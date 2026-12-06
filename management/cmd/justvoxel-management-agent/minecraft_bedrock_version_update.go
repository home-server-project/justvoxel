package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const bedrockVersionStatusHelper = "/usr/libexec/justvoxel/mjust/admin-version-status-json"

var bedrockUpdateVersionPattern = regexp.MustCompile(`^[0-9]{1,8}\.[0-9]{1,8}\.[0-9]{1,8}(\.[0-9]{1,8})?$`)

type bedrockReleaseEvidence struct {
	URL      string `json:"url"`
	Identity string `json:"identity"`
}

type bedrockVersionPublicationKey struct{}

func compareBedrockVersions(left, right string) int {
	a, b := strings.Split(left, "."), strings.Split(right, ".")
	component := func(parts []string, index int) uint64 {
		if index >= len(parts) {
			return 0
		}
		n, _ := strconv.ParseUint(parts[index], 10, 64)
		return n
	}
	for i := 0; i < 4; i++ {
		x, y := component(a, i), component(b, i)
		if x < y {
			return -1
		}
		if x > y {
			return 1
		}
	}
	return 0
}

func preferredBedrockVersionPolicy(record instanceRuntimeRecord) string {
	if record.PreferredVersionPolicy != "" {
		return record.PreferredVersionPolicy
	}
	return "pinned"
}

func validBedrockVersionUpdateChoice(policy, version string) bool {
	switch policy {
	case "pinned":
		return bedrockUpdateVersionPattern.MatchString(version)
	case "recommended", "latest":
		return version == ""
	}
	return false
}

func bedrockUnavailableVersionStatus(record instanceRuntimeRecord) adminVersionStatus {
	c := record.Runtime
	return adminVersionStatus{
		ServerType: "bedrock", ConfiguredServerType: "bedrock", ServerSoftware: "Bedrock",
		InstanceID: c.ID, PreferredVersionPolicy: record.PreferredVersionPolicy,
		ConfiguredVersion: c.Version, Policy: preferredBedrockVersionPolicy(record),
		ImageTag: c.ImageTag, ConfiguredImageTag: c.ImageTag,
		StackState: "unavailable", MinecraftState: "unavailable",
		GeyserState: "not_applicable", FloodgateState: "not_applicable", ViaVersionState: "not_applicable",
	}
}

func (b *instanceRuntimeBackend) bedrockVersionPlan(ctx context.Context, record instanceRuntimeRecord, policy, version string) (adminVersionStatus, error) {
	plan := bedrockUnavailableVersionStatus(record)
	c := record.Runtime
	if policy == "" && version == "" {
		policy = preferredBedrockVersionPolicy(record)
		if policy == "pinned" {
			version = c.Version
		}
	}
	plan.Policy = policy
	if !validBedrockVersionUpdateChoice(policy, version) || !bedrockUpdateVersionPattern.MatchString(c.Version) {
		return plan, nil
	}
	dir, _, _ := b.paths(c.ID)
	path := filepath.Join(dir, "config.json")
	before, err := b.readPrivate(path)
	if err != nil {
		return plan, err
	}
	if current, err := b.readRecord(c.ID); err != nil || !sameBedrockVersionRecord(current, record) {
		return plan, errInstanceRecovery
	}
	if err = b.verifyLive(record); err != nil {
		return plan, err
	}
	output, err := runAdminVersionStatus(context.WithValue(ctx, instanceVersionKey{}, c.ID), policy, version, "", "")
	var publisher adminVersionStatus
	if err != nil || json.Unmarshal(output, &publisher) != nil || publisher.ServerType != "bedrock" || publisher.ConfiguredVersion != c.Version || publisher.Policy != policy {
		return plan, errInstanceRecovery
	}
	after, err := b.readPrivate(path)
	if err != nil || !bytes.Equal(before, after) {
		return plan, errInstanceRecovery
	}
	plan.Available, plan.Recommended, plan.AvailableChannel = publisher.Available, publisher.Recommended, publisher.AvailableChannel
	plan.Installed = publisher.Installed
	state, err := b.observe(ctx, c.ID)
	if err != nil || (state.State != "running" && state.State != "stopped") {
		return plan, nil
	}
	// A stopped instance's committed pin is authoritative. Retained startup logs
	// may belong to a failed candidate whose data has already been rolled back.
	if state.State == "running" {
		running, err := b.runningBedrockVersion(ctx, c.ID)
		if err != nil || compareBedrockVersions(running, c.Version) != 0 {
			return plan, nil
		}
		plan.Installed = running
	} else if !bedrockUpdateVersionPattern.MatchString(plan.Installed) || compareBedrockVersions(plan.Installed, c.Version) != 0 {
		plan.Installed = ""
	}

	target, release := publisher.SelectedCandidate, publisher.BedrockRelease
	if !bedrockUpdateVersionPattern.MatchString(target) || release == nil || release.Identity == "" ||
		release.URL != officialBedrockArtifactURL(target) ||
		(policy == "pinned" && target != version) || (policy != "pinned" && target != plan.Available) ||
		compareBedrockVersions(target, c.Version) < 0 {
		return plan, nil
	}

	plan.ServerSupported = true
	plan.SelectedCandidate, plan.CandidateChannel = target, "RELEASE"
	plan.RuntimeUpdateRequired = target != c.Version
	plan.UpdateAvailable = plan.RuntimeUpdateRequired || policy != preferredBedrockVersionPolicy(record)
	if plan.Installed != "" {
		plan.MinecraftState, plan.StackState = "up_to_date", "up_to_date"
	}
	if plan.RuntimeUpdateRequired {
		plan.MinecraftState = "updates_available"
	}
	if plan.UpdateAvailable {
		plan.StackState = "updates_available"
	}
	evidence, err := json.Marshal(struct {
		ID, Configuration, Policy, Version string
		Release                            bedrockReleaseEvidence
	}{c.ID, instanceHash(before), policy, target, *release})
	if err != nil {
		return plan, err
	}
	plan.PlanFingerprint = "sha256:" + instanceHash(evidence)
	return plan, nil
}

