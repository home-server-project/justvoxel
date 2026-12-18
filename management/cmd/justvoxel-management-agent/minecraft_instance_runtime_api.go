package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Public settings deliberately omit private RCON credentials, host paths,
// image repositories, container/unit names, and container account IDs.
type instanceRuntimeSettings struct {
	JavaPort         int    `json:"java_port"`
	BedrockEnabled   bool   `json:"bedrock_enabled"`
	BedrockPort      int    `json:"bedrock_port"`
	BedrockTCPPort   int    `json:"bedrock_tcp_port,omitempty"`
	BedrockUDPStart  int    `json:"bedrock_udp_start,omitempty"`
	BedrockUDPEnd    int    `json:"bedrock_udp_end,omitempty"`
	JavaMemory       string `json:"java_memory"`
	ContainerMemory  string `json:"container_memory"`
	Software         string `json:"software"`
	LoaderVersion    string `json:"loader_version,omitempty"`
	PufferfishBuild  int    `json:"pufferfish_build,omitempty"`
	VersionPolicy    string `json:"version_policy,omitempty"`
	Version          string `json:"version"`
	PaperChannel     string `json:"paper_channel"`
	ImageTag         string `json:"image_tag"`
	StartOnBoot      bool   `json:"start_on_boot"`
	EULAAccepted     bool   `json:"eula_accepted"`
	Timezone         string `json:"timezone,omitempty"`
	GameMode         string `json:"game_mode"`
	Difficulty       string `json:"difficulty"`
	MaxPlayers       int    `json:"max_players"`
	Whitelist        bool   `json:"whitelist"`
	EnforceWhitelist bool   `json:"enforce_whitelist"`
	MOTD             string `json:"motd"`
}

