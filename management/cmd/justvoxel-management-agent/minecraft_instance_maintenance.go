package main

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type instancePlayers struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Online  int    `json:"online"`
	Maximum int    `json:"maximum"`
}

// Successful but oversized console output is invalid evidence, not a readiness failure.
var errInstanceConsoleResponseTooLarge = instanceRuntimeFailure("Instance console is unavailable.")

var instanceJavaPlayerListSGR = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// Remove only SGR decoration, then trim whitespace exposed by a trailing reset.
// Any remaining escape invalidates the whole response; empty text cannot match.
func normalizeInstanceJavaPlayerList(raw []byte) string {
	text := strings.TrimSpace(instanceJavaPlayerListSGR.ReplaceAllString(string(raw), ""))
	if strings.ContainsRune(text, '\x1b') {
		return ""
	}
	return text
}

// A failed or truncated response is never interpreted as an empty server.
func parseInstancePlayers(id string, raw []byte) (instancePlayers, error) {
	p := instancePlayers{ID: id, State: "unknown"}
	if len(raw) > 8192 {
		return p, instanceRuntimeFailure("Player status is unavailable.")
	}
	parts := instancePlayerListPattern.FindStringSubmatch(normalizeInstanceJavaPlayerList(raw))
	if parts != nil {
		online, e1 := strconv.Atoi(parts[1])
		maximum, e2 := strconv.Atoi(parts[2])
		names := strings.TrimSpace(parts[3])
		if e1 == nil && e2 == nil && maximum > 0 && maximum <= 1000 && online <= maximum && ((online == 0 && names == "") || (online > 0 && len(strings.Split(names, ", ")) == online && names != "")) {
			p.State = "online"
			p.Online = online
			p.Maximum = maximum
			return p, nil
		}
	}
	return p, instanceRuntimeFailure("Player presence cannot be verified; the instance was not interrupted.")
}
func (b *instanceRuntimeBackend) rcon(ctx context.Context, id, command string) ([]byte, error) {
	if !instanceIDPattern.MatchString(id) {
		return nil, errInstanceID
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	record, readErr := b.readRuntimeConfig(id)
	if readErr != nil {
		return nil, readErr
	}
	var out []byte
	var err error
	if record.Runtime.Software == "bedrock" {
		out, err = b.bedrockConsole(ctx, record.Runtime, command)
	} else {
		out, err = b.command(ctx, "podman", "exec", "minecraft-"+id, "rcon-cli", command)
	}
	if err != nil {
		return nil, instanceRuntimeFailure("Instance console is unavailable.")
	}
	if len(out) > 8192 {
		return nil, errInstanceConsoleResponseTooLarge
	}
	return out, nil
}
func (b *instanceRuntimeBackend) players(ctx context.Context, id string) (instancePlayers, error) {
	record, err := b.readRuntimeConfig(id)
	if err != nil {
		return instancePlayers{ID: id, State: "unknown"}, err
	}
	if record.Runtime.Software == "bedrock" {
		return b.bedrockPlayers(ctx, record.Runtime)
	}
	out, err := b.rcon(ctx, id, "list")
	if err != nil {
		return instancePlayers{ID: id, State: "unknown"}, instanceRuntimeFailure("Player presence cannot be verified; the instance was not interrupted.")
	}
	return parseInstancePlayers(id, out)
}
func instancePause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
func (b *instanceRuntimeBackend) waitMaintenance(ctx context.Context, d time.Duration) error {
	if b.pause != nil {
		return b.pause(ctx, d)
	}
	return instancePause(ctx, d)
}

// Only internally generated Forge/NeoForge shutdown warnings tolerate a response
// timeout: these servers deliver say before their RCON response hangs. The
// command remains synchronous and context-bound; ordinary RCON is unchanged.
const instanceShutdownAnnouncementWindow = time.Second

func (b *instanceRuntimeBackend) shutdownAnnouncement(ctx context.Context, id string, seconds int) error {
	record, err := b.readRuntimeConfig(id)
	if err != nil {
		return err
	}
	unit := "seconds"
	if seconds == 1 {
		unit = "second"
	}
	command := "say Server shutting down in " + strconv.Itoa(seconds) + " " + unit
	if record.Runtime.Software != "forge" && record.Runtime.Software != "neoforge" {
		_, err = b.rcon(ctx, id, command)
		return err
	}
	warningCtx, cancel := context.WithTimeout(ctx, instanceShutdownAnnouncementWindow)
	defer cancel()
	// Bound rcon-cli inside the container too: canceling podman exec alone
	// can leave the exec process alive. TERM is followed by bounded cleanup.
	_, err = b.command(warningCtx, "podman", "exec", "minecraft-"+id,
		"timeout", "--kill-after=0.1s", "0.25s", "rcon-cli", command)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exit interface{ ExitCode() int }
	responseTimeout := errors.As(err, &exit) && (exit.ExitCode() == 124 || exit.ExitCode() == 137)
	if err != nil && !responseTimeout && warningCtx.Err() != context.DeadlineExceeded {
		return instanceRuntimeFailure("Instance shutdown announcement is unavailable.")
	}
	return nil
}

func (b *instanceRuntimeBackend) stopGracefully(ctx context.Context, id string) error {
	return b.stopGracefullyWithRecovery(ctx, id, true)
}

func (b *instanceRuntimeBackend) stopGracefullyWithRecovery(ctx context.Context, id string, recoverFailure bool) error {
	if !instanceIDPattern.MatchString(id) {
		return errInstanceID
	}
	record, err := b.readRuntimeConfig(id)
	if err != nil {
		return err
	}
	neoForge := record.Runtime.Software == "neoforge"
	signal := func() error {
		_, err := b.command(ctx, "podman", "kill", "--signal", "SIGUSR1", "minecraft-"+id)
		return err
	}
	signalFailure := instanceRuntimeFailure("Instance graceful stop signal failed.")
	switch {
	case record.Runtime.Software == "bedrock":
		if _, err = b.rcon(ctx, id, "stop"); err != nil {
			return err
		}
	case !neoForge && record.Runtime.Software != "leaf":
		if err = signal(); err != nil {
			return signalFailure
		}
	}
	// For Leaf, let the unit stop drive the runner's graceful shutdown once.
	// NeoForge needs the systemd stop job queued before the graceful signal.
	unit := "minecraft-" + id + ".service"
	if _, err = b.command(ctx, "systemctl", "--no-block", "stop", "--", unit); err != nil {
		return instanceRuntimeFailure("Instance graceful stop request failed.")
	}
	if neoForge && signal() != nil {
		// The stop job may have finished before the signal could be delivered.
		state, err := b.observeShutdown(ctx, id)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			return signalFailure
		}
		if state.State == "stopped" {
			return nil
		}
		if recoverFailure && state.resettableFailure {
			return b.normalizeStoppedFailure(ctx, state)
		}
		return signalFailure
	}
	return b.waitForGracefulShutdownWithRecovery(ctx, id, recoverFailure)
}

