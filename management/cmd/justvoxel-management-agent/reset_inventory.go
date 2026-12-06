package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
)

// Reset diagnostics carry only a fixed category and a validated immutable ID.
// Errors from private records, helpers and commands are never returned to callers.
type resetVerificationError struct {
	category string
	id       string
}

func (e *resetVerificationError) Error() string {
	if e.id == "" {
		return e.category
	}
	return e.category + " (" + e.id + ")"
}
func (e *resetVerificationError) Unwrap() error { return errInstanceRecovery }

const (
	resetActive              = "An appliance operation is active."
	resetBlocked             = "Another appliance operation blocked Minecraft reset."
	resetInventory           = "Minecraft reset inventory could not be verified."
	resetInterrupted         = "Minecraft removal was interrupted."
	resetRevalidating        = "Revalidating Minecraft removal."
	resetLockAcquiring       = "Acquiring the Minecraft runtime maintenance lock."
	resetLockBusy            = "The Minecraft runtime maintenance lock is temporarily busy."
	resetLockUnavailable     = "The Minecraft runtime maintenance lock is unavailable."
	resetUnfinished          = "An appliance transaction is unfinished."
	resetTransaction         = "Historical transaction state could not be verified."
	resetPlanChanged         = "Minecraft removal plan changed; review it again"
	resetConfiguration       = "Reset configuration evidence could not be verified."
	resetPlayersConfirmation = "Players are online; explicit interruption confirmation is required."
	resetPlayers             = "Minecraft player presence could not be verified."
	resetPreservedStorage    = "Preserved Minecraft storage could not be verified."
	resetNetworkPreservation = "Preserved Minecraft Network state could not be verified."
	resetMixedStorage        = "Full Factory Reset requires all managed servers to have the same storage scope."
	resetMetadata            = "Instance metadata could not be verified."
	resetRuntime             = "Minecraft runtime configuration could not be verified."
	resetStorage             = "Minecraft storage ownership could not be verified."
	resetCrossplay           = "Crossplay ownership or recovery could not be verified."
	resetNetwork             = "Minecraft Network staging or recovery could not be verified."
	resetNetworkEnabled      = "Turn off Minecraft Network before resetting."
	resetRetirement          = "Minecraft runtime retirement failed."
	resetFinal               = "Final Minecraft cleanup could not be verified."
)

func resetVerification(category, id string) error {
	if !instanceIDPattern.MatchString(id) && !validOperationID(id) {
		id = ""
	}
	return &resetVerificationError{category, id}
}

// Keep any specific, safe category supplied by an earlier verification step.
func resetFailureCategory(err error, fallback, id string) error {
	if err == nil {
		return nil
	}
	var detail *resetVerificationError
	if errors.As(err, &detail) || errors.Is(err, errInstanceBusy) {
		return err
	}
	return resetVerification(fallback, id)
}

func resetDiagnostic(err error, fallback string) string {
	var detail *resetVerificationError
	if errors.As(err, &detail) {
		return detail.Error()
	}
	if errors.Is(err, errInstanceBusy) || errors.Is(err, errPluginRuntimeLockBusy) || errors.Is(err, errMinecraftResetOperationBusy) ||
		errors.Is(err, errFactoryResetOperationBusy) || errors.Is(err, errSetupLockBusy) ||
		errors.Is(err, errRestoreLockBusy) || errors.Is(err, errDataMigrationLockBusy) || errors.Is(err, errMigrationLockBusy) {
		return resetActive
	}
	return fallback
}

func minecraftResetDiagnostic(err error, fallback string) string {
	var lockError *pluginRuntimeLockError
	var verification *resetVerificationError
	switch {
	case errors.Is(err, errPluginRuntimeLockBusy):
		return resetLockBusy
	case errors.As(err, &lockError):
		return resetLockUnavailable
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return resetInterrupted
	case errors.As(err, &verification) && verification.category == resetActive:
		return resetVerification(resetBlocked, verification.id).Error()
	}
	if message := resetDiagnostic(err, fallback); message != resetActive {
		return message
	}
	return resetBlocked
}

func (s *operationStore) checkResetOperationStates(kind string) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range []string{s.currentSetupID, s.currentRestoreID, s.currentDataMigrationID,
		s.currentMinecraftResetID, s.currentFactoryResetID, s.currentMigrationID} {
		if id == "" {
			continue
		}
		j, ok := s.operations[id]
		if !ok {
			return resetVerification(resetTransaction, id)
		}
		if j.OperationType == kind && j.InstanceID == "" {
			continue
		}
		if j.State == operationNeedsAttention || j.State == operationFailed {
			return resetVerification(resetUnfinished, id)
		}
		return resetVerification(resetActive, id)
	}
	return nil
}