func (settings instanceRuntimeSettings) runtime(id string, uid, gid uint32, password string) minecraftInstanceRuntimeConfig {
	return minecraftInstanceRuntimeConfig{ID: id, JavaPort: settings.JavaPort, BedrockEnabled: settings.BedrockEnabled, BedrockPort: settings.BedrockPort, BedrockTCPPort: settings.BedrockTCPPort, BedrockUDPStart: settings.BedrockUDPStart, BedrockUDPEnd: settings.BedrockUDPEnd, JavaMemory: settings.JavaMemory, ContainerMemory: settings.ContainerMemory, Software: settings.Software, LoaderVersion: settings.LoaderVersion, PufferfishBuild: settings.PufferfishBuild, Version: settings.Version, VersionPolicy: settings.VersionPolicy, PaperChannel: settings.PaperChannel, ImageTag: settings.ImageTag, StartOnBoot: settings.StartOnBoot, EULAAccepted: settings.EULAAccepted, UID: uid, GID: gid, GameMode: settings.GameMode, Difficulty: settings.Difficulty, MaxPlayers: settings.MaxPlayers, Whitelist: settings.Whitelist, EnforceWhitelist: settings.EnforceWhitelist, MOTD: settings.MOTD, RCONPassword: password}
}
func instancePublicSettings(c minecraftInstanceRuntimeConfig) instanceRuntimeSettings {
	return instanceRuntimeSettings{JavaPort: c.JavaPort, BedrockEnabled: c.BedrockEnabled, BedrockPort: c.BedrockPort, BedrockTCPPort: c.BedrockTCPPort, BedrockUDPStart: c.BedrockUDPStart, BedrockUDPEnd: c.BedrockUDPEnd, JavaMemory: c.JavaMemory, ContainerMemory: c.ContainerMemory, Software: c.Software, LoaderVersion: c.LoaderVersion, PufferfishBuild: c.PufferfishBuild, Version: c.Version, VersionPolicy: c.VersionPolicy, PaperChannel: c.PaperChannel, ImageTag: c.ImageTag, StartOnBoot: c.StartOnBoot, EULAAccepted: c.EULAAccepted, GameMode: c.GameMode, Difficulty: c.Difficulty, MaxPlayers: c.MaxPlayers, Whitelist: c.Whitelist, EnforceWhitelist: c.EnforceWhitelist, MOTD: c.MOTD}
}
func registerInstanceRuntimeRoutes(mux *http.ServeMux, s *server) {
	mux.HandleFunc("GET /v1/minecraft/instances/deletions", s.instanceDeletionInventory)
	mux.HandleFunc("POST /v1/minecraft/instances/{id}/delete", s.instanceDelete)
	registerInstanceMaintenanceRoutes(mux, s)
	registerMinecraftSwitchRoutes(mux, s)
	registerSwitchMatrixRoutes(mux, s)
	registerInstanceBackupRoutes(mux, s)
	mux.HandleFunc("POST /v1/minecraft/instances", s.instanceRuntimeCreate)
	mux.HandleFunc("GET /v1/minecraft/instances/runtime", s.instanceRuntimeList)
	mux.HandleFunc("GET /v1/minecraft/instances/{id}/configuration", s.instanceRuntimeConfiguration)
	mux.HandleFunc("PUT /v1/minecraft/instances/{id}/configuration", s.instanceRuntimeConfigure)
	mux.HandleFunc("POST /v1/minecraft/instances/{id}/activate", s.instanceRuntimeApply)
	mux.HandleFunc("POST /v1/minecraft/instances/{id}/recover", s.instanceRuntimeRecover)
	mux.HandleFunc("GET /v1/minecraft/instances/{id}/status", s.instanceRuntimeStatus)
	for _, action := range []string{"start", "stop", "restart"} {
		mux.HandleFunc("POST /v1/minecraft/instances/{id}/"+action, func(w http.ResponseWriter, r *http.Request) { s.instanceRuntimeAction(w, r, action) })
	}
}
func instanceRuntimeError(w http.ResponseWriter, err error, id string) {
	code := http.StatusConflict
	switch {
	case errors.Is(err, errInstanceID), errors.Is(err, errInstanceName):
		code = http.StatusBadRequest
	case errors.Is(err, errInstanceNotFound):
		code = http.StatusNotFound
	case errors.Is(err, os.ErrNotExist):
		code = http.StatusServiceUnavailable
	}
	// Never include filesystem/command error strings: they may contain private
	// configuration bytes or host diagnostics. Detailed safe state is read below.
	message := "Instance runtime operation could not be completed. Verify configuration, storage, ports, and resources."
	var safe *instanceRuntimeSafeError
	if errors.As(err, &safe) {
		message = safe.Error()
	}
	if errors.Is(err, errInstanceRecovery) {
		message = errInstanceRecovery.Error()
	}
	if errors.Is(err, errInstanceBusy) {
		message = errInstanceBusy.Error()
	}
	if errors.Is(err, errInstanceID) {
		message = errInstanceID.Error()
	}
	if errors.Is(err, errInstanceNotFound) {
		message = errInstanceNotFound.Error()
	}
	reply := map[string]any{"error": message, "id": id, "recovery_required": errors.Is(err, errInstanceRecovery)}
	if reason := restoreValidationCode(err); reason != "" {
		reply["reason"] = reason
	}
	writeJSON(w, code, reply)
}
func instanceRequestID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !instanceIDPattern.MatchString(id) {
		instanceRuntimeError(w, errInstanceID, "")
		return "", false
	}
	return id, true
}
func (s *server) withInstanceMutation(w http.ResponseWriter, r *http.Request, id string, fn func(context.Context) error) {
	release, err := s.lockInstanceRuntime()
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 300*time.Second)
	err = fn(ctx)
	cancel()
	// Release failures are observable; never silently claim success.
	err = errors.Join(err, release())
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}
func (s *server) instanceRuntimeCreate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdministrator(w, r); !ok {
		return
	}
	var request struct {
		DisplayName string                  `json:"display_name"`
		Runtime     instanceRuntimeSettings `json:"runtime"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	release, err := s.lockInstanceRuntime()
	if err != nil {
		instanceRuntimeError(w, err, "")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 300*time.Second)
	defer cancel()
	snapshot, uid, gid, err := instanceRuntimes.snapshot(ctx)
	id := ""
	if err == nil {
		var secret string
		if secret, err = newInstanceRCONPassword(); err == nil {
			c := request.Runtime.runtime("", uid, gid, secret)
			id, err = instanceRuntimes.create(ctx, c, request.DisplayName, snapshot)
		}
	}
	err = errors.Join(err, release())
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "id": id, "state": "stopped"})
}
func (s *server) instanceRuntimeConfiguration(w http.ResponseWriter, r *http.Request) {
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
	settings := struct {
		instanceRuntimeSettings
		PreferredVersionPolicy string `json:"preferred_version_policy,omitempty"`
	}{instancePublicSettings(record.Runtime), record.PreferredVersionPolicy}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "runtime": settings})
}
func (s *server) instanceRuntimeConfigure(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdministrator(w, r); !ok {
		return
	}
	id, ok := instanceRequestID(w, r)
	if !ok {
		return
	}
	var request struct {
		Runtime instanceRuntimeSettings `json:"runtime"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	s.withInstanceMutation(w, r, id, func(ctx context.Context) error {
		old, err := instanceRuntimes.readRecord(id)
		if errors.Is(err, os.ErrNotExist) {
			// Recover a registered identity whose initial config publication failed.
			// This path never adopts an existing environment, Quadlet, or data tree.
			snapshot, uid, gid, e := instanceRuntimes.snapshot(ctx)
			if e != nil {
				return e
			}
			return instanceRuntimes.configureRegistered(ctx, id, request.Runtime, snapshot, uid, gid)
		}
		if err != nil {
			return err
		}
		snapshot, _, _, err := instanceRuntimes.snapshot(ctx)
		if err != nil {
			return err
		}
		if err := networkProtectBootPreference(old, request.Runtime.StartOnBoot); err != nil {
			return err
		}
		next := old
		next.Runtime = request.Runtime.runtime(id, old.Runtime.UID, old.Runtime.GID, old.Runtime.RCONPassword)
		next.Runtime.ImageDigest = old.Runtime.ImageDigest
		next.Runtime.BedrockOfficialDownload = old.Runtime.BedrockOfficialDownload
		records, err := instanceRuntimes.records()
		if err != nil {
			return err
		}
		return instanceRuntimes.apply(ctx, old, instanceReplaceRecord(records, next), snapshot)
	})
}

