package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
)

var persistentOperationIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type PersistentOperationRollback struct {
	State  string `json:"state"`
	Result string `json:"result,omitempty"`
}

type PluginBatchItem struct {
	PluginBatchSelection
	Name          string                       `json:"project_name,omitempty"`
	VersionNumber string                       `json:"version_number,omitempty"`
	OperationID   string                       `json:"operation_id,omitempty"`
	Outcome       string                       `json:"outcome"`
	Stage         string                       `json:"stage,omitempty"`
	Reason        string                       `json:"reason,omitempty"`
	Rollback      *PersistentOperationRollback `json:"rollback,omitempty"`
	Recovery      string                       `json:"recovery,omitempty"`
}

type PluginBatchReport struct {
	Server          PluginServerContext `json:"server"`
	Items           []PluginBatchItem   `json:"items"`
	Selected        int                 `json:"selected_count"`
	Installed       int                 `json:"installed_count"`
	Failed          int                 `json:"failed_count"`
	Skipped         int                 `json:"skipped_count"`
	NotAttempted    int                 `json:"not_attempted_count"`
	CurrentItem     int                 `json:"current_item,omitempty"`
	Outcome         string              `json:"outcome"`
	Reason          string              `json:"reason,omitempty"`
	OriginalRuntime string              `json:"original_runtime"`
	FinalRuntime    string              `json:"final_runtime"`
	CompletedAt     string              `json:"completed_at,omitempty"`
}

type PluginBatchResolution struct {
	Installed    bool   `json:"installed"`
	RuntimeState string `json:"runtime_state"`
}

type PluginBatchFailure struct {
	Stage  string `json:"stage"`
	Reason string `json:"reason"`
}

type PersistentOperation struct {
	Batch           *PluginBatchReport          `json:"batch,omitempty"`
	BatchParent     string                      `json:"batch_parent,omitempty"`
	BatchResolution *PluginBatchResolution      `json:"batch_resolution,omitempty"`
	BatchFailure    *PluginBatchFailure         `json:"batch_failure,omitempty"`
	InstanceSetup   bool                        `json:"instance_setup,omitempty"`
	InstanceID      string                      `json:"instance_id,omitempty"`
	SchemaVersion   string                      `json:"schema_version"`
	OperationID     string                      `json:"operation_id"`
	OperationType   string                      `json:"operation_type"`
	PlanFingerprint string                      `json:"plan_fingerprint"`
	State           string                      `json:"state"`
	Stage           string                      `json:"stage"`
	Status          string                      `json:"status"`
	StartedAt       string                      `json:"started_at"`
	UpdatedAt       string                      `json:"updated_at"`
	FinishedAt      string                      `json:"finished_at,omitempty"`
	InterruptedAt   string                      `json:"interrupted_at,omitempty"`
	Rollback        PersistentOperationRollback `json:"rollback"`
}

type PersistentOperationResponse struct {
	Operation    *PersistentOperation `json:"operation"`
	CurrentStage string               `json:"current_stage,omitempty"`
}

func (c *Client) AdminOperation(ctx context.Context, session, id string) (PersistentOperationResponse, error) {
	if migrationSelectedID(ctx) != "" {
		if !persistentOperationIDPattern.MatchString(id) {
			return PersistentOperationResponse{}, errors.New("invalid operation id")
		}
		path, err := selectedMigrationPath(ctx, "/v1/admin/migration/operations/"+id)
		if err != nil {
			return PersistentOperationResponse{}, err
		}
		return c.getPersistentOperation(ctx, session, path)
	}

	if !persistentOperationIDPattern.MatchString(id) {
		return PersistentOperationResponse{}, errors.New("invalid operation id")
	}
	selected, _ := ctx.Value(maintenanceSelectionKey{}).(maintenanceSelection)
	if selected.ID != "" {
		path, err := selectedMaintenancePath(ctx, "/v1/admin/"+selected.Kind+"/operations/"+id)
		if err != nil {
			return PersistentOperationResponse{}, err
		}
		return c.getPersistentOperation(ctx, session, path)
	}
	return c.getPersistentOperation(ctx, session, "/v1/admin/operations/"+id)
}

