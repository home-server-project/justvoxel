package server

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/home-server-project/justvoxel-webui/internal/api"
)

type versionStatusAPI interface {
	MinecraftInstanceVersionStatus(context.Context, string, string, string, string, string, ...string) (api.AdminVersionStatus, error)
}

func (a *App) versionWorkspaceStatus(w http.ResponseWriter, r *http.Request) {
	session, _, ok := a.minecraftWorkspaceIdentity(w, r, "administrator")
	if !ok {
		return
	}
	selected, ok := a.selectedMinecraft(w, r, session)
	if !ok {
		return
	}
	client, ok := a.api.(versionStatusAPI)
	if !ok {
		writeMinecraftWorkspaceError(w, http.StatusServiceUnavailable, ui(w, "ui.f0bee120b3cf"))
		return
	}
	status, err := client.MinecraftInstanceVersionStatus(r.Context(), session, selected.ID, r.URL.Query().Get("policy"), r.URL.Query().Get("version"), r.URL.Query().Get("server_type"), r.URL.Query().Get("image_tag"))
	if err != nil {
		a.writeMinecraftWorkspaceAPIError(w, err, ui(w, "ui.f0bee120b3cf"))
		return
	}
	writeMinecraftWorkspaceJSON(w, http.StatusOK, status)
}

type versionUpdateAPI interface {
	MinecraftInstanceStackUpdate(context.Context, string, string, api.MinecraftStackUpdateRequest) (api.PersistentOperationResponse, error)
	MinecraftInstanceStackUpdateOperation(context.Context, string, string, string) (api.PersistentOperationResponse, error)
	MinecraftInstanceAcknowledgeStackUpdate(context.Context, string, string, string) (api.PersistentOperationResponse, error)
}

func (a *App) versionWorkspaceUpdate(w http.ResponseWriter, r *http.Request) {
	// Selection is resolved before removing the server query for strict form validation.
	session, _, ok := a.minecraftWorkspaceIdentity(w, r, "administrator")
	if !ok {
		return
	}
	selected, ok := a.selectedMinecraft(w, r, session)
	if !ok {
		return
	}
	query := r.URL.Query()
	query.Del("server")
	r.URL.RawQuery = query.Encode()
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.ParseForm() != nil || len(r.URL.Query()) > 0 {
		writeMinecraftWorkspaceError(w, http.StatusBadRequest, ui(w, "ui.c3dbd8caff96"))
		return
	}
	allowed := []string{"csrf", "server_type", "image_tag", "plan_fingerprint", "confirm_players", "policy", "version", "preserve_version_preference"}
	if r.FormValue("acknowledge") == "yes" {
		allowed = []string{"csrf", "acknowledge", "operation_id", "confirm_recovery_start"}
	}
	for key, values := range r.PostForm {
		if !slices.Contains(allowed, key) || len(values) != 1 {
			writeMinecraftWorkspaceError(w, http.StatusBadRequest, ui(w, "ui.c3dbd8caff96"))
			return
		}
	}
	if choice := r.FormValue("confirm_players"); (choice != "" && choice != "yes" && choice != "no") || (r.FormValue("preserve_version_preference") != "" && r.FormValue("preserve_version_preference") != "yes") {
		writeMinecraftWorkspaceError(w, http.StatusBadRequest, ui(w, "ui.6ac89936dabd"))
		return
	}
	if !a.validCSRF(r) {
		writeMinecraftWorkspaceError(w, http.StatusForbidden, ui(w, "ui.74bccc44f472"))
		return
	}
	client, ok := a.api.(versionUpdateAPI)
	if !ok {
		writeMinecraftWorkspaceError(w, http.StatusServiceUnavailable, ui(w, "ui.c4e765635f1b"))
		return
	}
	if r.FormValue("acknowledge") == "yes" {
		operationID := r.FormValue("operation_id")
		var result api.PersistentOperationResponse
		var err error
		switch r.FormValue("confirm_recovery_start") {
		case "":
			result, err = client.MinecraftInstanceAcknowledgeStackUpdate(r.Context(), session, selected.ID, operationID)
		case "yes":
			recovery, ok := a.api.(interface {
				MinecraftInstanceConfirmStackRecovery(context.Context, string, string, string) (api.PersistentOperationResponse, error)
			})
			if !ok {
				writeMinecraftWorkspaceError(w, http.StatusServiceUnavailable, ui(w, "ui.8f112f87a881"))
				return
			}
			result, err = recovery.MinecraftInstanceConfirmStackRecovery(r.Context(), session, selected.ID, operationID)
			if err == nil && (result.Operation == nil || result.Operation.InstanceID != selected.ID ||
				result.Operation.OperationID != operationID || result.Operation.OperationType != "minecraft_update") {
				writeMinecraftWorkspaceError(w, http.StatusBadGateway, ui(w, "ui.8f112f87a881"))
				return
			}
		default:
			writeMinecraftWorkspaceError(w, http.StatusBadRequest, ui(w, "ui.c3dbd8caff96"))
			return
		}
		if err != nil {
			var response *api.ResponseError
			if errors.As(err, &response) && response.ConfirmVersionRecoveryStart && r.FormValue("confirm_recovery_start") == "" {
				writeMinecraftWorkspaceJSON(w, http.StatusOK, map[string]bool{"confirm_recovery_start": true})
				return
			}
			a.writeMinecraftWorkspaceAPIError(w, err, ui(w, "ui.8f112f87a881"))
			return
		}
		writeMinecraftWorkspaceJSON(w, http.StatusOK, result)
		return
	}
	result, err := client.MinecraftInstanceStackUpdate(r.Context(), session, selected.ID, api.MinecraftStackUpdateRequest{
		Policy: r.FormValue("policy"), Version: r.FormValue("version"), ServerType: r.FormValue("server_type"), ImageTag: r.FormValue("image_tag"), PlanFingerprint: r.FormValue("plan_fingerprint"), ConfirmPlayers: r.FormValue("confirm_players") == "yes", PreserveVersionPreference: r.FormValue("preserve_version_preference") == "yes",
	})
	if err != nil {
		a.writeMinecraftWorkspaceAPIError(w, err, ui(w, "ui.270b2e2b90d6"))
		return
	}
	if result.Operation == nil || result.Operation.InstanceID != selected.ID {
		writeMinecraftWorkspaceError(w, 503, ui(w, "ui.343b07be0ca6"))
		return
	}
	writeMinecraftWorkspaceJSON(w, http.StatusAccepted, result)
}

