package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"
)

type fileBrowserUpdateCheck struct {
	Availability       string `json:"availability,omitempty"`
	State              string `json:"state,omitempty"`
	UpdateAvailability string `json:"update_availability"`
	fileBrowserVersions
}

func fileBrowserDigest(raw []byte) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
}

func validFileBrowserDigest(value string) bool {
	digest, ok := strings.CutPrefix(value, "sha256:")
	if !ok || len(digest) != sha256.Size*2 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func fileBrowserManifestConfig(raw []byte) string {
	var manifest struct {
		SchemaVersion int
		Config        struct{ Digest string }
		Manifests     json.RawMessage
	}
	if json.Unmarshal(raw, &manifest) != nil || manifest.SchemaVersion != 2 ||
		len(manifest.Manifests) != 0 || !validFileBrowserDigest(manifest.Config.Digest) {
		return ""
	}
	return manifest.Config.Digest
}

func localFileBrowserImage(ctx context.Context, state string) (image, digest string) {
	ref := fileBrowserImage
	switch state {
	case "active":
		var err error
		ref, err = runningFileBrowserImage(ctx)
		if err != nil {
			return "", ""
		}
	case "inactive", "failed":
	default:
		return "", ""
	}
	output, err := fileBrowserCommand(ctx, "podman", "image", "inspect", "--format", "{{.ID}} {{.Os}} {{.Architecture}}", ref)
	fields := strings.Fields(string(output))
	if err != nil || len(fields) != 3 {
		return ref, ""
	}
	image = strings.TrimPrefix(fields[0], "sha256:")
	if fields[1] != runtime.GOOS || fields[2] != runtime.GOARCH || !validFileBrowserDigest("sha256:"+image) {
		return ref, ""
	}
	// Read the actual stored image manifest by ID. RepoDigests may also
	// contain the index digest. The manifest must describe this image ID.
	raw, err := fileBrowserCommand(ctx, "skopeo", "inspect", "--raw", "containers-storage:"+image)
	if err != nil || fileBrowserManifestConfig(raw) != "sha256:"+image {
		return image, ""
	}
	return image, fileBrowserDigest(raw)
}

// Read the channel manifest once and reuse the platform selection in
// jv_remote_platform_digest. Resolve an index to its platform manifest before
// comparing, and verify the selected config even for a single-image channel.
func remoteFileBrowserPlatformDigest(ctx context.Context) (string, error) {
	raw, err := fileBrowserCommand(ctx, "skopeo", "inspect", "--raw", "docker://"+fileBrowserImage)
	if err != nil {
		return "", err
	}
	var index struct{ Manifests []json.RawMessage }
	if json.Unmarshal(raw, &index) != nil {
		return "", nil
	}
	digest := fileBrowserDigest(raw)
	repository, _, _ := strings.Cut(fileBrowserImage, ":")
	if len(index.Manifests) != 0 {
		// Pass only the public registry index to the packaged selector. Leave
		// room under the per-argument limit and reject unexpected large indexes.
		if len(raw) >= 64*1024 {
			return "", nil
		}
		output, err := fileBrowserCommand(ctx, "/usr/bin/bash", "-c",
			`source /usr/libexec/justvoxel/mjust/update-policy.sh &&
jv_manifest_platform_digest "$1" "$2" "$3"`, "filebrowser-update-check", string(raw), runtime.GOOS, runtime.GOARCH)
		if err != nil {
			return "", err
		}
		digest = strings.TrimSpace(string(output))
		if !validFileBrowserDigest(digest) {
			return "", nil
		}
		raw, err = fileBrowserCommand(ctx, "skopeo", "inspect", "--raw", "docker://"+repository+"@"+digest)
		if err != nil {
			return "", err
		}
	}
	configDigest := fileBrowserManifestConfig(raw)
	if configDigest == "" || fileBrowserDigest(raw) != digest {
		return "", nil
	}
	config, err := fileBrowserCommand(ctx, "skopeo", "inspect", "--raw", "--config", "docker://"+repository+"@"+digest)
	if err != nil {
		return "", err
	}
	var platform struct{ OS, Architecture string }
	if fileBrowserDigest(config) != configDigest || json.Unmarshal(config, &platform) != nil ||
		platform.OS != runtime.GOOS || platform.Architecture != runtime.GOARCH {
		return "", nil
	}
	return digest, nil
}

func (s *server) fileBrowserCheckUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePrimaryAdministrator(w, r); !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	status, local := s.fileBrowserCheckSnapshot(ctx, true)
	status.UpdateAvailability = "unavailable"
	if local != "" {
		remote, err := remoteFileBrowserPlatformDigest(ctx)
		if err != nil {
			status.UpdateAvailability = "failed"
		} else if remote != "" {
			current, currentDigest := s.fileBrowserCheckSnapshot(ctx, false)
			if current.State == status.State && currentDigest == local {
				status.Availability = current.Availability
				status.UpdateAvailability = "available"
				if remote == local {
					status.UpdateAvailability = "current"
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *server) fileBrowserCheckSnapshot(ctx context.Context, includeVersions bool) (fileBrowserUpdateCheck, string) {
	var status fileBrowserUpdateCheck
	if !s.fileBrowserMu.TryLock() {
		return status, ""
	}
	defer s.fileBrowserMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	mode, err := s.store.readFileBrowserAvailability()
	if err != nil {
		return status, ""
	}
	status.Availability = mode
	state, err := fileBrowserServiceState(ctx)
	if err != nil {
		return status, ""
	}
	status.State = state
	image, digest := localFileBrowserImage(ctx, state)
	if includeVersions && image != "" {
		if state == "active" {
			status.Version = runningFileBrowserVersion(ctx, image)
		} else {
			status.CachedVersion = fileBrowserImageVersion(ctx, image)
		}
	}
	return status, digest
}
