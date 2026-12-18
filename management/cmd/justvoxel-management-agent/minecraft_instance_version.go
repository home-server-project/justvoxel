package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type reviewedMigrationInstanceKey struct{}

type reviewedMigrationInstance struct {
	id                string
	preflight         bool
	transaction       string
	crossplayVerified bool
}

type instanceVersionKey struct{}
type instanceVersionSelectionKey struct{}
type instanceSaveVersionPreferenceKey struct{}
type reviewedModLoaderVersionKey struct{}
type restoreTranslationKey struct{}

func validPreferredVersionPolicy(_ string, policy string) bool {
	return policy == "" || policy == "recommended" || policy == "latest" || policy == "pinned"
}

func canApplyVersionPreference(software string) bool {
	return javaServerPaperFamily(software) || software == "vanilla" || software == "spigot" || software == "bedrock" || javaServerModLoader(software)
}

var (
	errContainerPublishArguments = instanceRuntimeFailure("Invalid container image publication arguments.")
	errContainerPublishRecovery  = instanceRuntimeFailure("Pending runtime publication could not be recovered.")
	errContainerPublishRecord    = instanceRuntimeFailure("Committed runtime record or instance identity is invalid for image publication.")
	errContainerPublishRuntime   = instanceRuntimeFailure("Committed environment or Quadlet failed integrity verification.")
	errContainerPublishVersion   = instanceRuntimeFailure("Committed Minecraft version selection is invalid for container image publication.")
	errContainerPublishSnapshot  = instanceRuntimeFailure("Appliance snapshot is unavailable for image publication.")
	errContainerPublishInventory = instanceRuntimeFailure("Runtime inventory, reservations, or sibling commitments could not be verified.")
	errContainerPublishStorage   = instanceRuntimeFailure("Instance storage could not be verified for image publication.")
	errContainerPublishLifecycle = instanceRuntimeFailure("Systemd or container lifecycle state is unsafe for image publication.")
	errContainerPublishDirective = instanceRuntimeFailure("Committed Quadlet Image directive is invalid or does not match the committed selection.")
	errContainerPublishImage     = instanceRuntimeFailure("Selected local image digest could not be verified for publication.")
	errContainerPublishCandidate = instanceRuntimeFailure("Candidate Quadlet or its staged runtime failed validation.")
	errContainerPublishApply     = instanceRuntimeFailure("Runtime transaction could not publish or restore the selected image.")
)

var committedImageDirective = regexp.MustCompile(`^([ \t]*Image[ \t]*=[ \t]*)([^ \t\r]+)([ \t]*\r?)$`)