func (b *instanceRuntimeBackend) waitForGracefulShutdown(ctx context.Context, id string) error {
	return b.waitForGracefulShutdownWithRecovery(ctx, id, true)
}

func (b *instanceRuntimeBackend) waitForGracefulShutdownWithRecovery(ctx context.Context, id string, recoverFailure bool) error {
	return b.waitForInstanceStop(ctx, id, recoverFailure, false)
}

func (b *instanceRuntimeBackend) waitForInstanceStop(ctx context.Context, id string, recoverFailure, acceptInactiveFailure bool) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		state, err := b.observeShutdown(ctx, id)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			return instanceRuntimeFailure("Graceful shutdown state is unavailable.")
		}
		if state.State == "stopped" || (acceptInactiveFailure && state.inactiveFailure) {
			return nil
		}
		if state.State == "failed" {
			if !recoverFailure {
				return instanceRuntimeFailure("Instance graceful shutdown could not be confirmed.")
			}
			return b.normalizeStoppedFailureWithExit(ctx, state, acceptInactiveFailure)
		}
		if err = b.waitMaintenance(ctx, time.Second); err != nil {
			return err
		}
	}
}

// Retry snapshots that can straddle container removal only after shutdown
// has been authorized. Exhausted or invalid evidence stays unverified.
func (b *instanceRuntimeBackend) observeShutdown(ctx context.Context, id string) (instanceRuntimeStatus, error) {
	for attempt := 0; ; attempt++ {
		state, err := b.observeRaw(ctx, id)
		if !state.shutdownObservationTransient || attempt == 3 {
			return state, err
		}
		if err = b.waitMaintenance(ctx, time.Second); err != nil {
			return state, err
		}
	}
}

func (b *instanceRuntimeBackend) normalizeStoppedFailure(ctx context.Context, observed instanceRuntimeStatus) error {
	return b.normalizeStoppedFailureWithExit(ctx, observed, false)
}

