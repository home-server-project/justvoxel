package main

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const runtimeDiagnosticsTimeout = 9 * time.Second

type runtimeService struct {
	ID         string            `json:"id"`
	Name       string            `json:"name,omitempty"`
	InstanceID string            `json:"instance_id,omitempty"`
	Software   string            `json:"software,omitempty"`
	State      string            `json:"state,omitempty"`
	Metadata   map[string]string `json:"metadata,omitempty"`
	unit       string
	container  string
	upsName    string
	config     *instanceRuntimeRecord
}

var runtimeSystemServices = []runtimeService{
	{ID: "velocity", Name: "Minecraft Network / Velocity", unit: "justvoxel-velocity.service", container: "justvoxel-velocity"},
	{ID: "management", Name: "JustVoxel Management Agent", unit: "justvoxel-management.service"},
	{ID: "webui", Name: "JustVoxel WebUI", unit: "justvoxel-webui.service"},
	{ID: "filebrowser", Name: "File Browser", unit: "justvoxel-filebrowser.service", container: "justvoxel-filebrowser"},
	{ID: "networkmanager", Name: "NetworkManager", unit: "NetworkManager.service"},
}

var runtimeUPSServices = []runtimeService{
	{ID: "ups_monitor", Name: "UPS monitor", unit: "nut-monitor.service"},
	{ID: "ups_server", Name: "UPS server", unit: "nut-server.service"},
	{ID: "ups_drivers", Name: "UPS driver enumerator", unit: "nut-driver-enumerator.service"},
}

func runtimeServices(b *instanceRuntimeBackend, includeConfig bool) ([]runtimeService, error) {
	instances, err := b.identities().listInstances("")
	if err != nil {
		return nil, err
	}
	services := make([]runtimeService, 0, len(instances)+len(runtimeSystemServices)+len(remoteProviders)+len(runtimeUPSServices))
	for _, instance := range instances {
		// The unit and stable container name follow the Quadlet's immutable ID.
		// Keep the journal accessible even with a missing runtime record or unit.
		if !instanceIDPattern.MatchString(instance.ID) {
			return nil, errInstanceID
		}
		target := runtimeService{
			ID: instance.ID, InstanceID: instance.ID, Name: instance.DisplayName,
			unit: "minecraft-" + instance.ID + ".service", container: "minecraft-" + instance.ID,
		}
		if includeConfig {
			target = runtimeServiceConfig(b, target)
		}
		services = append(services, target)
	}
	services = append(services, runtimeSystemServices...)
	for _, provider := range remoteProviders {
		services = append(services, runtimeService{ID: provider.id, Name: provider.name, unit: provider.unit})
	}
	if _, _, variant := upsCapability(); variant == "justvoxel-hws" {
		services = append(services, runtimeUPSServices...)
		if source, err := readUPSSource(); err == nil && source.Mode == "local" && source.Driver != "" {
			services = append(services, runtimeService{ID: "ups_driver", Name: "UPS driver", upsName: source.UPSName})
		}
	}
	return services, nil
}

func runtimeServiceConfig(b *instanceRuntimeBackend, target runtimeService) runtimeService {
	if target.InstanceID == "" {
		return target
	}
	secret := ""
	if record, err := b.readRecord(target.InstanceID); err == nil {
		target.Software, target.config = record.Runtime.Software, &record
		secret = record.Runtime.RCONPassword
	}
	// A configured secret must never appear even when copied into a display name.
	target.Name = runtimeSafeText(target.Name, secret)
	return target
}

func runtimeTarget(services []runtimeService, id string) (runtimeService, bool) {
	for _, service := range services {
		if service.ID == id {
			return service, true
		}
	}
	return runtimeService{}, false
}

func registerRuntimeDiagnosticsRoutes(mux *http.ServeMux, s *server) {
	mux.HandleFunc("GET /v1/admin/runtime/services", s.adminRuntimeServices)
	mux.HandleFunc("GET /v1/admin/runtime/services/{id}", s.adminRuntimeSnapshot)
	mux.HandleFunc("GET /v1/admin/runtime/health", s.adminRuntimeHealth)
}

func (s *server) requireRuntimeAdministrator(w http.ResponseWriter, r *http.Request) bool {
	actor, ok := s.requireAdministrator(w, r)
	if !ok {
		return false
	}
	if actor.ConnectionID != "" || actor.AuthSource == authSourceExternal ||
		actor.AuthSource == authSourceTelegram || actor.AuthSource == authSourceDiscord {
		writeError(w, http.StatusForbidden, "Operation not permitted for this role.")
		return false
	}
	return true
}

func (s *server) adminRuntimeServices(w http.ResponseWriter, r *http.Request) {
	if !s.requireRuntimeAdministrator(w, r) {
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 {
		writeError(w, http.StatusBadRequest, "Invalid runtime request.")
		return
	}
	services, err := runtimeServices(instanceRuntimes, true)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Runtime inventory is unavailable.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"services": services})
}

