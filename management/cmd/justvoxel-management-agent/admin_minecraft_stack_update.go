package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type minecraftStackUpdateRequest struct {
	NativeBedrock             bool   `json:"-"`
	InstanceID                string `json:"-"`
	Policy                    string `json:"policy,omitempty"`
	Version                   string `json:"version,omitempty"`
	ServerType                string `json:"server_type,omitempty"`
	ImageTag                  string `json:"image_tag,omitempty"`
	PlanFingerprint           string `json:"plan_fingerprint"`
	ConfirmPlayers            bool   `json:"confirm_players"`
	PreserveVersionPreference bool   `json:"preserve_version_preference,omitempty"`
}

var runMinecraftStackUpdate = func(ctx context.Context, fingerprint string, confirmPlayers bool, serverType, imageTag string) error {
	args := []string{"--reviewed-stack", fingerprint}
	if serverType != "" {
		args = append([]string{"--server-type", serverType}, args...)
	}
	if imageTag != "" {
		args = append([]string{"--image-tag", imageTag}, args...)
	}
	if confirmPlayers {
		args = append(args, "--confirm-players")
	}
	if choice, ok := ctx.Value(instanceVersionSelectionKey{}).([2]string); ok && choice[0] != "" {
		args = append([]string{"--policy", choice[0], "--version", choice[1]}, args...)
		if save, _ := ctx.Value(instanceSaveVersionPreferenceKey{}).(bool); save {
			args = append([]string{"--save-version-preference"}, args...)
		}
	}
	if id, ok := ctx.Value(instanceVersionKey{}).(string); ok {
		args = append([]string{"--instance", id}, args...)
	}
	// Output stays privileged; the operation journal exposes appliance messages.
	command := exec.CommandContext(ctx, "/usr/libexec/justvoxel/mjust/update-minecraft-backend", args...)
	if exact, _ := ctx.Value(switchWorkerKey{}).(bool); exact {
		content, _ := ctx.Value(switchContentKey{}).(string)
		build, _ := ctx.Value(switchPufferfishBuildKey{}).(int)
		command.Env = append(os.Environ(), "JUSTVOXEL_SWITCH_PUFFERFISH_BUILD="+strconv.Itoa(build), "JUSTVOXEL_SWITCH_EXACT=yes", "JUSTVOXEL_SWITCH_CONTENT="+content)
	}
	output, err := command.CombinedOutput()
	if err == nil {
		return nil
	}
	message := "Server update stopped. Review Minecraft state before continuing."
	text := string(output)
	switch {
	case strings.Contains(text, "operation requires attention"):
		message = "Previous server recovery is incomplete. This update requires attention; verify the current server before continuing."
	case strings.Contains(text, "download verification failed"):
		message = "Cross-play download verification failed. Installed plugins were preserved."
	case strings.Contains(text, "update download failed"):
		message = "Cross-play update download failed. Installed plugins were preserved."
	case strings.Contains(text, "release information is unavailable"):
		message = "Cross-play release information is unavailable. Installed plugins were preserved."
	case strings.Contains(text, "Update cancelled"):
		message = "Update cancelled because player interruption was not confirmed. Minecraft was left untouched."
	case strings.Contains(text, "review again"):
		message = "Server update information changed. Review updates again before applying."
	}
	return &minecraftStackMaintenanceError{message: message}
}

