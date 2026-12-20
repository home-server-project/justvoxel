package main

import (
	"errors"
	"log"
	"os"
	"slices"
	"time"
)

type pluginBatchCounts struct {
	Selected     int `json:"selected_count"`
	Installed    int `json:"installed_count"`
	Failed       int `json:"failed_count"`
	Skipped      int `json:"skipped_count"`
	NotAttempted int `json:"not_attempted_count"`
}

type pluginBatchResolution struct {
	Installed bool   `json:"installed"`
	Runtime   string `json:"runtime_state"`
}

type pluginBatchFailure struct {
	Stage  string `json:"stage"`
	Reason string `json:"reason"`
}

func clonePluginBatchReport(report *pluginBatchReport) *pluginBatchReport {
	copy := *report
	copy.Items = slices.Clone(report.Items)
	return &copy
}

func countPluginBatchItems(report *pluginBatchReport) pluginBatchCounts {
	counts := pluginBatchCounts{Selected: len(report.Items)}
	for _, item := range report.Items {
		switch item.Outcome {
		case "installed":
			counts.Installed++
		case "failed":
			counts.Failed++
		case "skipped":
			counts.Skipped++
		case "not_attempted":
			counts.NotAttempted++
		}
	}
	return counts
}

func validatePluginBatchJournal(j operationJournal) error {
	if j.BatchParent != "" && (j.OperationType != operationTypePluginInstall || j.MatrixParent != "" ||
		!validOperationID(j.BatchParent) || j.BatchParent == j.OperationID || !instanceIDPattern.MatchString(j.InstanceID)) {
		return errInstanceRecovery
	}
	if j.BatchParent == "" && (j.BatchResolution != nil || j.BatchFailure != nil) {
		return errInstanceRecovery
	}
	if j.BatchResolution != nil && (j.State != operationResolved ||
		(j.BatchResolution.Runtime != "running" && j.BatchResolution.Runtime != "stopped")) {
		return errInstanceRecovery
	}
	if j.BatchFailure != nil && (!operationStagePattern.MatchString(j.BatchFailure.Stage) || !validOperationStatus(j.BatchFailure.Reason)) {
		return errInstanceRecovery
	}
	if j.OperationType != operationTypePluginBatchInstall {
		if j.Batch != nil {
			return errInstanceRecovery
		}
		return nil
	}
	report := j.Batch
	if report == nil || !instanceIDPattern.MatchString(j.InstanceID) || report.Server.InstanceID != j.InstanceID ||
		!report.Server.Supported || report.Server.MinecraftVersion == "" ||
		report.CurrentItem < 0 || report.CurrentItem > len(report.Items) || report.pluginBatchCounts != countPluginBatchItems(report) {
		return errInstanceRecovery
	}
	selections := make([]pluginBatchSelection, len(report.Items))
	children := make(map[string]bool, len(report.Items))
	for i, item := range report.Items {
		selections[i] = item.pluginBatchSelection
		if item.Source == "" || (item.Stage != "" && !operationStagePattern.MatchString(item.Stage)) ||
			(item.Reason != "" && !validOperationStatus(item.Reason)) {
			return errInstanceRecovery
		}
		if item.OperationID != "" {
			if !validOperationID(item.OperationID) || item.OperationID == j.OperationID || children[item.OperationID] {
				return errInstanceRecovery
			}
			children[item.OperationID] = true
		}
	}
	if !normalizePluginBatch(selections) {
		return errInstanceRecovery
	}
	return nil
}

func (s *operationStore) savePluginBatchReview(review pluginBatchReview) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pluginBatchReviews == nil {
		s.pluginBatchReviews = make(map[string]pluginBatchReview)
	}
	now := s.now()
	for id, r := range s.pluginBatchReviews {
		if !now.Before(r.expires) {
			delete(s.pluginBatchReviews, id)
		}
	}
	if len(s.pluginBatchReviews) >= pluginBatchReviewLimit {
		return "", errInstanceBusy
	}
	id, err := newOperationID()
	if err == nil {
		review.expires = now.Add(pluginBatchReviewLifetime)
		s.pluginBatchReviews[id] = review
	}
	return id, err
}

