package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestFileBrowserCheckObservesOnlyComparableImages(t *testing.T) {
	config := []byte(fmt.Sprintf(`{"os":%q,"architecture":%q}`, runtime.GOOS, runtime.GOARCH))
	imageID := strings.TrimPrefix(fileBrowserDigest(config), "sha256:")
	manifest := func(annotation string) []byte {
		return []byte(fmt.Sprintf(`{"schemaVersion":2,"config":{"digest":"sha256:%s"},"annotations":{"test":%q}}`, imageID, annotation))
	}
	local := manifest("local")
	for _, tc := range []struct {
		name, state, want string
		local, remote     []byte
		registryFails     bool
		noPlatform        bool
		changed           bool
	}{
		{name: "running image is current", state: "active", want: "current", local: local, remote: local},
		{name: "running image differs", state: "active", want: "available", local: local, remote: manifest("new")},
		{name: "stopped uses cached image", state: "inactive", want: "current", local: local, remote: local},
		{name: "missing local identity", state: "active", want: "unavailable"},
		{name: "ambiguous remote identity", state: "active", want: "unavailable", local: local, remote: []byte(`{"schemaVersion":2,"manifests":[]}`)},
		{name: "no matching platform", state: "active", want: "unavailable", local: local, remote: local, noPlatform: true},
		{name: "changed during the check", state: "active", want: "unavailable", local: local, remote: local, changed: true},
		{name: "registry failure", state: "active", want: "failed", local: local, registryFails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := systemMonitorProfileTestServer(t, roleAdministrator)
			session := s.sessions["token"]
			session.Username = systemAdminUsername
			s.sessions["token"] = session
			oldCommand, oldHealth := fileBrowserCommand, fileBrowserHealth
			t.Cleanup(func() { fileBrowserCommand, fileBrowserHealth = oldCommand, oldHealth })
			registryCalls, localReads := 0, 0
			fileBrowserHealth = func(context.Context) bool { return tc.state == "active" }
			fileBrowserCommand = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("unbounded File Browser check command")
				}
				command := cmd + " " + strings.Join(args, " ")
				switch {
				case command == "systemctl show --property=ActiveState --value "+fileBrowserUnit:
					return []byte(tc.state), nil
				case command == "podman container inspect --format {{.State.Running}} {{.Image}} "+fileBrowserContainer:
					if tc.state != "active" {
						t.Fatal("inspected the running container while stopped")
					}
					return []byte("true sha256:" + imageID), nil
				case strings.HasPrefix(command, "podman image inspect --format "):
					ref := imageID
					if tc.state != "active" && (strings.Contains(command, "{{.ID}}") || localReads == 0) {
						ref = fileBrowserImage
					}
					if !strings.HasSuffix(command, " "+ref) {
						t.Fatalf("used incorrect image reference: %s", command)
					}
					if strings.Contains(command, "org.opencontainers.image.version") {
						return []byte("2.0.1-stable"), nil
					}
					return []byte(imageID + " " + runtime.GOOS + " " + runtime.GOARCH), nil
				case command == "skopeo inspect --raw containers-storage:"+imageID:
					localReads++
					if tc.changed && localReads > 1 {
						return manifest("changed while checking"), nil
					}
					return tc.local, nil
				case command == "skopeo inspect --raw docker://"+fileBrowserImage:
					registryCalls++
					if tc.registryFails {
						return nil, errors.New("registry unavailable")
					}
					return []byte(`{"schemaVersion":2,"manifests":[{"digest":"` + fileBrowserDigest(tc.remote) + `"}]}`), nil
				case cmd == "/usr/bin/bash":
					if len(args) != 6 || args[4] != runtime.GOOS || args[5] != runtime.GOARCH ||
						!strings.Contains(args[1], "jv_manifest_platform_digest") {
						t.Fatalf("unexpected platform selector: %v", args)
					}
					if tc.noPlatform {
						return nil, nil
					}
					return []byte(fileBrowserDigest(tc.remote)), nil
				case strings.HasPrefix(command, "skopeo inspect --raw docker://"):
					return tc.remote, nil
				case strings.HasPrefix(command, "skopeo inspect --raw --config docker://"):
					return config, nil
				default:
					t.Fatalf("read-only check dispatched unexpected command: %s", command)
					return nil, nil
				}
			}
			mux := http.NewServeMux()
			registerFileBrowserRoutes(mux, s)
			for _, query := range []string{"", "?details=version"} {
				rr := httptest.NewRecorder()
				mux.ServeHTTP(rr, systemMonitorProfileRequest("GET", "/v1/admin/filebrowser"+query, nil))
				if rr.Code != 200 || registryCalls != 0 || localReads != 0 {
					t.Fatalf("ordinary status performed update inspection: %d %s", rr.Code, rr.Body.String())
				}
			}
			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, systemMonitorProfileRequest("GET", "/v1/admin/filebrowser/update-check", nil))
			var result fileBrowserUpdateCheck
			if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &result) != nil || result.UpdateAvailability != tc.want {
				t.Fatalf("update check: %d %s", rr.Code, rr.Body.String())
			}
			if result.State != tc.state || result.Availability != "on-demand" {
				t.Fatalf("unexpected local settings: %#v", result)
			}
			if tc.state == "active" && (result.Version != "2.0.1-stable" || result.CachedVersion != "") {
				t.Fatalf("expected only a running version: %#v", result)
			}
			if tc.state == "inactive" && (result.CachedVersion != "2.0.1-stable" || result.Version != "") {
				t.Fatalf("expected only a cached version: %#v", result)
			}
			if (tc.local != nil && registryCalls != 1) || (tc.local == nil && registryCalls != 0) {
				t.Fatalf("unexpected number of registry checks: %d", registryCalls)
			}
		})
	}
}