func (b *instanceRuntimeBackend) configureRegistered(ctx context.Context, id string, settings instanceRuntimeSettings, snapshot minecraftInstanceRuntimeContext, uid, gid uint32) error {
	return b.configureRegisteredCandidate(ctx, id, snapshot, func() (instanceRuntimeRecord, error) {
		secret, err := newInstanceRCONPassword()
		if err != nil {
			return instanceRuntimeRecord{}, err
		}
		return instanceRuntimeRecord{SchemaVersion: 1, Runtime: settings.runtime(id, uid, gid, secret),
			Storage: instanceStorageFor(snapshot, id), Backups: instanceBackupsFor(snapshot, id), Firewall: []instanceFirewallRule{}}, nil
	})
}

func (b *instanceRuntimeBackend) configureRegisteredCandidate(ctx context.Context, id string, snapshot minecraftInstanceRuntimeContext, candidate func() (instanceRuntimeRecord, error)) error {
	registered, err := b.identities().readRecord(id + ".json")
	if err != nil || registered != id {
		return errInstanceNotFound
	}
	dir, env, q := b.paths(id)
	for _, path := range []string{env, q, filepath.Join(dir, "config.json"), filepath.Join(dir, "pending.json")} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return errInstanceRecovery
		}
	}
	records, err := b.records()
	if err != nil {
		return err
	}
	next, err := candidate()
	if err != nil {
		return err
	}
	if next.Runtime.ID != id {
		return errInstanceRecovery
	}
	if err = b.selectTranslation(ctx, instanceRuntimeRecord{}, &next); err != nil {
		return err
	}
	ctx = context.WithValue(ctx, translationSelectionKey{}, next.Runtime)
	candidates := instanceReplaceRecord(records, next)
	if next.Runtime.StartOnBoot {
		if err = b.admitMemory(ctx, snapshot.TotalMemoryMiB, candidates, next.Runtime, true); err != nil {
			return err
		}
	}
	if _, err = b.render(snapshot, candidates); err != nil {
		return err
	}
	if err = b.storage(ctx, "preflight-new", next); err != nil {
		return err
	}
	if next.Runtime.Software == "bedrock" {
		if err = b.validateNewNativeBedrock(ctx, next.Runtime); err != nil {
			return err
		}
		if _, err = b.command(ctx, instanceRuntimeHelper, "bedrock-release", next.Runtime.Version); err != nil {
			return instanceRuntimeFailure("The exact official Bedrock release could not be verified")
		}
	}
	if err = b.validateSoftwareSelection(ctx, next.Runtime, next.standaloneSelection(ctx)); err != nil {
		return err
	}
	root, err := b.privateDirectory(b.root, true)
	if err != nil {
		return err
	}
	root.Close()
	f, err := b.privateDirectory(dir, true)
	if err != nil {
		return err
	}
	f.Close()
	if err = b.writeJSON(filepath.Join(dir, "config.json"), next, false); err != nil {
		return err
	}
	return b.apply(ctx, next, candidates, snapshot)
}
func (s *server) instanceRuntimeApply(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdministrator(w, r); !ok {
		return
	}
	id, ok := instanceRequestID(w, r)
	if !ok {
		return
	}
	var request struct{}
	if !decodeJSON(w, r, &request) {
		return
	}
	s.withInstanceMutation(w, r, id, func(ctx context.Context) error {
		record, err := instanceRuntimes.readRecord(id)
		if err != nil {
			return err
		}
		snapshot, _, _, err := instanceRuntimes.snapshot(ctx)
		if err != nil {
			return err
		}
		records, err := instanceRuntimes.records()
		if err != nil {
			return err
		}
		if record.Runtime.Software == "bedrock" && record.EnvironmentSHA256 != "" {
			return instanceRuntimes.applyRuntime(ctx, record, records, snapshot, false, false, true)
		}
		if record.Runtime.BedrockEnabled && !record.NetworkMember && (record.Runtime.Software == "fabric" || record.Runtime.Software == "neoforge") {
			ctx = context.WithValue(ctx, translationRefreshKey{}, true)
		}
		return instanceRuntimes.apply(ctx, record, records, snapshot)
	})
}

