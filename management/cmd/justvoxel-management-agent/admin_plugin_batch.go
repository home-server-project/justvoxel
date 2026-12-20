package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

const (
	operationTypePluginBatchInstall = "plugin_batch_install"
	pluginBatchLimit                = 10
	pluginBatchReviewLimit          = 32
	pluginBatchReviewLifetime       = 15 * time.Minute
)

type pluginBatchSelection struct {
	pluginInstallRequest
	Target string `json:"target"`
}

type pluginBatchItem struct {
	pluginBatchSelection
	Name          string             `json:"project_name,omitempty"`
	VersionNumber string             `json:"version_number,omitempty"`
	OperationID   string             `json:"operation_id,omitempty"`
	Outcome       string             `json:"outcome"`
	Stage         string             `json:"stage,omitempty"`
	Reason        string             `json:"reason,omitempty"`
	Rollback      *operationRollback `json:"rollback,omitempty"`
	Recovery      string             `json:"recovery,omitempty"`
}

type pluginBatchReport struct {
	pluginBatchCounts
	Server          pluginServerContext `json:"server"`
	Items           []pluginBatchItem   `json:"items"`
	CurrentItem     int                 `json:"current_item,omitempty"` // 1-based while processing
	Outcome         string              `json:"outcome"`
	Reason          string              `json:"reason,omitempty"`
	OriginalRuntime string              `json:"original_runtime"`
	FinalRuntime    string              `json:"final_runtime"`
	CompletedAt     string              `json:"completed_at,omitempty"`
}

type pluginBatchReview struct {
	server      pluginServerContext
	fingerprint string
	items       []pluginBatchItem
	principal   pluginBatchPrincipal
	expires     time.Time
}

type pluginBatchPrincipal struct {
	username   string
	authSource authSource
	userID     int64
	connection string
}

func batchPrincipal(actor session) pluginBatchPrincipal {
	return pluginBatchPrincipal{actor.Username, actor.AuthSource, actor.WebUserID, actor.ConnectionID}
}

type pluginBatchApplyRequest struct {
	ReviewID                     string `json:"review_id"`
	ConfirmSequentialMaintenance bool   `json:"confirm_sequential_maintenance"`
	ConfirmPlayers               bool   `json:"confirm_players"`
}

func normalizePluginBatch(items []pluginBatchSelection) bool {
	if len(items) == 0 || len(items) > pluginBatchLimit {
		return false
	}
	seen := make(map[string]bool, len(items))
	for i := range items {
		item := &items[i]
		item.Source = pluginSource(item.Source)
		id := pluginIdentity(item.Source, item.ProjectID)
		if seen[id] || !validPluginIdentity(item.Source, item.ProjectID) ||
			!validPluginIdentity(item.Source, item.VersionID) || (item.Target != "plugins" && item.Target != "mods") {
			return false
		}
		seen[id] = true
	}
	return true
}

// Bind Review and every transaction boundary to the live instance definition,
// storage identity and actual target directory. Only the digest is journaled.
func pluginInstallContext(ctx context.Context, id string) (pluginServerContext, string, string, error) {
	b := instanceRuntimes
	record, err := b.readRecord(id)
	if err != nil || b.verifyLive(record) != nil {
		return pluginServerContext{}, "", "", errors.New("Authoritative instance configuration unavailable")
	}
	server := pluginContentContext(record.Runtime.Software)
	server.InstanceID, server.Configured, server.MinecraftVersion = id, true, record.Runtime.Version
	path := record.Storage.DataPath
	if !server.Supported || server.MinecraftVersion == "" {
		return server, "", "", errors.New("This instance does not support batch content installation")
	}
	if err := b.storage(ctx, "validate", record); err != nil {
		return server, "", "", errors.New("Instance storage identity could not be verified")
	}
	root, err := openContentDirectory(path, server.ContentKind)
	if err != nil {
		return server, "", "", errors.New("Content directory could not be verified")
	}
	defer root.Close()
	var stat unix.Stat_t
	if unix.Fstat(int(root.Fd()), &stat) != nil {
		return server, "", "", errors.New("Content directory identity could not be verified")
	}
	data, err := json.Marshal(record)
	if err != nil {
		return server, "", "", err
	}
	fingerprint := "sha256:" + instanceHash(append(data, []byte(":"+strconv.FormatUint(uint64(stat.Dev), 10)+":"+strconv.FormatUint(stat.Ino, 10))...))
	return server, path, fingerprint, nil
}

