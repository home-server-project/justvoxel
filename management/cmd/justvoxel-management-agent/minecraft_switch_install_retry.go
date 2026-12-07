package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"
)

var switchInvocationID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var switchInstallerTransport = regexp.MustCompile(`(?m)^(?:Caused by: )?java\.net\.(?:SocketTimeoutException:|ConnectException:|SocketException: Connection reset)|(?m)^java\.io\.IOException: Server returned HTTP response code: (?:408|429|500|502|503|504) for URL:`)

func switchNeoForgeDownloadFailure(log string) (code string, retry bool) {
	if len(log) >= 64<<10 || strings.Count(log, "\n") >= 256 ||
		!strings.Contains(log, "These libraries failed to download.") ||
		!strings.Contains(log, "Forge installer failed with exit code 1") ||
		!strings.Contains(log, "install-neoforge") ||
		strings.Contains(log, "Starting minecraft server version ") ||
		strings.Contains(log, "Done (") {
		return "", false
	}
	lower := strings.ToLower(log)
	for _, invalid := range []string{"checksum mismatch", "checksum failed", "checksum did not match",
		"hash mismatch", "invalid checksum", "pkix path", "certificate", "file not found", "filenotfoundexception",
		"http response code: 404", "http response code: 401", "http response code: 403"} {
		if strings.Contains(lower, invalid) {
			return "target_installer_artifact_unverified", false
		}
	}
	if switchInstallerTransport.MatchString(log) {
		return "target_installer_transient_download", true
	}
	return "target_installer_download_unverified", false
}

func switchFailedInstallerInvocation(raw []byte) string {
	if len(raw) > 4096 {
		return ""
	}
	properties := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if _, duplicate := properties[key]; !ok || duplicate {
			return ""
		}
		properties[key] = value
	}
	job, hasJob := properties["Job"]
	id := properties["InvocationID"]
	if !hasJob || !systemdJobIdle([]byte(job), nil) || !switchInvocationID.MatchString(id) || id == strings.Repeat("0", 32) ||
		properties["LoadState"] != "loaded" || properties["ActiveState"] != "failed" ||
		properties["SubState"] != "failed" || properties["Result"] != "exit-code" ||
		properties["ExecMainCode"] != "1" || properties["ExecMainStatus"] != "1" {
		return ""
	}
	return id
}

// Quadlet normally removes the failed container. Require verified absence
// after the failed invocation, since a remaining or restarting container can
// already have progressed beyond installation.
func (b *instanceRuntimeBackend) switchTerminalInstaller(ctx context.Context, id string) string {
	unit := "minecraft-" + id
	out, err := b.command(ctx, "systemctl", "show", "--all",
		"--property=LoadState,ActiveState,SubState,Result,ExecMainCode,ExecMainStatus,InvocationID,Job", "--", unit+".service")
	if err != nil {
		return ""
	}
	if invocation := switchFailedInstallerInvocation(out); invocation != "" {
		var status interface{ ExitCode() int }
		_, err := b.command(ctx, "podman", "container", "exists", unit)
		if errors.As(err, &status) && status.ExitCode() == 1 {
			return invocation
		}
	}
	return ""
}