func (c *Client) AdminCurrentSetupOperation(ctx context.Context, session string) (PersistentOperationResponse, error) {
	return c.getPersistentOperation(ctx, session, "/v1/admin/setup/current-operation")
}

func (c *Client) AdminCurrentRestoreOperation(ctx context.Context, session string) (PersistentOperationResponse, error) {
	return c.getPersistentOperation(ctx, session, "/v1/admin/restore/current-operation")
}

func (c *Client) AdminCurrentDataMigrationOperation(ctx context.Context, session string) (PersistentOperationResponse, error) {
	return c.getPersistentOperation(ctx, session, "/v1/admin/data-migration/current-operation")
}

func (c *Client) AdminCurrentMinecraftResetOperation(ctx context.Context, session string) (PersistentOperationResponse, error) {
	return c.getPersistentOperation(ctx, session, "/v1/admin/reset/minecraft/current-operation")
}

func (c *Client) AdminCurrentFactoryResetOperation(ctx context.Context, session string) (PersistentOperationResponse, error) {
	return c.getPersistentOperation(ctx, session, "/v1/admin/reset/factory/current-operation")
}

func (c *Client) AdminCurrentMigrationOperation(ctx context.Context, session string) (PersistentOperationResponse, error) {
	path, err := selectedMigrationPath(ctx, "/v1/admin/migration/current-operation")
	if err != nil {
		return PersistentOperationResponse{}, err
	}
	return c.getPersistentOperation(ctx, session, path)
}

func (c *Client) getPersistentOperation(ctx context.Context, session, path string) (PersistentOperationResponse, error) {
	var out PersistentOperationResponse
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix"+path, nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+session)
	resp, err := c.http.Do(req)
	if err != nil {
		return out, fmt.Errorf("management API unavailable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return out, ErrUnauthorized
	}
	if resp.StatusCode == http.StatusForbidden {
		return out, ErrPasswordChangeRequired
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return out, readResponseError(resp)
	}
	limit := int64(16 << 10)
	if selected, _ := ctx.Value(maintenanceSelectionKey{}).(maintenanceSelection); selected.Kind == "plugins" {
		limit = 64 << 10
	}
	if err := decodePersistentOperation(io.LimitReader(resp.Body, limit), &out); err != nil {
		return out, fmt.Errorf("management API returned invalid operation response: %w", err)
	}
	if id := migrationSelectedID(ctx); id != "" && out.Operation != nil && out.Operation.InstanceID != id {
		return PersistentOperationResponse{}, errors.New("migration instance mismatch")
	}
	selected, _ := ctx.Value(maintenanceSelectionKey{}).(maintenanceSelection)
	if selected.ID != "" && out.Operation != nil && !(out.Operation.OperationType == "minecraft_reset" && out.Operation.InstanceID == "") && out.Operation.InstanceID != selected.ID {
		return PersistentOperationResponse{}, errors.New("Minecraft operation instance mismatch")
	}
	return out, nil
}

func decodePersistentOperationResponse(reader io.Reader, target *PersistentOperationResponse) error {
	return decodePersistentOperation(io.LimitReader(reader, 16<<10), target)
}

func decodePersistentOperation(reader io.Reader, target *PersistentOperationResponse) error {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return errors.New("unexpected trailing JSON value")
		}
		return err
	}
	if op := target.Operation; op != nil {
		if !persistentOperationIDPattern.MatchString(op.OperationID) {
			return errors.New("invalid operation id in response")
		}
		if op.BatchParent != "" && (!persistentOperationIDPattern.MatchString(op.BatchParent) || op.BatchParent == op.OperationID) {
			return errors.New("invalid batch parent id in response")
		}
		if op.Batch != nil && (op.Batch.Server.InstanceID != op.InstanceID || op.OperationType != "plugin_batch_install") {
			return errors.New("batch report instance or operation type mismatch")
		}
	}
	return nil
}