func (s *server) instanceRuntimeRecover(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdministrator(w, r); !ok {
		return
	}
	id, ok := instanceRequestID(w, r)
	if !ok {
		return
	}
	var request struct{}
	if !decodeJSON(w, r, &request) {
		return
	}
	s.withInstanceMutation(w, r, id, func(ctx context.Context) error { return instanceRuntimes.recover(ctx, id) })
}
func (s *server) instanceRuntimeStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireReadAccess(w, r); !ok {
		return
	}
	id, ok := instanceRequestID(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	status, err := instanceRuntimes.observe(ctx, id)
	if errors.Is(err, errInstanceNotFound) {
		instanceRuntimeError(w, err, id)
		return
	}
	if err != nil {
		status.Message = "Instance configuration, storage, or runtime evidence is unavailable."
	} else if status.inactiveFailure {
		status.State = "stopped"
	} else if status.State == "failed" && !status.resettableFailure {
		status.State = "unavailable"
	}
	status.ConsoleUnavailable = instanceRuntimes.statusConsoleUnavailable(ctx, id, err == nil && status.State == "running")
	writeJSON(w, http.StatusOK, status)
}

type instanceConsoleReadiness struct {
	done        chan struct{}
	unavailable bool
	expires     time.Time
}

// Share recent console evidence between the initial summary and live status
// reads. Operations that interrupt a server still check fresh player evidence.
func (b *instanceRuntimeBackend) statusConsoleUnavailable(ctx context.Context, id string, running bool) bool {
	b.consoleReadinessMu.Lock()
	if !running {
		delete(b.consoleReadiness, id)
		b.consoleReadinessMu.Unlock()
		return false
	}
	now := time.Now()
	for key, entry := range b.consoleReadiness {
		if !entry.expires.IsZero() && !now.Before(entry.expires) {
			delete(b.consoleReadiness, key)
		}
	}
	if entry := b.consoleReadiness[id]; entry != nil {
		b.consoleReadinessMu.Unlock()
		select {
		case <-entry.done:
			return entry.unavailable
		case <-ctx.Done():
			return true
		}
	}
	if b.consoleReadiness == nil {
		b.consoleReadiness = make(map[string]*instanceConsoleReadiness)
	}
	entry := &instanceConsoleReadiness{done: make(chan struct{})}
	b.consoleReadiness[id] = entry
	b.consoleReadinessMu.Unlock()

	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	_, err := b.players(probe, id)
	cancel()
	b.consoleReadinessMu.Lock()
	entry.unavailable = err != nil
	entry.expires = time.Now().Add(6 * time.Second)
	if ctx.Err() != nil && b.consoleReadiness[id] == entry {
		delete(b.consoleReadiness, id)
	}
	close(entry.done)
	b.consoleReadinessMu.Unlock()
	return entry.unavailable
}
func (s *server) instanceRuntimeList(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireReadAccess(w, r); !ok {
		return
	}
	idsOnly := r.URL.Query().Get("ids_only") == "true"
	legacySoftware := ""
	if !idsOnly {
		// Only presentation names depend on legacy configuration discovery.
		legacySoftware = minecraftLegacyNameSoftware(r)
	}
	// Include registered-but-unconfigured identities.
	store := instanceRuntimes.identities()
	instances, err := store.listInstances(legacySoftware)
	if err != nil {
		instanceRuntimeError(w, err, "")
		return
	}
	legacy, err := store.read()
	if err != nil {
		instanceRuntimeError(w, err, "")
		return
	}
	instances = slices.DeleteFunc(instances, func(i minecraftRegisteredInstance) bool {
		return i.ID == legacy.ID
	})
	if idsOnly {
		type instanceID struct {
			ID string `json:"id"`
		}
		ids := make([]instanceID, 0, len(instances))
		for _, i := range instances {
			ids = append(ids, instanceID{ID: i.ID})
		}
		writeJSON(w, http.StatusOK, map[string]any{"instances": ids})
		return
	}
	states := []instanceRuntimeStatus{}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	for _, i := range instances {
		state, err := instanceRuntimes.observe(ctx, i.ID)
		if err != nil {
			state.Message = "Instance configuration, storage, or runtime evidence is unavailable."
		}
		states = append(states, state)
	}
	writeJSON(w, http.StatusOK, map[string]any{"instances": states})
}