// The runtime staging artifacts are subordinate to authoritative operation
// journals. Historical evidence can outlive its instance, so verification
// deliberately uses private records and never probes historical runtimes.
func (b *instanceRuntimeBackend) checkResetHistory(name string, store *operationStore, matrixMembers map[string]map[string]bool, checked map[string]operationJournal) error {
	if name == "container-images" {
		dir, err := b.privateDirectory(filepath.Join(b.staging, name), false)
		if err != nil {
			return resetVerification(resetTransaction, "")
		}
		defer dir.Close()
		files, err := dir.ReadDir(-1)
		if err != nil {
			return resetVerification(resetTransaction, "")
		}
		for _, f := range files {
			id, ok := strings.CutSuffix(f.Name(), ".json")
			if !ok || !instanceIDPattern.MatchString(id) || !f.Type().IsRegular() {
				return resetVerification(resetTransaction, id)
			}
			if _, err := b.containerHistory(id); err != nil {
				return resetVerification(resetTransaction, id)
			}
		}
		return nil
	}
	stem, ok := strings.CutSuffix(name, ".json")
	if !ok || store == nil {
		return resetVerification(resetTransaction, "")
	}
	lookup := func(id, kind string) (operationJournal, error) {
		j, found := checked[id]
		if !found {
			var err error
			j, err = store.get(id)
			if err != nil || j.OperationID != id || !store.verifyHistoricalResetJournal(j) {
				return j, resetVerification(resetTransaction, id)
			}
			checked[id] = j
		}
		if j.OperationType != kind {
			return j, resetVerification(resetTransaction, id)
		}
		if operationIsCurrent(j.State) {
			return j, resetVerification(resetUnfinished, id)
		}
		return j, nil
	}
	belongs := func(parent operationJournal, id string) bool {
		members := matrixMembers[parent.OperationID]
		if members == nil {
			members = make(map[string]bool, len(parent.MatrixFixtures))
			for _, member := range parent.MatrixFixtures {
				members[member] = true
			}
			matrixMembers[parent.OperationID] = members
		}
		return members[id]
	}
	readSwitch := func(id string) (operationJournal, minecraftSwitchEvidence, error) {
		j, err := lookup(id, operationTypeMinecraftSwitch)
		if err != nil {
			return j, minecraftSwitchEvidence{}, err
		}
		e, err := readSwitchEvidence(j)
		if err != nil || validateInstanceRecordPlacement(*e.SourceRecord) != nil ||
			e.CloneRecord != nil && validateInstanceRecordPlacement(*e.CloneRecord) != nil {
			return j, e, resetVerification(resetTransaction, id)
		}
		switch e.Stage {
		case "validating", "reviewed", "source_copy", "creating_clone", "copying_clone", "verifying_clone", "converting_world", "complete", "recovered":
			if !completedResetSwitch(j, e) {
				return j, e, resetVerification(resetUnfinished, id)
			}
		default:
			return j, e, resetVerification(resetTransaction, id)
		}
		if j.MatrixParent != "" {
			parent, err := lookup(j.MatrixParent, operationTypeSwitchMatrix)
			if err != nil {
				return j, e, err
			}
			if !belongs(parent, j.InstanceID) || e.CloneID != "" && !belongs(parent, e.CloneID) {
				return j, e, resetVerification(resetTransaction, id)
			}
		}
		return j, e, nil
	}

	switch {
	case strings.HasPrefix(stem, "switch-"):
		_, _, err := readSwitch(strings.TrimPrefix(stem, "switch-"))
		return err
	case strings.HasPrefix(stem, "setup-"):
		id := strings.TrimPrefix(stem, "setup-")
		j, err := lookup(id, operationTypeSetup)
		if err != nil {
			return err
		}
		e, err := setupInstanceRead(id, j.PlanFingerprint)
		if err != nil || !j.InstanceSetup || e.Request.SchemaVersion != "v1" {
			return resetVerification(resetTransaction, id)
		}
		switch j.State {
		case operationSucceeded:
			if !e.RolledBack && instanceIDPattern.MatchString(e.Record.Runtime.ID) &&
				(e.Schema == 1 || e.Publication != nil && e.Publication.Stage == "finalized") {
				return nil
			}
		case operationRolledBack:
			if e.RolledBack && (e.Publication == nil || e.Publication.Stage == "rolled_back") {
				return nil
			}
		}
		return resetVerification(resetUnfinished, id)
	case strings.HasPrefix(stem, "matrix-mod-retirement-"):
		id := strings.TrimPrefix(stem, "matrix-mod-retirement-")
		j, e, err := readSwitch(id)
		if err != nil {
			return err
		}
		var receipt struct {
			Child, Clone, Config, Mods string
			Data                       switchMatrixDataIdentity
		}
		raw, err := b.readPrivate(filepath.Join(b.staging, name))
		if err != nil || instanceDecode(raw, &receipt) != nil || j.MatrixParent == "" ||
			j.State != operationResolved || receipt.Child != id || receipt.Clone != e.CloneID ||
			!instanceIDPattern.MatchString(receipt.Clone) || !instanceSHA256Pattern.MatchString(receipt.Config) ||
			!instanceSHA256Pattern.MatchString(receipt.Mods) || receipt.Data.Parent[1] == 0 ||
			!validResetDataIdentity(receipt.Data.Data) {
			return resetVerification(resetTransaction, id)
		}
		return nil
	case strings.HasPrefix(stem, "matrix-"):
		key := strings.TrimPrefix(stem, "matrix-")
		if len(key) < 38 || key[36] != '-' || !instanceIDPattern.MatchString(key[37:]) {
			return resetVerification(resetTransaction, "")
		}
		parent, id := key[:36], key[37:]
		j, err := lookup(parent, operationTypeSwitchMatrix)
		if err != nil {
			return err
		}
		if !belongs(j, id) {
			return resetVerification(resetTransaction, parent)
		}
		f, err := readSwitchMatrixFixture(parent, id)
		if err != nil {
			return resetVerification(resetTransaction, parent)
		}
		if f.Stage != "retired" {
			return resetVerification(resetUnfinished, parent)
		}
		return nil
	default:
		return resetVerification(resetTransaction, "")
	}
}