func (b *instanceRuntimeBackend) runningBedrockVersion(ctx context.Context, id string) (string, error) {
	raw, err := b.command(ctx, bedrockVersionStatusHelper, "--instance", id, "--bedrock-running-version")
	version := strings.TrimSpace(string(raw))
	if err != nil || !bedrockUpdateVersionPattern.MatchString(version) {
		return "", instanceRuntimeFailure("Native Bedrock version information is unavailable")
	}
	return version, nil
}

func replaceBedrockVersion(environment []byte, previous, target minecraftInstanceRuntimeConfig) ([]byte, error) {
	oldDownload := bedrockDownloadEnvironment(previous)
	var found bool
	if oldDownload != "" {
		environment, found = bytes.CutSuffix(environment, []byte(oldDownload))
		if !found {
			return nil, errInstanceRecovery
		}
	}
	lines := strings.Split(string(environment), "\n")
	found = false
	for i, line := range lines {
		key, _, _ := strings.Cut(line, "=")
		switch strings.TrimSpace(key) {
		case "DIRECT_DOWNLOAD_URL":
			return nil, errInstanceRecovery
		case "VERSION":
			if found || line != "VERSION="+previous.Version {
				return nil, errInstanceRecovery
			}
			lines[i], found = "VERSION="+target.Version, true
		}
	}
	if !found {
		return nil, errInstanceRecovery
	}
	return []byte(strings.Join(lines, "\n") + bedrockDownloadEnvironment(target)), nil
}

func bedrockVersionRecordHash(record instanceRuntimeRecord) string {
	raw, _ := json.Marshal(record)
	return instanceHash(append(raw, '\n'))
}

func sameBedrockVersionRecord(a, b instanceRuntimeRecord) bool {
	return bedrockVersionRecordHash(a) == bedrockVersionRecordHash(b)
}

type bedrockVersionUpdateRecovery struct {
	OperationID             string                `json:"operation_id"`
	PlanFingerprint         string                `json:"plan_fingerprint"`
	Previous                instanceRuntimeRecord `json:"previous"`
	Target                  instanceRuntimeRecord `json:"target"`
	ImageID                 string                `json:"image_id"`
	WasRunning              bool                  `json:"was_running"`
	LegacyEnvironmentSHA256 string                `json:"legacy_environment_sha256,omitempty"`
}

func (b *instanceRuntimeBackend) bedrockVersionRecoveryPath(journal operationJournal) string {
	return filepath.Join(b.staging, "bedrock-version-"+journal.InstanceID+"-"+journal.OperationID+".json")
}