func (b *instanceRuntimeBackend) normalizeStoppedFailureWithExit(ctx context.Context, observed instanceRuntimeStatus, acceptInactiveFailure bool) error {
	unconfirmed := instanceRuntimeFailure("Instance graceful shutdown could not be confirmed.")
	if !observed.resettableFailure {
		return unconfirmed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	id := observed.ID
	_, err := b.command(ctx, "systemctl", "reset-failed", "--", "minecraft-"+id+".service")
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		return instanceRuntimeFailure("Failed instance unit could not be stopped.")
	}
	state, err := b.observeShutdown(ctx, id)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil || (state.State != "stopped" && !(acceptInactiveFailure && state.inactiveFailure)) {
		return unconfirmed
	}
	return nil
}

func (b *instanceRuntimeBackend) stopWithWarnings(ctx context.Context, id string) error {
	if err := b.announceShutdown(ctx, id); err != nil {
		return err
	}
	return b.stopGracefully(ctx, id)
}

func (b *instanceRuntimeBackend) announceShutdown(ctx context.Context, id string) error {
	return b.announceShutdownDuringStop(ctx, id, false)
}

func (b *instanceRuntimeBackend) announceShutdownDuringStop(ctx context.Context, id string, allowStartup bool) error {
	previous := 60
	for _, seconds := range []int{60, 30, 15, 10, 5, 4, 3, 2, 1, 0} {
		if previous != seconds {
			if err := b.waitMaintenance(ctx, time.Duration(previous-seconds)*time.Second); err != nil {
				return instanceRuntimeFailure("Safe shutdown countdown could not complete; the instance was not interrupted.")
			}
		}
		state, err := b.observeRaw(ctx, id)
		if err != nil || (state.State != "running" && !(allowStartup && state.canCheckStartupPlayers())) {
			return instanceRuntimeFailure("Shutdown countdown state is unavailable; the instance was not interrupted.")
		}
		if seconds > 0 {
			if err = b.shutdownAnnouncement(ctx, id, seconds); err != nil {
				return instanceRuntimeFailure("Shutdown countdown announcement failed; the instance was not interrupted.")
			}
		}
		previous = seconds
	}
	return nil
}

func registerInstanceMaintenanceRoutes(mux *http.ServeMux, s *server) {
	mux.HandleFunc("GET /v1/minecraft/instances/{id}/players", s.instanceMaintenanceRead)
	mux.HandleFunc("GET /v1/minecraft/instances/{id}/logs", s.minecraftLogs)
	mux.HandleFunc("GET /v1/minecraft/instances/{id}/version", s.instanceMaintenanceRead)
	mux.HandleFunc("POST /v1/minecraft/instances/{id}/console", s.instanceConsole)
	mux.HandleFunc("POST /v1/minecraft/instances/{id}/version/verify", s.instanceVersionVerify)
}
func (s *server) instanceMaintenanceRead(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireReadAccess(w, r); !ok {
		return
	}
	id, ok := instanceRequestID(w, r)
	if !ok {
		return
	}
	record, err := instanceRuntimes.readRecord(id)
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/version") {
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "software": record.Runtime.Software, "version": record.Runtime.Version, "backup_available": true})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	state, err := instanceRuntimes.observe(ctx, id)
	if strings.HasSuffix(r.URL.Path, "/players") {
		p := instancePlayers{ID: id, State: "unknown"}
		if err == nil {
			switch {
			case state.State == "running":
				p, _ = instanceRuntimes.players(ctx, id)
			case state.State == "stopped", state.State == "configured", state.resettableFailure, state.inactiveFailure:
				p.State = "offline"
			}
		}
		if p.State == "unknown" {
			writeJSON(w, http.StatusOK, map[string]string{"id": id, "state": "unknown"})
			return
		}
		writeJSON(w, http.StatusOK, p)
	}
}
func instanceDiagnosticText(out []byte, secret string) string {
	text := strings.ToValidUTF8(string(out), "?")
	text = strings.Map(func(r rune) rune {
		if (r < 32 && r != '\t' && r != '\n') || r == 127 {
			return -1
		}
		return r
	}, text)
	if secret != "" {
		text = strings.ReplaceAll(text, secret, "[redacted]")
	}
	lines := []string{}
	for _, line := range strings.Split(text, "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "password") || strings.Contains(lower, "secret") || strings.Contains(lower, "token") || strings.Contains(lower, "environment") || strings.Contains(line, "=") {
			line = "[private diagnostic line omitted]"
		}
		lines = append(lines, line)
	}
	text = strings.Join(lines, "\n")
	if len(text) > 16384 {
		text = strings.ToValidUTF8(text[:16384], "") + "\n[truncated]"
	}
	return text
}
func (s *server) instanceConsole(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}
	id, ok := instanceRequestID(w, r)
	if !ok {
		return
	}
	var request struct {
		Command  string `json:"command"`
		Discover bool   `json:"discover,omitempty"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	command, err := normalizeInstanceConsoleCommand(request.Command)
	if (request.Discover && request.Command != "") || (!request.Discover && err != nil) {
		writeError(w, http.StatusBadRequest, "Enter a single Minecraft command. Use the normal server controls to stop the server.")
		return
	}
	release, err := s.lockInstanceRuntime()
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result := instanceConsoleResponse{OK: true, ID: id}
	run := func() error {
		state, err := instanceRuntimes.observe(ctx, id)
		if err != nil {
			return err
		}
		if state.State != "running" {
			return instanceRuntimeFailure("Server is stopped. Start it before using RCON.")
		}
		record, err := instanceRuntimes.readRuntimeConfig(id)
		if err != nil {
			return err
		}
		if request.Discover {
			result.Commands, result.Partial, err = instanceRuntimes.discoverCommands(ctx, id, record.Runtime.RCONPassword)
		} else {
			var out []byte
			out, err = instanceRuntimes.rcon(ctx, id, command)
			if err == nil {
				result.Output = instanceRCONText(out, record.Runtime.RCONPassword)
			}
		}
		if err != nil {
			return err
		}
		if s.store != nil {
			return s.store.recordAuditEvent(actor, "minecraft_console", "minecraft-"+id+".service", true, "Instance console request completed")
		}
		return nil
	}
	err = errors.Join(run(), release())
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) instanceVersionVerify(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdministrator(w, r); !ok {
		return
	}
	id, ok := instanceRequestID(w, r)
	if !ok {
		return
	}
	var request struct {
		Version string `json:"version"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if !instanceRuntimeVersionPattern.MatchString(request.Version) {
		writeError(w, http.StatusBadRequest, "Invalid Minecraft version.")
		return
	}
	record, err := instanceRuntimes.readRecord(id)
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	record.Runtime.Version = request.Version
	timeout := 45 * time.Second
	if record.standaloneSelection(r.Context()) {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	if record.standaloneSelection(ctx) {
		if err = instanceRuntimes.selectTranslation(ctx, instanceRuntimeRecord{}, &record); err != nil {
			instanceRuntimeError(w, err, id)
			return
		}
	}
	if err = instanceRuntimes.validateSoftwareSelection(ctx, record.Runtime, record.standaloneSelection(ctx)); err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "version": request.Version, "available": true, "backup_available": true})
}