func (s *operationStore) verifyHistoricalResetJournal(j operationJournal) bool {
	f, err := instanceOpen(filepath.Join(s.operationsDir, j.OperationID+".json"), syscall.O_RDONLY|syscall.O_NONBLOCK)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !privateTraceInfo(st, false) {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil || len(raw) > 1<<20 {
		return false
	}
	var disk operationJournal
	if len(j.MatrixFixtures) == 0 {
		j.MatrixFixtures = nil
	}
	return instanceDecode(raw, &disk) == nil && validateOperationJournal(disk) == nil && reflect.DeepEqual(j, disk)
}

// Explicit recovery of a Convert leaves its original phase in the evidence.
// A Matrix child can also be resolved after successful verification was saved.
func completedResetSwitch(j operationJournal, e minecraftSwitchEvidence) bool {
	if j.State == operationSucceeded {
		// Convert retains the source content change on successful completion.
		return e.Stage == "complete" && !e.WorldChanged && !e.SourceStopped &&
			(e.Action == "convert" || !e.SourceContentChanged)
	}
	if j.State != operationResolved && j.State != operationRolledBack {
		return false
	}
	if e.WorldChanged || e.SourceStopped || e.SourceContentChanged {
		return false
	}
	switch e.Stage {
	case "recovered":
		return e.Action == "clone"
	case "validating":
		return e.CloneID == ""
	case "reviewed", "converting_world", "complete":
		return e.Action == "convert" || j.MatrixParent != "" && e.Stage == "complete"
	}
	return false
}

// Use the same identity representation emitted by the instance storage helper.
func validResetDataIdentity(value string) bool {
	dev, ino, ok := strings.Cut(value, ":")
	return ok && dev != "" && ino != "" && !strings.ContainsFunc(dev+ino, func(r rune) bool { return r < '0' || r > '9' })
}

func resetRuntimeCheck(err error, id string) error {
	category := resetRuntime
	if errors.Is(err, errInstanceBusy) {
		category = resetActive
	}
	return resetVerification(category, id)
}

func (b *instanceRuntimeBackend) resetNetworkState() error {
	if err := networkPending(b); err != nil {
		return resetVerification(resetNetwork, "")
	}
	n, err := networkRead(b)
	if err != nil {
		return resetVerification(resetNetworkPreservation, "")
	}
	if n.Config.Enabled {
		return resetVerification(resetNetworkEnabled, "")
	}
	return nil
}

func (b *instanceRuntimeBackend) checkResetRestore(id string) error {
	restore, err := b.restoreJournal(id)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return resetVerification(resetTransaction, id)
	}
	if !restoreTerminal(restore.Stage) {
		return resetVerification(resetUnfinished, id)
	}
	return nil
}
