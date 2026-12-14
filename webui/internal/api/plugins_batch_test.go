package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestPluginBatchClientContracts(t *testing.T) {
	const id = "12345678-1234-4123-8123-123456789abc"
	const child = "12345678-1234-4123-8123-123456789abd"
	const prefix = "/v1/minecraft/instances/jv-family1/plugins/"
	const review = `{"review_id":"` + id + `","server":{"instance_id":"jv-family1"},"items":[{"source":"Hangar","project_id":"91","version_id":"1","target":"plugins","outcome":"ready","project_name":"Example","version_number":"2.0"}],"sequential_maintenance_confirmation_required":true}`
	const report = `{"operation":{"instance_id":"jv-family1","operation_id":"` + id + `","operation_type":"plugin_batch_install","state":"running","batch":{"server":{"instance_id":"jv-family1"},"items":[{"operation_id":"` + child + `","outcome":"in_progress"}],"current_item":1,"selected_count":1,"outcome":"running"}}}`
	selection := PluginBatchSelection{PluginInstallRequest: PluginInstallRequest{Source: "Hangar", ProjectID: "91", VersionID: "1"}, Target: "plugins"}
	var paths []string
	client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer session" {
			t.Fatal("session not forwarded")
		}
		status, payload := http.StatusOK, report
		switch r.URL.Path {
		case prefix + "batch-install/review":
			var in PluginBatchReviewRequest
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&in) != nil ||
				!reflect.DeepEqual(in.Selections, []PluginBatchSelection{selection}) {
				t.Fatalf("invalid review request: %+v", in)
			}
			payload = review
		case prefix + "batch-install/apply":
			var in PluginBatchApplyRequest
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&in) != nil ||
				in.ReviewID != id || !in.ConfirmSequentialMaintenance {
				t.Fatalf("invalid apply request: %+v", in)
			}
			status = http.StatusAccepted
			if !in.ConfirmPlayers {
				status, payload = http.StatusConflict, `{"confirmation_required":true,"online":1,"players":["Alex"]}`
			}
		case prefix + "batch-install/" + id:
			payload = strings.TrimSuffix(report, "}") + `,"current_stage":"backup"}`
		case prefix + "operation":
			payload = `{"operation":{"instance_id":"jv-family1","operation_id":"` + child + `","operation_type":"plugin_install","state":"needs_attention","batch_parent":"` + id + `","batch_failure":{"stage":"verifying","reason":"Startup failed"}}}`
		default:
			t.Fatal("unexpected path", r.URL.Path)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
	})}}
	ctx := WithMinecraftMaintenanceInstance(context.Background(), "jv-family1", "plugins")
	out, err := client.AdminPluginBatchReview(ctx, "session", PluginBatchReviewRequest{Selections: []PluginBatchSelection{selection}})
	if err != nil || out.ReviewID != id || !out.SequentialMaintenanceConfirmationRequired || len(out.Items) != 1 ||
		out.Items[0].PluginBatchSelection != selection || out.Items[0].Name != "Example" || out.Items[0].VersionNumber != "2.0" {
		t.Fatalf("review fields lost: %+v, %v", out, err)
	}
	request := PluginBatchApplyRequest{ReviewID: id, ConfirmSequentialMaintenance: true}
	_, err = client.AdminPluginBatchApply(ctx, "session", request)
	var conflict *ResponseError
	if !errors.As(err, &conflict) || conflict.PluginBatchPlayers == nil ||
		!reflect.DeepEqual(conflict.PluginBatchPlayers.Players, []string{"Alex"}) {
		t.Fatal("new player confirmation was lost", err)
	}
	request.ConfirmPlayers = true
	for _, read := range []func() (PersistentOperationResponse, error){
		func() (PersistentOperationResponse, error) {
			return client.AdminPluginBatchApply(ctx, "session", request)
		},
		func() (PersistentOperationResponse, error) { return client.AdminPluginBatchStatus(ctx, "session", id) },
	} {
		out, err := read()
		if err != nil || out.Operation == nil || out.Operation.Batch == nil || out.Operation.OperationID != id ||
			len(out.Operation.Batch.Items) != 1 || out.Operation.Batch.Items[0].OperationID != child {
			t.Fatalf("batch or child identity lost: %+v, %v", out, err)
		}
		if paths[len(paths)-1] == prefix+"batch-install/"+id && out.CurrentStage != "backup" {
			t.Fatal("live child stage was lost", out)
		}
	}
	current, err := client.AdminCurrentPluginOperation(ctx, "session")
	if err != nil || current.Operation == nil || current.Operation.OperationID != child || current.Operation.BatchParent != id ||
		current.Operation.BatchFailure == nil || current.Operation.BatchFailure.Stage != "verifying" {
		t.Fatalf("child recovery discovery lost identity: %+v, %v", current, err)
	}
}

func TestPluginBatchClientRejectsSiblingStatus(t *testing.T) {
	const id = "12345678-1234-4123-8123-123456789abc"
	client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
			`{"operation":{"instance_id":"jv-sibling","operation_id":"` + id + `","operation_type":"plugin_batch_install"}}`))}, nil
	})}}
	ctx := WithMinecraftMaintenanceInstance(context.Background(), "jv-family1", "plugins")
	if _, err := client.AdminPluginBatchStatus(ctx, "session", id); err == nil {
		t.Fatal("sibling batch accepted")
	}
}