func (b *instanceRuntimeBackend) bedrockVersionImageID(ctx context.Context, c minecraftInstanceRuntimeConfig) (string, error) {
	raw, err := b.command(ctx, "podman", "image", "inspect", instanceRuntimeImage(c), "--format", "{{.Id}}")
	id := strings.TrimSpace(string(raw))
	if err != nil || (!operationFingerprintPattern.MatchString(id) && !instanceSHA256Pattern.MatchString(id)) {
		return "", errInstanceRecovery
	}
	return id, nil
}

func (b *instanceRuntimeBackend) verifyRunningBedrockVersion(ctx context.Context, c minecraftInstanceRuntimeConfig) error {
	if err := b.waitNativeBedrockReady(ctx, c.ID); err != nil {
		return err
	}
	version, err := b.runningBedrockVersion(ctx, c.ID)
	if err != nil || compareBedrockVersions(version, c.Version) != 0 {
		return instanceRuntimeFailure("Running Minecraft does not match the selected version.")
	}
	return nil
}

func (b *instanceRuntimeBackend) verifyRunningBedrockUpdate(ctx context.Context, c minecraftInstanceRuntimeConfig, imageID string) error {
	if err := b.verifyRunningBedrockVersion(ctx, c); err != nil {
		return err
	}
	raw, err := b.command(ctx, "podman", "inspect", "--type", "container", "--format", "{{.Image}}", "minecraft-"+c.ID)
	if err != nil || strings.TrimPrefix(strings.TrimSpace(string(raw)), "sha256:") != strings.TrimPrefix(imageID, "sha256:") {
		return errInstanceRecovery
	}
	return nil
}

func (b *instanceRuntimeBackend) startBedrockVersionUpdate(ctx context.Context, c minecraftInstanceRuntimeConfig, imageID, transaction string) error {
	currentImage, err := b.bedrockVersionImageID(ctx, c)
	if err != nil || currentImage != imageID {
		return errInstanceRecovery
	}
	start := func() error {
		if transaction != "" {
			revoke, err := b.allowInstanceRestoreStart(c.ID, transaction)
			if err != nil {
				return err
			}
			_, err = b.command(ctx, "systemctl", "start", "--", "minecraft-"+c.ID+".service")
			return errors.Join(err, revoke())
		}
		_, err := b.command(ctx, "systemctl", "start", "--", "minecraft-"+c.ID+".service")
		return err
	}
	if err = start(); err != nil {
		return err
	}
	return b.verifyRunningBedrockUpdate(ctx, c, imageID)
}

func (b *instanceRuntimeBackend) publishBedrockVersion(ctx context.Context, previous, target instanceRuntimeRecord) error {
	snapshot, _, _, err := b.snapshot(ctx)
	if err != nil {
		return err
	}
	records, err := b.records()
	if err != nil {
		return err
	}
	target.EnvironmentSHA256 = previous.EnvironmentSHA256 // The activation computes the new hash.
	ctx = context.WithValue(ctx, bedrockVersionPublicationKey{}, true)
	return b.applyVersion(ctx, previous, instanceReplaceRecord(records, target), snapshot, true)
}

