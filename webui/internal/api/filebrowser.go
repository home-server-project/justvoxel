package api

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

type FileBrowserStatus struct {
	Availability string `json:"availability"`
	Ready        bool   `json:"ready"`
	State        string `json:"state"`
	FileBrowserVersions
}

type FileBrowserVersions struct {
	Version       string `json:"version,omitempty"`
	CachedVersion string `json:"cached_version,omitempty"`
}

type FileBrowserUpdateResult struct {
	Result string `json:"result"`
	FileBrowserVersions
}

func (c *Client) AdminFileBrowser(ctx context.Context, session string, includeVersion bool) (FileBrowserStatus, error) {
	var out FileBrowserStatus
	path := "/v1/admin/filebrowser"
	if includeVersion {
		path += "?details=version"
	}
	err := c.do(ctx, http.MethodGet, path, session, nil, &out)
	return out, err
}

type FileBrowserUpdateCheck struct {
	Availability       string `json:"availability,omitempty"`
	State              string `json:"state,omitempty"`
	UpdateAvailability string `json:"update_availability"`
	FileBrowserVersions
}

func (c *Client) AdminFileBrowserCheckUpdate(ctx context.Context, session string) (FileBrowserUpdateCheck, error) {
	client := *c.http
	client.Timeout = 17 * time.Second
	caller := &Client{http: &client}
	var out FileBrowserUpdateCheck
	err := caller.do(ctx, http.MethodGet, "/v1/admin/filebrowser/update-check", session, nil, &out)
	return out, err
}

func (c *Client) AdminFileBrowserUpdate(ctx context.Context, session string) (FileBrowserUpdateResult, error) {
	client := *c.http
	client.Timeout = 10 * time.Minute
	caller := &Client{http: &client}
	var out FileBrowserUpdateResult
	err := caller.do(ctx, http.MethodPost, "/v1/admin/filebrowser/update", session, nil, &out)
	return out, err
}

func (c *Client) AdminFileBrowserAction(ctx context.Context, session, action, availability string) error {
	switch action {
	case "start", "stop", "refresh", "availability":
	default:
		return fmt.Errorf("invalid File Browser action")
	}
	client := *c.http
	client.Timeout = 40 * time.Second
	caller := &Client{http: &client}
	return caller.do(ctx, http.MethodPost, "/v1/admin/filebrowser/"+action, session, map[string]string{"availability": availability}, nil)
}