type runtimeSnapshot struct {
	Service    runtimeService `json:"service"`
	Journal    runtimeJournal `json:"journal"`
	Timestamp  time.Time      `json:"timestamp"`
	Release    string         `json:"release,omitempty"`
	APIVersion string         `json:"api_version"`
	BootID     string         `json:"boot_id,omitempty"`
}

func (s *server) adminRuntimeSnapshot(w http.ResponseWriter, r *http.Request) {
	if !s.requireRuntimeAdministrator(w, r) {
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	cursor := q.Get("cursor")
	if err != nil || len(q) > 1 || (len(q) == 1 && (len(q["cursor"]) != 1 || !validRuntimeCursor(cursor))) || r.ContentLength != 0 {
		writeError(w, http.StatusBadRequest, "Invalid runtime request.")
		return
	}
	services, err := runtimeServices(instanceRuntimes, false)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Runtime inventory is unavailable.")
		return
	}
	target, ok := runtimeTarget(services, r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "Runtime service is unavailable.")
		return
	}

	target = runtimeServiceConfig(instanceRuntimes, target)
	ctx, cancel := context.WithTimeout(r.Context(), runtimeDiagnosticsTimeout)
	defer cancel()
	boot, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	release, _ := readReleaseMetadata()
	result := runtimeSnapshot{
		Timestamp: time.Now().UTC(), APIVersion: "v1", Release: runtimeToken(release.Version),
		BootID: runtimeToken(strings.TrimSpace(string(boot))),
	}
	if target.upsName != "" {
		target.unit = runtimeUPSDriverUnit(ctx, target.upsName)
		if target.unit == "" {
			target.State = "unavailable"
			result.Service = target
			result.Journal = runtimeJournal{Entries: []runtimeJournalEntry{}, Unavailable: true}
			writeJSON(w, http.StatusOK, result)
			return
		}
	}
	// Journal availability is independent of unit and container availability.
	journal := make(chan runtimeJournal, 1)
	go func() { journal <- readRuntimeJournal(ctx, target, cursor) }()
	props := readRuntimeUnit(ctx, target.unit)
	var container runtimeContainerEvidence
	if target.InstanceID != "" {
		container = observeRuntimeContainer(ctx, target)
	}
	ready := runtimeReady(ctx, instanceRuntimes, target, props, container)
	state := runtimeState(props, target.InstanceID != "", container.status, ready)
	if runtimeLoopCandidate(props, state) && hasRuntimeRestartLoop(ctx, target, props, readRuntimeRestarts(ctx, []runtimeService{target})[target.unit]) {
		state = "restart_loop"
	}
	if target.ID == "velocity" && (state == "missing" || state == "stopped") {
		if network, err := networkRead(instanceRuntimes); err == nil && !network.Config.Enabled {
			state = "disabled"
		}
	}
	target.State = state
	target.Metadata = runtimeUnitMetadata(target.unit, props)
	addRuntimeJournalExit(ctx, target)
	if target.InstanceID != "" {
		addMinecraftRuntimeMetadata(ctx, instanceRuntimes, target, container, ready)
	}
	result.Service = target
	result.Journal = <-journal
	if target.InstanceID != "" {
		addRuntimeVersions(ctx, target, container)
	}
	writeJSON(w, http.StatusOK, result)
}

func runtimeUPSDriverUnit(ctx context.Context, device string) string {
	if !upsIdentifier.MatchString(device) {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	// Use the installed enumerator's read-only mapping. Device names and
	// systemd instance suffixes are not necessarily the same.
	raw, err := runRuntimeProbe(ctx, "upsdrvsvcctl", "list", device)
	unit := strings.TrimSpace(string(raw))
	if err != nil || !validFailedUnitName(unit) || !strings.HasPrefix(unit, "nut-driver@") ||
		!strings.HasSuffix(unit, ".service") || unit == "nut-driver@.service" || strings.Count(unit, "@") != 1 {
		return ""
	}
	return unit
}

const runtimeUnitProperties = "LoadState,ActiveState,SubState,Result,NRestarts,RestartUSec,RestartUSecNext,Restart,ExecMainCode,ExecMainStatus,ExecMainStartTimestamp,ExecMainExitTimestamp,ActiveEnterTimestamp,InactiveExitTimestamp,InvocationID"

var runRuntimeProbe = runFailedUnitCommand

func readRuntimeUnit(ctx context.Context, unit string) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	raw, err := runRuntimeNative(ctx, "systemctl", "show", "--no-pager", "--property="+runtimeUnitProperties, "--", unit)
	props := make(map[string]string)
	if err != nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if line == "LoadState=not-found" {
				props["LoadState"] = "not-found"
			}
		}
		return props
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if key, value, found := strings.Cut(line, "="); found {
			props[key] = value
		}
	}
	return props
}

var runtimeTokenPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.+:/@-]{0,255}$`)

func runtimeToken(value string) string {
	if runtimeTokenPattern.MatchString(value) && !supportSensitivePattern.MatchString(value) {
		return value
	}
	return ""
}

func runtimeSafeText(value, secret string) string {
	if secret != "" {
		value = strings.ReplaceAll(value, secret, "<redacted>")
	}
	hostname, _ := os.Hostname()
	return sanitizeSupportLine(value, hostname)
}

func runtimeUnitMetadata(unit string, props map[string]string) map[string]string {
	metadata := map[string]string{"unit": unit}
	for key, property := range map[string]string{
		"load_state": "LoadState", "active_state": "ActiveState", "sub_state": "SubState",
		"result": "Result", "automatic_restarts": "NRestarts", "restart_policy": "Restart",
	} {
		if value := runtimeToken(props[property]); value != "" {
			metadata[key] = value
		}
	}
	for key, property := range map[string]string{
		"restart_delay": "RestartUSec", "activation": "ExecMainStartTimestamp", "termination": "ExecMainExitTimestamp",
	} {
		value := props[property]
		if key == "restart_delay" && instanceRestartPending(props["SubState"]) && props["RestartUSecNext"] != "" {
			value = props["RestartUSecNext"]
		}
		if key == "activation" && (value == "" || value == "n/a") {
			value = props["ActiveEnterTimestamp"]
			if props["ActiveState"] == "activating" && props["InactiveExitTimestamp"] != "" {
				value = props["InactiveExitTimestamp"]
			}
		}
		if value != "" && value != "n/a" && len(value) <= 64 {
			metadata[key] = runtimeSafeText(value, "")
		}
	}
	// ExecMainStatus=0 on its own is also the pre-execution default.
	switch props["ExecMainCode"] {
	case "1", "2", "3":
		if n, err := strconv.ParseUint(props["ExecMainStatus"], 10, 8); err == nil {
			metadata["last_exit_status"] = strconv.FormatUint(n, 10)
			metadata["exit_reason"] = map[string]string{"1": "exited", "2": "signaled", "3": "core_dumped"}[props["ExecMainCode"]]
		}
	}
	return metadata
}

func runtimeState(props map[string]string, minecraft bool, containerStatus string, ready bool) string {
	switch props["LoadState"] {
	case "not-found":
		return "missing"
	case "loaded", "masked":
	default:
		return "unavailable"
	}
	if instanceRestartPending(props["SubState"]) {
		return "restarting"
	}
	switch props["ActiveState"] {
	case "failed":
		return "failed"
	case "inactive":
		return "stopped"
	case "activating", "reloading":
		return "starting"
	case "deactivating":
		return "stopping"
	case "active":
		if !minecraft || ready {
			return "running"
		}
		if containerStatus == "running" || containerStatus == "starting" {
			return "starting"
		}
	}
	return "unknown"
}

func runtimeLoopCandidate(props map[string]string, state string) bool {
	restarts, _ := strconv.Atoi(props["NRestarts"])
	return restarts >= 3 && (state == "restarting" || state == "starting" || state == "failed" || (state == "unknown" && props["ActiveState"] == "active"))
}

func runtimeRestartLoop(props map[string]string, events []runtimeRestartEvent, recovery time.Time) bool {
	current, err := strconv.Atoi(props["NRestarts"])
	if err != nil || current < 3 || len(events) < 3 {
		return false
	}
	// Require the current uninterrupted sequence. Manual stops and a reset of
	// systemd's counter cannot join older events to a new activation.
	last := events[len(events)-3:]
	return last[0].count == current-2 && last[1].count == current-1 && last[2].count == current && (recovery.IsZero() || last[0].at.After(recovery))
}

func hasRuntimeRestartLoop(ctx context.Context, target runtimeService, props map[string]string, events []runtimeRestartEvent) bool {
	return runtimeRestartLoop(props, events, time.Time{}) &&
		runtimeRestartLoop(props, events, runtimeRecentRecovery(ctx, target))
}

func (s *server) adminRuntimeHealth(w http.ResponseWriter, r *http.Request) {
	if !s.requireRuntimeAdministrator(w, r) {
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 {
		writeError(w, http.StatusBadRequest, "Invalid runtime request.")
		return
	}
	services, err := runtimeServices(instanceRuntimes, false)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Runtime inventory is unavailable.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), runtimeDiagnosticsTimeout)
	defer cancel()
	var minecraft []runtimeService
	for _, target := range services {
		if target.InstanceID != "" {
			minecraft = append(minecraft, target)
		}
	}
	events := readRuntimeRestarts(ctx, minecraft)
	warnings := []runtimeService{}
	for _, target := range minecraft {
		if len(events[target.unit]) < 3 {
			continue
		}
		props := readRuntimeUnit(ctx, target.unit)
		if !runtimeRestartLoop(props, events[target.unit], time.Time{}) || !runtimeLoopCandidate(props, runtimeState(props, true, "", false)) {
			continue
		}
		target = runtimeServiceConfig(instanceRuntimes, target)
		container := observeRuntimeContainer(ctx, target)
		if !runtimeReady(ctx, instanceRuntimes, target, props, container) && hasRuntimeRestartLoop(ctx, target, props, events[target.unit]) {
			target.State = "restart_loop"
			warnings = append(warnings, target)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"services": warnings})
}