func (b *instanceRuntimeBackend) bedrockVersionUpdate(ctx context.Context, journal operationJournal, request minecraftStackUpdateRequest) error {
	exclusion, err := acquireInstanceRestoreExclusion()
	if err != nil {
		return err
	}
	defer exclusion.Close()
	lock, err := acquirePluginRuntimeLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = b.requireNoInstanceRestore(); err != nil {
		return err
	}
	id := journal.InstanceID
	previous, err := b.readRecord(id)
	if err != nil {
		return err
	}
	plan, err := b.bedrockVersionPlan(ctx, previous, request.Policy, request.Version)
	if err != nil || !plan.UpdateAvailable || plan.PlanFingerprint != journal.PlanFingerprint {
		return &minecraftStackMaintenanceError{message: "Server update information changed. Review updates again before applying."}
	}
	if !plan.RuntimeUpdateRequired {
		return b.publishVersionPreference(previous, plan.Policy, previous.Runtime.Version, "pinned", "stable")
	}
	c := previous.Runtime
	imageID, err := b.bedrockVersionImageID(ctx, c)
	if err != nil {
		return err
	}
	env, _, err := b.readCommittedRuntimeFiles(previous)
	if err != nil {
		return err
	}
	env, repair, err := migrateLegacyBedrockBooleans(env)
	if err != nil {
		return err
	}
	repaired := previous
	repaired.EnvironmentSHA256 = instanceHash(env)
	target := repaired
	target.Runtime.Version, target.PreferredVersionPolicy = plan.SelectedCandidate, plan.Policy
	target.Runtime.BedrockOfficialDownload = true
	env, err = replaceBedrockVersion(env, c, target.Runtime)
	if err != nil {
		return err
	}
	target.EnvironmentSHA256 = instanceHash(env)

	if _, err = b.backupStorage(ctx, "preflight", id); err != nil {
		return err
	}
	state, err := b.observe(ctx, id)
	if err != nil || (state.State != "running" && state.State != "stopped") {
		return errInstanceBusy
	}
	evidence := bedrockVersionUpdateRecovery{
		OperationID: journal.OperationID, PlanFingerprint: journal.PlanFingerprint,
		Previous: repaired, Target: target, ImageID: imageID, WasRunning: state.State == "running",
	}
	if repair {
		evidence.LegacyEnvironmentSHA256 = previous.EnvironmentSHA256
	}
	// Persist the original lifecycle intent before the graceful stop can begin.
	preserveIntent := func() error {
		return b.writeJSON(b.bedrockVersionRecoveryPath(journal), evidence, true)
	}
	if evidence.WasRunning {
		if err = b.verifyRunningBedrockUpdate(ctx, c, imageID); err != nil {
			return err
		}
		err = b.actionWithObservedRecordWarnings(ctx, previous, state, "stop", request.ConfirmPlayers, preserveIntent)
	} else {
		err = preserveIntent()
	}
	if err != nil {
		var confirmation *instancePlayersConfirmation
		if errors.As(err, &confirmation) {
			return &minecraftStackMaintenanceError{message: "Update cancelled because player interruption was not confirmed. Minecraft was left untouched."}
		}
		return err
	}
	if repair {
		if err = b.repairCommittedBedrockBooleans(ctx, previous); err != nil {
			return err
		}
		previous, err = b.readRecord(id)
		if err != nil || !sameBedrockVersionRecord(previous, repaired) {
			return errInstanceRecovery
		}
	}

	backup, err := b.backupStorage(ctx, "create-version-update", id)
	var metadata instanceBackupMetadata
	if err != nil || instanceDecode(backup, &metadata) != nil || metadata.ID != id ||
		metadata.Software != "bedrock" || metadata.Version != c.Version || !validInstanceRestoreArchive(metadata.Archive) {
		return errInstanceRecovery
	}
	raw, err := b.restoreStorage(ctx, "plan-version-update", id, metadata.Archive, "", evidence.WasRunning)
	var inspection instanceRestoreInspection
	if err != nil || instanceDecode(raw, &inspection) != nil || inspection.Metadata != metadata ||
		inspection.Integrity != "verified" || !instanceSHA256Pattern.MatchString(inspection.Fingerprint) {
		return errInstanceRecovery
	}
	step := func(action string, binding ...string) error {
		_, err := b.restoreStorage(ctx, action, id, metadata.Archive, inspection.Fingerprint, evidence.WasRunning, binding...)
		return err
	}
	// Use the restore engine to try the new executable on the verified copy. Its
	// atomic exchange keeps the exact prior directory out of reach of the update.
	binding := journal.OperationID + ":" + bedrockVersionRecordHash(target) + ":" + bedrockVersionRecordHash(previous)
	if err = step("prepare-version-update", binding); err != nil {
		return err
	}
	for _, action := range []string{"shutdown", "activate"} {
		if err = step(action); err != nil {
			return err
		}
	}
	if err = b.publishBedrockVersion(ctx, previous, target); err != nil {
		return err
	}
	if err = step("verifying"); err != nil {
		return err
	}
	restore, err := b.restoreJournal(id)
	if err != nil || restore.UpdateOperation != journal.OperationID {
		return errInstanceRecovery
	}
	if err = b.startBedrockVersionUpdate(ctx, target.Runtime, imageID, restore.Transaction); err != nil {
		return err
	}
	if !evidence.WasRunning {
		if err = b.actionWithWarnings(ctx, id, "stop", true); err != nil {
			return err
		}
	}
	if err = step("completed"); err != nil {
		return err
	}
	b.retireBedrockVersionStaging(ctx, restore)
	return nil
}