// Explicit Stop can cancel a pending start without issuing a Minecraft console
// command or signaling the container. Configuration and storage are checked on
// both sides of the systemd Stop.
var errInstancePlayersUnknown = instanceRuntimeFailure("Player presence cannot be verified. Connected players may be interrupted.")

func (b *instanceRuntimeBackend) verifyStoppedRuntime(ctx context.Context, id string, normalize bool) error {
	state, err := b.observe(ctx, id)
	if err != nil {
		return err
	}
	if normalize && state.resettableFailure {
		if err = b.normalizeStoppedFailureWithExit(ctx, state, true); err != nil {
			return err
		}
		state, err = b.observe(ctx, id)
	}
	if err != nil || (state.State != "stopped" && !state.inactiveFailure) {
		return instanceRuntimeFailure("The server could not be verified as stopped.")
	}
	state, err = b.observeRaw(ctx, id)
	if err != nil || (state.State != "stopped" && !state.inactiveFailure) {
		return instanceRuntimeFailure("The server could not be verified as stopped.")
	}
	return nil
}

func (state instanceRuntimeStatus) canCheckStartupPlayers() bool {
	return state.containerRunning && (state.State == "starting" || state.State == "restart_pending")
}

type instanceStopOptions struct {
	warnings, allowUnknown, protectNetwork bool
	beforeInterrupt                        func()
	cancelQuiescentRestart                 bool // Caller owns the startup prerequisite's maintenance lock.
}

