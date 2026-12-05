package main

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type reviewedMigrationInstanceKey struct{}

type reviewedMigrationInstance struct {
	id        string
	preflight bool
}

type instanceVersionKey struct{}
type instanceVersionSelectionKey struct{}

var (
	errContainerPublishArguments = instanceRuntimeFailure("Invalid container image publication arguments.")
	errContainerPublishRecovery  = instanceRuntimeFailure("Pending runtime publication could not be recovered.")
	errContainerPublishRuntime   = instanceRuntimeFailure("Committed runtime could not be verified for image publication.")
	errContainerPublishVersion   = instanceRuntimeFailure("Committed Minecraft version selection is invalid for container image publication.")
	errContainerPublishImage     = instanceRuntimeFailure("Selected local image digest could not be verified for publication.")
	errContainerPublishApply     = instanceRuntimeFailure("Selected image could not be published and verified in the committed runtime.")
)

func validatedVersionInstance(w http.ResponseWriter, r *http.Request, live ...bool) (string, bool) {
	id, ok := instanceRequestID(w, r)
	if !ok {
		return "", false
	}
	record, err := instanceRuntimes.readRecord(id)
	if err == nil && (len(live) == 0 || live[0]) {
		err = instanceRuntimes.verifyLive(record)
	}
	if err != nil {
		instanceRuntimeError(w, err, id)
		return "", false
	}
	return id, true
}

// These bounded root-only commands are used by the mature update worker while
// it holds appliance maintenance. They expose no generic shell/container action.
func instanceVersionCommand(ctx context.Context, args []string) error {
	if os.Geteuid() != 0 || len(args) < 2 || !instanceIDPattern.MatchString(args[1]) {
		if len(args) > 0 && args[0] == "instance-container-publish" {
			return errContainerPublishArguments
		}
		return errInstanceID
	}
	b := instanceRuntimes
	id := args[1]
	if args[0] == "instance-container-publish" {
		if len(args) != 3 || (args[2] != "" && !operationFingerprintPattern.MatchString(args[2])) {
			return errContainerPublishArguments
		}
		return b.publishContainerImage(ctx, id, args[2])
	}
	previous, err := b.readRecord(id)
	if err != nil {
		return err
	}
	if err = b.verifyLive(previous); err != nil {
		return err
	}
	switch args[0] {
	case "instance-switch-content-verify":
		if len(args) != 5 || !validSetupServerType(args[2]) || !instanceRuntimeVersionPattern.MatchString(args[3]) || args[3] == "LATEST" {
			return errInstanceID
		}
		return verifySwitchContent(ctx, id, args[2], args[3], args[4])
	case "instance-version-backup":
		if len(args) != 2 {
			return errInstanceID
		}
		return instanceMaintenanceColdBackup(ctx, id)
	case "instance-version-publish", "instance-version-migration-preflight":
		migration := len(args) == 9 && args[7] == "--migration"
		preflight := args[0] == "instance-version-migration-preflight"
		if preflight && !migration {
			return errInstanceID
		}
		if (len(args) != 7 && !migration) || (args[6] != "" && !operationFingerprintPattern.MatchString(args[6])) || !validSetupServerType(args[2]) || !imageTagInputPattern.MatchString(args[3]) || !(instanceRuntimeVersionPattern.MatchString(args[4]) || migration && args[2] == "bedrock" && bedrockVersionPattern.MatchString(args[4])) || (args[5] != "recommended" && args[5] != "latest" && args[5] != "pinned") {
			return errInstanceID
		}
		if !javaServerAllowsSwitch(previous.Runtime.Software, args[2]) {
			return instanceRuntimeFailure("Software conversion requires a separate supported operation.")
		}
		if !migration && !javaServerPaperFamily(previous.Runtime.Software) && previous.Runtime.Software != "vanilla" && (args[2] != previous.Runtime.Software || args[4] != previous.Runtime.Version || args[5] != previous.Runtime.VersionPolicy) {
			return instanceRuntimeFailure("Version updates for this server software require separate compatibility support.")
		}
		snapshot, _, _, err := b.snapshot(ctx)
		if err != nil {
			return err
		}
		records, err := b.records()
		if err != nil {
			return err
		}
		next := previous
		if migration {
			next, err = b.migrationPortableSettings(previous, args[8])
			if err != nil {
				return err
			}
			if args[2] != previous.Runtime.Software || args[3] != previous.Runtime.ImageTag || args[6] != previous.Runtime.ImageDigest || args[5] != "pinned" || next.Runtime.VersionPolicy != "pinned" || args[4] != next.Runtime.Version {
				return errInstanceRecovery
			}
			ctx = context.WithValue(ctx, reviewedMigrationInstanceKey{}, reviewedMigrationInstance{id: id, preflight: preflight})
		} else {
			next.Runtime.PreserveContent = previous.Runtime.SwitchCloneExclusions || os.Getenv("JUSTVOXEL_SWITCH_PRESERVE_CONTENT") == "yes"
		}
		if args[2] != "pufferfish" {
			next.Runtime.PufferfishBuild = 0
		} else if previous.Runtime.Software != args[2] {
			build, err := strconv.Atoi(os.Getenv("JUSTVOXEL_PUBLISH_PUFFERFISH_BUILD"))
			if err != nil || build <= 0 {
				return errInstanceRecovery
			}
			next.Runtime.PufferfishBuild = build
		}
		next.Runtime.Software = args[2]
		next.Runtime.ImageTag = args[3]
		next.Runtime.Version = args[4]
		next.Runtime.VersionPolicy = args[5]
		next.Runtime.ImageDigest = args[6]
		if previous.Runtime.Version != next.Runtime.Version || previous.Runtime.Software != next.Runtime.Software {
			next.Runtime.SwitchLeafBuild, next.Runtime.SwitchPublisherBuild = "", ""
			channel, err := b.command(ctx, instanceRuntimeHelper, "channel", next.Runtime.Software, next.Runtime.Version, next.Runtime.VersionPolicy)
			if err != nil {
				return instanceRuntimeFailure("Selected release channel could not be verified.")
			}
			next.Runtime.PaperChannel = strings.TrimSpace(string(channel))
		}
		if next.Runtime.VersionPolicy != "pinned" {
			next.Runtime.SwitchPublisherBuild = ""
		}
		return b.applyVersion(ctx, previous, instanceReplaceRecord(records, next), snapshot, true)
	}
	return errInstanceID
}