// A refused normal lifecycle request may explain the reserved recovery.
// The transaction is independently verified by the explicit recovery endpoint.
func (s *server) instanceLifecycleMaintenanceRefusal(w http.ResponseWriter, r *http.Request, id string, actor session) bool {
	if s.operations == nil {
		return false
	}
	journal, err := s.operations.currentMinecraftMaintenance()
	if err != nil || journal == nil || journal.State != operationNeedsAttention {
		return false
	}
	if actor.Role.isAdministratorLevel() && journal.OperationType == operationTypePluginInstall && journal.InstanceID == id {
		tx, err := s.pluginRecoveryTransaction(*journal)
		if err == nil {
			if _, _, ok := s.pluginRecoveryContext(r, tx); ok {
				ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
				defer cancel()
				if active, err := pluginServiceActive(ctx, id); err == nil && active != tx.OriginallyRunning {
					current, err := s.operations.currentMinecraftMaintenance()
					if err == nil && current != nil && current.OperationID == journal.OperationID && current.State == operationNeedsAttention {
						writeJSON(w, http.StatusConflict, pluginRuntimeRecovery(tx))
						return true
					}
					return false
				}
			}
		}
	}
	writeError(w, http.StatusConflict, "JustVoxel maintenance requires attention before normal server controls are available.")
	return true
}