func (b *instanceRuntimeBackend) retireBedrockVersionStaging(ctx context.Context, restore instanceRestoreJournal) {
	if _, err := b.restoreStorage(ctx, "retire-version-update", restore.ID, restore.Archive, restore.Fingerprint, restore.OriginallyRunning); err != nil {
		log.Print("Verified Bedrock version update staging could not be retired")
	}
}

func (b *instanceRuntimeBackend) recoverBedrockVersionUpdate(ctx context.Context, journal operationJournal) error {
	exclusion, err := acquireInstanceRestoreExclusion()
	if err != nil {
		return err
	}
	defer exclusion.Close()
	lock, err := acquirePluginRuntimeLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	id := journal.InstanceID
	record, err := b.readRecord(id)
	if err != nil || record.Runtime.Software != "bedrock" {
		return errInstanceRecovery
	}
	raw, err := b.readPrivate(b.bedrockVersionRecoveryPath(journal))
	var evidence bedrockVersionUpdateRecovery
	if err == nil && instanceDecode(raw, &evidence) != nil {
		return errInstanceRecovery
	}
	restore, restoreErr := b.restoreJournal(id)
	if restoreErr != nil && !errors.Is(restoreErr, os.ErrNotExist) {
		return restoreErr
	}
	if errors.Is(err, os.ErrNotExist) {
		if restore.UpdateOperation == journal.OperationID || (restoreErr == nil && !restoreTerminal(restore.Stage)) {
			return errInstanceRecovery
		}
		// A stale review, player refusal before shutdown, or preference-only
		// operation had no permission to change the runtime or its world.
		return b.verifyLive(record)
	}
	if err != nil || evidence.OperationID != journal.OperationID || evidence.PlanFingerprint != journal.PlanFingerprint ||
		evidence.Previous.Runtime.ID != id || !nativeBedrockValid(evidence.Previous.Runtime) ||
		!nativeBedrockValid(evidence.Target.Runtime) || !validPreferredVersionPolicy("bedrock", evidence.Target.PreferredVersionPolicy) {
		return errInstanceRecovery
	}
	expected := evidence.Previous
	expected.Runtime.Version = evidence.Target.Runtime.Version
	expected.Runtime.BedrockOfficialDownload = true
	expected.PreferredVersionPolicy = evidence.Target.PreferredVersionPolicy
	expected.EnvironmentSHA256 = evidence.Target.EnvironmentSHA256
	if !sameBedrockVersionRecord(expected, evidence.Target) {
		return errInstanceRecovery
	}
	if hash := evidence.LegacyEnvironmentSHA256; hash != "" &&
		(!instanceSHA256Pattern.MatchString(hash) || hash == evidence.Previous.EnvironmentSHA256) {
		return errInstanceRecovery
	}
	if restore.UpdateOperation != journal.OperationID {
		if restoreErr == nil && !restoreTerminal(restore.Stage) {
			return errInstanceRecovery
		}
		return b.recoverBedrockBeforeVersionRestore(ctx, record, evidence)
	}
	if restore.UpdateTargetConfig != bedrockVersionRecordHash(evidence.Target) ||
		restore.UpdateOriginalConfig != bedrockVersionRecordHash(evidence.Previous) || restore.OriginallyRunning != evidence.WasRunning {
		return errInstanceRecovery
	}
	if restore.Stage == "completed" {
		// The target passed both checks before the durable restore commit. A crash
		// between that commit and journal publication never replays the update.
		if err := b.verifyBedrockRecoveryIntent(ctx, evidence.Target, evidence, ""); err != nil {
			return err
		}
		b.retireBedrockVersionStaging(ctx, restore)
		return nil
	}
	if restore.Stage == "rolled_back" {
		if err := b.verifyBedrockRecoveryIntent(ctx, evidence.Previous, evidence, ""); err != nil {
			return err
		}
		b.retireBedrockVersionStaging(ctx, restore)
		return nil
	}
	if restore.Stage == "rollback_verification" {
		return b.finishBedrockVersionRollback(ctx, restore, evidence)
	}
	state, err := b.observeRaw(ctx, id)
	if err != nil {
		return err
	}
	switch state.State {
	case "running", "starting", "restart_pending":
		// The candidate may have failed before its console was ready. Use the
		// ordinary Stop recovery when the unverified candidate owns the service.
		candidate := sameBedrockVersionRecord(record, evidence.Target)
		err = b.stopInstance(ctx, id, instanceStopOptions{warnings: true, allowUnknown: candidate})
	case "stopping":
		err = b.waitForInstanceStop(ctx, id, true, true)
	}
	if err != nil {
		return err
	}
	state, err = b.observeRaw(ctx, id)
	if err != nil {
		return err
	}
	if state.State == "failed" && (state.resettableFailure || state.inactiveFailure) {
		_, err = b.command(ctx, "systemctl", "reset-failed", "--", "minecraft-"+id+".service")
		if err == nil {
			state, err = b.observeRaw(ctx, id)
		}
	}
	if err != nil || state.State != "stopped" {
		return errInstanceBusy
	}
	if pending, err := b.pending(id); err != nil {
		return err
	} else if pending {
		dir, _, _ := b.paths(id)
		raw, err := b.readPrivate(filepath.Join(dir, "pending.json"))
		var publication instanceActivationEvidence
		if err != nil || instanceDecode(raw, &publication) != nil || publication.LiveDefinition || len(publication.Changes) != 0 {
			return errInstanceRecovery
		}
		forward := sameBedrockVersionRecord(publication.Previous, evidence.Previous) && sameBedrockVersionRecord(publication.Target, evidence.Target)
		backward := sameBedrockVersionRecord(publication.Previous, evidence.Target) && sameBedrockVersionRecord(publication.Target, evidence.Previous)
		if !forward && !backward {
			return errInstanceRecovery
		}
		if err = b.recover(ctx, id); err != nil {
			return err
		}
	}
	record, err = b.readRecord(id)
	if err != nil {
		return err
	}
	if sameBedrockVersionRecord(record, evidence.Target) {
		if err = b.publishBedrockVersion(ctx, record, evidence.Previous); err != nil {
			return err
		}
	} else if !sameBedrockVersionRecord(record, evidence.Previous) {
		return errInstanceRecovery
	}
	step := func(action string) error {
		_, err := b.restoreStorage(ctx, action, id, restore.Archive, restore.Fingerprint, restore.OriginallyRunning)
		return err
	}
	if err = step("rollback"); err != nil {
		return err
	}
	if err = step("rollback-verifying"); err != nil {
		return err
	}
	return b.finishBedrockVersionRollback(ctx, restore, evidence)
}