type pluginBatchReuseKey struct{}

func pluginBatchMayReuseRoot(ctx context.Context) bool {
	allow, _ := ctx.Value(pluginBatchReuseKey{}).(bool)
	return allow
}

func pluginBatchReason(s *operationStore, err error) string {
	if err == nil {
		return ""
	}
	reason := err.Error()
	key, _ := readCurseForgeKey()
	if key != "" {
		reason = strings.ReplaceAll(reason, key, "<REDACTED>")
	}
	if operationDiagnosticSensitivePattern.MatchString(reason) || strings.Contains(reason, "://") ||
		gatewayPrivatePath.MatchString(reason) || strings.Contains(reason, "\\") || gatewayCredentialText.MatchString(reason) {
		return "Detailed reason redacted for privacy"
	}
	reason = sanitizeSetupDiagnosticText(reason, s.diagnosticHostname)
	if len(reason) > 384 {
		reason = reason[:384]
	}
	return reason
}

func pluginBatchDisplay(s *operationStore, value string) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, value)
	if value == "" {
		return ""
	}
	value = pluginBatchReason(s, errors.New(value))
	if strings.Contains(value, "<REDACTED>") || value == "Detailed reason redacted for privacy" {
		return ""
	}
	value = strings.ToValidUTF8(value, "")
	if len(value) > 128 {
		end := 128
		for !utf8.RuneStart(value[end]) {
			end--
		}
		value = value[:end]
	}
	return strings.TrimSpace(value)
}

func pluginBatchReleaseFilename(s *operationStore, name string) string {
	if !safePluginFilename(name) || len(name) > 128 || !utf8.ValidString(name) ||
		strings.ContainsRune(name, ':') || strings.IndexFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	}) >= 0 {
		return ""
	}
	key, _ := readCurseForgeKey()
	if (key != "" && strings.Contains(name, key)) || gatewayCredentialText.MatchString(name) ||
		(s.diagnosticHostname != "" && strings.Contains(strings.ToLower(name), strings.ToLower(s.diagnosticHostname))) {
		return ""
	}
	// Only the extension of the exact public artifact can be excluded from
	// the hostname check. Its stem must pass the usual privacy checks intact.
	stem := name[:len(name)-len(".jar")]
	if strings.TrimSpace(stem) == "" || setupDiagnosticHostnamePattern.MatchString(stem) ||
		pluginBatchReason(s, errors.New(stem)) != stem {
		return ""
	}
	return name
}