func (s *server) adminMinecraftStackUpdate(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}
	id, ok := validatedVersionInstance(w, r)
	if !ok {
		return
	}
	record, err := instanceRuntimes.readRecord(id)
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	if software := record.Runtime.Software; !javaServerPaperFamily(software) && software != "vanilla" && software != "spigot" && software != "bedrock" {
		writeError(w, http.StatusConflict, "Server updates for this software require separate compatibility support")
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), instanceVersionKey{}, id))
	var request minecraftStackUpdateRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || !operationFingerprintPattern.MatchString(request.PlanFingerprint) {
		writeError(w, http.StatusBadRequest, "Invalid reviewed server update")
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "Invalid reviewed server update")
		return
	}
	request.InstanceID = id
	request.NativeBedrock = record.Runtime.Software == "bedrock"
	if s.operations == nil {
		writeError(w, http.StatusServiceUnavailable, "Server update tracking is unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	if request.ServerType != "" && !validSetupServerType(request.ServerType) {
		writeError(w, http.StatusBadRequest, "Invalid server type")
		return
	}
	if request.ImageTag != "" && !imageTagInputPattern.MatchString(request.ImageTag) {
		writeError(w, http.StatusBadRequest, "Invalid container image tag")
		return
	}
	if request.Policy != "" && request.Policy != "pinned" && request.Policy != "latest" && request.Policy != "recommended" {
		writeError(w, 400, "Invalid version policy")
		return
	}
	if request.Version != "" && (len(request.Version) > 64 || !versionInputPattern.MatchString(request.Version)) {
		writeError(w, 400, "Invalid Minecraft version")
		return
	}
	if request.ServerType != "" && request.ServerType != record.Runtime.Software {
		writeError(w, http.StatusConflict, "Review software conversion in Server Migration → Switch.")
		return
	}
	if request.NativeBedrock && (!validBedrockVersionUpdateChoice(request.Policy, request.Version) ||
		request.PreserveVersionPreference || (request.ImageTag != "" && request.ImageTag != record.Runtime.ImageTag)) {
		writeError(w, http.StatusBadRequest, "Invalid reviewed server update")
		return
	}
	if request.PreserveVersionPreference {
		configuredPolicy := record.Runtime.VersionPolicy
		if configuredPolicy == "" {
			configuredPolicy = "pinned"
			if record.Runtime.Version == "LATEST" {
				configuredPolicy = "latest"
			}
		}
		if request.ImageTag == "" || request.ImageTag == record.Runtime.ImageTag || request.Policy != configuredPolicy ||
			(configuredPolicy == "pinned" && request.Version != record.Runtime.Version) {
			writeError(w, http.StatusBadRequest, "Invalid container channel selection")
			return
		}
	}
	var plan adminVersionStatus
	if request.NativeBedrock {
		plan, err = instanceRuntimes.bedrockVersionPlan(ctx, record, request.Policy, request.Version)
	} else {
		var data []byte
		data, err = runAdminVersionStatus(ctx, request.Policy, request.Version, request.ServerType, request.ImageTag)
		if err == nil {
			err = json.Unmarshal(data, &plan)
		}
	}
	if err != nil || plan.StackState != "updates_available" || !plan.UpdateAvailable || !plan.ServerSupported || (plan.CrossplayEnabled && !plan.CrossplayCompatible) {
		writeError(w, http.StatusServiceUnavailable, "A safe server update could not be verified")
		return
	}
	if plan.PlanFingerprint != request.PlanFingerprint {
		writeError(w, http.StatusConflict, "Server updates changed; review again")
		return
	}
	if request.NativeBedrock && plan.RuntimeUpdateRequired && !request.ConfirmPlayers {
		state, err := instanceRuntimes.observe(ctx, id)
		if err == nil && state.State == "running" {
			_, err = instanceRuntimes.interruptionPlayers(ctx, record, false, false)
		}
		if err != nil {
			var confirmation *instancePlayersConfirmation
			if errors.As(err, &confirmation) {
				writeError(w, http.StatusConflict, "Update cancelled because player interruption was not confirmed. Minecraft was left untouched.")
			} else {
				instanceRuntimeError(w, err, id)
			}
			return
		}
	}
	journal, created, err := s.operations.beginMinecraftMaintenance(request.PlanFingerprint, operationTypeMinecraftUpdate, id)
	if err != nil {
		writeError(w, http.StatusConflict, "Another appliance maintenance operation requires attention")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "operation": journal})
	if !created {
		return
	}
	startMinecraftStackUpdateWorker(s, journal.OperationID, request, actor)
}

var startMinecraftStackUpdateWorker = func(s *server, operationID string, request minecraftStackUpdateRequest, actor session) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
		defer cancel()
		_ = executeMinecraftStackUpdate(ctx, s, operationID, request, actor)
	}()
}

func executeMinecraftStackUpdate(ctx context.Context, s *server, operationID string, request minecraftStackUpdateRequest, actor session) error {
	journal, err := s.operations.get(operationID)
	if err != nil {
		return err
	}
	if !instanceIDPattern.MatchString(request.InstanceID) || journal.InstanceID != request.InstanceID || journal.PlanFingerprint != request.PlanFingerprint {
		return errInstanceID
	}
	if _, err := s.operations.transition(operationID, operationValidating, "validating", "Revalidating the reviewed server stack."); err != nil {
		return err
	}
	status := "Preparing verified updates, a cold backup and a safe restart."
	if request.NativeBedrock {
		status = "Revalidating the reviewed server stack."
	}
	if _, err := s.operations.transition(operationID, operationRunning, "updating", status); err != nil {
		return err
	}
	ctx = context.WithValue(ctx, instanceVersionKey{}, request.InstanceID)
	ctx = context.WithValue(ctx, instanceVersionSelectionKey{}, [2]string{request.Policy, request.Version})
	if request.Policy != "" && !request.PreserveVersionPreference {
		ctx = context.WithValue(ctx, instanceSaveVersionPreferenceKey{}, true)
	}
	if request.NativeBedrock {
		err = instanceRuntimes.bedrockVersionUpdate(ctx, journal, request)
	} else {
		err = runMinecraftStackUpdate(ctx, request.PlanFingerprint, request.ConfirmPlayers, request.ServerType, request.ImageTag)
	}
	success := err == nil
	if err != nil && request.NativeBedrock {
		err = s.finishFailedBedrockVersionUpdate(journal, err)
	} else if err != nil {
		message := "Server update stopped. Review Minecraft state before continuing."
		var safe *minecraftStackMaintenanceError
		if errors.As(err, &safe) {
			message = safe.message
		}
		if _, transitionErr := s.operations.transition(operationID, operationNeedsAttention, "update_failed", message); transitionErr != nil {
			return errors.Join(err, transitionErr)
		}
		// A stopped update remains a failure even when its current runtime is safe.
		verifyCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		verifyErr := verifyMinecraftFailedUpdateSafeToRelease(verifyCtx, request.InstanceID)
		cancel()
		var transitionErr error
		if verifyErr == nil {
			_, transitionErr = s.operations.transition(operationID, operationResolved, "resolved", "Server update stopped. Already-running committed runtime independently verified and kept automatically. No update was retried.")
		}
		err = errors.Join(err, verifyErr, transitionErr)
	} else {
		if _, err := s.operations.transition(operationID, operationVerifying, "verifying", "Server runtime verification completed."); err != nil {
			return err
		}
		if _, err := s.operations.transition(operationID, operationSucceeded, "complete", "Server update completed."); err != nil {
			return err
		}
		if request.NativeBedrock {
			_ = instanceRuntimes.removePrivate(instanceRuntimes.bedrockVersionRecoveryPath(journal))
		}
	}
	if s.store != nil {
		_ = s.store.recordAuditEvent(actor, "minecraft_update", request.InstanceID, success, "Managed server stack maintenance")
	}
	return err
}