func (a *App) versionWorkspaceUpdateOperation(w http.ResponseWriter, r *http.Request) {
	session, _, ok := a.minecraftWorkspaceIdentity(w, r, "administrator")
	if !ok {
		return
	}
	selected, ok := a.selectedMinecraft(w, r, session)
	if !ok {
		return
	}
	client, ok := a.api.(versionUpdateAPI)
	if !ok {
		writeMinecraftWorkspaceError(w, http.StatusServiceUnavailable, ui(w, "ui.13f772ac9bb2"))
		return
	}
	result, err := client.MinecraftInstanceStackUpdateOperation(r.Context(), session, selected.ID, r.URL.Query().Get("id"))
	if err != nil {
		a.writeMinecraftWorkspaceAPIError(w, err, ui(w, "ui.13f772ac9bb2"))
		return
	}
	if result.Operation != nil && (result.Operation.OperationType != "minecraft_update" || result.Operation.InstanceID != selected.ID) {
		writeMinecraftWorkspaceError(w, http.StatusNotFound, ui(w, "ui.0825da4da15f"))
		return
	}
	writeMinecraftWorkspaceJSON(w, http.StatusOK, result)
}

// Version planning delegates compatibility and fingerprinting to the same
// authoritative selected-instance planner used by Apply. It never writes config.
func (a *App) selectedVersionReview(w http.ResponseWriter, r *http.Request, session string, selected selectedServerContext, current api.InstanceRuntimeSettings, apply bool) {
	if apply {
		writeMinecraftWorkspaceError(w, 409, ui(w, "ui.cfae783617f5"))
		return
	}
	client, ok := a.api.(versionStatusAPI)
	if !ok {
		writeMinecraftWorkspaceError(w, 503, ui(w, "ui.f0bee120b3cf"))
		return
	}
	status, err := client.MinecraftInstanceVersionStatus(r.Context(), session, selected.ID, r.FormValue("version_policy"), r.FormValue("version"), "", r.FormValue("image_tag"))
	if err != nil {
		a.writeMinecraftWorkspaceAPIError(w, err, ui(w, "ui.f0bee120b3cf"))
		return
	}
	if current.VersionPolicy == "" {
		current.VersionPolicy = "pinned"
		if current.Version == "LATEST" {
			current.VersionPolicy = "latest"
		}
	}
	changes := []api.AdminConfigurationChange{}
	if (status.ServerType != "bedrock" && current.Version != status.SelectedCandidate) ||
		(status.ServerType == "bedrock" && status.RuntimeUpdateRequired) {
		changes = append(changes, api.AdminConfigurationChange{Field: "version", Label: "Minecraft", Before: current.Version, After: status.SelectedCandidate})
	}
	if current.LoaderVersion != "" && status.LoaderVersion != "" && current.LoaderVersion != status.LoaderVersion {
		changes = append(changes, api.AdminConfigurationChange{Field: "loader_version", Label: "Loader", Before: current.LoaderVersion, After: status.LoaderVersion})
	}
	if current.ImageTag != status.ImageTag {
		changes = append(changes, api.AdminConfigurationChange{Field: "image_tag", Label: ui(w, "ui.e85847baf044"), Before: current.ImageTag, After: status.ImageTag})
	}
	preferred := status.PreferredVersionPolicy
	if preferred == "" {
		preferred = current.PreferredVersionPolicy
	}
	if preferred == "" && status.ServerType != "spigot" {
		preferred = current.VersionPolicy
	}
	if preferred != status.Policy {
		changes = append(changes, api.AdminConfigurationChange{Field: "version_policy", Label: ui(w, "ui.3e9ec30db683"), Before: preferred, After: status.Policy})
	}
	writeMinecraftWorkspaceJSON(w, 200, map[string]any{"ok": true, "changes": changes, "review": status.PlanFingerprint, "warnings": []string{}})
}