func inspectPluginBatchItem(ctx context.Context, store *operationStore, server pluginServerContext, path string, item pluginBatchItem, review bool) (pluginInstallPlan, pluginBatchItem, error) {
	fail := func(stage string, err error) (pluginInstallPlan, pluginBatchItem, error) {
		item.Outcome, item.Stage, item.Reason = "failed", stage, pluginBatchReason(store, err)
		return pluginInstallPlan{}, item, err
	}
	if item.Target != server.ContentKind {
		return fail("compatibility", errors.New("Selected content type is incompatible with this instance"))
	}
	switch item.Source {
	case "Hangar":
		if !server.Providers.Hangar {
			return fail("compatibility", errors.New("Hangar is unavailable for this server software"))
		}
	case "CurseForge":
		if !server.Providers.CurseForge {
			return fail("compatibility", errors.New("CurseForge is unavailable for this server software"))
		}
	case "Modrinth":
		if !server.Providers.Modrinth {
			return fail("compatibility", errors.New("Modrinth is unavailable for this server software"))
		}
	}
	ctx = context.WithValue(ctx, pluginBatchReuseKey{}, true)
	plan, err := resolveProviderPluginInstallPlan(ctx, server, path, item.Source, item.ProjectID, item.VersionID)
	if err != nil {
		return fail("resolve", err)
	}
	exactPlan := pluginSource(plan.Source) == item.Source && plan.ProjectID == item.ProjectID && plan.VersionID == item.VersionID &&
		plan.Server == server && plan.DataPath == path
	filenameLabel := strings.HasSuffix(strings.ToLower(strings.TrimSpace(plan.VersionNumber)), ".jar")
	if exactPlan {
		if name := pluginBatchDisplay(store, plan.Name); name != "" {
			item.Name = name
		}
		item.VersionNumber = ""
		if !filenameLabel {
			number := pluginBatchDisplay(store, plan.VersionNumber)
			if !strings.Contains(number, "<HOSTNAME-REDACTED>") && !strings.Contains(number, "<IP-REDACTED>") {
				item.VersionNumber = number
			}
		}
	}
	if !plan.InstallAvailable {
		return fail("compatibility", errors.New(plan.Compatibility))
	}
	if !exactPlan {
		return fail("identity", batchSafety(errors.New("Resolved release or instance context changed")))
	}
	rootFound, rootSatisfied, allSatisfied := false, false, true
	var releaseFilename string
	for _, artifact := range plan.Artifacts {
		if artifact.Requested {
			if rootFound || pluginSource(artifact.Source) != item.Source || artifact.ProjectID != item.ProjectID ||
				artifact.VersionID != item.VersionID || pluginTarget(artifact.Target) != item.Target {
				return fail("identity", batchSafety(errors.New("Resolved artifact does not match the selected release")))
			}
			rootFound, rootSatisfied = true, artifact.Satisfied != ""
			releaseFilename = artifact.Filename
		}
		allSatisfied = allSatisfied && artifact.Satisfied != ""
	}
	if !rootFound {
		return fail("identity", batchSafety(errors.New("The exact selected release is missing from its install plan")))
	}
	if filenameLabel && plan.VersionNumber == releaseFilename {
		item.VersionNumber = pluginBatchReleaseFilename(store, releaseFilename)
	}
	if checkCurseForgeUploads(plan, nil) != nil {
		item.Outcome, item.Stage, item.Reason = "skipped", "manual_installation", "Manual installation requires the exact CurseForge JAR upload"
		return plan, item, nil
	}
	if rootSatisfied {
		if !allSatisfied {
			return fail("preflight", errors.New("Selected release is installed, but a required dependency is missing"))
		}
		item.Outcome, item.Stage, item.Reason = "installed", "already_satisfied", "Exact managed release and required artifacts verified"
		return plan, item, nil
	}
	if review {
		if err := reviewRootPluginArtifact(ctx, plan); err != nil {
			return fail("review", err)
		}
	}
	item.Outcome, item.Stage, item.Reason = "ready", "", ""
	return plan, item, nil
}

