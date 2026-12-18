package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const javaVersionRecoveryStage = "java_version_recovery"

var errJavaVersionStartConfirmation = instanceRuntimeFailure("The stopped server has insufficient evidence to verify managed cross-play after incomplete recovery. Confirm temporary startup for live verification.")

// The caller retains the selected operation's reservation and the maintenance
// flock throughout verification and resolution. These checks are read-only.
func verifyJavaVersionAcknowledgement(ctx context.Context, journal operationJournal) (string, error) {
	record, state, err := javaVersionRecoveryRuntime(ctx, journal.InstanceID)
	if err != nil {
		return "", err
	}
	b := instanceRuntimes
	id := journal.InstanceID
	if journal.Stage == javaVersionRecoveryStage {
		if err := b.verifyJavaVersionRecoveryStart(ctx, record, state); err != nil {
			return "", err
		}
		return "", errJavaVersionStartConfirmation
	}
	switch state.State {
	case "running":
		if record.Runtime.Version == "LATEST" {
			return "", instanceRuntimeFailure("The committed configuration does not identify an exact Minecraft version to verify.")
		}
		if err := verifyMinecraftFailedUpdateSafeToRelease(ctx, id); err != nil {
			return "", instanceRuntimeFailure("The running server could not be verified against the committed image, Minecraft version, software and applicable managed plugins.")
		}
		latest, err := b.observeRaw(ctx, id)
		if err != nil || latest.State != "running" {
			return "", instanceRuntimeFailure("The server's running state changed during verification.")
		}
		return "Current running Minecraft runtime verified and kept. No update was retried.", nil
	case "stopped":
		if journal.Stage != "update_failed" {
			return "", instanceRuntimeFailure("This Version update was interrupted. There is insufficient evidence to keep the stopped configuration safely.")
		}
		// Deployed Version workers could stage the managed pair in temporary
		// storage. A reboot can erase that evidence after incomplete recovery.
		if record.Runtime.BedrockEnabled && strings.HasPrefix(journal.Status, minecraftVersionIncompleteRecovery) {
			if err := b.verifyJavaVersionRecoveryStart(ctx, record, state); err != nil {
				return "", err
			}
			return "", errJavaVersionStartConfirmation
		}
		if err := b.verifyStoppedJavaVersion(ctx, record); err != nil {
			return "", err
		}
		return "Committed configuration and local image verified and kept. The server remained stopped. No update was retried.", nil
	default:
		return "", instanceRuntimeFailure("The service must be verifiably running or cleanly stopped before keeping this version.")
	}
}

func javaVersionRecoveryRuntime(ctx context.Context, id string) (instanceRuntimeRecord, instanceRuntimeStatus, error) {
	b := instanceRuntimes
	var state instanceRuntimeStatus
	record, err := b.readRecord(id)
	if err != nil {
		return record, state, err
	}
	if !javaServerPaperFamily(record.Runtime.Software) && record.Runtime.Software != "vanilla" && record.Runtime.Software != "spigot" && !javaServerModLoader(record.Runtime.Software) {
		return record, state, instanceRuntimeFailure("Java Version recovery is unavailable for this server software.")
	}
	if err := b.verifyLive(record); err != nil {
		return record, state, err
	}
	if err := b.requireNoInstanceRestore(); err != nil {
		return record, state, err
	}
	dir, _, _ := b.paths(id)
	if _, err := os.Lstat(b.migrationMarker(id)); !errors.Is(err, os.ErrNotExist) {
		return record, state, instanceRuntimeFailure("Storage migration recovery is required before keeping this version.")
	}
	if _, err := os.Lstat(filepath.Join(dir, "network-retiring")); !errors.Is(err, os.ErrNotExist) {
		return record, state, instanceRuntimeFailure("Minecraft Network publication evidence remains unresolved.")
	}
	if _, err := os.Lstat(filepath.Join(dir, "crossplay-staging")); !errors.Is(err, os.ErrNotExist) {
		return record, state, instanceRuntimeFailure("Managed cross-play publication evidence remains unresolved.")
	}
	if !instanceRuntimeVersionPattern.MatchString(record.Runtime.Version) {
		return record, state, instanceRuntimeFailure("The committed Minecraft version is invalid.")
	}
	state, err = b.observe(ctx, id)
	return record, state, err
}

