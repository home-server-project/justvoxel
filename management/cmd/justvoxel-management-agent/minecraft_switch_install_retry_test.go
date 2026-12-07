package main

import (
	"strings"
	"testing"
)

func TestSwitchInstallerRetryRequiresTransportAndNoMinecraftStartup(t *testing.T) {
	const failed = "These libraries failed to download. Try again.\n'install-neoforge' command failed\nForge installer failed with exit code 1\n"
	for _, tc := range []struct {
		name, evidence, code string
		retry                bool
	}{
		{"transport", "java.net.SocketTimeoutException: Read timed out\n", "target_installer_transient_download", true},
		{"failed download alone", "", "target_installer_download_unverified", false},
		{"invalid checksum", "Checksum mismatch\njava.net.SocketTimeoutException: Read timed out\n", "target_installer_artifact_unverified", false},
		{"permanent HTTP failure", "java.io.IOException: Server returned HTTP response code: 404 for URL: artifact\n", "target_installer_artifact_unverified", false},
		{"already started", "Starting minecraft server version 26.3\njava.net.SocketTimeoutException: Read timed out\n", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, retry := switchNeoForgeDownloadFailure(tc.evidence + failed)
			if code != tc.code || retry != tc.retry {
				t.Fatalf("unexpected installer evidence: %q %t", code, retry)
			}
		})
	}
}

func TestSwitchInstallerRetryRequiresTerminalInvocationWithoutJob(t *testing.T) {
	const id = "1234567890abcdef1234567890abcdef"
	const terminal = "LoadState=loaded\nActiveState=failed\nSubState=failed\nResult=exit-code\nExecMainCode=1\nExecMainStatus=1\nInvocationID=" + id + "\nJob=\n"
	if got := switchFailedInstallerInvocation([]byte(terminal)); got != id {
		t.Fatalf("terminal invocation unverified: %q", got)
	}
	for _, invalid := range []string{
		strings.Replace(terminal, "Job=", "Job=12", 1),
		strings.Replace(terminal, "SubState=failed", "SubState=auto-restart", 1),
		strings.Replace(terminal, "Result=exit-code", "Result=oom-kill", 1),
		strings.Replace(terminal, id, "", 1),
	} {
		if actual := switchFailedInstallerInvocation([]byte(invalid)); actual != "" {
			t.Fatalf("uncertain service state accepted: %q", actual)
		}
	}
}
