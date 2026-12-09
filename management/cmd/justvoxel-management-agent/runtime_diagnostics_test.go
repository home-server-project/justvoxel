package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func runtimeRequest(t *testing.T, s *server, path string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	registerRuntimeDiagnosticsRoutes(mux, s)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, surfaceRequest(http.MethodGet, path, ""))
	return response
}

func TestRuntimeDiagnosticsRequireAdministratorAndKnownTargets(t *testing.T) {
	f := newInstanceActivationFixture(t)
	previous := instanceRuntimes
	instanceRuntimes = f.backend
	t.Cleanup(func() { instanceRuntimes = previous })
	paths := []string{"/v1/admin/runtime/services", "/v1/admin/runtime/services/jv-a1b2c3", "/v1/admin/runtime/health"}
	for _, role := range []principalRole{roleOperator, roleViewer} {
		s := surfaceTestServer(t, role)
		for _, path := range paths {
			if response := runtimeRequest(t, s, path); response.Code != http.StatusForbidden {
				t.Fatalf("%s: %s returned %d", role, path, response.Code)
			}
		}
	}
	administrator := surfaceTestServer(t, roleAdministrator)
	external := administrator.sessions["token"]
	external.AuthSource, external.ConnectionID = authSourceExternal, "remote"
	administrator.sessions["token"] = external
	if response := runtimeRequest(t, administrator, paths[0]); response.Code != http.StatusForbidden {
		t.Fatal("external principal reached Runtime inventory")
	}

	administrator = surfaceTestServer(t, roleAdministrator)
	list := runtimeRequest(t, administrator, paths[0])
	if list.Code != http.StatusOK {
		t.Fatalf("inventory returned %d %s", list.Code, list.Body)
	}
	for _, config := range f.configs {
		if !strings.Contains(list.Body.String(), config.ID) {
			t.Fatalf("registered instance %s missing from inventory", config.ID)
		}
	}
	for _, target := range []string{"sshd.service", "jv-nope999", "arbitrary-container", url.PathEscape("../etc/passwd")} {
		response := runtimeRequest(t, administrator, paths[0]+"/"+target)
		if response.Code != http.StatusNotFound {
			t.Fatalf("accepted target %q: %d", target, response.Code)
		}
	}
	for _, query := range []string{"?unit=ssh.service", "?cursor=--all", "?cursor=a&cursor=b"} {
		response := runtimeRequest(t, administrator, paths[1]+query)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("accepted query %q: %d", query, response.Code)
		}
	}
}