func (s *operationStore) getPluginBatchReview(id, instance string, principal pluginBatchPrincipal) (pluginBatchReview, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	review, ok := s.pluginBatchReviews[id]
	return review, ok && review.server.InstanceID == instance && review.principal == principal && s.now().Before(review.expires)
}

// This admission follows Switch Matrix's lock order and uses the same existing
// exclusion files. The parent owns the store reservation throughout the batch.
func (s *operationStore) beginPluginBatch(id string, review pluginBatchReview) (operationJournal, *pluginMaintenanceLock, error) {
	s.mu.Lock()
	existing, exists := s.operations[id]
	s.mu.Unlock()
	if exists && existing.OperationType == operationTypePluginBatchInstall && existing.InstanceID == review.server.InstanceID {
		return existing, nil, nil
	}
	if !instanceBackupWorkerMu.TryLock() {
		return operationJournal{}, nil, errInstanceBusy
	}
	defer instanceBackupWorkerMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, exists = s.operations[id]; exists {
		if existing.OperationType == operationTypePluginBatchInstall && existing.InstanceID == review.server.InstanceID {
			return existing, nil, nil
		}
		return operationJournal{}, nil, errInstanceBusy
	}
	if !s.now().Before(s.pluginBatchReviews[id].expires) ||
		s.currentSetupID != "" || s.currentRestoreID != "" || s.currentDataMigrationID != "" ||
		s.currentMigrationID != "" || s.currentMinecraftResetID != "" || s.currentFactoryResetID != "" {
		return operationJournal{}, nil, errInstanceBusy
	}
	if err := s.acquireMinecraftResetLocks(); err != nil {
		return operationJournal{}, nil, err
	}
	var exclusion *os.File
	var lock *pluginMaintenanceLock
	defer func() {
		if s.pluginBatchWorker != id {
			if exclusion != nil {
				_ = exclusion.Close()
			}
			if lock != nil {
				_ = lock.Close()
			}
			_ = s.releaseMinecraftResetLocks()
		}
	}()
	var err error
	exclusion, err = acquireInstanceRestoreExclusion()
	if err != nil {
		return operationJournal{}, nil, err
	}
	lock, err = acquirePluginMaintenanceLock()
	if err != nil {
		return operationJournal{}, nil, err
	}
	if err := instanceRuntimes.requireNoInstanceRestore(); err != nil {
		return operationJournal{}, nil, err
	}
	now := s.now().UTC().Format(time.RFC3339Nano)
	report := &pluginBatchReport{Server: review.server, Items: make([]pluginBatchItem, len(review.items)),
		Outcome: "running", OriginalRuntime: "unknown", FinalRuntime: "unknown"}
	for i, item := range review.items {
		report.Items[i] = pluginBatchItem{pluginBatchSelection: item.pluginBatchSelection, Name: item.Name, VersionNumber: item.VersionNumber, Outcome: "not_attempted"}
	}
	report.pluginBatchCounts = countPluginBatchItems(report)
	j := operationJournal{SchemaVersion: operationSchemaVersion, OperationID: id, OperationType: operationTypePluginBatchInstall,
		InstanceID: review.server.InstanceID, PlanFingerprint: review.fingerprint, State: operationRunning, Stage: "batch",
		Status: "Sequential plugin or mod installation started.", StartedAt: now, UpdatedAt: now,
		Rollback: operationRollback{State: "not_started"}, Batch: report}
	if err := s.persist(j); err != nil {
		return operationJournal{}, nil, err
	}
	delete(s.pluginBatchReviews, id)
	s.operations[id], s.currentMinecraftResetID = j, id
	s.pluginBatchWorker, s.pluginBatchExclusion = id, exclusion
	s.appendOperationJournalDiagnosticBestEffort(j)
	return j, lock, nil
}