// A temporary start may only verify the selected standalone committed world.
// Normal startup checks still run independently under ExecStartPre.
func (b *instanceRuntimeBackend) verifyJavaVersionRecoveryStart(ctx context.Context, record instanceRuntimeRecord, state instanceRuntimeStatus) error {
	c := record.Runtime
	if c.Version == "LATEST" {
		return instanceRuntimeFailure("The committed configuration does not identify an exact Minecraft version to verify.")
	}
	if record.NetworkMember {
		return instanceRuntimeFailure("Temporary Version recovery requires a standalone Minecraft server.")
	}
	if err := b.storage(ctx, "validate", record); err != nil {
		return err
	}
	dir, _, _ := b.paths(c.ID)
	for _, path := range []string{filepath.Join(dir, "network-before.json"), filepath.Join(record.Storage.DataPath, ".justvoxel-network-standalone.json")} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return instanceRuntimeFailure("Minecraft Network publication evidence remains unresolved.")
		}
	}
	if state.State != "stopped" && state.State != "running" {
		return instanceRuntimeFailure("The service must be verifiably running or cleanly stopped before keeping this version.")
	}
	if state.State == "stopped" {
		return b.verifyStoppedJavaVersion(ctx, record)
	}
	return b.verifyJavaVersionLocalImage(ctx, record)
}