func TestRuntimeSnapshotVelocityDisabled(t *testing.T) {
	previousBackend, previousNative := instanceRuntimes, runRuntimeNative
	t.Cleanup(func() { instanceRuntimes, runRuntimeNative = previousBackend, previousNative })
	administrator := surfaceTestServer(t, roleAdministrator)

	for _, tc := range []struct {
		name, id, unit, network string
		load, active, sub, want string
	}{
		{"default Network", "velocity", "justvoxel-velocity.service", "", "not-found", "inactive", "dead", "disabled"},
		{"disabled absent", "velocity", "justvoxel-velocity.service", "disabled", "not-found", "inactive", "dead", "disabled"},
		{"disabled inactive", "velocity", "justvoxel-velocity.service", "disabled", "loaded", "inactive", "dead", "disabled"},
		{"enabled absent", "velocity", "justvoxel-velocity.service", "enabled", "not-found", "inactive", "dead", "missing"},
		{"enabled inactive", "velocity", "justvoxel-velocity.service", "enabled", "loaded", "inactive", "dead", "stopped"},
		{"invalid configuration absent", "velocity", "justvoxel-velocity.service", "invalid", "not-found", "inactive", "dead", "missing"},
		{"invalid configuration inactive", "velocity", "justvoxel-velocity.service", "invalid", "loaded", "inactive", "dead", "stopped"},
		{"disabled active", "velocity", "justvoxel-velocity.service", "disabled", "loaded", "active", "running", "running"},
		{"disabled failed", "velocity", "justvoxel-velocity.service", "disabled", "loaded", "failed", "failed", "failed"},
		{"disabled starting", "velocity", "justvoxel-velocity.service", "disabled", "loaded", "activating", "start", "starting"},
		{"disabled restarting", "velocity", "justvoxel-velocity.service", "disabled", "loaded", "inactive", "dead-before-auto-restart", "restarting"},
		{"disabled stopping", "velocity", "justvoxel-velocity.service", "disabled", "loaded", "deactivating", "stop", "stopping"},
		{"unavailable unit status", "velocity", "justvoxel-velocity.service", "disabled", "", "", "", "unavailable"},
		{"another absent service", "webui", "justvoxel-webui.service", "disabled", "not-found", "inactive", "dead", "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &instanceRuntimeBackend{store: testMinecraftInstances(t), networkRoot: t.TempDir()}
			instanceRuntimes = b
			statePath := filepath.Join(b.networkDirectory(), "state.json")
			switch tc.network {
			case "disabled", "enabled":
				network := networkDefaultState()
				network.Config.Enabled = tc.network == "enabled"
				network.ForwardingSecret, network.FloodgateKey = strings.Repeat("a", 64), make([]byte, 16)
				if err := b.writeJSON(statePath, network, false); err != nil {
					t.Fatal(err)
				}
			case "invalid":
				if err := b.writePrivate(statePath, []byte("{"), false); err != nil {
					t.Fatal(err)
				}
			}
			runRuntimeNative = func(_ context.Context, name string, args ...string) ([]byte, error) {
				switch {
				case name == "systemctl" && slices.Contains(args, tc.unit):
					return []byte(fmt.Sprintf("LoadState=%s\nActiveState=%s\nSubState=%s\n", tc.load, tc.active, tc.sub)), nil
				case name == "journalctl" && slices.Contains(args, "--output-fields=EXIT_CODE,EXIT_STATUS"):
					return nil, nil
				case name == "journalctl" && slices.Contains(args, "_SYSTEMD_UNIT="+tc.unit):
					return runtimeJournalFixture(1, "previous runtime message"), nil
				default:
					return nil, fmt.Errorf("unexpected runtime command %s %v", name, args)
				}
			}
			response := runtimeRequest(t, administrator, "/v1/admin/runtime/services/"+tc.id)
			if response.Code != http.StatusOK {
				t.Fatalf("snapshot returned %d: %s", response.Code, response.Body)
			}
			var snapshot runtimeSnapshot
			if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
				t.Fatal(err)
			}
			if snapshot.Service.State != tc.want {
				t.Errorf("state = %q, want %q", snapshot.Service.State, tc.want)
			}
			metadata := snapshot.Service.Metadata
			if metadata["unit"] != tc.unit || metadata["load_state"] != tc.load || metadata["active_state"] != tc.active || metadata["sub_state"] != tc.sub {
				t.Errorf("native unit metadata changed: %v", metadata)
			}
			journal := snapshot.Journal
			if journal.Unavailable || len(journal.Entries) != 1 || journal.Entries[0].Message != "previous runtime message" || journal.Cursor != runtimeFixtureCursor(1) {
				t.Errorf("journal was not retained: %+v", journal)
			}
		})
	}
}