func replaceCommittedImage(quadlet []byte, previous, selected string) ([]byte, error) {
	if strings.ContainsRune(string(quadlet), 0) {
		return nil, errContainerPublishDirective
	}
	lines := strings.Split(string(quadlet), "\n")
	section := ""
	continued := false
	found := false
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, _, _ := strings.Cut(line, "=")
		fields := strings.Fields(strings.ReplaceAll(key, ":", " "))
		isImage := len(fields) > 0 && fields[0] == "Image"
		isSection := strings.HasPrefix(line, "[")
		if continued && (isImage || isSection) {
			return nil, errContainerPublishDirective
		}
		continued = strings.HasSuffix(line, `\`)
		if isSection {
			section = line
		}
		if isImage {
			match := committedImageDirective.FindStringSubmatch(raw)
			if section != "[Container]" || found || continued || match == nil || match[2] != previous {
				return nil, errContainerPublishDirective
			}
			lines[i] = match[1] + selected + match[3]
			found = true
		}
	}
	if !found {
		return nil, errContainerPublishDirective
	}
	return []byte(strings.Join(lines, "\n")), nil
}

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
	if args[0] == "instance-version-migration-rollback" {
		if len(args) != 3 {
			return errInstanceID
		}
		return b.rollbackMigrationPublication(ctx, previous, args[2])
	}
	if args[0] == "instance-version-preference-publish" {
		if len(args) != 6 {
			return errInstanceID
		}
		return b.publishVersionPreference(previous, args[2], args[3], args[4], args[5])
	}
	if err = b.verifyLive(previous); err != nil {
		return err
	}
	switch args[0] {
	case "instance-bedrock-repair-stopped":
		if len(args) != 2 || previous.Runtime.Software != "bedrock" {
			return errInstanceID
		}
		return b.repairCommittedBedrockBooleans(ctx, previous)
	case "instance-bedrock-verify-running":
		if len(args) != 2 || previous.Runtime.Software != "bedrock" {
			return errInstanceID
		}
		ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		return b.verifyRunningBedrockVersion(ctx, previous.Runtime)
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
		if !migration && !javaServerPaperFamily(previous.Runtime.Software) && previous.Runtime.Software != "vanilla" &&
			!(javaServerModLoader(previous.Runtime.Software) && args[2] == previous.Runtime.Software) &&
			(args[2] != previous.Runtime.Software || args[4] != previous.Runtime.Version || args[5] != previous.Runtime.VersionPolicy) {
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
			review := reviewedMigrationInstance{id: id, preflight: preflight, transaction: args[8]}
			if !next.Runtime.PreserveContent &&
				(next.Runtime.Software == "fabric" || next.Runtime.Software == "neoforge") {
				dataPath := next.Storage.DataPath
				mode := "native-live-verify"
				if preflight {
					mode = "native-verify"
					dataPath = filepath.Join(review.transaction, "staged-server")
				}
				dir, _, _ := b.paths(id)
				verifiedTranslation, err := b.command(ctx, "/usr/libexec/justvoxel/mjust/managed-crossplay-mod-ownership",
					mode, next.Runtime.Software, dataPath, filepath.Join(dir, "crossplay-mods.json"),
					review.transaction, next.Runtime.Version, next.Runtime.LoaderVersion, strconv.FormatBool(next.Runtime.BedrockEnabled))
				if err != nil || strings.TrimSpace(string(verifiedTranslation)) != next.Runtime.Translation {
					return instanceRuntimeFailure("The reviewed native cross-play artifacts could not be verified.")
				}
				review.crossplayVerified = true
			}
			ctx = context.WithValue(ctx, reviewedMigrationInstanceKey{}, review)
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
		if !migration && javaServerModLoader(args[2]) {
			loader := strings.TrimSpace(os.Getenv("JUSTVOXEL_PUBLISH_LOADER_VERSION"))
			if loader == "" && args[4] == previous.Runtime.Version {
				loader = previous.Runtime.LoaderVersion
			}
			if loader == "" {
				return errInstanceRecovery
			}
			next.Runtime.LoaderVersion = loader
			ctx = context.WithValue(ctx, reviewedModLoaderVersionKey{}, true)
			if restore := strings.TrimSpace(os.Getenv("JUSTVOXEL_PUBLISH_RESTORE_TRANSLATION")); restore != "" {
				if restore != "native" && !instanceSHA256Pattern.MatchString(restore) {
					return errInstanceRecovery
				}
				ctx = context.WithValue(ctx, restoreTranslationKey{}, restore)
			}
		}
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

// Called under the stack worker's maintenance lock after runtime verification.
// A single replacement commits metadata alongside the unchanged live hashes.
func (b *instanceRuntimeBackend) publishVersionPreference(record instanceRuntimeRecord, preference, version, policy, imageTag string) error {
	c := record.Runtime
	if !canApplyVersionPreference(c.Software) || preference == "" || !validPreferredVersionPolicy(c.Software, preference) ||
		c.Version != version || c.VersionPolicy != policy || c.ImageTag != imageTag {
		return errInstanceRecovery
	}
	if record.PreferredVersionPolicy == preference {
		return nil
	}
	if err := b.verifyLive(record); err != nil {
		return err
	}
	next := record
	next.PreferredVersionPolicy = preference
	dir, _, _ := b.paths(c.ID)
	path := filepath.Join(dir, "config.json")
	if err := b.writeJSON(path, next, true); err != nil {
		// Replacement can have succeeded before a directory sync failed.
		committed, readErr := b.readRecord(c.ID)
		if readErr == nil && committed.PreferredVersionPolicy == preference {
			return errors.Join(err, b.writeJSON(path, record, true))
		}
		return err
	}
	return nil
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
		if err := b.recover(recoveryCtx, id, true); err != nil {
			return errContainerPublishRecovery
		}
	}
	previous, err := b.readRecord(id)
	if err == errInstanceNativeBedrockVersion {
		return errContainerPublishVersion
	}
	if err != nil || previous.EnvironmentSHA256 == "" {
		return errContainerPublishRecord
	}
	if err := b.verifyLive(previous); err != nil {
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
		return errContainerPublishRecord
	}
	snapshot, _, _, err := b.snapshot(ctx)
	if err != nil {
		return errContainerPublishSnapshot
	}
	records, err := b.records()
	if err != nil {
		return errContainerPublishInventory
	}
	next := previous
	next.Runtime.ImageDigest = digest
	return b.applyVersion(ctx, previous, instanceReplaceRecord(records, next), snapshot, true, true)
}

// instanceMaintenanceColdBackup leaves only the selected instance stopped for maintenance.
func instanceMaintenanceColdBackup(ctx context.Context, id string) error {
	return instanceMaintenanceColdBackupWithConfirmation(ctx, id, true, false)
}

func instanceMaintenanceColdBackupWithConfirmation(ctx context.Context, id string, confirmPlayers, acceptInactiveFailure bool) error {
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
		if err = b.actionWithWarnings(ctx, id, "stop", confirmPlayers); err != nil {
			return err
		}
	} else if state.State != "stopped" && !(acceptInactiveFailure && state.inactiveFailure) {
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