func (s *server) adminPluginBatchReview(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}
	var request struct {
		Selections []pluginBatchSelection `json:"selections"`
	}
	if !decodePluginInstallJSON(w, r, &request) {
		return
	}
	if !normalizePluginBatch(request.Selections) {
		writeError(w, 400, "Select one to ten distinct projects with exact releases and content types")
		return
	}
	o := s.operations
	if o == nil {
		writeError(w, 503, "Plugin operation tracking unavailable")
		return
	}
	id := pluginInstanceID(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	server, path, fingerprint, err := pluginInstallContext(ctx, id)
	if err != nil {
		writeError(w, 409, err.Error())
		return
	}
	items := make([]pluginBatchItem, len(request.Selections))
	for i, selection := range request.Selections {
		_, items[i], _ = inspectPluginBatchItem(ctx, o, server, path, pluginBatchItem{pluginBatchSelection: selection}, true)
	}
	online, players, err := pluginInstallPlayers(ctx, id)
	if err != nil {
		writeError(w, 503, "Player status unavailable")
		return
	}
	reviewID, err := o.savePluginBatchReview(pluginBatchReview{server: server, fingerprint: fingerprint, items: items, principal: batchPrincipal(actor)})
	if err != nil {
		writeError(w, 503, "Batch review is temporarily unavailable")
		return
	}
	writeJSON(w, 200, map[string]any{"review_id": reviewID, "server": server, "items": items, "online": online,
		"players": players, "confirmation_required": online > 0, "sequential_maintenance_confirmation_required": true})
}

func (s *server) adminPluginBatchApply(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireAdministrator(w, r)
	if !ok {
		return
	}
	var request pluginBatchApplyRequest
	if !decodePluginInstallJSON(w, r, &request) {
		return
	}
	if !validOperationID(request.ReviewID) || !request.ConfirmSequentialMaintenance {
		writeError(w, 400, "A batch review and explicit confirmation of sequential Minecraft maintenance are required")
		return
	}
	o := s.operations
	if o == nil {
		writeError(w, 503, "Plugin operation tracking unavailable")
		return
	}
	id := pluginInstanceID(r.Context())
	if existing, err := o.get(request.ReviewID); err == nil {
		if existing.OperationType != operationTypePluginBatchInstall || existing.InstanceID != id {
			writeError(w, 409, "Batch operation instance mismatch")
			return
		}
		writeJSON(w, 202, adminOperationResponse{Operation: &existing})
		return
	}
	review, ok := o.getPluginBatchReview(request.ReviewID, id, batchPrincipal(actor))
	if !ok {
		// A concurrent Apply may have consumed the review between the lookups.
		if existing, err := o.get(request.ReviewID); err == nil && existing.OperationType == operationTypePluginBatchInstall && existing.InstanceID == id {
			writeJSON(w, 202, adminOperationResponse{Operation: &existing})
			return
		}
		writeError(w, 409, "Batch review expired or does not match this instance and administrator")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	_, _, fingerprint, err := pluginInstallContext(ctx, id)
	if err != nil || fingerprint != review.fingerprint {
		writeError(w, 409, "Authoritative server context changed; review again")
		return
	}
	online, names, err := pluginInstallPlayers(ctx, id)
	if err != nil {
		writeError(w, 503, "Player status unavailable")
		return
	}
	if online > 0 && !request.ConfirmPlayers {
		writeJSON(w, 409, minecraftActionResponse{ConfirmationRequired: true, Online: online, Players: names,
			Message: "Confirm player interruptions across the sequential installations"})
		return
	}
	j, lock, err := o.beginPluginBatch(request.ReviewID, review)
	if err != nil {
		writeError(w, 409, "Minecraft maintenance or durable operation tracking is unavailable")
		return
	}
	if lock != nil {
		go s.runPluginBatch(j.OperationID, lock, request.ConfirmPlayers, actor)
	}
	writeJSON(w, 202, adminOperationResponse{Operation: &j})
}

// Historical reports remain available even if the instance is later removed
// or is the subject of an unresolved recovery.
func (s *server) adminPluginBatchStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdministrator(w, r); !ok {
		return
	}
	id, ok := instanceRequestID(w, r)
	if !ok {
		return
	}
	if s.operations == nil {
		writeError(w, 503, "Plugin operation tracking unavailable")
		return
	}
	j, err := s.operations.get(r.PathValue("operation"))
	if err != nil || j.InstanceID != id || j.OperationType != operationTypePluginBatchInstall {
		writeError(w, 404, "Batch operation not found for this instance")
		return
	}
	if operationIsCurrent(j.State) {
		// Also retry closing a batch if the child recovery was durable but
		// writing the parent's final report temporarily failed.
		_, _ = s.operations.currentMinecraftMaintenance()
		if current, err := s.operations.get(j.OperationID); err == nil {
			j = current
		}
	}
	response := map[string]any{"operation": &j}
	if j.Batch.CurrentItem > 0 {
		item := j.Batch.Items[j.Batch.CurrentItem-1]
		if child, err := s.operations.get(item.OperationID); err == nil && child.BatchParent == j.OperationID {
			response["current_stage"] = child.Stage
		}
	}
	writeJSON(w, 200, response)
}