func TestRuntimeTargetUsesIndependentImmutableInstances(t *testing.T) {
	f := newInstanceActivationFixture(t)
	services, err := runtimeServices(f.backend, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, config := range f.configs {
		target, ok := runtimeTarget(services, config.ID)
		if !ok || target.InstanceID != config.ID || target.config == nil || target.config.Runtime.ID != config.ID ||
			target.unit != "minecraft-"+config.ID+".service" || target.container != "minecraft-"+config.ID {
			t.Fatalf("incorrect target for %s", config.ID)
		}
	}
	if _, ok := runtimeTarget(services, "minecraft-"+f.configs[0].ID+".service"); ok {
		t.Fatal("resolved a unit name as a service ID")
	}
}

func TestRuntimeStatesAndRestartEvidence(t *testing.T) {
	for _, tt := range []struct {
		load, active, sub, container string
		minecraft, ready             bool
		want                         string
	}{
		{"loaded", "active", "running", "", false, false, "running"},
		{"loaded", "active", "running", "running", true, false, "starting"},
		{"loaded", "active", "running", "running", true, true, "running"},
		{"loaded", "active", "running", "absent", true, false, "unknown"},
		{"loaded", "inactive", "dead", "absent", true, false, "stopped"},
		{"loaded", "activating", "start-pre", "", true, false, "starting"},
		{"loaded", "activating", "auto-restart", "absent", true, false, "restarting"},
		{"loaded", "active", "auto-restart-queued", "", true, false, "restarting"},
		{"loaded", "failed", "failed", "", true, false, "failed"},
		{"not-found", "inactive", "dead", "", false, false, "missing"},
		{"", "", "", "", false, false, "unavailable"},
	} {
		if got := runtimeState(map[string]string{"LoadState": tt.load, "ActiveState": tt.active, "SubState": tt.sub}, tt.minecraft, tt.container, tt.ready); got != tt.want {
			t.Errorf("%+v: got %q", tt, got)
		}
	}
	now := time.Now()
	events := []runtimeRestartEvent{{8, now.Add(-3 * time.Minute)}, {9, now.Add(-2 * time.Minute)}, {10, now.Add(-time.Minute)}}
	props := map[string]string{"NRestarts": "10", "ActiveState": "activating"}
	if !runtimeLoopCandidate(props, "restarting") || !runtimeRestartLoop(props, events, time.Time{}) {
		t.Fatal("the recent consecutive automatic restarts did not establish a loop")
	}
	if runtimeRestartLoop(props, nil, time.Time{}) || runtimeRestartLoop(props, events[1:], time.Time{}) {
		t.Fatal("a cumulative counter became recent evidence")
	}
	if runtimeLoopCandidate(props, "running") || runtimeRestartLoop(props, events, now.Add(-150*time.Second)) {
		t.Fatal("confirmed recovery did not clear the loop")
	}
	props["NRestarts"] = "0"
	if runtimeRestartLoop(props, events, time.Time{}) {
		t.Fatal("a manual stop/restart could re-use old automatic events")
	}
}

func runtimeFixtureCursor(index int) string {
	return fmt.Sprintf("s=abcd;i=%x;b=abcd;m=%x;t=%x;x=%x", index, index, index, index)
}

func runtimeJournalFixture(index int, message string) []byte {
	row, _ := json.Marshal(map[string]string{
		"__CURSOR": runtimeFixtureCursor(index), "__REALTIME_TIMESTAMP": fmt.Sprint(1700000000000000 + index),
		"MESSAGE": message, "PRIORITY": "6",
	})
	return append(row, '\n')
}

func TestRuntimeJournalContinuityBoundsAndRedaction(t *testing.T) {
	old := runRuntimeNative
	t.Cleanup(func() { runRuntimeNative = old })
	target := runtimeService{ID: "jv-a1b2c3", unit: "minecraft-jv-a1b2c3.service", container: "minecraft-jv-a1b2c3", config: &instanceRuntimeRecord{
		Runtime: minecraftInstanceRuntimeConfig{RCONPassword: "private-rcon-value"},
	}}
	var mode string
	runRuntimeNative = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 2*time.Second {
			t.Fatal("unbounded journal request")
		}
		for _, match := range []string{"--boot=0", "_PID=1", "UNIT=" + target.unit, "_SYSTEMD_UNIT=" + target.unit, "_UID=0", "_COMM=conmon", "CONTAINER_NAME=" + target.container} {
			if name != "journalctl" || !slices.Contains(args, match) {
				t.Fatalf("missing exact journal attribution %q: %v", match, args)
			}
		}
		if strings.Contains(strings.Join(args, " "), "CONTAINER_ID_FULL=") {
			t.Fatal("journal tied to a transient container ID")
		}
		switch mode {
		case "initial":
			return bytes.Join([][]byte{
				runtimeJournalFixture(1, "old container stdout"),
				runtimeJournalFixture(2, "unit stopped and scheduled a restart"),
				runtimeJournalFixture(3, "new container stdout"),
			}, nil), nil
		case "incremental":
			if !slices.Contains(args, "--cursor="+runtimeFixtureCursor(3)) || !slices.Contains(args, "--lines=+62") {
				t.Fatalf("missing inclusive bounded cursor: %v", args)
			}
			return bytes.Join([][]byte{
				runtimeJournalFixture(3, "duplicate anchor"),
				runtimeJournalFixture(4, "echo private-rcon-value"),
				runtimeJournalFixture(4, "duplicate entry"),
				runtimeJournalFixture(5, "Authorization: Bearer should-not-leak"),
				runtimeJournalFixture(6, "https://login.provider.test/a/private-login"),
			}, nil), nil
		case "rotation":
			return runtimeJournalFixture(99, "most recent message"), nil
		case "bounded":
			var out bytes.Buffer
			for i := 1; i <= runtimeJournalEntries+1; i++ {
				message := "entry"
				if i == 3 {
					message = strings.Repeat("x", supportLineLimit+1)
				}
				out.Write(runtimeJournalFixture(i, message))
			}
			return out.Bytes(), nil
		case "bytes":
			var out bytes.Buffer
			for i := 1; i <= runtimeJournalEntries; i++ {
				out.Write(runtimeJournalFixture(i, strings.Repeat("x", supportLineLimit)))
			}
			return out.Bytes(), nil
		case "unavailable":
			return nil, errors.New("privileged stderr")
		default:
			return nil, nil
		}
	}
	mode = "initial"
	initial := readRuntimeJournal(context.Background(), target, "")
	if initial.Unavailable || len(initial.Entries) != 3 || initial.Entries[0].Message != "old container stdout" ||
		initial.Entries[2].Message != "new container stdout" || !initial.Entries[0].Timestamp.Before(initial.Entries[2].Timestamp) {
		t.Fatalf("initial chronological journal: %+v", initial)
	}
	mode = "incremental"
	increment := readRuntimeJournal(context.Background(), target, initial.Cursor)
	serialized, _ := json.Marshal(increment)
	if increment.Gap || len(increment.Entries) != 3 || increment.Cursor != runtimeFixtureCursor(6) ||
		strings.Contains(string(serialized), "duplicate") || strings.Contains(string(serialized), "private-rcon-value") ||
		strings.Contains(string(serialized), "should-not-leak") || strings.Contains(string(serialized), "private-login") {
		t.Fatalf("incremental diagnostics: %s", serialized)
	}
	mode = "rotation"
	if result := readRuntimeJournal(context.Background(), target, initial.Cursor); !result.Gap || len(result.Entries) != 1 {
		t.Fatalf("rotation not reported: %+v", result)
	}
	mode = "bounded"
	if result := readRuntimeJournal(context.Background(), target, ""); !result.Limited ||
		len(result.Entries) != runtimeJournalEntries || !result.Entries[1].Omitted {
		t.Fatalf("entry and history limits not reported: %+v", result)
	}
	mode = "bytes"
	if result := readRuntimeJournal(context.Background(), target, ""); !result.Limited || !result.More ||
		len(result.Entries) == 0 || len(result.Entries) >= runtimeJournalEntries {
		t.Fatalf("response byte budget was not enforced: %d entries", len(result.Entries))
	}
	mode = "unavailable"
	if result := readRuntimeJournal(context.Background(), target, ""); !result.Unavailable {
		t.Fatal("journal access error appeared as an empty journal")
	}
	mode = ""
	if result := readRuntimeJournal(context.Background(), target, ""); result.Unavailable || len(result.Entries) != 0 {
		t.Fatal("empty journal appeared unavailable")
	}
}