func (b *instanceRuntimeBackend) verifyJavaVersionRecoveryCrossplay(ctx context.Context, record instanceRuntimeRecord) error {
	if !record.Runtime.BedrockEnabled {
		return nil
	}
	if record.Runtime.Software == "fabric" || record.Runtime.Software == "neoforge" {
		mods := filepath.Join(record.Storage.DataPath, "mods")
		directory, err := os.Lstat(mods)
		if err != nil || !directory.IsDir() {
			return instanceRuntimeFailure("The managed cross-play mods directory could not be verified for recovery startup.")
		}
		entries, err := os.ReadDir(mods)
		if err != nil {
			return instanceRuntimeFailure("The managed cross-play mods directory could not be verified for recovery startup.")
		}
		for _, entry := range entries {
			for _, prefix := range []string{".justvoxel-geyser.", ".justvoxel-floodgate.", ".justvoxel-fabric-api.", ".justvoxel-rollback-geyser.", ".justvoxel-rollback-floodgate.", ".justvoxel-rollback-fabric-api."} {
				if strings.HasPrefix(entry.Name(), prefix) {
					return instanceRuntimeFailure("Managed cross-play publication evidence remains unresolved.")
				}
			}
		}
		dir, _, _ := b.paths(record.Runtime.ID)
		if _, err := b.command(ctx, "/usr/libexec/justvoxel/mjust/managed-crossplay-mod-ownership", "retire-check",
			record.Runtime.Software, record.Storage.DataPath, filepath.Join(dir, "crossplay-mods.json"), "true"); err != nil {
			return instanceRuntimeFailure("The installed managed cross-play mods could not be verified for recovery startup.")
		}
		return nil
	}
	plugins := filepath.Join(record.Storage.DataPath, "plugins")
	directory, err := os.Lstat(plugins)
	if err != nil || !directory.IsDir() {
		return instanceRuntimeFailure("The managed cross-play plugin directory could not be verified for recovery startup.")
	}
	entries, err := os.ReadDir(plugins)
	if err != nil {
		return instanceRuntimeFailure("The managed cross-play plugin directory could not be verified for recovery startup.")
	}
	for _, entry := range entries {
		for _, prefix := range []string{".justvoxel-geyser.", ".justvoxel-floodgate.", ".justvoxel-rollback-geyser.", ".justvoxel-rollback-floodgate."} {
			if strings.HasPrefix(entry.Name(), prefix) {
				return instanceRuntimeFailure("Managed cross-play publication evidence remains unresolved.")
			}
		}
	}
	// Normal startup must use the installed pair without recreating missing
	// artifacts. Full live verification establishes that they actually load.
	for _, name := range []string{"Geyser-Spigot.jar", "floodgate-spigot.jar"} {
		info, err := os.Lstat(filepath.Join(plugins, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return instanceRuntimeFailure("The installed Geyser and Floodgate files could not be verified for recovery startup.")
		}
	}
	return nil
}

func verifyJavaVersionWithTemporaryStart(ctx context.Context, id string, lock *pluginMaintenanceLock) (string, error) {
	b := instanceRuntimes
	record, state, err := javaVersionRecoveryRuntime(ctx, id)
	if err != nil {
		return "", err
	}
	if err := b.verifyJavaVersionRecoveryStart(ctx, record, state); err != nil {
		return "", err
	}
	var failure error
	if state.State == "stopped" {
		if err := b.verifyJavaVersionRecoveryCrossplay(ctx, record); err != nil {
			return "", err
		}
		if err := lock.start(ctx, id); err != nil {
			if !lock.protected() {
				return "", instanceRuntimeFailure("Maintenance ownership could not be restored after recovery startup. The Version operation still requires attention.")
			}
			failure = instanceRuntimeFailure("The selected server could not start for Version recovery.")
		}
	}
	if failure == nil {
		// Bind the verifier to one running container and its committed /data
		// mount. A service restart during verification invalidates the result.
		session, err := b.switchStartupSession(ctx, record)
		if err != nil {
			failure = instanceRuntimeFailure("Recovery could not verify the selected container and its storage.")
		} else if verifyMinecraftFailedUpdateSafeToRelease(ctx, id) != nil {
			failure = instanceRuntimeFailure("Recovery could not verify the running image, exact Minecraft version, software and applicable managed plugins.")
		} else if b.verifySwitchStartupSession(ctx, record, session) != nil {
			failure = instanceRuntimeFailure("The selected server restarted during Version recovery verification.")
		}
	}
	// A failed or timed-out probe still owes the selected server a graceful stop.
	stopCtx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	if err := b.stopInstance(stopCtx, id, instanceStopOptions{warnings: true, allowUnknown: true}); err != nil {
		return "", instanceRuntimeFailure("The server could not be returned to its stopped state after Version recovery.")
	}
	current, _, err := javaVersionRecoveryRuntime(stopCtx, id)
	if err != nil {
		return "", err
	}
	if current.Runtime != record.Runtime || current.Storage != record.Storage ||
		current.EnvironmentSHA256 != record.EnvironmentSHA256 || current.QuadletSHA256 != record.QuadletSHA256 {
		return "", instanceRuntimeFailure("The committed configuration changed during Version recovery.")
	}
	if err := b.verifyStoppedJavaVersion(stopCtx, record); err != nil {
		return "", err
	}
	if failure != nil {
		return "", failure
	}
	return "Previous Minecraft runtime verified and kept. The server was returned to its stopped state. No update was retried.", nil
}

func (b *instanceRuntimeBackend) verifyJavaVersionLocalImage(ctx context.Context, record instanceRuntimeRecord) error {
	c := record.Runtime
	if !operationFingerprintPattern.MatchString(c.ImageDigest) {
		return instanceRuntimeFailure("The committed Minecraft image digest is unavailable or invalid.")
	}
	digest, err := b.command(ctx, "podman", "image", "inspect", instanceRuntimeImage(c), "--format", "{{.Digest}}")
	if err != nil {
		return instanceRuntimeFailure("The committed Minecraft image could not be inspected locally.")
	}
	if strings.TrimSpace(string(digest)) != c.ImageDigest {
		return instanceRuntimeFailure("The local Minecraft image digest does not match the committed configuration.")
	}
	return nil
}

func (b *instanceRuntimeBackend) verifyStoppedJavaVersion(ctx context.Context, record instanceRuntimeRecord) error {
	c := record.Runtime
	if err := b.verifyJavaVersionLocalImage(ctx, record); err != nil {
		return err
	}
	if err := b.verifyStoppedRuntime(ctx, c.ID, false); err != nil {
		return err
	}
	// The shared stopped verifier also accepts an inactive failure for callers
	// that are stopping a server. Keeping a Version update requires a clean unit.
	out, err := b.command(ctx, "systemctl", "show", "--all", "--property=LoadState,ActiveState,SubState,Result,Job", "--", "minecraft-"+c.ID+".service")
	if err != nil {
		return instanceRuntimeFailure("The stopped Minecraft service result could not be read.")
	}
	props := make(map[string]string, 5)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if _, duplicate := props[key]; !ok || duplicate {
			return instanceRuntimeFailure("The stopped Minecraft service result is invalid.")
		}
		props[key] = value
	}
	job, hasJob := props["Job"]
	if !hasJob || !systemdJobIdle([]byte(job), nil) || props["LoadState"] != "loaded" ||
		props["ActiveState"] != "inactive" || props["SubState"] != "dead" || props["Result"] != "success" {
		return instanceRuntimeFailure("The Minecraft service could not be verified as cleanly stopped with no queued job.")
	}
	state, err := b.observeRaw(ctx, c.ID)
	if err != nil || state.State != "stopped" {
		return instanceRuntimeFailure("The Minecraft container could not be verified as cleanly stopped.")
	}
	return nil
}