const pluginBatchRecoveryRequired = "The current installation requires verified recovery"

type pluginBatchSafetyError struct{ error }

func (e *pluginBatchSafetyError) Unwrap() error { return e.error }
func batchSafety(err error) error               { return &pluginBatchSafetyError{err} }

func pluginBatchMustHalt(err error) bool {
	var safety *pluginBatchSafetyError
	if errors.As(err, &safety) {
		return true
	}
	// Provider diagnostics intentionally keep their public error contract.
	// Inspect the private cause only for the batch safety decision.
	var provider *pluginProviderDiagnosticError
	return errors.As(err, &provider) && pluginBatchMustHalt(provider.underlying)
}

func (s *server) checkPluginBatchContext(ctx context.Context, j operationJournal, lock *pluginMaintenanceLock) (string, error) {
	if !lock.protected() || !s.operations.ownsPluginBatch(j.OperationID) {
		return "", errors.New("Minecraft maintenance ownership could not be verified")
	}
	server, path, fingerprint, err := pluginInstallContext(ctx, j.InstanceID)
	if err != nil {
		return "", err
	}
	if fingerprint != j.PlanFingerprint || server != j.Batch.Server {
		return "", errors.New("Authoritative server context changed")
	}
	return path, nil
}

func (s *server) checkPluginBatchBoundary(ctx context.Context, j operationJournal, lock *pluginMaintenanceLock) (string, string, error) {
	path, err := s.checkPluginBatchContext(ctx, j, lock)
	if err != nil {
		return "", "unknown", err
	}
	status, err := instanceRuntimes.observe(ctx, j.InstanceID)
	if status.inactiveFailure {
		status.State = "stopped"
	}
	if err != nil || (status.State != "running" && status.State != "stopped") {
		return "", "unknown", errors.New("Current Minecraft runtime state could not be verified")
	}
	if j.Batch.OriginalRuntime != "unknown" && status.State != j.Batch.OriginalRuntime {
		return "", status.State, errors.New("Minecraft is no longer in its original runtime state")
	}
	if _, _, err := readPluginManifest(path); err != nil {
		return "", status.State, errors.New("Content ownership evidence could not be verified")
	}
	return path, status.State, nil
}

func (s *server) runPluginBatch(id string, lock *pluginMaintenanceLock, confirm bool, actor session) {
	o := s.operations
	defer o.pluginBatchWorkerDone(id)
	defer lock.Close()
	j, err := o.get(id)
	if err != nil {
		return
	}
	report := clonePluginBatchReport(j.Batch)
	j.Batch = report
	ctx := withPluginInstance(context.Background(), j.InstanceID)
	outcome, runtime, reason := "completed_successfully", "unknown", ""
	for i := range report.Items {
		item := report.Items[i]
		report.CurrentItem, item.Outcome = i+1, "in_progress"
		report.Items[i] = item
		if err := o.savePluginBatchProgress(id, report); err != nil {
			outcome, reason = "halted", "Durable batch progress could not be established"
			item.Outcome = "not_attempted"
			report.Items[i] = item
			break
		}
		itemCtx, cancel := context.WithTimeout(ctx, 45*time.Minute)
		item, runtime, err = s.runPluginBatchItem(itemCtx, j, lock, confirm, actor, i)
		cancel()
		report.Items[i] = item
		report.FinalRuntime = runtime
		if err != nil {
			outcome, reason = "halted", pluginBatchReason(o, err)
			break
		}
		if item.Outcome != "installed" {
			outcome = "completed_with_errors"
		}
		report.CurrentItem = 0
		if err := o.savePluginBatchProgress(id, report); err != nil {
			outcome, reason = "halted", "Durable batch progress could not be established"
			break
		}
	}
	report.Outcome, report.FinalRuntime, report.Reason = outcome, runtime, reason
	report.CurrentItem = 0
	o.finishPluginBatch(id, report)
}

