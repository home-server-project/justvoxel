package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"syscall"
	"time"
)

const fileBrowserImage = "ghcr.io/gtsteffaniak/filebrowser:stable-slim"
const fileBrowserContainer = "justvoxel-filebrowser"
const fileBrowserConfig = "/usr/share/justvoxel/filebrowser/config.yaml"
const fileBrowserRuntimeConfig = "/run/justvoxel-filebrowser/config.yaml"

type fileBrowserVersions struct {
	Version       string `json:"version,omitempty"`
	CachedVersion string `json:"cached_version,omitempty"`
}

type fileBrowserUpdateResult struct {
	Result string `json:"result"`
	fileBrowserVersions
}

func runningFileBrowserImage(ctx context.Context) (string, error) {
	output, err := fileBrowserCommand(ctx, "podman", "container", "inspect", "--format", "{{.State.Running}} {{.Image}}", fileBrowserContainer)
	fields := strings.Fields(string(output))
	if err == nil && len(fields) == 2 && fields[0] == "true" {
		if image := strings.TrimPrefix(fields[1], "sha256:"); image != "" {
			return image, nil
		}
	}
	return "", errors.New("File Browser running image unavailable")
}

func fileBrowserImageVersion(ctx context.Context, image string) string {
	output, err := fileBrowserCommand(ctx, "podman", "image", "inspect", "--format",
		`{{with .Labels}}{{index . "org.opencontainers.image.version"}}{{end}}`, image)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

func runningFileBrowserVersion(ctx context.Context, image string) string {
	if version := fileBrowserImageVersion(ctx, image); version != "" {
		return version
	}
	// Quantum's version command does not open the database.
	output, err := fileBrowserCommand(ctx, "podman", "exec", fileBrowserContainer, "filebrowser", "version")
	if err == nil {
		for _, line := range strings.Split(string(output), "\n") {
			name, value, _ := strings.Cut(line, ":")
			if strings.TrimSpace(name) == "Version" {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}

func observeFileBrowserVersions(ctx context.Context, state string) fileBrowserVersions {
	switch state {
	case "active":
		if image, err := runningFileBrowserImage(ctx); err == nil {
			return fileBrowserVersions{Version: runningFileBrowserVersion(ctx, image)}
		}
	case "inactive", "failed":
		return fileBrowserVersions{CachedVersion: fileBrowserImageVersion(ctx, fileBrowserImage)}
	}
	return fileBrowserVersions{}
}

// The caller holds fileBrowserMu across the pull, activation and readiness check.
func (s *server) updateFileBrowser(ctx context.Context) (fileBrowserUpdateResult, error) {
	var result fileBrowserUpdateResult
	mode, err := s.store.readFileBrowserAvailability()
	if err != nil {
		return result, errors.New("File Browser settings unavailable")
	}
	observeCtx, cancelObserve := context.WithTimeout(ctx, 4*time.Second)
	defer cancelObserve()
	state, err := fileBrowserServiceState(observeCtx)
	if err != nil {
		return result, errors.New("File Browser status unavailable")
	}
	job, err := fileBrowserCommand(observeCtx, "systemctl", "show", "--property=Job", "--value", fileBrowserUnit)
	if !systemdJobIdle(job, err) {
		return result, errors.New("File Browser is changing state. Retry the update.")
	}
	var runningImage string
	switch state {
	case "active":
		runningImage, err = runningFileBrowserImage(observeCtx)
		if err != nil {
			return result, err
		}
	case "inactive", "failed":
	default:
		return result, errors.New("File Browser is changing state. Retry the update.")
	}

	pullCtx, cancelPull := context.WithTimeout(ctx, 5*time.Minute)
	_, err = fileBrowserCommand(pullCtx, "podman", "pull", fileBrowserImage)
	cancelPull()
	if err != nil {
		return result, errors.New("File Browser image download failed. Retry the update.")
	}
	inspectCtx, cancelInspect := context.WithTimeout(ctx, 4*time.Second)
	defer cancelInspect()
	output, err := fileBrowserCommand(inspectCtx, "podman", "image", "inspect", "--format", "{{.ID}}", fileBrowserImage)
	image := strings.TrimPrefix(strings.TrimSpace(string(output)), "sha256:")
	if err != nil || image == "" {
		return result, errors.New("Downloaded File Browser image unavailable. Retry the update.")
	}
	if runningImage == "" && mode == "on-demand" {
		result.Result = "downloaded"
		result.CachedVersion = fileBrowserImageVersion(inspectCtx, image)
		return result, nil
	}
	if runningImage == image && fileBrowserHealth(inspectCtx) {
		current, err := runningFileBrowserImage(inspectCtx)
		if err != nil || current != image {
			return result, errors.New("File Browser running image changed or could not be verified. Retry the update.")
		}
		versionCtx, cancelVersion := context.WithTimeout(ctx, 4*time.Second)
		defer cancelVersion()
		result.Result = "current"
		result.Version = runningFileBrowserVersion(versionCtx, current)
		return result, nil
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}

	// Once dispatched, keep serializing lifecycle actions even if the WebUI
	// disconnects. The systemd job and HTTP readiness have bounded waits.
	activationCtx, cancelActivation := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Minute)
	defer cancelActivation()
	if _, err := fileBrowserCommand(activationCtx, "systemctl", "restart", fileBrowserUnit); err != nil {
		return result, errors.New("File Browser could not restart. Retry the update.")
	}
	if err := waitForFileBrowserImage(activationCtx, image); err != nil {
		return result, err
	}
	versionCtx, cancelVersion := context.WithTimeout(activationCtx, 4*time.Second)
	defer cancelVersion()
	result.Result = "activated"
	result.Version = runningFileBrowserVersion(versionCtx, image)
	return result, nil
}

func waitForFileBrowserImage(ctx context.Context, image string) error {
	for ctx.Err() == nil {
		state, err := fileBrowserServiceState(ctx)
		if err != nil || state == "failed" || state == "inactive" {
			break
		}
		if state == "active" && fileBrowserHealth(ctx) {
			if active, err := runningFileBrowserImage(ctx); err == nil {
				if active != image {
					return errors.New("File Browser started with a different image. Retry the update.")
				}
				if ctx.Err() == nil {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
	return errors.New("File Browser did not become ready. Retry the update.")
}

type fileBrowserSource struct {
	Host         string
	Path         string
	Name         string
	ReadOnly     bool
	NonRecursive bool
	Mount        *fileBrowserMount
}

func safeFileBrowserRoot(path string) error {
	if err := validateInstanceRuntimePath(path); err != nil {
		return err
	}
	// Reject both sensitive trees and broad ancestors which would include them.
	for _, private := range []string{
		"/etc", "/usr", "/boot", "/proc", "/sys", "/dev", "/run", "/root", "/home",
		"/var/lib/containers", "/var/lib/justvoxel-web", "/var/lib/justvoxel-instance-runtime",
		stateDir, minecraftInstanceDirectory, "/var/lib/justvoxel/management",
		"/var/lib/justvoxel/config-backups", "/var/lib/justvoxel/state", "/var/lib/justvoxel/exports",
	} {
		if instanceRuntimeInside(path, private) || instanceRuntimeInside(private, path) {
			return errors.New("File Browser root includes private state")
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("File Browser source is not a directory")
	}
	return nil
}

// Discover mounted filesystems before considering exact curated application roots.
func fileBrowserSources(ctx context.Context) ([]fileBrowserSource, error) {
	sources, err := discoverFileBrowserFilesystems(ctx)
	if err != nil {
		return nil, err
	}
	filesystems := append([]fileBrowserSource(nil), sources...)
	b := instanceRuntimes
	records, err := b.records()
	if err != nil {
		return nil, err
	}
	backups := map[string]bool{}
	for _, record := range records {
		if err := validateInstanceRecordPlacement(record); err != nil {
			return nil, err
		}
		if err := b.storage(ctx, "validate", record); err != nil {
			return nil, err
		}
		name := "Minecraft Servers"
		if len(records) > 1 {
			name += " (" + record.Runtime.ID + ")"
		}
		if !fileBrowserPathCovered(record.Storage.DataPath, filesystems) {
			if err := safeFileBrowserRoot(record.Storage.DataPath); err != nil {
				return nil, err
			}
			sources = append(sources, fileBrowserSource{Host: record.Storage.DataPath, Path: "/data/minecraft/" + record.Runtime.ID, Name: name, NonRecursive: true})
		}
		// Inventory validates backup mount identity without creating/changing data.
		// Unavailable optional backup storage must never expose a fallback directory.
		if _, err := b.backupStorage(ctx, "inventory", record.Runtime.ID); err != nil {
			continue
		}
		root := ""
		if record.Backups != nil {
			root = record.Backups.Root
		} else {
			snapshot, _, _, err := b.snapshot(ctx)
			if err != nil {
				return nil, err
			}
			root = snapshot.BackupPath
		}
		if !fileBrowserPathCovered(root, filesystems) {
			if err := safeFileBrowserRoot(root); err != nil {
				return nil, err
			}
			backups[root] = true
		}
	}
	// Stable source names/paths survive recreation and persisted user scopes.
	roots := make([]string, 0, len(backups))
	for root := range backups {
		roots = append(roots, root)
	}
	sort.Strings(roots)
	for i, root := range roots {
		name := "Backups"
		if len(roots) > 1 {
			name += fmt.Sprintf(" (%d)", i+1)
		}
		sources = append(sources, fileBrowserSource{Host: root, Path: fmt.Sprintf("/data/backups/%d", i+1), Name: name, NonRecursive: true})
	}
	if len(sources) == 0 {
		return nil, errors.New("No File Browser sources are available")
	}
	nameFileBrowserSources(sources)
	return sources, nil
}

func fileBrowserContainerArgs(sources []fileBrowserSource) []string {
	args := []string{"run", "--rm", "--replace", "--name", fileBrowserContainer, "--pull=newer",
		"--publish", "127.0.0.1:61209:8080", "--security-opt", "label=disable", "--security-opt", "no-new-privileges",
		"--cap-drop=ALL",
		// Backup archives are root-owned 0600 under root-owned 0700 directories
		// (instance-backup). This one capability permits file management without
		// changing host ownership/modes or running FileBrowser as root.
		"--cap-add=DAC_OVERRIDE", "--user", "1000:1000", "--health-cmd=none",
		"--env", "FILEBROWSER_CONFIG=/etc/filebrowser/config.yaml",
		"--mount", "type=volume,source=justvoxel-filebrowser-state,target=/home/filebrowser/data",
		"--mount", "type=bind,source=" + fileBrowserRuntimeConfig + ",target=/etc/filebrowser/config.yaml,ro=true"}
	for _, source := range sources {
		fields := []string{"type=bind", "source=" + source.Host, "target=" + source.Path}
		if source.NonRecursive {
			fields = append(fields, "bind-nonrecursive=true")
		}
		if source.ReadOnly {
			fields = append(fields, "ro=true")
		}
		// Podman's --mount value is CSV, not shell text. Quote literal commas
		// and quotes in host mountpoints without creating additional options.
		var encoded strings.Builder
		writer := csv.NewWriter(&encoded)
		_ = writer.Write(fields) // strings.Builder writes cannot fail.
		writer.Flush()
		mount := strings.TrimSuffix(encoded.String(), "\n")
		args = append(args, "--mount", mount)
	}
	return append(args, fileBrowserImage)
}

func renderFileBrowserConfig(base []byte, sources []fileBrowserSource) ([]byte, error) {
	// JSON is a YAML subset; packaged and generated files use the upstream YAML
	// schema, with JSON encoding to avoid interpolating paths into YAML syntax.
	var config map[string]any
	if err := json.Unmarshal(base, &config); err != nil {
		return nil, err
	}
	server, ok := config["server"].(map[string]any)
	if !ok {
		return nil, errors.New("File Browser server configuration missing")
	}
	entries := []any{}
	for _, source := range sources {
		entries = append(entries, map[string]any{"path": source.Path, "name": source.Name, "config": map[string]any{
			"readOnly": source.ReadOnly, "private": true, "defaultEnabled": true, "defaultUserScope": "/",
			"rules":              []any{map[string]any{"ignoreSymlinks": true}},
			"defaultPermissions": map[string]bool{"view": true, "download": true, "create": !source.ReadOnly, "modify": !source.ReadOnly, "delete": !source.ReadOnly, "configured": true},
		}})
	}
	server["sources"] = entries
	return json.MarshalIndent(config, "", "  ")
}

func runFileBrowserContainer() error {
	if os.Geteuid() != 0 {
		return errors.New("File Browser service requires appliance privileges")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	lock, err := acquirePluginRuntimeLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	sources, err := fileBrowserSources(ctx)
	if err != nil {
		return err
	}
	base, err := os.ReadFile(fileBrowserConfig)
	if err != nil {
		return err
	}
	config, err := renderFileBrowserConfig(base, sources)
	if err != nil {
		return err
	}
	if err := os.WriteFile(fileBrowserRuntimeConfig, config, 0644); err != nil {
		return err
	}
	if err := lock.Close(); err != nil {
		return err
	}
	args := append([]string{"podman"}, fileBrowserContainerArgs(sources)...)
	if err := revalidateFileBrowserMounts(sources, readFileBrowserMountInfo, os.Lstat); err != nil {
		return err
	}
	// Replace this service process so systemd owns the foreground Podman process.
	return syscall.Exec("/usr/bin/podman", args, os.Environ())
}
