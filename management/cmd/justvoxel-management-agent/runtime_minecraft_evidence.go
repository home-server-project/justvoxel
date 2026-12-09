package main

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type runtimeContainerEvidence struct {
	id, image, status, exit string
	started                 time.Time
}

func validRuntimeImageID(value string) string {
	if id := strings.TrimPrefix(value, "sha256:"); instanceSHA256Pattern.MatchString(id) {
		return id
	}
	return ""
}

func observeRuntimeContainer(ctx context.Context, target runtimeService) runtimeContainerEvidence {
	name := target.container
	if name == "" || target.config == nil {
		return runtimeContainerEvidence{}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// Absence needs a successful inventory result. Inspect failure alone can
	// occur during recreation, and tells us nothing about a prior exit code.
	raw, err := runRuntimeProbe(ctx, "podman", "ps", "--all", "--filter", "name=^"+name+"$", "--format", "{{.Names}}")
	if err != nil {
		return runtimeContainerEvidence{}
	}
	switch strings.TrimSpace(string(raw)) {
	case "":
		return runtimeContainerEvidence{status: "absent"}
	case name:
	default:
		return runtimeContainerEvidence{}
	}
	raw, err = runRuntimeProbe(ctx, "podman", "container", "inspect", "--format",
		`{{.Id}}|{{.Image}}|{{.State.Status}}|{{.State.ExitCode}}|{{.State.StartedAt.Format "2006-01-02T15:04:05.999999999Z07:00"}}|{{range .Mounts}}{{if eq .Destination "/data"}}{{.Type}}:{{.Source}}{{end}}{{end}}`, name)
	fields := strings.Split(strings.TrimSpace(string(raw)), "|")
	if err != nil || len(fields) != 6 || !switchContainerID.MatchString(fields[0]) ||
		fields[5] != "bind:"+target.config.Storage.DataPath {
		return runtimeContainerEvidence{}
	}
	result := runtimeContainerEvidence{id: fields[0], image: validRuntimeImageID(fields[1])}
	switch fields[2] {
	case "created", "configured", "initialized", "running", "paused", "exited", "stopped", "starting", "stopping", "removing", "restarting":
		result.status = fields[2]
	}
	if result.status == "exited" || result.status == "stopped" {
		if code, err := strconv.ParseUint(fields[3], 10, 8); err == nil {
			result.exit = strconv.FormatUint(code, 10)
		}
	}
	result.started, _ = time.Parse(time.RFC3339Nano, fields[4])
	return result
}

func runtimeReady(ctx context.Context, b *instanceRuntimeBackend, target runtimeService, props map[string]string, container runtimeContainerEvidence) bool {
	if target.config == nil || props["ActiveState"] != "active" || container.status != "running" || props["InvocationID"] == "" {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, err := b.players(probe, target.InstanceID); err != nil {
		return false
	}
	// A successful console response must belong to the same invocation and
	// container used for the summary.
	current := readRuntimeUnit(probe, target.unit)
	if current["InvocationID"] != props["InvocationID"] || current["ActiveState"] != "active" {
		return false
	}
	currentContainer := observeRuntimeContainer(probe, target)
	return currentContainer.status == "running" && currentContainer.id == container.id && currentContainer.started.Equal(container.started)
}

func addMinecraftRuntimeMetadata(ctx context.Context, b *instanceRuntimeBackend, target runtimeService, container runtimeContainerEvidence, ready bool) {
	metadata := target.Metadata
	for key, value := range map[string]string{
		"instance_id":     target.InstanceID,
		"container_state": container.status,
		"container_exit":  container.exit,
	} {
		metadata[key] = value
	}
	metadata["readiness"] = "unconfirmed"
	if ready {
		metadata["readiness"] = "confirmed"
	}
	if container.status == "running" && container.image != "" {
		metadata["running_image_id"] = container.image
		probe, cancel := context.WithTimeout(ctx, time.Second)
		label, err := runRuntimeProbe(probe, "podman", "image", "inspect", "--format",
			`{{with .Labels}}{{index . "org.opencontainers.image.version"}}{{end}}`, container.image)
		cancel()
		if err == nil {
			metadata["running_image_release"] = runtimeToken(strings.TrimSpace(string(label)))
		}
	}
	if target.config == nil {
		return
	}
	config := target.config.Runtime
	metadata["software"] = config.Software
	metadata["configured_version"] = runtimeToken(config.Version)
	metadata["configured_tag"] = runtimeToken(config.ImageTag)
	metadata["container_memory"] = runtimeToken(config.ContainerMemory)
	if config.Software == "bedrock" {
		metadata["crossplay"] = "native_bedrock"
	} else {
		metadata["java_memory"] = runtimeToken(config.JavaMemory)
		switch {
		case target.config.NetworkMember:
			metadata["crossplay"] = "network_managed"
		case !javaServerCrossplay(config.Software):
			metadata["crossplay"] = "unsupported"
		case config.BedrockEnabled:
			metadata["crossplay"] = "configured_enabled"
		default:
			metadata["crossplay"] = "configured_disabled"
		}
	}
	ref := runtimeToken(instanceRuntimeImage(config))
	if ref != "" {
		metadata["configured_image"] = ref
		probe, cancel := context.WithTimeout(ctx, time.Second)
		image, err := b.inspectLocalContainerImage(probe, ref)
		cancel()
		if err == nil {
			metadata["cached_image_id"] = image.ID
		}
	}
}

// These are startup banners, scoped to the inspected container and its start
// time. Match the beginning of the diagnostic payload to exclude player chat.
var runtimeBedrockVersionBanner = regexp.MustCompile(`^\[[0-9 :.-]+ INFO\] Version: ([0-9]+\.[0-9]+\.[0-9]+(?:\.[0-9]+)?)$`)
var runtimeJavaGameBanner = regexp.MustCompile(`^Starting minecraft server version ([0-9][0-9A-Za-z_.+-]{0,63})$`)
var runtimeLoaderBanner = regexp.MustCompile(`^(?:Loading Minecraft ([0-9]+\.[0-9]+(?:\.[0-9]+)?) with (?:Fabric|Quilt) Loader [0-9A-Za-z_.+-]+|(?:Forge|NeoForge) mod loading, version [0-9A-Za-z_.+-]+, for MC ([0-9]+\.[0-9]+(?:\.[0-9]+)?)(?:[[:space:],].*)?)$`)
var runtimeJavaBanner = regexp.MustCompile(`^(?:\[(?:bootstrap|init)\] )?Running Java ([0-9][0-9A-Za-z_.+-]{0,63})(?:[[:space:]]|$)`)
var runtimePluginBanner = regexp.MustCompile(`(?i)^(?:\[(?:Geyser(?:-Spigot)?|floodgate)\] )?(?:Loading server plugin )?(Geyser(?:-Spigot)?|floodgate)(?: version| v| \()\s*([0-9][0-9A-Za-z_.+-]{0,63})(?:[[:space:])]|$)`)

func runtimeObservedVersion(message, software string) (key, version string) {
	if software == "bedrock" {
		if match := runtimeBedrockVersionBanner.FindStringSubmatch(message); match != nil && bedrockUpdateVersionPattern.MatchString(match[1]) {
			return "observed_version", match[1]
		}
		return "", ""
	}
	if prefix := switchStartupClock.FindStringIndex(message); prefix != nil {
		message = strings.TrimSpace(message[prefix[1]:])
	}
	if match := runtimeJavaGameBanner.FindStringSubmatch(message); match != nil {
		return "observed_version", match[1]
	}
	if match := runtimeLoaderBanner.FindStringSubmatch(message); match != nil {
		return "observed_version", match[1] + match[2]
	}
	if match := runtimeJavaBanner.FindStringSubmatch(message); match != nil {
		return "java_version", match[1]
	}
	if match := runtimePluginBanner.FindStringSubmatch(message); match != nil {
		if strings.EqualFold(match[1], "floodgate") {
			return "floodgate_version", match[2]
		}
		return "geyser_version", match[2]
	}
	return "", ""
}

func addRuntimeVersions(ctx context.Context, target runtimeService, container runtimeContainerEvidence) {
	if target.config == nil || container.status != "running" || container.started.IsZero() || container.started.After(time.Now()) {
		return
	}
	since := fmt.Sprintf("@%d.%06d", container.started.Unix(), container.started.Nanosecond()/1000)
	rows, err := runtimeJournalRead(ctx, "--since="+since, "--lines=40", "--output-fields=MESSAGE",
		"--grep=(?i)Starting minecraft server version|Loading Minecraft .* with (Fabric|Quilt) Loader|mod loading, version .* for MC|Version:|Running Java|(?:Geyser(?:-Spigot)?|floodgate)(?: version| v| \\()",
		"_UID=0", "_COMM=conmon", "CONTAINER_NAME="+target.container, "CONTAINER_ID_FULL="+container.id)
	if err != nil {
		return
	}
	// --grep with a recent limit reads newest first. Keep the latest
	// attributable candidate of each supported version family.
	for _, row := range rows {
		if runtimeJournalTime(row.Realtime).Before(container.started.Truncate(time.Microsecond)) {
			continue
		}
		message := runtimeVersionMessage(row, target.config.Runtime.RCONPassword)
		key, version := runtimeObservedVersion(message, target.Software)
		if key != "" && target.Metadata[key] == "" {
			target.Metadata[key] = runtimeToken(version)
		}
	}
}

// Look for existing, software-specific evidence of a completed startup within
// the same window. A current player query is checked separately. These are
// historical signals scoped to the managed container, across recreations.
func runtimeRecentRecovery(ctx context.Context, target runtimeService) time.Time {
	if target.config == nil {
		return time.Time{}
	}
	pattern := switchStartupDone.String()[1:]
	if target.Software == "bedrock" {
		pattern = bedrockPlayersPattern.String()
	}
	rows, err := runtimeJournalRead(ctx, "--since=-5min", "--lines=20", "--output-fields=MESSAGE", "--grep="+pattern,
		"_UID=0", "_COMM=conmon", "CONTAINER_NAME="+target.container)
	if err != nil {
		return time.Time{}
	}
	for _, row := range rows {
		message := runtimeVersionMessage(row, target.config.Runtime.RCONPassword)
		if target.Software == "bedrock" {
			if bedrockPlayersPattern.MatchString(message) {
				return runtimeJournalTime(row.Realtime)
			}
		} else if prefix := switchStartupClock.FindStringIndex(message); prefix != nil &&
			switchStartupDone.MatchString(strings.TrimSpace(message[prefix[1]:])) {
			return runtimeJournalTime(row.Realtime)
		}
	}
	return time.Time{}
}
