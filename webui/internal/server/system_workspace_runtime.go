package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"

	"github.com/home-server-project/justvoxel-webui/internal/api"
)

type systemWorkspaceRuntimeAPI interface {
	AdminRuntimeServices(context.Context, string) ([]api.RuntimeService, error)
	AdminRuntimeSnapshot(context.Context, string, string, string) (api.RuntimeSnapshot, error)
}

type systemWorkspaceRuntimeHealthAPI interface {
	AdminRuntimeHealth(context.Context, string) ([]api.RuntimeService, error)
}

var runtimeServiceID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func (a *App) writeRuntimeWorkspaceError(w http.ResponseWriter, err error, fallback string) {
	if errors.Is(err, api.ErrUnauthorized) || errors.Is(err, api.ErrPasswordChangeRequired) {
		a.writeSystemWorkspaceAPIError(w, err, fallback)
		return
	}
	status := http.StatusBadGateway
	var response *api.ResponseError
	if errors.As(err, &response) && response.StatusCode >= 400 && response.StatusCode <= 599 {
		status = response.StatusCode
	}
	writeSystemWorkspaceError(w, status, fallback)
}

func (a *App) systemWorkspaceRuntime(w http.ResponseWriter, r *http.Request) {
	session, _, ok := a.systemWorkspaceIdentity(w, r, "administrator")
	if !ok {
		return
	}
	client, ok := a.api.(systemWorkspaceRuntimeAPI)
	if !ok {
		writeSystemWorkspaceError(w, http.StatusServiceUnavailable, ui(w, "ui.b523bf4b424f"))
		return
	}
	id := r.PathValue("id")
	query, err := url.ParseQuery(r.URL.RawQuery)
	cursor := query.Get("cursor")
	if err != nil || r.ContentLength != 0 || len(query) > 1 ||
		(len(query) == 1 && (len(query["cursor"]) != 1 || cursor == "" || len(cursor) > 256)) ||
		(id == "" && len(query) != 0) || (id != "" && !runtimeServiceID.MatchString(id)) {
		writeSystemWorkspaceError(w, http.StatusBadRequest, ui(w, "runtime.invalid_request"))
		return
	}
	if id == "" {
		services, err := client.AdminRuntimeServices(r.Context(), session)
		if err != nil {
			a.writeRuntimeWorkspaceError(w, err, ui(w, "ui.b523bf4b424f"))
			return
		}
		writeSystemWorkspaceJSON(w, http.StatusOK, map[string]any{"services": services})
		return
	}
	snapshot, err := client.AdminRuntimeSnapshot(r.Context(), session, id, cursor)
	if err != nil {
		a.writeRuntimeWorkspaceError(w, err, ui(w, "ui.b523bf4b424f"))
		return
	}
	if snapshot.Service.ID != id {
		writeSystemWorkspaceError(w, http.StatusBadGateway, ui(w, "ui.b523bf4b424f"))
		return
	}
	writeSystemWorkspaceJSON(w, http.StatusOK, snapshot)
}

func (a *App) runtimeHealthWarnings(ctx context.Context, session string) []api.RuntimeService {
	client, ok := a.api.(systemWorkspaceRuntimeHealthAPI)
	if !ok {
		return nil
	}
	warnings, err := client.AdminRuntimeHealth(ctx, session)
	if err != nil {
		return nil
	}
	return warnings
}

func runtimeLoopInstances(warnings []api.RuntimeService) map[string]bool {
	instances := make(map[string]bool, len(warnings))
	for _, warning := range warnings {
		if warning.State == "restart_loop" && addServerIDPattern.MatchString(warning.InstanceID) {
			instances[warning.InstanceID] = true
		}
	}
	return instances
}
