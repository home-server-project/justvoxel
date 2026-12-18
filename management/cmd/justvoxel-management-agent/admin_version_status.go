package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"syscall"
	"time"
)

type switchRuntimeKey struct{}
type switchRuntimeImageKey struct{}
type switchRuntimeImageBinding struct {
	tag, digest string
}
type switchInstalledKey struct{}
type switchInitialPreviewKey struct{}
type switchCrossplayPreviewKey struct{}

type adminVersionStatus struct {
	BedrockRelease            *bedrockReleaseEvidence `json:"bedrock_release,omitempty"`
	PreferredVersionPolicy    string                  `json:"preferred_version_policy,omitempty"`
	SwitchLeafBuild           string                  `json:"switch_leaf_build,omitempty"`
	SwitchLeafDigest          string                  `json:"switch_leaf_digest,omitempty"`
	SwitchPublisherBuild      string                  `json:"switch_publisher_build,omitempty"`
	SwitchVerification        string                  `json:"switch_verification,omitempty"`
	BedrockTCPPort            int                     `json:"bedrock_tcp_port,omitempty"`
	BedrockUDPStart           int                     `json:"bedrock_udp_start,omitempty"`
	BedrockUDPEnd             int                     `json:"bedrock_udp_end,omitempty"`
	LoaderVersion             string                  `json:"loader_version,omitempty"`
	PufferfishBuild           int                     `json:"pufferfish_build,omitempty"`
	InstanceID                string                  `json:"instance_id,omitempty"`
	ServerType                string                  `json:"server_type"`
	ServerSupported           bool                    `json:"server_supported"`
	StackState                string                  `json:"stack_state"`
	MinecraftState            string                  `json:"minecraft_state"`
	GeyserState               string                  `json:"geyser_state,omitempty"`
	FloodgateState            string                  `json:"floodgate_state,omitempty"`
	NetworkFloodgateState     string                  `json:"network_floodgate_state,omitempty"`
	ViaVersionState           string                  `json:"viaversion_state,omitempty"`
	ImageState                string                  `json:"image_state"`
	PlanFingerprint           string                  `json:"plan_fingerprint"`
	ServerSoftware            string                  `json:"server_software"`
	Installed                 string                  `json:"installed"`
	Available                 string                  `json:"available"`
	AvailableChannel          string                  `json:"available_channel"`
	Recommended               string                  `json:"recommended"`
	SelectedCandidate         string                  `json:"selected_candidate"`
	CandidateChannel          string                  `json:"candidate_channel"`
	ImageTag                  string                  `json:"image_tag"`
	ConfiguredImageTag        string                  `json:"configured_image_tag"`
	ConfiguredServerType      string                  `json:"configured_server_type"`
	RuntimeUpdateRequired     bool                    `json:"runtime_update_required"`
	Policy                    string                  `json:"policy"`
	ConfiguredVersion         string                  `json:"configured_version"`
	UpdateAvailable           bool                    `json:"update_available"`
	PaperSupported            bool                    `json:"paper_supported"`
	ManagedCrossplayAvailable bool                    `json:"managed_crossplay_available,omitempty"`
	CrossplayEnabled          bool                    `json:"crossplay_enabled,omitempty"`
	GeyserSupportedVersion    string                  `json:"geyser_supported_version,omitempty"`
	CrossplayCompatible       bool                    `json:"crossplay_compatible,omitempty"`
	Reason                    string                  `json:"reason"`

	CrossplaySupportedVersion *string `json:"crossplay_supported_version,omitempty"`

	LeafVersions []struct {
		Game    string `json:"game"`
		Channel string `json:"channel"`
	} `json:"leaf_versions,omitempty"`
}

var versionInputPattern = regexp.MustCompile(`^[0-9A-Za-z._-]+$`)
var imageTagInputPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// Keep helper diagnostics separate from the JSON protocol on stdout.
func versionCommandOutput(ctx context.Context, executable string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, executable, args...).Output()
}