// Shutdown intent precedes the compatibility repair. Before restore staging
// exists, either verified environment commitment may still be on disk.
func (b *instanceRuntimeBackend) recoverBedrockBeforeVersionRestore(ctx context.Context, record instanceRuntimeRecord, evidence bedrockVersionUpdateRecovery) error {
	if evidence.LegacyEnvironmentSHA256 == "" {
		return b.verifyBedrockRecoveryIntent(ctx, evidence.Previous, evidence, "")
	}
	id := record.Runtime.ID
	legacy := evidence.Previous
	legacy.EnvironmentSHA256 = evidence.LegacyEnvironmentSHA256
	if pending, err := b.pending(id); err != nil {
		return err
	} else if pending {
		dir, _, _ := b.paths(id)
		raw, err := b.readPrivate(filepath.Join(dir, "pending.json"))
		var publication instanceActivationEvidence
		if err != nil || instanceDecode(raw, &publication) != nil || publication.LiveDefinition || len(publication.Changes) != 0 ||
			!sameBedrockVersionRecord(publication.Previous, legacy) || !sameBedrockVersionRecord(publication.Target, evidence.Previous) {
			return errInstanceRecovery
		}
		env, changed, err := migrateLegacyBedrockBooleans(publication.Environment)
		if err != nil || !changed || instanceHash(env) != evidence.Previous.EnvironmentSHA256 {
			return errInstanceRecovery
		}
		if err = b.recover(ctx, id); err != nil {
			return err
		}
		record, err = b.readRecord(id)
		if err != nil {
			return err
		}
	}
	if sameBedrockVersionRecord(record, evidence.Previous) {
		return b.verifyBedrockRecoveryIntent(ctx, record, evidence, "")
	}
	if !sameBedrockVersionRecord(record, legacy) {
		return errInstanceRecovery
	}
	env, _, err := b.readCommittedRuntimeFiles(record)
	if err != nil {
		return err
	}
	env, changed, err := migrateLegacyBedrockBooleans(env)
	if err != nil || !changed || instanceHash(env) != evidence.Previous.EnvironmentSHA256 {
		return errInstanceRecovery
	}
	state, err := b.observeRaw(ctx, id)
	if err != nil {
		return err
	}
	if !evidence.WasRunning || state.State != "stopped" {
		return b.verifyBedrockRecoveryIntent(ctx, legacy, evidence, "")
	}
	if err := b.repairCommittedBedrockBooleans(ctx, legacy); err != nil {
		return err
	}
	return b.verifyBedrockRecoveryIntent(ctx, evidence.Previous, evidence, "")
}