func (s *operationStore) ownsPluginBatch(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentMinecraftResetID == id && s.pluginBatchWorker == id && s.pluginBatchExclusion != nil &&
		s.setupLockHeld && s.restoreLockHeld && s.dataMigrationLockHeld && s.migrationLockHeld
}

func (s *operationStore) pluginBatchWorkerDone(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pluginBatchWorker == id {
		s.pluginBatchWorker = ""
	}
}

func (s *operationStore) savePluginBatchProgress(id string, report *pluginBatchReport) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.currentMinecraftResetID != id || s.pluginBatchWorker != id {
		return errInstanceBusy
	}
	return s.persistPluginBatchLocked(s.operations[id], report)
}

func (s *operationStore) persistPluginBatchLocked(j operationJournal, report *pluginBatchReport) error {
	j.Batch = clonePluginBatchReport(report)
	j.Batch.pluginBatchCounts = countPluginBatchItems(j.Batch)
	j.UpdatedAt = s.now().UTC().Format(time.RFC3339Nano)
	if err := s.persist(j); err != nil {
		return err
	}
	s.operations[j.OperationID] = j
	return nil
}

func (s *operationStore) beginPluginBatchChild(id string, report *pluginBatchReport, index int, plan pluginInstallPlan) (operationJournal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	parent := s.operations[id]
	if s.currentMinecraftResetID != id || s.pluginBatchWorker != id || parent.State != operationRunning ||
		parent.Batch.CurrentItem != index+1 || parent.Batch.Items[index].OperationID != "" {
		return operationJournal{}, errInstanceBusy
	}
	item := report.Items[index]
	if item.OperationID != "" || item.Source != pluginSource(plan.Source) || item.ProjectID != plan.ProjectID ||
		item.VersionID != plan.VersionID || plan.Server != parent.Batch.Server {
		return operationJournal{}, errInstanceRecovery
	}
	for _, previous := range parent.Batch.Items {
		if child, ok := s.operations[previous.OperationID]; ok && operationIsCurrent(child.State) {
			return operationJournal{}, errInstanceBusy
		}
	}
	childID, err := newOperationID()
	if err != nil {
		return operationJournal{}, err
	}
	item.OperationID = childID
	report.Items[index] = item
	// A child can never execute before both its parent reference and its own
	// queued journal are durable. A reference without a child is safe to close.
	if err := s.persistPluginBatchLocked(parent, report); err != nil {
		return operationJournal{}, err
	}
	now := s.now().UTC().Format(time.RFC3339Nano)
	child := operationJournal{SchemaVersion: operationSchemaVersion, OperationID: childID, OperationType: operationTypePluginInstall,
		InstanceID: parent.InstanceID, BatchParent: id, PlanFingerprint: plan.Fingerprint, State: operationQueued,
		Stage: "queued", Status: "Plugin installation queued.", StartedAt: now, UpdatedAt: now,
		Rollback: operationRollback{State: "not_started"}}
	if err := s.persist(child); err != nil {
		return operationJournal{}, err
	}
	s.operations[childID] = child
	s.appendOperationJournalDiagnosticBestEffort(child)
	return child, nil
}

func (s *operationStore) recordPluginBatchChildFailure(id string, err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	child := s.operations[id]
	if child.BatchParent == "" || !operationIsCurrent(child.State) {
		return errInstanceRecovery
	}
	reason := pluginBatchReason(s, err)
	if reason == "" {
		reason = "Plugin installation failed"
	}
	child.BatchFailure = &pluginBatchFailure{Stage: child.Stage, Reason: reason}
	if err := s.persist(child); err != nil {
		return err
	}
	s.operations[id] = child
	return nil
}

