package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeStatusFixture(t *testing.T, script string) string {
	t.Helper()
	helper := filepath.Join(t.TempDir(), "status-fixture")
	if err := os.WriteFile(helper, []byte("#!/usr/bin/bash\nset -eu\n"+script), 0700); err != nil {
		t.Fatal(err)
	}
	return helper
}

func TestStatusCollectorHTTPContract(t *testing.T) {
	now := time.Now()
	s := &server{webUID: 123, sessions: map[string]session{
		"valid":      {Created: now, LastSeen: now},
		"mustChange": {Created: now, LastSeen: now, MustChange: true},
	}}
	const normal = `{"system":{"health":"Healthy"}}`
	const degraded = `{"system":{"health":"Attention needed"},"extended":{"storage":{"system":{"available_kib":null}}}}`
	helper := writeStatusFixture(t, `
case "$*" in
    status) echo '`+normal+`' ;;
    'status --details') echo '`+degraded+`' ;;
    *) exit 3 ;;
esac
`)
	failed := writeStatusFixture(t, "printf '%s' '"+normal+"'\nexit 3\n")
	invalid := writeStatusFixture(t, "echo 'invalid JSON'\n")
	for _, tc := range []struct {
		name, helper, query, token, body string
		uid                              uint32
		code                             int
	}{
		{"wrong peer", helper, "", "valid", `{"error":"peer not permitted"}`, 124, 403},
		{"missing session", helper, "", "", `{"error":"invalid session"}`, 123, 401},
		{"password change", helper, "", "mustChange", `{"error":"password change required"}`, 123, 403},
		{"normal", helper, "", "valid", normal, 123, 200},
		{"complete failure", failed, "", "valid", `{"error":"status collection failed"}`, 123, 503},
		{"invalid JSON", invalid, "", "valid", `{"error":"status collector returned invalid data"}`, 123, 500},
		{"degraded details after failure", helper, "?details=1", "valid", degraded, 123, 200},
		{"root after failure", helper, "", "", normal, 0, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
				s.serveStatus(w, r, tc.helper)
			})
			req := httptest.NewRequest(http.MethodGet, "/v1/status"+tc.query, nil)
			req = req.WithContext(context.WithValue(req.Context(), peerUIDKey{}, tc.uid))
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rr := httptest.NewRecorder()
			s.requirePeer(mux).ServeHTTP(rr, req)
			if rr.Code != tc.code || strings.TrimSpace(rr.Body.String()) != tc.body {
				t.Fatalf("got HTTP %d with %s, want HTTP %d with %s", rr.Code, rr.Body, tc.code, tc.body)
			}
			if tc.code == http.StatusOK && (rr.Header().Get("Content-Type") != "application/json" ||
				rr.Header().Get("Cache-Control") != "no-store") {
				t.Fatalf("unexpected status response headers: %v", rr.Header())
			}
		})
	}
}

func TestStatusCollectorProcessGroupCleanup(t *testing.T) {
	for _, scenario := range []string{"leader-exits", "request-canceled", "request-deadline"} {
		t.Run(scenario, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "child-pid")
			t.Setenv("JV_STATUS_CHILD_PID_FILE", pidFile)
			script := `
sleep 10 &
printf '%s\n' "$!" >"$JV_STATUS_CHILD_PID_FILE"
`
			if scenario != "leader-exits" {
				script += "wait\n"
			}
			helper := writeStatusFixture(t, script)
			req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
			ctx, cancel := context.WithCancel(context.WithValue(req.Context(), peerUIDKey{}, uint32(0)))
			defer cancel()
			if scenario == "request-deadline" {
				deadlineCtx, cancelDeadline := context.WithTimeout(ctx, time.Second)
				defer cancelDeadline()
				ctx = deadlineCtx
			}
			rr := httptest.NewRecorder()
			done := make(chan struct{})
			go func() {
				defer close(done)
				(&server{}).serveStatus(rr, req.WithContext(ctx), helper)
			}()

			var childPID int
			startDeadline := time.Now().Add(2 * time.Second)
			for childPID == 0 && time.Now().Before(startDeadline) {
				raw, _ := os.ReadFile(pidFile)
				childPID, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
				if childPID == 0 {
					time.Sleep(10 * time.Millisecond)
				}
			}
			if childPID <= 0 {
				t.Fatal("collector fixture did not start its child")
			}
			if scenario == "request-canceled" {
				cancel()
			}
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("status request hung with inherited output pipes")
			}
			if rr.Code != http.StatusServiceUnavailable ||
				strings.TrimSpace(rr.Body.String()) != `{"error":"status collection failed"}` {
				t.Fatalf("got HTTP %d with %s", rr.Code, rr.Body)
			}

			// An orphan may remain a zombie until PID 1 reaps it.
			statFile := filepath.Join("/proc", strconv.Itoa(childPID), "stat")
			cleanupDeadline := time.Now().Add(time.Second)
			for {
				stat, err := os.ReadFile(statFile)
				if os.IsNotExist(err) || errors.Is(err, syscall.ESRCH) {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if i := strings.LastIndex(string(stat), ") "); i >= 0 && i+2 < len(stat) && stat[i+2] == 'Z' {
					break
				}
				if time.Now().After(cleanupDeadline) {
					t.Fatalf("status collector child %d survived process-group cleanup", childPID)
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}
