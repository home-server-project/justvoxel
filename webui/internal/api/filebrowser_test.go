package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAdminFileBrowserActionsAreExplicit(t *testing.T) {
	calls := 0
	expectedAction := "refresh"
	client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/v1/admin/filebrowser/"+expectedAction || r.Header.Get("Authorization") != "Bearer session-token" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})}}
	for _, action := range []string{"start", "stop", "refresh", "availability"} {
		expectedAction = action
		if err := client.AdminFileBrowserAction(context.Background(), "session-token", action, "on-demand"); err != nil {
			t.Fatal(err)
		}
	}
	for _, action := range []string{"restart", "mount", "refresh/other.service", "../system/reboot", ""} {
		if err := client.AdminFileBrowserAction(context.Background(), "session-token", action, ""); err == nil {
			t.Fatal("unbounded action", action)
		}
	}
	if calls != 4 {
		t.Fatalf("unbounded actions sent %d requests", calls)
	}
}

func TestAdminFileBrowserUpdateUsesFixedRouteAndOwnTimeout(t *testing.T) {
	client := &Client{http: &http.Client{Timeout: 10 * time.Second, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/v1/admin/filebrowser/update" || r.Body != nil || r.Header.Get("Authorization") != "Bearer session-token" {
			t.Fatalf("unexpected update request: %s %s", r.Method, r.URL)
		}
		deadline, ok := r.Context().Deadline()
		if remaining := time.Until(deadline); !ok || remaining < 9*time.Minute || remaining > 10*time.Minute {
			t.Fatalf("unexpected update timeout: %v", remaining)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"result":"activated","version":"2.0.2-stable"}`))}, nil
	})}}
	result, err := client.AdminFileBrowserUpdate(context.Background(), "session-token")
	if err != nil || result.Result != "activated" || result.Version != "2.0.2-stable" {
		t.Fatalf("update result = %#v, %v", result, err)
	}
	if client.http.Timeout != 10*time.Second {
		t.Fatal("update changed the timeout for other API calls")
	}
}

func TestAdminFileBrowserCheckUsesFixedReadOnlyRouteAndOwnTimeout(t *testing.T) {
	client := &Client{http: &http.Client{Timeout: 1 * time.Second, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/admin/filebrowser/update-check" ||
			r.Body != nil || r.Header.Get("Authorization") != "Bearer session-token" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
		}
		if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) < 10*time.Second {
			t.Fatal("missing dedicated update-check timeout")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"update_availability":"current"}`))}, nil
	})}}
	out, err := client.AdminFileBrowserCheckUpdate(context.Background(), "session-token")
	if err != nil || out.UpdateAvailability != "current" || client.http.Timeout != time.Second {
		t.Fatalf("update check: %#v, %v", out, err)
	}
}
