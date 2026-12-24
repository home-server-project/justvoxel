package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestValidPlayitNetherNetToken(t *testing.T) {
	for _, valid := range []string{"pnx1.5327035.example_token", "12345678"} {
		if !ValidPlayitNetherNetToken(valid) {
			t.Fatalf("expected valid token %q", valid)
		}
	}
	for _, bad := range []string{"", "short", "has space token", "bad'quote12", `bad"quote12`, "bad\ntoken12"} {
		if ValidPlayitNetherNetToken(bad) {
			t.Fatalf("expected invalid token %q", bad)
		}
	}
}

func TestPlayitNetherNetRequestAndTimeout(t *testing.T) {
	var seen map[string]any
	client := &Client{http: &http.Client{
		Timeout: 10 * time.Second,
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodPost || r.URL.Path != "/v1/admin/network/remote-access/playit/nethernet" || r.Header.Get("Authorization") != "Bearer session" {
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			}
			if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
				t.Fatal(err)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"ok":true,"nethernet_ports":[19132],"restarted":["justvoxel-velocity.service"]}`)),
			}, nil
		}),
	}}

	res, err := client.PlayitNetherNet(context.Background(), "session", "save", 19132, "pnx1.5327035.secret")
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !reflect.DeepEqual(res.NetherNetPorts, []int{19132}) || !reflect.DeepEqual(res.Restarted, []string{"justvoxel-velocity.service"}) {
		t.Fatalf("unexpected result: %+v", res)
	}
	if seen["action"] != "save" || seen["port"] != float64(19132) || seen["token"] != "pnx1.5327035.secret" {
		t.Fatalf("unexpected payload: %+v", seen)
	}
	if client.http.Timeout != 10*time.Second {
		t.Fatalf("base client timeout mutated: got %v, want 10s", client.http.Timeout)
	}

	seen = nil
	if _, err := client.PlayitNetherNet(context.Background(), "session", "clear", 19132, ""); err != nil {
		t.Fatal(err)
	}
	if _, hasToken := seen["token"]; hasToken {
		t.Fatalf("clear request must omit token: %+v", seen)
	}
}
