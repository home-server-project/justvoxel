package api

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

type RuntimeService struct {
	ID         string            `json:"id"`
	Name       string            `json:"name,omitempty"`
	InstanceID string            `json:"instance_id,omitempty"`
	Software   string            `json:"software,omitempty"`
	State      string            `json:"state,omitempty"`
	Metadata   map[string]string `json:"metadata,omitempty"`
}

type RuntimeJournalEntry struct {
	Cursor    string    `json:"cursor"`
	Timestamp time.Time `json:"timestamp"`
	Message   string    `json:"message,omitempty"`
	Priority  string    `json:"priority,omitempty"`
	Omitted   bool      `json:"omitted,omitempty"`
}

type RuntimeJournal struct {
	Entries     []RuntimeJournalEntry `json:"entries"`
	Cursor      string                `json:"cursor,omitempty"`
	Unavailable bool                  `json:"unavailable,omitempty"`
	Limited     bool                  `json:"limited,omitempty"`
	Gap         bool                  `json:"gap,omitempty"`
	More        bool                  `json:"more,omitempty"`
}

type RuntimeSnapshot struct {
	Service    RuntimeService `json:"service"`
	Journal    RuntimeJournal `json:"journal"`
	Timestamp  time.Time      `json:"timestamp"`
	Release    string         `json:"release,omitempty"`
	APIVersion string         `json:"api_version"`
	BootID     string         `json:"boot_id,omitempty"`
}

func (c *Client) runtimeServices(ctx context.Context, session, endpoint string) ([]RuntimeService, error) {
	var result struct {
		Services []RuntimeService `json:"services"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/admin/runtime/"+endpoint, session, nil, &result)
	return result.Services, err
}

func (c *Client) AdminRuntimeServices(ctx context.Context, session string) ([]RuntimeService, error) {
	return c.runtimeServices(ctx, session, "services")
}

func (c *Client) AdminRuntimeHealth(ctx context.Context, session string) ([]RuntimeService, error) {
	return c.runtimeServices(ctx, session, "health")
}

func (c *Client) AdminRuntimeSnapshot(ctx context.Context, session, id, cursor string) (RuntimeSnapshot, error) {
	path := "/v1/admin/runtime/services/" + url.PathEscape(id)
	if cursor != "" {
		path += "?" + url.Values{"cursor": {cursor}}.Encode()
	}
	var result RuntimeSnapshot
	err := c.do(ctx, http.MethodGet, path, session, nil, &result)
	return result, err
}