func applyPluginBatchChildResult(item *pluginBatchItem, child operationJournal) {
	if child.State != operationResolved || item.Stage == "" {
		item.Stage = child.Stage
	}
	if item.Stage == "" {
		item.Stage = "interrupted"
	}
	if child.BatchFailure != nil {
		item.Stage, item.Reason = child.BatchFailure.Stage, child.BatchFailure.Reason
	}
	switch child.State {
	case operationSucceeded:
		item.Outcome = "installed"
	case operationRolledBack:
		item.Outcome = "failed"
		rollback := child.Rollback
		item.Rollback = &rollback
		if child.InterruptedAt != "" && child.BatchFailure == nil {
			item.Stage, item.Reason, item.Outcome = "interrupted", "Agent restarted before installation validation began", "not_attempted"
		}
	case operationResolved:
		item.Outcome = "failed"
		if child.BatchResolution != nil {
			item.Recovery = "previous_state_verified"
			item.Rollback = &operationRollback{State: "succeeded", Result: "previous_state_verified"}
			if child.BatchResolution.Installed {
				item.Outcome, item.Recovery = "installed", "installation_verified"
				item.Rollback = nil
			}
		}
	default:
		item.Outcome, item.Recovery = "failed", "needs_attention"
		item.Rollback = &operationRollback{State: "unverified", Result: "needs_attention"}
		if item.Reason == "" {
			item.Reason = "Installation or rollback could not be verified"
		}
	}
	if child.InterruptedAt != "" && item.Reason == "" && item.Outcome == "failed" {
		item.Reason = "Agent restarted during installation"
	}
}

func (s *operationStore) finishPluginBatch(id string, report *pluginBatchReport) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.currentMinecraftResetID != id || s.pluginBatchWorker != id {
		return
	}
	if err := s.finishPluginBatchLocked(s.operations[id], report); err != nil {
		log.Printf("Plugin batch %s: final report could not be saved. Maintenance remains reserved.", id)
	}
}

func (s *operationStore) finishPluginBatchLocked(parent operationJournal, report *pluginBatchReport) error {
	parent.State, parent.Stage, parent.Status = operationResolved, "complete", "Plugin batch processing ended."
	if report.Outcome == "completed_successfully" {
		parent.State, parent.Status = operationSucceeded, "Plugin batch completed successfully."
	}
	if report.CompletedAt == "" {
		report.CompletedAt = s.now().UTC().Format(time.RFC3339Nano)
	}
	parent.FinishedAt = report.CompletedAt
	for _, item := range report.Items {
		child, ok := s.operations[item.OperationID]
		if !ok {
			continue
		}
		// Also covers a restart after child resolution but before parent finalization.
		if child.State == operationResolved && child.BatchResolution != nil &&
			(report.Outcome == "running" || report.Outcome == "halted" && report.Reason == pluginBatchRecoveryRequired) {
			report.Outcome, report.Reason = "halted", "Recovery verified. Remaining projects were not attempted."
		}
		if operationIsCurrent(child.State) {
			parent.State, parent.Stage, parent.Status = operationNeedsAttention, "child_recovery", "The batch stopped. Use the current plugin installation recovery actions."
			parent.FinishedAt = ""
		}
	}
	if err := s.persistPluginBatchLocked(parent, report); err != nil {
		// Keep the exact final report until it can be reconciled with the
		// durable child journals and published under the same reservation.
		s.pluginBatchPendingFinal = clonePluginBatchReport(report)
		return err
	}
	s.pluginBatchPendingFinal = nil
	s.appendOperationJournalDiagnosticBestEffort(s.operations[parent.OperationID])
	if !operationIsCurrent(parent.State) {
		s.currentMinecraftResetID = ""
		if s.pluginBatchExclusion != nil {
			exclusion := s.pluginBatchExclusion
			s.pluginBatchExclusion = nil
			return errors.Join(exclusion.Close(), s.releaseMinecraftResetLocks())
		}
		return s.releaseMinecraftResetLocks()
	}
	return nil
}