func (b *instanceRuntimeBackend) stopInstance(ctx context.Context, id string, options instanceStopOptions) error {
	observe := func() (instanceRuntimeStatus, error) {
		if !options.cancelQuiescentRestart {
			return b.observe(ctx, id)
		}
		probe, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		for {
			state, err := b.observeRuntime(probe, id, true)
			// Let an automatic ExecStartPre attempt blocked on maintenance
			// return to restart_pending before trying to cancel its restart.
			if err != nil || !(state.automaticallyRestarted && state.startPreQuiescent ||
				state.State == "failed" && state.containerQuiescent && !state.resettableFailure && !state.inactiveFailure) {
				return state, err
			}
			if err := instancePause(probe, time.Second); err != nil {
				return state, instanceRuntimeFailure("The failed startup state could not be verified.")
			}
		}
	}
	canCancelRestart := func(state instanceRuntimeStatus) bool {
		return options.cancelQuiescentRestart && state.State == "restart_pending" && state.containerQuiescent
	}
	state, err := observe()
	if err != nil {
		return err
	}
	if canCancelRestart(state) {
		// A restart may have advanced while storage or container state was
		// checked. Route a now-live container through the player checks.
		state, err = observe()
		if err != nil {
			return err
		}
		if canCancelRestart(state) {
			stop, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			return b.stopInstanceUnit(stop, id)
		}
	}
	if state.State == "stopped" || state.resettableFailure || state.inactiveFailure {
		return b.verifyStoppedRuntime(ctx, id, true)
	}
	if state.State != "running" && state.State != "starting" && state.State != "restart_pending" {
		return instanceRuntimeFailure("The server cannot be safely stopped in its current state.")
	}
	record, err := b.readRecord(id)
	if err != nil {
		return err
	}

	interruption := func(state instanceRuntimeStatus, wait bool) (instancePlayers, error) {
		if state.State != "running" && state.State != "starting" && state.State != "restart_pending" {
			return instancePlayers{}, instanceRuntimeFailure("The server cannot be safely stopped in its current state.")
		}
		if state.State != "running" && !state.canCheckStartupPlayers() {
			return instancePlayers{}, errInstancePlayersUnknown
		}
		players, err := b.interruptionPlayers(ctx, record, options.warnings, wait && state.State == "running")
		var confirmation *instancePlayersConfirmation
		if err != nil && !errors.As(err, &confirmation) && ctx.Err() == nil {
			return players, errInstancePlayersUnknown
		}
		return players, err
	}

	// A healthy Network member still follows the Network lifecycle policy.
	// A recovery approval can finish the requested Stop if the console returns
	// while the administrator is reviewing it, using normal player warnings.
	players, playerErr := interruption(state, !options.allowUnknown && !options.protectNetwork && options.beforeInterrupt == nil)
	if options.protectNetwork && state.State == "running" && !options.allowUnknown && !errors.Is(playerErr, errInstancePlayersUnknown) {
		return instanceRuntimeFailure(networkManagedStopMessage)
	}
	if playerErr != nil && !(errors.Is(playerErr, errInstancePlayersUnknown) && (options.allowUnknown || options.cancelQuiescentRestart)) {
		return playerErr
	}

	// Take fresh committed and runtime evidence before the interruption. A
	// server that became ready goes through the regular shutdown countdown.
	latest, err := observe()
	if err != nil {
		return err
	}
	if latest.State == "stopped" || latest.resettableFailure || latest.inactiveFailure {
		return b.verifyStoppedRuntime(ctx, id, true)
	}
	if canCancelRestart(latest) {
		stop, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return b.stopInstanceUnit(stop, id)
	}
	if latest.State != state.State || latest.containerRunning != state.containerRunning ||
		(options.cancelQuiescentRestart && playerErr == nil && players.Online == 0) ||
		(playerErr != nil && (latest.State == "running" || latest.canCheckStartupPlayers())) {
		players, playerErr = interruption(latest, false)
	}
	err = playerErr
	switch {
	case err == nil:
		if players.Online > 0 {
			allowStartup := latest.canCheckStartupPlayers()
			if err = b.announceShutdownDuringStop(ctx, id, allowStartup); err != nil {
				return err
			}
			latest, err := b.observe(ctx, id)
			if err != nil {
				return err
			}
			if latest.State != "running" && !(allowStartup && latest.canCheckStartupPlayers()) {
				return instanceRuntimeFailure("The server changed during the shutdown countdown.")
			}
			if _, err := b.players(ctx, id); err != nil {
				return errInstancePlayersUnknown
			}
		}
		if options.beforeInterrupt != nil {
			options.beforeInterrupt()
		}
		if err = b.stopGracefully(ctx, id); err != nil {
			return err
		}
	case options.allowUnknown && errors.Is(err, errInstancePlayersUnknown):
		return b.stopInstanceUnit(ctx, id)
	default:
		return err
	}
	return b.verifyStoppedRuntime(ctx, id, false)
}

func (b *instanceRuntimeBackend) stopInstanceUnit(ctx context.Context, id string) error {
	if _, err := b.command(ctx, "systemctl", "--no-block", "stop", "--", "minecraft-"+id+".service"); err != nil {
		return instanceRuntimeFailure("The server Stop request failed.")
	}
	if err := b.waitForInstanceStop(ctx, id, true, true); err != nil {
		return errors.Join(instanceRuntimeFailure("The server could not be verified as stopped."), err)
	}
	return b.verifyStoppedRuntime(ctx, id, false)
}
