package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPlayitNetherNetPermissionsAndValidation(t *testing.T) {
	oldDir := playitNetherNetDir
	oldRestart := playitNetherNetRestart
	playitNetherNetDir = filepath.Join(t.TempDir(), "playit-nethernet")
	playitNetherNetRestart = func(context.Context, int) []string { return nil }
	t.Cleanup(func() {
		playitNetherNetDir = oldDir
		playitNetherNetRestart = oldRestart
	})

	for _, role := range []principalRole{roleOperator, roleViewer} {
		rr := networkAdminRequest(roleServerForTest(role), "/v1/admin/network/remote-access/playit/nethernet", `{"action":"save","port":19132,"token":"pnx1.5327035.secretvalue"}`)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("role %s status = %d, want 403", role, rr.Code)
		}
	}

	for _, body := range []string{
		`{"action":"unknown","port":19132}`,
		`{"action":"save","port":80,"token":"pnx1.5327035.secretvalue"}`,
		`{"action":"save","port":70000,"token":"pnx1.5327035.secretvalue"}`,
		`{"action":"save","port":19132,"token":"short"}`,
		`{"action":"save","port":19132,"token":"bad token with space"}`,
		`{"action":"save","port":19132,"token":"bad'quote123"}`,
		`{"action":"save","port":19132,"token":"bad\"quote123"}`,
		`{"action":"clear","port":19132,"token":"pnx1.5327035.unexpected"}`,
		`{"action":"clear","port":0}`,
	} {
		rr := networkAdminRequest(adminServerForTest(), "/v1/admin/network/remote-access/playit/nethernet", body)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("body %s status = %d, want 400", body, rr.Code)
		}
		if strings.Contains(rr.Body.String(), "secretvalue") || strings.Contains(rr.Body.String(), "unexpected") {
			t.Fatalf("token reflected in error response: %s", rr.Body.String())
		}
	}
}

func TestPlayitNetherNetSaveClearAndRestart(t *testing.T) {
	oldDir := playitNetherNetDir
	oldRestart := playitNetherNetRestart
	playitNetherNetDir = filepath.Join(t.TempDir(), "playit-nethernet")
	var restartedPorts []int
	playitNetherNetRestart = func(_ context.Context, port int) []string {
		restartedPorts = append(restartedPorts, port)
		return []string{"justvoxel-velocity.service"}
	}
	t.Cleanup(func() {
		playitNetherNetDir = oldDir
		playitNetherNetRestart = oldRestart
	})

	const secret = "pnx1.5327035.super-secret-value"
	rr := networkAdminRequest(adminServerForTest(), "/v1/admin/network/remote-access/playit/nethernet", `{"action":"save","port":19132,"token":"`+secret+`"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("save status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), secret) {
		t.Fatalf("token leaked in save response: %s", rr.Body.String())
	}
	var out struct {
		OK             bool     `json:"ok"`
		NetherNetPorts []int    `json:"nethernet_ports"`
		Restarted      []string `json:"restarted"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || !reflect.DeepEqual(out.NetherNetPorts, []int{19132}) || !reflect.DeepEqual(out.Restarted, []string{"justvoxel-velocity.service"}) {
		t.Fatalf("unexpected save response: %+v", out)
	}
	target := filepath.Join(playitNetherNetDir, "19132.token")
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("token file mode = %o, want 0600", info.Mode().Perm())
	}
	raw, err := os.ReadFile(target)
	if err != nil || string(raw) != secret {
		t.Fatalf("token contents mismatch: %q, %v", string(raw), err)
	}

	rr = networkAdminRequest(adminServerForTest(), "/v1/admin/network/remote-access/playit/nethernet", `{"action":"clear","port":19132}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("clear status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("token file still present after clear: %v", err)
	}
	if ports := playitNetherNetConfiguredPorts(); len(ports) != 0 {
		t.Fatalf("expected no configured ports after clear, got %v", ports)
	}
	if !reflect.DeepEqual(restartedPorts, []int{19132, 19132}) {
		t.Fatalf("restartedPorts = %v, want [19132 19132]", restartedPorts)
	}
}