// A Stop challenge belongs to one administrator session, immutable instance
// and action (ordinary Stop or Stop for the exact failed update). It expires
// and is consumed before a confirmed attempt can change runtime.
type instanceStopScope struct {
	session         [32]byte
	id, operationID string
}

type instanceStopChallenge struct {
	token   string
	expires time.Time
}

func (s *server) newInstanceStopChallenge(scope instanceStopScope) (string, error) {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(value[:])
	now := time.Now()
	s.instanceStopMu.Lock()
	defer s.instanceStopMu.Unlock()
	if s.instanceStopChallenges == nil {
		s.instanceStopChallenges = make(map[instanceStopScope]instanceStopChallenge)
	}
	for key, challenge := range s.instanceStopChallenges {
		if !now.Before(challenge.expires) {
			delete(s.instanceStopChallenges, key)
		}
	}
	s.instanceStopChallenges[scope] = instanceStopChallenge{token, now.Add(5 * time.Minute)}
	return token, nil
}

func (s *server) consumeInstanceStopChallenge(scope instanceStopScope, token string) bool {
	s.instanceStopMu.Lock()
	defer s.instanceStopMu.Unlock()
	challenge, ok := s.instanceStopChallenges[scope]
	if !ok || !time.Now().Before(challenge.expires) || !hmac.Equal([]byte(challenge.token), []byte(token)) {
		return false
	}
	delete(s.instanceStopChallenges, scope)
	return true
}