func (s *server) runPluginBatchItem(ctx context.Context, j operationJournal, lock *pluginMaintenanceLock, confirm bool, actor session, i int) (pluginBatchItem, string, error) {
	o, report := s.operations, j.Batch
	item := report.Items[i]
	failed := func(stage string, err error) (pluginBatchItem, string, error) {
		item.Outcome, item.Stage, item.Reason = "failed", stage, pluginBatchReason(o, err)
		return item, "unknown", err
	}
	path, runtime, err := s.checkPluginBatchBoundary(ctx, j, lock)
	if err != nil {
		item.Outcome, item.Stage, item.Reason = "failed", "preflight", pluginBatchReason(o, err)
		return item, runtime, err
	}
	if report.OriginalRuntime == "unknown" {
		report.OriginalRuntime = runtime
		if err := o.savePluginBatchProgress(j.OperationID, report); err != nil {
			return failed("journal", errors.New("Original Minecraft state could not be saved"))
		}
	}
	plan, item, inspectErr := inspectPluginBatchItem(ctx, o, report.Server, path, item, false)
	if pluginBatchMustHalt(inspectErr) {
		return item, runtime, inspectErr
	}
	if item.Outcome == "ready" {
		report.Items[i].Name, report.Items[i].VersionNumber = item.Name, item.VersionNumber
		child, err := o.beginPluginBatchChild(j.OperationID, report, i, plan)
		if err != nil {
			item.OperationID = report.Items[i].OperationID
			return failed("journal", errors.New("Durable child operation could not be established"))
		}
		item.OperationID = child.OperationID
		execution := &pluginBatchInstallExecution{lock: lock, parent: j, confirm: confirm}
		installErr := executePluginInstall(ctx, s, child.OperationID, plan, confirm, actor, execution)
		child, err = o.get(child.OperationID)
		if err != nil {
			return failed("journal", errors.New("Durable child outcome could not be read"))
		}
		if operationIsCurrent(child.State) && child.State != operationNeedsAttention {
			child, err = o.transition(child.OperationID, operationNeedsAttention, "interrupted", "Plugin installation could not save a verified final state. Recovery evidence was preserved.")
			if err != nil {
				return failed("journal", errors.New("Durable child outcome could not be established"))
			}
		}
		applyPluginBatchChildResult(&item, child)
		if installErr != nil {
			item.Reason = pluginBatchReason(o, installErr)
			if execution.failedStage != "" {
				item.Stage = execution.failedStage
			}
		}
		if operationIsCurrent(child.State) {
			return item, "unknown", errors.New(pluginBatchRecoveryRequired)
		}
		if pluginBatchMustHalt(installErr) {
			// A verified rollback does not make an unsafe prerequisite suitable
			// for the next project.
			inspectErr = installErr
		}
	}
	// Use a fresh context after a bounded provider or installer timeout.
	checkCtx, cancel := context.WithTimeout(withPluginInstance(context.Background(), j.InstanceID), 30*time.Second)
	defer cancel()
	_, runtime, err = s.checkPluginBatchBoundary(checkCtx, j, lock)
	if err == nil && pluginBatchMustHalt(inspectErr) {
		err = errors.New("A maintenance prerequisite could not be verified")
	}
	return item, runtime, err
}