var runAdminVersionStatus = func(ctx context.Context, policy, version, serverType, imageTag string) ([]byte, error) {
	args := []string{policy, version}
	if installed, _ := ctx.Value(switchInstalledKey{}).(bool); installed {
		args = []string{"--switch-installed"}
	}
	if choice, _ := ctx.Value(switchCrossplayPreviewKey{}).(string); choice != "" {
		args = append([]string{"--switch-crossplay", choice}, args...)
	}
	if exact, _ := ctx.Value(switchRuntimeKey{}).(bool); exact {
		preview := "yes"
		if initial, _ := ctx.Value(switchInitialPreviewKey{}).(bool); initial {
			preview = "uninitialized"
		}
		args = append([]string{"--switch-preview", preview}, args...)
		if image, ok := ctx.Value(switchRuntimeImageKey{}).(switchRuntimeImageBinding); ok {
			args = append([]string{"--switch-image", image.tag + "@" + image.digest}, args...)
		}
	}
	if imageTag != "" {
		args = append([]string{"--image-tag", imageTag}, args...)
	}
	if serverType != "" {
		args = append([]string{"--server-type", serverType}, args...)
	}
	if id, ok := ctx.Value(instanceVersionKey{}).(string); ok {
		args = append([]string{"--instance", id}, args...)
	}
	return versionCommandOutput(ctx, "/usr/libexec/justvoxel/mjust/admin-version-status-json", args...)
}
var runSetupVersionPreview = func(ctx context.Context, policy, version, bedrock, serverType string) ([]byte, error) {
	args := []string{policy, version, bedrock}
	if serverType != "" {
		args = append([]string{"--server-type", serverType}, args...)
	}
	cmd := exec.CommandContext(ctx, "/usr/libexec/justvoxel/mjust/admin-version-status-json", args...)
	if serverType == "fabric" || serverType == "neoforge" {
		// Cancel the shell's publisher children along with the obsolete preview.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	}
	return cmd.Output()
}

func registerAdminVersionStatusRoutes(mux *http.ServeMux, s *server) {
	mux.HandleFunc("GET /v1/minecraft/instances/{id}/container/status", s.adminMinecraftContainerStatus)
	mux.HandleFunc("POST /v1/minecraft/instances/{id}/container/retention", s.adminMinecraftContainerRetention)
	mux.HandleFunc("POST /v1/minecraft/instances/{id}/container/update", s.adminMinecraftContainerUpdate)
	mux.HandleFunc("GET /v1/minecraft/instances/{id}/container/update/current", s.adminMinecraftContainerUpdateCurrent)
	mux.HandleFunc("POST /v1/minecraft/instances/{id}/container/update/acknowledge", s.adminMinecraftContainerUpdateAcknowledge)
	mux.HandleFunc("GET /v1/minecraft/instances/{id}/version/status", s.adminVersionStatus)
	mux.HandleFunc("POST /v1/minecraft/instances/{id}/version/update", s.adminMinecraftStackUpdate)
	mux.HandleFunc("GET /v1/minecraft/instances/{id}/version/update/current", s.adminMinecraftStackUpdateCurrent)
	mux.HandleFunc("POST /v1/minecraft/instances/{id}/version/update/acknowledge", s.adminMinecraftStackUpdateAcknowledge)
	mux.HandleFunc("GET /v1/admin/setup/version-preview", s.adminSetupVersionPreview)
}

func (s *server) adminSetupVersionPreview(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdministrator(w, r); !ok {
		return
	}
	policy, version, bedrock := r.URL.Query().Get("policy"), r.URL.Query().Get("version"), r.URL.Query().Get("bedrock")
	if policy != "recommended" && policy != "latest" && policy != "pinned" {
		writeError(w, http.StatusBadRequest, "Invalid version policy")
		return
	}
	if version != "" && (len(version) > 64 || !versionInputPattern.MatchString(version)) {
		writeError(w, http.StatusBadRequest, "Invalid Minecraft version")
		return
	}
	if bedrock != "yes" && bedrock != "no" {
		writeError(w, http.StatusBadRequest, "Invalid Bedrock choice")
		return
	}
	serverType := r.URL.Query().Get("server_type")
	if serverType != "" && !validSetupServerType(serverType) {
		writeError(w, http.StatusBadRequest, "Invalid server type")
		return
	}
	timeout := 90 * time.Second
	if bedrock == "yes" && (serverType == "fabric" || serverType == "neoforge") {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	output, err := runSetupVersionPreview(ctx, policy, version, bedrock, serverType)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Version information is unavailable")
		return
	}
	var out adminVersionStatus
	if err := json.Unmarshal(output, &out); err != nil {
		writeError(w, http.StatusServiceUnavailable, "Version information is unavailable")
		return
	}
	if serverType == "bedrock" && out.SelectedCandidate != "" {
		players, err := strconv.Atoi(r.URL.Query().Get("max_players"))
		if err != nil || players < 1 || players > 1000 {
			writeError(w, 400, "Bedrock maximum players must be between 1 and 1000")
			return
		}
		m := adminSetupPlanMinecraft{}
		if err = instanceRuntimes.planNativeBedrock(ctx, &m, players); err != nil {
			writeError(w, 409, "Bedrock connection ports could not be allocated")
			return
		}
		out.BedrockTCPPort, out.BedrockUDPStart, out.BedrockUDPEnd = m.BedrockTCPPort, m.BedrockUDPStart, m.BedrockUDPEnd
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) adminVersionStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdministrator(w, r); !ok {
		return
	}
	id, ok := validatedVersionInstance(w, r, false)
	if !ok {
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), instanceVersionKey{}, id))
	serverType := r.URL.Query().Get("server_type")
	if serverType != "" && !validSetupServerType(serverType) {
		writeError(w, http.StatusBadRequest, "Invalid server type")
		return
	}
	imageTag := r.URL.Query().Get("image_tag")
	if imageTag != "" && !imageTagInputPattern.MatchString(imageTag) {
		writeError(w, http.StatusBadRequest, "Invalid container image tag")
		return
	}
	policy, version := r.URL.Query().Get("policy"), r.URL.Query().Get("version")
	if policy != "" && policy != "recommended" && policy != "latest" && policy != "pinned" {
		writeError(w, http.StatusBadRequest, "Invalid version policy")
		return
	}
	if version != "" && (len(version) > 64 || !versionInputPattern.MatchString(version)) {
		writeError(w, http.StatusBadRequest, "Invalid Minecraft version")
		return
	}
	record, err := instanceRuntimes.readRecord(id)
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	timeout := 90 * time.Second
	if record.Runtime.BedrockEnabled && (record.Runtime.Software == "fabric" || record.Runtime.Software == "neoforge") {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	if record.Runtime.Software == "bedrock" {
		if (serverType != "" && serverType != "bedrock") || (imageTag != "" && imageTag != record.Runtime.ImageTag) {
			writeError(w, http.StatusBadRequest, "Invalid reviewed server update")
			return
		}
		if s.operations != nil {
			pending, err := s.operations.currentMinecraftMaintenance()
			if err != nil {
				writeError(w, http.StatusServiceUnavailable, "Server update tracking is unavailable")
				return
			}
			if pending != nil && pending.OperationType == operationTypeMinecraftUpdate && pending.InstanceID == id {
				writeJSON(w, http.StatusOK, bedrockUnavailableVersionStatus(record))
				return
			}
		}
		status, err := instanceRuntimes.bedrockVersionPlan(ctx, record, policy, version)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "Version information is unavailable")
			return
		}
		writeJSON(w, http.StatusOK, status)
		return
	}
	if err = instanceRuntimes.verifyLive(record); err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	output, err := runAdminVersionStatus(ctx, policy, version, serverType, imageTag)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Version information is unavailable")
		return
	}
	var out adminVersionStatus
	if err := json.Unmarshal(output, &out); err != nil {
		writeError(w, http.StatusServiceUnavailable, "Version information is unavailable")
		return
	}
	record, err = instanceRuntimes.readRecord(id)
	if err != nil {
		instanceRuntimeError(w, err, id)
		return
	}
	out.InstanceID = id
	out.PreferredVersionPolicy = record.PreferredVersionPolicy
	writeJSON(w, http.StatusOK, out)
}