func TestRuntimeRestartJournalUsesTrustedRecentAutomaticEvidence(t *testing.T) {
	old := runRuntimeNative
	t.Cleanup(func() { runRuntimeNative = old })
	target := runtimeService{unit: "minecraft-jv-a1b2c3.service"}
	now := time.Now()
	runRuntimeNative = func(_ context.Context, name string, args ...string) ([]byte, error) {
		for _, required := range []string{"--since=-5min", "_PID=1", "UNIT=" + target.unit, "MESSAGE_ID=" + runtimeRestartMessage} {
			if name != "journalctl" || !slices.Contains(args, required) {
				t.Fatalf("missing trusted recent evidence filter %q: %v", required, args)
			}
		}
		var result bytes.Buffer
		for i := 1; i <= 4; i++ {
			message, unit := "Scheduled restart job.", target.unit
			if i == 3 {
				message = "Scheduled restart job immediately on client request."
			}
			if i == 4 {
				unit = "other.service"
			}
			row, _ := json.Marshal(map[string]string{
				"__CURSOR": runtimeFixtureCursor(i), "__REALTIME_TIMESTAMP": fmt.Sprint(now.UnixMicro()), "UNIT": unit,
				"N_RESTARTS": fmt.Sprint(i), "MESSAGE": message,
			})
			result.Write(append(row, '\n'))
		}
		return result.Bytes(), nil
	}
	events := readRuntimeRestarts(context.Background(), []runtimeService{target})[target.unit]
	if len(events) != 2 || events[0].count != 1 || events[1].count != 2 {
		t.Fatalf("incorrect automatic restart evidence: %+v", events)
	}
}