func (b *instanceRuntimeBackend) finishBedrockVersionRollback(ctx context.Context, restore instanceRestoreJournal, evidence bedrockVersionUpdateRecovery) error {
	if err := b.verifyBedrockRecoveryIntent(ctx, evidence.Previous, evidence, restore.Transaction); err != nil {
		return err
	}
	if _, err := b.restoreStorage(ctx, "rolled-back", restore.ID, restore.Archive, restore.Fingerprint, restore.OriginallyRunning); err != nil {
		return err
	}
	b.retireBedrockVersionStaging(ctx, restore)
	return nil
}

func (b *instanceRuntimeBackend) verifyBedrockRecoveryIntent(ctx context.Context, record instanceRuntimeRecord, evidence bedrockVersionUpdateRecovery, transaction string) error {
	id := record.Runtime.ID
	committed, err := b.readRecord(id)
	if err != nil || !sameBedrockVersionRecord(record, committed) || b.verifyLive(committed) != nil {
		return errInstanceRecovery
	}
	state, err := b.observe(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case evidence.WasRunning && state.State == "running":
		return b.verifyRunningBedrockUpdate(ctx, record.Runtime, evidence.ImageID)
	case evidence.WasRunning && state.State == "stopped":
		return b.startBedrockVersionUpdate(ctx, record.Runtime, evidence.ImageID, transaction)
	case !evidence.WasRunning && state.State == "stopped":
		return nil
	default:
		return errInstanceRecovery
	}
}

func (s *server) finishFailedBedrockVersionUpdate(journal operationJournal, cause error) error {
	message := "Server update stopped. Review Minecraft state before continuing."
	var safe *minecraftStackMaintenanceError
	if errors.As(cause, &safe) {
		message = safe.message
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	recoveryErr := instanceRuntimes.recoverBedrockVersionUpdate(ctx, journal)
	if recoveryErr != nil {
		message = "Previous server recovery is incomplete. This update requires attention; verify the current server before continuing."
	}
	_, err := s.operations.transition(journal.OperationID, operationNeedsAttention, "update_failed", message)
	if err == nil && recoveryErr == nil {
		_, err = s.operations.transition(journal.OperationID, operationResolved, "resolved", message)
		if err == nil {
			_ = instanceRuntimes.removePrivate(instanceRuntimes.bedrockVersionRecoveryPath(journal))
		}
	}
	return errors.Join(cause, recoveryErr, err)
}

func (s *server) startBedrockVersionRecovery(journal operationJournal) error {
	if _, err := s.operations.transition(journal.OperationID, operationRollingBack, "version_recovery", "Revalidating the reviewed server stack."); err != nil {
		return err
	}
	backend := instanceRuntimes
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
		defer cancel()
		if err := backend.recoverBedrockVersionUpdate(ctx, journal); err != nil {
			_, _ = s.operations.transition(journal.OperationID, operationNeedsAttention, "update_failed", "Previous server recovery is incomplete. This update requires attention; verify the current server before continuing.")
			return
		}
		if _, err := s.operations.transition(journal.OperationID, operationResolved, "resolved", "Current Minecraft runtime verified and kept. No update was retried."); err == nil {
			_ = backend.removePrivate(backend.bedrockVersionRecoveryPath(journal))
		}
	}()
	return nil
}