type minecraftStackMaintenanceError struct{ message string }

func (e *minecraftStackMaintenanceError) Error() string { return e.message }

func (s *server) adminMinecraftStackUpdateCurrent(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdministrator(w, r); !ok {
		return
	}
	id, ok := validatedVersionInstance(w, r, false)
	if !ok {
		return
	}
	if s.operations == nil {
		writeError(w, http.StatusServiceUnavailable, "Server update tracking is unavailable")
		return
	}
	journal, err := s.operations.currentMinecraftMaintenance()
	if operationID := r.URL.Query().Get("operation_id"); operationID != "" {
		var found operationJournal
		found, err = s.operations.get(operationID)
		journal = &found
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Server update tracking is unavailable")
		return
	}
	if journal != nil && (journal.OperationType != operationTypeMinecraftUpdate || journal.InstanceID != id) {
		journal = nil
	}
	writeJSON(w, http.StatusOK, adminOperationResponse{Operation: journal})
}

var verifyMinecraftStack = func(ctx context.Context) error {
	args := []string{}
	if id, ok := ctx.Value(instanceVersionKey{}).(string); ok {
		args = []string{"--instance", id}
	}
	return exec.CommandContext(ctx, "/usr/libexec/justvoxel/mjust/verify-minecraft-stack", args...).Run()
}

// Acknowledging a failed update keeps the current verified runtime. It never retries.
func (s *server) adminMinecraftStackUpdateAcknowledge(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdministrator(w, r); !ok {
		return
	}
	id, ok := validatedVersionInstance(w, r, false)
	if !ok {
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), instanceVersionKey{}, id))
	if s.operations == nil {
		writeError(w, http.StatusServiceUnavailable, "Server update tracking is unavailable")
		return
	}
	var request struct {
		OperationID string `json:"operation_id"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF || !validOperationID(request.OperationID) {
		writeError(w, http.StatusBadRequest, "Invalid server update acknowledgement")
		return
	}
	journal, err := s.operations.currentMinecraftMaintenance()
	if err != nil || journal == nil || journal.OperationID != request.OperationID || journal.OperationType != operationTypeMinecraftUpdate || journal.InstanceID != id || journal.State != operationNeedsAttention {
		writeError(w, http.StatusConflict, "No failed server update can be acknowledged")
		return
	}
	record, err := instanceRuntimes.readRecord(id)
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	if record.Runtime.Software == "bedrock" {
		if err := s.startBedrockVersionRecovery(*journal); err != nil {
			writeError(w, http.StatusConflict, "Server update could not be acknowledged")
			return
		}
		recovering, err := s.operations.get(journal.OperationID)
		if err != nil {
			writeError(w, http.StatusConflict, "Server update could not be acknowledged")
			return
		}
		writeJSON(w, http.StatusAccepted, adminOperationResponse{Operation: &recovering})
		return
	}
	if err := instanceRuntimes.verifyLive(record); err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	if verifyMinecraftStack(ctx) != nil {
		writeError(w, http.StatusConflict, "Minecraft runtime could not be verified. Keep this update for review.")
		return
	}
	resolved, err := s.operations.transition(journal.OperationID, operationResolved, "resolved", "Current Minecraft runtime verified and kept. No update was retried.")
	if err != nil {
		writeError(w, http.StatusConflict, "Server update could not be acknowledged")
		return
	}
	writeJSON(w, http.StatusOK, adminOperationResponse{Operation: &resolved})
}