// Only the digest is supplied by the worker. Reuse the committed selection and
// the same transaction for publication and restoration.
func (b *instanceRuntimeBackend) publishContainerImage(ctx context.Context, id, digest string) error {
	pending, err := b.pending(id)
	if err != nil {
		return errContainerPublishRecovery
	}
	if pending {
		recoveryCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		if err := b.recover(recoveryCtx, id); err != nil {
			return errContainerPublishRecovery
		}
	}
	previous, err := b.readRecord(id)
	if err == errInstanceNativeBedrockVersion {
		return errContainerPublishVersion
	}
	if err != nil || b.verifyLive(previous) != nil {
		return errContainerPublishRuntime
	}
	runtime := previous.Runtime
	validVersion := instanceRuntimeVersionPattern.MatchString(runtime.Version)
	if runtime.Software == "bedrock" {
		validVersion = nativeBedrockVersionValid(runtime)
	}
	if !validVersion {
		return errContainerPublishVersion
	}
	if !imageTagInputPattern.MatchString(runtime.ImageTag) {
		return errContainerPublishRuntime
	}
	snapshot, _, _, err := b.snapshot(ctx)
	if err != nil {
		return errContainerPublishRuntime
	}
	records, err := b.records()
	if err != nil {
		return errContainerPublishRuntime
	}
	next := previous
	next.Runtime.ImageDigest = digest
	switch err := b.applyVersion(ctx, previous, instanceReplaceRecord(records, next), snapshot, true, true); err {
	case nil, errContainerPublishRuntime, errContainerPublishImage:
		return err
	default:
		return errContainerPublishApply
	}
}

// instanceMaintenanceColdBackup leaves only the selected instance stopped for maintenance.
func instanceMaintenanceColdBackup(ctx context.Context, id string) error {
	if !instanceIDPattern.MatchString(id) {
		return errInstanceID
	}
	switchVersion := os.Getenv("JUSTVOXEL_SWITCH_BACKUP_VERSION")
	if switchVersion != "" && (switchVersion == "LATEST" || !instanceRuntimeVersionPattern.MatchString(switchVersion)) {
		return errInstanceID
	}
	b := instanceRuntimes
	record, err := b.readRecord(id)
	if err != nil {
		return err
	}
	if err = b.verifyLive(record); err != nil {
		return err
	}
	if _, err = b.backupStorage(ctx, "preflight", id); err != nil {
		return err
	}
	state, err := b.observe(ctx, id)
	if err != nil {
		return err
	}
	if state.State == "running" {
		if err = b.actionWithWarnings(ctx, id, "stop", true); err != nil {
			return err
		}
	} else if state.State != "stopped" {
		return errInstanceBusy
	}
	// Switch's backup records the verified fixed game version, even when the
	// source normally follows releases. Ordinary version/container maintenance
	// keeps its established backup behavior.
	if switchVersion != "" {
		if err = b.prepareSwitchSourceCopy(ctx, id, switchVersion); err != nil {
			return err
		}
	}
	_, err = b.backupStorage(ctx, "create", id)
	return err
}
