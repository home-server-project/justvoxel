package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type minecraftStackUpdateRequest struct {
	NativeBedrock             bool   `json:"-"`
	InstanceID                string `json:"-"`
	PreferenceOnly            bool   `json:"-"`
	Policy                    string `json:"policy,omitempty"`
	Version                   string `json:"version,omitempty"`
	ServerType                string `json:"server_type,omitempty"`
	ImageTag                  string `json:"image_tag,omitempty"`
	PlanFingerprint           string `json:"plan_fingerprint"`
	ConfirmPlayers            bool   `json:"confirm_players"`
	PreserveVersionPreference bool   `json:"preserve_version_preference,omitempty"`
}

type minecraftVersionReservationKey struct{}

const minecraftVersionRecoveryMarker = "Starting previous Minecraft runtime recovery."
const minecraftVersionLockLost = "ERROR: Unable to reacquire maintenance lock; operation requires attention."
const minecraftVersionUnlockFailed = "ERROR: Unable to release maintenance lock for startup; operation requires attention."
const minecraftVersionIncompleteRecovery = "Previous server recovery is incomplete."

var minecraftVersionStartupFailure = regexp.MustCompile(`^ERROR: Minecraft (candidate|rollback) startup failed \(exit [0-9]{1,3}\)\.$`)

// Select fixed failure evidence from the command output. Player responses,
// environment assignments and arbitrary subprocess output stay out of logs.
func minecraftVersionFailureDetails(output string) string {
	var details []string
	for _, line := range strings.Split(output, "\n") {
		if summary, _, ok := strings.Cut(line, " Recovery files: "); ok {
			line = summary
		}
		switch line {
		case minecraftVersionLockLost, minecraftVersionUnlockFailed,
			"ERROR: another JustVoxel maintenance operation is already running.",
			"ERROR: instance version operation: Version updates for this server software require separate compatibility support.",
			"ERROR: committed Minecraft runtime publication failed.",
			"ERROR: Minecraft version preference publication failed.",
			"ERROR: reviewed Minecraft update plan could not be read.",
			"ERROR: the reviewed server update changed; review again.",
			"ERROR: the reviewed image changed; review again.",
			"ERROR: server update plan changed; review again.",
			"ERROR: current Minecraft image cannot be verified; review again.",
			"ERROR: server update plan changed before shutdown; review again.",
			"ERROR: cross-play releases changed during preparation; review again.",
			"ERROR: Minecraft maintenance staging could not be prepared.",
			"ERROR: managed cross-play update preparation failed.",
			"ERROR: geyser release information is unavailable.",
			"ERROR: floodgate release information is unavailable.",
			"ERROR: geyser update download failed; installed plugins were preserved.",
			"ERROR: floodgate update download failed; installed plugins were preserved.",
			"ERROR: geyser download verification failed; installed plugins were preserved.",
			"ERROR: floodgate download verification failed; installed plugins were preserved.",
			"ERROR: pre-update cold backup could not be completed.",
			"ERROR: Minecraft did not become ready after the update.",
			"ERROR: Minecraft is not running the newly selected local image.",
			"ERROR: Minecraft is not running the selected game version.",
			"ERROR: Minecraft is not running the selected server software.",
			"ERROR: Minecraft version response could not be verified.",
			"ERROR: the selected Spigot software could not be verified.",
			"ERROR: the selected Spigot game version could not be verified.",
			"ERROR: Cross-play plugins could not be verified.",
			"ERROR: Geyser version response could not be verified.",
			"ERROR: Geyser Floodgate authentication could not be verified.",
			"ERROR: Candidate Minecraft runtime verification failed.",
			"ERROR: Minecraft could not be stopped for rollback; operation requires attention.",
			"ERROR: managed Geyser/Floodgate rollback failed; previous runtime was not restored; operation requires attention.",
			"ERROR: Previous Minecraft runtime verification failed.",
			"ERROR: previous runtime recovery is incomplete; operation requires attention.":
		default:
			if !minecraftVersionStartupFailure.MatchString(line) {
				continue
			}
		}
		details = append(details, sanitizeOperationTrace(line, nil))
		if len(details) == 8 {
			break
		}
	}
	return strings.Join(details, " ")
}