func (s *server) instanceRuntimeAction(w http.ResponseWriter, r *http.Request, action string) {
	var actor session
	var ok bool
	if action == "stop" {
		actor, ok = s.requireAdministrator(w, r)
	} else {
		actor, ok = s.requireRoles(w, r, roleAdministrator, roleOperator)
	}
	if !ok {
		return
	}
	id, ok := instanceRequestID(w, r)
	if !ok {
		return
	}
	var request struct {
		ConfirmPlayers   *bool  `json:"confirm_players"`
		ReviewStop       bool   `json:"review_stop,omitempty"`
		StopConfirmation string `json:"stop_confirmation,omitempty"`
		OperationID      string `json:"operation_id,omitempty"`
	}
	if action == "stop" {
		if decodeContainerJSON(r.Body, &request) != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON request")
			return
		}
	} else if !decodeJSON(w, r, &request) {
		return
	}
	if (request.OperationID != "" && !validOperationID(request.OperationID)) ||
		(action != "stop" && (request.ReviewStop || request.OperationID != "" || request.StopConfirmation != "")) ||
		(!request.ReviewStop && (request.OperationID != "" || request.StopConfirmation != "")) {
		writeError(w, http.StatusBadRequest, "Invalid server Stop recovery request.")
		return
	}
	scope := instanceStopScope{sha256.Sum256([]byte(r.Header.Get("Authorization"))), id, request.OperationID}
	allowUnknown := request.StopConfirmation != ""
	checkStopChallenge := func() error {
		if allowUnknown && !s.consumeInstanceStopChallenge(scope, request.StopConfirmation) {
			return instanceRuntimeFailure("Server Stop confirmation expired or no longer matches. Review Stop again.")
		}
		return nil
	}

	// Reject stale identities before opening an allowance transaction.
	if _, err := instanceRuntimes.readRecord(id); err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	var guard *operatorRestartGuard
	if action == "restart" && actor.Role == roleOperator {
		operatorRestartMu.Lock()
		defer operatorRestartMu.Unlock()
		if s.store == nil {
			writeError(w, http.StatusForbidden, "operator restart controls are unavailable")
			return
		}
		guard, ok = s.instanceOperatorRestartGuard(w, actor, id)
		if !ok {
			return
		}
		defer guard.cancel()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 300*time.Second)
	defer cancel()
	warnings := actor.Role.isAdministratorLevel()
	if request.ConfirmPlayers != nil {
		warnings = *request.ConfirmPlayers
	}
	stopOptions := instanceStopOptions{warnings: warnings, allowUnknown: allowUnknown}
	var err, releaseErr error
	if request.OperationID != "" {
		err = s.withContainerUpdateRecovery(id, request.OperationID, func() error {
			if err := checkStopChallenge(); err != nil {
				return err
			}
			if err := recoverMinecraftContainerPublication(ctx, id); err != nil {
				return errInstanceRecovery
			}
			return instanceRuntimes.stopInstance(ctx, id, stopOptions)
		})
	} else {
		var release func() error
		release, err = s.lockInstanceRuntime()
		if err != nil {
			if errors.Is(err, errInstanceBusy) && s.instanceLifecycleMaintenanceRefusal(w, r, id, actor) {
				return
			}
			instanceRuntimeError(w, err, id)
			return
		}
		if action == "stop" {
			record, readErr := instanceRuntimes.readRecord(id)
			network, networkErr := networkRead(instanceRuntimes)
			err = errors.Join(readErr, networkErr, checkStopChallenge())
			if err == nil {
				stopOptions.protectNetwork = network.Config.Enabled && record.NetworkMember
				err = instanceRuntimes.stopInstance(ctx, id, stopOptions)
			}
		} else {
			err = instanceRuntimes.publicActionWithWarnings(ctx, id, action, warnings)
		}
		releaseErr = release()
	}
	if request.ReviewStop && errors.Is(err, errInstancePlayersUnknown) && releaseErr == nil {
		challenge, signErr := s.newInstanceStopChallenge(scope)
		if signErr != nil {
			instanceRuntimeError(w, signErr, id)
			return
		}
		writeJSON(w, http.StatusOK, minecraftActionResponse{ID: id, Action: action, ConfirmationRequired: true,
			Reason: "players_unknown", StopConfirmation: challenge, OperationID: request.OperationID, Message: errInstancePlayersUnknown.Error()})
		return
	}
	var confirmation *instancePlayersConfirmation
	if errors.As(err, &confirmation) && releaseErr == nil {
		var challenge string
		if allowUnknown {
			var challengeErr error
			challenge, challengeErr = s.newInstanceStopChallenge(scope)
			if challengeErr != nil {
				instanceRuntimeError(w, challengeErr, id)
				return
			}
		}
		writeJSON(w, http.StatusOK, minecraftActionResponse{ID: id, Action: action, ConfirmationRequired: true,
			Reason: "players_online", OperationID: request.OperationID, StopConfirmation: challenge, Online: confirmation.Players.Online, Players: confirmation.Names})
		return
	}
	// A failed action never consumes allowance. If systemd accepted the action,
	// account for it once even if releasing a maintenance lock reports failure.
	if err != nil {
		if guard != nil {
			guard.cancel()
		}
		if s.store != nil {
			_ = s.store.recordAuditEvent(actor, "minecraft_"+action, id, false, "Instance lifecycle action failed")
		}
		instanceRuntimeError(w, errors.Join(err, releaseErr), id)
		return
	}
	result := minecraftActionResponse{ID: id, OK: true, Action: action, OperationID: request.OperationID}
	if guard != nil {
		used, accountingErr := guard.acceptTarget(actor, id)
		if accountingErr != nil {
			writeError(w, http.StatusServiceUnavailable, "Minecraft restart was requested, but restart allowance accounting failed")
			return
		}
		result.OperatorUsage = &operatorRestartUsageView{RestartUsed: used, RestartLimit: operatorRestartLimit, CooldownSeconds: int(operatorRestartCooldown.Seconds())}
	} else if s.store != nil {
		if err = s.store.recordAuditEvent(actor, "minecraft_"+action, id, true, "Instance lifecycle action completed"); err != nil {
			writeError(w, http.StatusServiceUnavailable, "Minecraft action completed, but audit recording failed")
			return
		}
	}
	if releaseErr != nil {
		instanceRuntimeError(w, releaseErr, id)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