func (s *server) switchInstallerRetryEvidence(ctx context.Context, e minecraftSwitchEvidence, p minecraftSwitchPlan,
	record instanceRuntimeRecord, archive, startContent string, launched time.Time, request minecraftSwitchRequest) (string, bool) {
	b, id := instanceRuntimes, record.Runtime.ID
	if s.operations == nil || p.Target != "neoforge" || !instanceIDPattern.MatchString(id) ||
		!validInstanceRestoreArchive(archive) || !instanceSHA256Pattern.MatchString(startContent) || launched.IsZero() {
		return "", false
	}
	j, err := s.operations.get(e.OperationID)
	if err != nil || !switchStartupAuthorized(j, e, p, request) || !switchReviewAllows(p, request) {
		return "", false
	}
	saved, err := readSwitchEvidence(j)
	if err != nil || !reflect.DeepEqual(saved, e) {
		return "", false
	}
	switch e.Action {
	case "clone":
		if id != e.CloneID || e.Stage != "verifying_clone" || !validSwitchClonePlacement(e) ||
			record.Runtime != e.CloneRecord.Runtime || record.Storage != e.CloneRecord.Storage ||
			b.verifySwitchCloneStartupRestore(ctx, record, archive) != nil {
			return "", false
		}
	case "convert":
		if id != e.Source || e.Stage != "converting_world" || !e.WorldChanged || e.ColdArchive != archive ||
			e.SourceRecord == nil || record.Storage != e.SourceRecord.Storage {
			return "", false
		}
	default:
		return "", false
	}
	current, err := b.readRecord(id)
	if err != nil || current.Runtime != record.Runtime || current.Storage != record.Storage || current.NetworkMember ||
		current.Runtime.Software != p.Target || current.Runtime.Version != p.Version || current.Runtime.VersionPolicy != "pinned" ||
		current.Runtime.LoaderVersion != p.Runtime.LoaderVersion || current.Runtime.ImageDigest != p.RuntimeDigest ||
		current.Runtime.ImageTag != p.Runtime.ImageTag || current.Runtime.BedrockEnabled != p.Runtime.CrossplayEnabled ||
		!current.Runtime.PreserveContent || b.verifyLive(current) != nil || b.storage(ctx, "validate", current) != nil {
		return "", false
	}
	invocation := b.switchTerminalInstaller(ctx, id)
	if invocation == "" {
		return "", false
	}
	since := fmt.Sprintf("@%d.%06d", launched.Unix(), launched.Nanosecond()/1000)
	out, err := b.command(ctx, "journalctl", "-b", "--no-pager", "--output=cat", "--since", since, "-n", "256",
		"_SYSTEMD_INVOCATION_ID="+invocation, "CONTAINER_NAME=minecraft-"+id)
	if err != nil {
		return "", false
	}
	code, retry := switchNeoForgeDownloadFailure(string(out))
	if !retry {
		return code, false
	}
	content, err := currentSwitchCloneContentFingerprint(current.Storage.DataPath)
	if err != nil || content != startContent {
		return "target_installer_retry_content_unverified", false
	}
	return code, b.switchTerminalInstaller(ctx, id) == invocation
}

// Both Switch actions may repeat startup once. Their cold copy, runtime
// publication, world transformation and rollback are outside this retry.
func (s *server) startSwitchTarget(ctx context.Context, e minecraftSwitchEvidence, p minecraftSwitchPlan, lock *pluginMaintenanceLock,
	record instanceRuntimeRecord, archive, startContent string, request minecraftSwitchRequest) (switchStartupSession, error) {
	for attempt := 0; ; attempt++ {
		launched := time.Now()
		err := lock.start(ctx, record.Runtime.ID)
		var session switchStartupSession
		if err == nil {
			session, err = s.confirmSwitchStartupMigration(ctx, e, p, record, archive, launched, request)
		}
		if err == nil {
			err = verifyPluginRuntimeMode(ctx, record.Runtime.ID, p.Version, "--switch")
		}
		if err == nil || p.Target != "neoforge" || !lock.protected() || ctx.Err() != nil {
			return session, err
		}
		var start *pluginStartError
		var verification *pluginRuntimeVerificationError
		if !errors.As(err, &start) &&
			(!errors.As(err, &verification) || verification.switchStatus != switchVerificationStartupExit) {
			return session, err
		}
		probe, cancel := context.WithTimeout(ctx, 20*time.Second)
		code, retry := s.switchInstallerRetryEvidence(probe, e, p, record, archive, startContent, launched, request)
		cancel()
		if code == "" {
			return session, err
		}
		if !retry || attempt != 0 {
			return session, switchFailure(code, err)
		}
		_ = s.operations.appendOperationDiagnostic(e.OperationID, operationTypeMinecraftSwitch, "switch_startup",
			"Retrying the reviewed runtime after a verified installer transport failure", map[string]string{"reason": code})
	}
}