// Called after a child recovery has durably verified the transaction and
// runtime. Closing the batch never schedules additional projects.
func (s *operationStore) completePluginBatchRecoveryLocked(child operationJournal) {
	parent := s.operations[child.BatchParent]
	if s.currentMinecraftResetID != parent.OperationID || parent.Batch == nil || child.BatchResolution == nil {
		return
	}
	report := clonePluginBatchReport(parent.Batch)
	if s.pluginBatchPendingFinal != nil {
		report = clonePluginBatchReport(s.pluginBatchPendingFinal)
	}
	for i := range report.Items {
		if report.Items[i].OperationID == child.OperationID {
			applyPluginBatchChildResult(&report.Items[i], child)
		}
	}
	report.CurrentItem, report.FinalRuntime = 0, child.BatchResolution.Runtime
	if err := s.finishPluginBatchLocked(parent, report); err != nil {
		log.Printf("Plugin batch %s: recovery report could not be saved. Maintenance remains reserved.", parent.OperationID)
	}
}

func (s *operationStore) reconcilePluginBatch() error {
	for _, child := range s.operations {
		if child.BatchParent == "" {
			continue
		}
		parent := s.operations[child.BatchParent]
		if parent.Batch == nil || child.InstanceID != parent.InstanceID || !slices.ContainsFunc(parent.Batch.Items, func(item pluginBatchItem) bool {
			return item.OperationID == child.OperationID
		}) || (operationIsCurrent(child.State) && parent.OperationID != s.currentMinecraftResetID) {
			return errInstanceRecovery
		}
	}
	parent := s.operations[s.currentMinecraftResetID]
	if parent.OperationType != operationTypePluginBatchInstall {
		return nil
	}
	return s.reconcilePluginBatchParentLocked(parent, clonePluginBatchReport(parent.Batch))
}

func (s *operationStore) reconcilePluginBatchParentLocked(parent operationJournal, report *pluginBatchReport) error {
	if report.Outcome == "running" {
		report.Outcome, report.Reason = "interrupted", "Management Agent restarted. Remaining projects were not started."
		parent.InterruptedAt = s.now().UTC().Format(time.RFC3339Nano)
		report.FinalRuntime = "unknown"
	}
	activeChildren := 0
	for i := range report.Items {
		item := &report.Items[i]
		child, exists := s.operations[item.OperationID]
		if !exists {
			if item.Outcome == "in_progress" {
				item.Outcome, item.Stage, item.Reason = "failed", "interrupted", "The current item was interrupted before installation began"
			}
			continue
		}
		if child.BatchParent != parent.OperationID || child.InstanceID != parent.InstanceID {
			return errInstanceRecovery
		}
		if operationIsCurrent(child.State) {
			activeChildren++
			if activeChildren > 1 {
				return errInstanceRecovery
			}
			if child.State != operationNeedsAttention {
				now := s.now().UTC().Format(time.RFC3339Nano)
				child.State, child.Stage = operationNeedsAttention, "interrupted"
				child.Status = "Plugin installation was interrupted. Recovery evidence was preserved."
				child.UpdatedAt, child.InterruptedAt = now, now
				if err := s.persist(child); err != nil {
					return err
				}
				s.operations[child.OperationID] = child
				s.appendOperationJournalDiagnosticBestEffort(child)
			}
		}
		if item.Outcome == "in_progress" || item.Stage == "journal" || operationIsCurrent(child.State) || child.BatchResolution != nil {
			applyPluginBatchChildResult(item, child)
		}
		if child.BatchResolution != nil {
			report.FinalRuntime = child.BatchResolution.Runtime
		}
	}
	report.CurrentItem = 0
	return s.finishPluginBatchLocked(parent, report)
}

func (s *operationStore) resolvePluginInstallRecovery(id, status string, installed, active bool) (operationJournal, error) {
	if !validOperationStatus(status) {
		return operationJournal{}, errInstanceRecovery
	}
	runtime := "stopped"
	if active {
		runtime = "running"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.transitionLocked(id, operationResolved, "resolved", status, pluginBatchResolution{Installed: installed, Runtime: runtime})
}