func logMinecraftVersionFailure(id string, output string, exitCode int) (string, string) {
	original, recovery, _ := strings.Cut("\n"+output, "\n"+minecraftVersionRecoveryMarker+"\n")
	detail := minecraftVersionFailureDetails(original)
	if detail == "" {
		detail = "Server update stopped before completion."
	}
	log.Printf("Minecraft Version update failed for %s (exit %d): %s", id, exitCode, detail)
	recoveryDetail := minecraftVersionFailureDetails(recovery)
	if recoveryDetail != "" {
		log.Printf("Minecraft Version recovery failed for %s: %s", id, recoveryDetail)
	}
	return detail, recoveryDetail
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
	id, _ := ctx.Value(instanceVersionKey{}).(string)
	if id != "" {
		args = append([]string{"--instance", id}, args...)
	}
	// Output stays privileged; the operation journal exposes appliance messages.
	command := exec.CommandContext(ctx, "/usr/libexec/justvoxel/mjust/update-minecraft-backend", args...)
	if reservation, ok := ctx.Value(minecraftVersionReservationKey{}).([]*os.File); ok {
		command.ExtraFiles = reservation
	}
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
		message = minecraftVersionIncompleteRecovery + " This update requires attention; verify the current server before continuing."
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
	exitCode := -1
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		exitCode = exitErr.ExitCode()
	}
	failureDetail, recoveryDetail := logMinecraftVersionFailure(id, text, exitCode)
	outputLines := "\n" + text
	return &minecraftStackMaintenanceError{
		message:        message,
		failureDetail:  failureDetail,
		recoveryDetail: recoveryDetail,
		interrupted:    exitCode < 0,
		lockLost: strings.Contains(outputLines, "\n"+minecraftVersionLockLost+"\n") ||
			strings.Contains(outputLines, "\n"+minecraftVersionUnlockFailed+"\n"),
	}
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
	if software := record.Runtime.Software; !javaServerPaperFamily(software) && software != "vanilla" && software != "spigot" && software != "bedrock" && !javaServerModLoader(software) {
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
	timeout := 90 * time.Second
	if record.Runtime.BedrockEnabled && (record.Runtime.Software == "fabric" || record.Runtime.Software == "neoforge") {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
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
	request.PreferenceOnly = (record.Runtime.Software == "spigot" || javaServerModLoader(record.Runtime.Software)) && !plan.RuntimeUpdateRequired &&
		(request.ImageTag == "" || request.ImageTag == record.Runtime.ImageTag)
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
	if !request.NativeBedrock {
		// Explicit recovery must wait for the worker's automatic verification
		// and resolution attempt to finish before it can use the reservation.
		s.operations.containerUpdateMu.Lock()
		defer s.operations.containerUpdateMu.Unlock()
	}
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
	if request.NativeBedrock || request.PreferenceOnly {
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
		reservation := []*os.File{s.operations.lockFile, s.operations.restoreLockFile, s.operations.dataMigrationLockFile, s.operations.migrationLockFile}
		ctx = context.WithValue(ctx, minecraftVersionReservationKey{}, reservation)
		err = runMinecraftStackUpdate(ctx, request.PlanFingerprint, request.ConfirmPlayers, request.ServerType, request.ImageTag)
	}
	success := err == nil
	if err != nil && request.NativeBedrock {
		err = s.finishFailedBedrockVersionUpdate(journal, err)
	} else if err != nil {
		message := "Server update stopped. Review Minecraft state before continuing."
		var safe *minecraftStackMaintenanceError
		lockLost := false
		stage := "update_failed"
		if errors.As(err, &safe) {
			message = safe.message
			lockLost = safe.lockLost
			if safe.interrupted {
				stage = "interrupted"
				message = "Server update was interrupted. Review Minecraft state before continuing."
			}
		}
		details := map[string]string{"reason": message}
		if safe != nil && safe.failureDetail != "" {
			details["reason"] = safe.failureDetail
		}
		if safe != nil && safe.recoveryDetail != "" {
			details["recovery"] = safe.recoveryDetail
		}
		_ = s.operations.appendOperationDiagnostic(operationID, operationTypeMinecraftUpdate, "FAILURE", "Minecraft Version update failed", details)
		if _, transitionErr := s.operations.transition(operationID, operationNeedsAttention, stage, message); transitionErr != nil {
			return errors.Join(err, transitionErr)
		}
		if !lockLost && stage == "update_failed" {
			// A stopped update remains a failure even when its current runtime is safe.
			verifyCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			verifyErr := verifyMinecraftFailedUpdateSafeToRelease(verifyCtx, request.InstanceID)
			cancel()
			var transitionErr error
			if verifyErr == nil {
				_, transitionErr = s.operations.transition(operationID, operationResolved, "resolved", "Server update stopped. Already-running committed runtime independently verified and kept automatically. No update was retried.")
			}
			err = errors.Join(err, verifyErr, transitionErr)
		}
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

type minecraftStackMaintenanceError struct {
	message        string
	failureDetail  string
	recoveryDetail string
	lockLost       bool
	interrupted    bool
}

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

// Acknowledging a failed update keeps the current verified runtime. It never retries.
func (s *server) adminMinecraftStackUpdateAcknowledge(w http.ResponseWriter, r *http.Request) {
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
	var request struct {
		OperationID          string `json:"operation_id"`
		ConfirmRecoveryStart bool   `json:"confirm_recovery_start,omitempty"`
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
		if request.ConfirmRecoveryStart {
			writeError(w, http.StatusBadRequest, "Invalid server update acknowledgement")
			return
		}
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
	if request.ConfirmRecoveryStart {
		s.adminJavaVersionRecoveryStart(w, r, id, request.OperationID)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	var resolved operationJournal
	err = s.withMinecraftUpdateRecovery(id, request.OperationID, operationTypeMinecraftUpdate,
		"No failed server update can be acknowledged", func(current operationJournal, _ *pluginMaintenanceLock) error {
			status, err := verifyJavaVersionAcknowledgement(ctx, current)
			if err != nil {
				return err
			}
			resolved, err = s.operations.transition(current.OperationID, operationResolved, "resolved", status)
			return err
		})
	if errors.Is(err, errJavaVersionStartConfirmation) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": errJavaVersionStartConfirmation.Error(), "confirm_recovery_start": true})
		return
	}
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	writeJSON(w, http.StatusOK, adminOperationResponse{Operation: &resolved})
}

func (s *server) adminJavaVersionRecoveryStart(w http.ResponseWriter, r *http.Request, id, operationID string) {
	type recoveryResponse struct {
		operation *operationJournal
		err       error
	}
	response := make(chan recoveryResponse, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Minute)
		defer cancel()
		started := false
		err := s.withMinecraftUpdateRecovery(id, operationID, operationTypeMinecraftUpdate,
			"No failed server update can be acknowledged", func(current operationJournal, lock *pluginMaintenanceLock) error {
				preflightCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
				_, err := verifyJavaVersionAcknowledgement(preflightCtx, current)
				cancel()
				if err == nil {
					return instanceRuntimeFailure("Temporary startup is no longer required. Choose Keep current version again.")
				}
				if !errors.Is(err, errJavaVersionStartConfirmation) {
					return err
				}
				recovering, err := s.operations.transition(operationID, operationRollingBack, javaVersionRecoveryStage, "Verifying the previous Minecraft runtime and returning the server to its stopped state.")
				if err != nil {
					return err
				}
				started = true
				response <- recoveryResponse{operation: &recovering}

				status, err := verifyJavaVersionWithTemporaryStart(ctx, id, lock)
				if err != nil {
					message := "Temporary Version recovery could not be completed."
					var safe *instanceRuntimeSafeError
					if errors.As(err, &safe) {
						message = safe.Error()
					}
					_, transitionErr := s.operations.transition(operationID, operationNeedsAttention, javaVersionRecoveryStage, message)
					return errors.Join(err, transitionErr)
				}
				_, err = s.operations.transition(operationID, operationResolved, "resolved", status)
				return err
			})
		if !started {
			response <- recoveryResponse{err: err}
		}
	}()
	select {
	case result := <-response:
		if result.err != nil {
			instanceRuntimeError(w, result.err, id)
			return
		}
		writeJSON(w, http.StatusAccepted, adminOperationResponse{Operation: result.operation})
	case <-r.Context().Done():
	}
}