func TestRuntimeMissingContainerAndNativeBedrockMetadata(t *testing.T) {
	old := runRuntimeProbe
	t.Cleanup(func() { runRuntimeProbe = old })
	runRuntimeProbe = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "podman" || !slices.Equal(args, []string{"ps", "--all", "--filter", "name=^minecraft-jv-bedrock$", "--format", "{{.Names}}"}) {
			t.Fatalf("unexpected runtime probe: %s %v", name, args)
		}
		return nil, nil
	}
	container := observeRuntimeContainer(context.Background(), runtimeService{
		container: "minecraft-jv-bedrock", config: &instanceRuntimeRecord{},
	})
	if container.status != "absent" || container.exit != "" || container.image != "" {
		t.Fatalf("container absence implied exit or image evidence: %+v", container)
	}
	b := &instanceRuntimeBackend{}
	b.command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "podman" || len(args) < 3 || args[2] != "docker.io/itzg/minecraft-bedrock-server:latest" {
			t.Fatalf("incorrect local image lookup: %s %v", name, args)
		}
		return nil, errors.New("local image unavailable")
	}
	target := runtimeService{InstanceID: "jv-bedrock", Software: "bedrock", Metadata: map[string]string{}, config: &instanceRuntimeRecord{
		Runtime: minecraftInstanceRuntimeConfig{Software: "bedrock", ImageTag: "latest", JavaMemory: "4G", ContainerMemory: "2G"},
	}}
	addMinecraftRuntimeMetadata(context.Background(), b, target, container, false)
	if target.Metadata["crossplay"] != "native_bedrock" || target.Metadata["container_memory"] != "2G" || target.Metadata["readiness"] != "unconfirmed" {
		t.Fatalf("Bedrock metadata: %v", target.Metadata)
	}
	for _, key := range []string{"java_memory", "java_version", "running_image_id", "cached_image_id"} {
		if _, ok := target.Metadata[key]; ok {
			t.Fatalf("unexpected metadata %s", key)
		}
	}
}

func TestRuntimeExitAndUPSDriverUseFixedNativeEvidence(t *testing.T) {
	oldNative, oldProbe := runRuntimeNative, runRuntimeProbe
	t.Cleanup(func() { runRuntimeNative, runRuntimeProbe = oldNative, oldProbe })
	target := runtimeService{unit: "minecraft-jv-a1b2c3.service", Metadata: map[string]string{}}
	runRuntimeNative = func(_ context.Context, name string, args ...string) ([]byte, error) {
		for _, required := range []string{"--boot=0", "_PID=1", "UNIT=" + target.unit, "MESSAGE_ID=" + runtimeExitMessage, "--grep=Main process exited"} {
			if name != "journalctl" || !slices.Contains(args, required) {
				t.Fatalf("unscoped exit evidence: %s %v", name, args)
			}
		}
		row, _ := json.Marshal(map[string]string{
			"__CURSOR": runtimeFixtureCursor(1), "__REALTIME_TIMESTAMP": "1700000000000000",
			"EXIT_CODE": "killed", "EXIT_STATUS": "9",
		})
		return row, nil
	}
	addRuntimeJournalExit(context.Background(), target)
	if target.Metadata["last_exit_status"] != "9" || target.Metadata["exit_reason"] != "signaled" || target.Metadata["termination"] == "" {
		t.Fatalf("previous main exit was not recovered: %v", target.Metadata)
	}
	unit := "nut-driver@escaped-name.service"
	runRuntimeProbe = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "upsdrvsvcctl" || !slices.Equal(args, []string{"list", "ups.local"}) {
			t.Fatalf("expected the fixed read-only UPS mapping query, received %s %v", name, args)
		}
		return []byte(unit + "\n"), nil
	}
	if got := runtimeUPSDriverUnit(context.Background(), "ups.local"); got != unit {
		t.Fatalf("UPS driver unit = %q", got)
	}
	unit = "sshd.service"
	if got := runtimeUPSDriverUnit(context.Background(), "ups.local"); got != "" {
		t.Fatalf("UPS mapping accepted an unrelated unit: %q", got)
	}
}

func TestRuntimeVersionEvidenceRejectsChatAndKeepsSoftwareSpecificFields(t *testing.T) {
	for _, sample := range []struct{ message, software, key, version string }{
		{"[16:30:00 INFO]: Starting minecraft server version 1.21.10", "paper", "observed_version", "1.21.10"},
		{"[16:30:00] [main/INFO]: Loading Minecraft 1.21.10 with Fabric Loader 0.17.0", "fabric", "observed_version", "1.21.10"},
		{"[2026-11-23 16:30:00:001 INFO] Version: 1.21.90.4", "bedrock", "observed_version", "1.21.90.4"},
		{"[16:30:00 INFO]: [bootstrap] Running Java 25 (OpenJDK)", "paper", "java_version", "25"},
		{"[16:30:00 INFO]: [floodgate] Loading server plugin floodgate v2.2.5-SNAPSHOT", "paper", "floodgate_version", "2.2.5-SNAPSHOT"},
		{"[16:30:00 INFO]: <user> Running Java 99", "paper", "", ""},
		{"[16:30:00 INFO]: Running Java 25", "bedrock", "", ""},
	} {
		if key, version := runtimeObservedVersion(sample.message, sample.software); key != sample.key || version != sample.version {
			t.Errorf("%q produced %q=%q", sample.message, key, version)
		}
	}
}
