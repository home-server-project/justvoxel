package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// A validated receipt can identify which files need attention even when its
// artifacts cannot be verified. It confers no ownership in that case.
type runtimeModArtifactError struct {
	error
	filenames []string
}

func (e *runtimeModArtifactError) Unwrap() error { return e.error }

// The standalone cross-play receipt proves runtime ownership on Fabric and NeoForge.
func runtimeOwnedModComponents(server pluginServerContext, dataPath string) ([]trustedModComponent, error) {
	out := []trustedModComponent{}
	if server.ServerType != "fabric" && server.ServerType != "neoforge" {
		return out, nil
	}
	if !instanceIDPattern.MatchString(server.InstanceID) {
		return nil, errors.New("Runtime mod instance identity unavailable")
	}
	directory := filepath.Join(instanceRuntimes.root, server.InstanceID)
	dir, err := instanceRuntimes.privateDirectory(directory, false)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, errors.New("Unsafe runtime mod ownership directory")
	}
	defer dir.Close()
	fd, err := unix.Openat(int(dir.Fd()), "crossplay-mods.json", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ENOENT) {
		return out, nil
	}
	if err != nil {
		return nil, errors.New("Unsafe runtime mod ownership file")
	}
	file := os.NewFile(uintptr(fd), "crossplay-mods.json")
	defer file.Close()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&07777 != 0600 || st.Uid != 0 || st.Gid != 0 || st.Nlink != 1 || st.Size <= 0 || st.Size > 65536 {
		return nil, errors.New("Unsafe runtime mod ownership permissions or size")
	}
	raw, err := io.ReadAll(io.LimitReader(file, 65537))
	var manifest struct {
		Schema    int               `json:"schema"`
		Platform  string            `json:"platform"`
		Artifacts map[string]string `json:"artifacts"`
		Game      json.RawMessage   `json:"game,omitempty"`
		Loader    json.RawMessage   `json:"loader,omitempty"`
	}
	if err != nil || len(raw) > 65536 || instanceDecode(raw, &manifest) != nil || manifest.Platform != server.ServerType || manifest.Artifacts == nil || len(manifest.Artifacts) > pluginMaxArtifacts {
		return nil, errors.New("Invalid runtime mod ownership evidence")
	}
	switch manifest.Schema {
	case 1:
		if manifest.Game != nil || manifest.Loader != nil {
			return nil, errors.New("Invalid runtime mod ownership evidence")
		}
	case 2:
		// Accept existing version-bound receipts during the transition to schema 1.
		var game, loader string
		names := []string{"Geyser-NeoForge.jar", "floodgate-neoforge.jar"}
		if manifest.Platform == "fabric" {
			names = []string{"Geyser-Fabric.jar", "floodgate-fabric.jar", "fabric-api.jar"}
		}
		if json.Unmarshal(manifest.Game, &game) != nil || json.Unmarshal(manifest.Loader, &loader) != nil ||
			(!java21GameReleasePattern.MatchString(game) && !java25GameReleasePattern.MatchString(game)) ||
			!javaLoaderVersionPattern.MatchString(loader) || len(manifest.Artifacts) != len(names) {
			return nil, errors.New("Invalid runtime mod ownership evidence")
		}
		for _, name := range names {
			if _, ok := manifest.Artifacts[name]; !ok {
				return nil, errors.New("Invalid runtime mod ownership evidence")
			}
		}
	default:
		return nil, errors.New("Invalid runtime mod ownership evidence")
	}
	if bytes.HasPrefix(raw, []byte("\n\t")) {
		record, err := instanceRuntimes.readRecord(server.InstanceID)
		if err != nil || record.Storage.DataPath != dataPath || record.Runtime.Software != server.ServerType {
			return nil, errors.New("Imported runtime mod ownership binding could not be verified")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		evidence, err := instanceRuntimes.command(ctx, matrixCrossplayOwnershipHelper, "metadata", server.ServerType,
			dataPath, filepath.Join(directory, "crossplay-mods.json"), "", record.Runtime.Version, record.Runtime.LoaderVersion)
		if err != nil || string(bytes.TrimSpace(evidence)) != instanceHash(raw) {
			return nil, errors.New("Imported runtime mod ownership binding could not be verified")
		}
	}
	names := make([]string, 0, len(manifest.Artifacts))
	for name, expected := range manifest.Artifacts {
		if !safePluginFilename(name) || len(expected) != 64 || strings.Trim(expected, "0123456789abcdef") != "" {
			return nil, errors.New("Invalid runtime mod artifact evidence")
		}
		names = append(names, name)
	}
	sort.Strings(names)
	suspended, err := suspendedRuntimeMods(server.InstanceID, directory, dataPath, names)
	if err != nil {
		return nil, &runtimeModArtifactError{err, names}
	}
	root, err := openContentDirectory(dataPath, "mods")
	if err != nil {
		return nil, &runtimeModArtifactError{err, names}
	}
	defer root.Close()
	for _, name := range names {
		if slices.Contains(suspended, name) {
			continue
		}
		jar, err := openPluginAt(root, name)
		if err != nil {
			return nil, &runtimeModArtifactError{errors.New("Runtime-owned mod missing or unsafe"), names}
		}
		h := sha256.New()
		h512 := sha512.New()
		n, hashErr := io.Copy(io.MultiWriter(h, h512), io.LimitReader(jar, pluginMaxJar+1))
		ids, inspectErr := modArtifactIdentities(jar, name, server.ServerType)
		jar.Close()
		hash := hex.EncodeToString(h512.Sum(nil))
		if hashErr != nil || n <= 0 || n > pluginMaxJar || hex.EncodeToString(h.Sum(nil)) != manifest.Artifacts[name] || inspectErr != nil {
			return nil, &runtimeModArtifactError{errors.New("Runtime-owned mod hash or loader identity differs from ownership"), names}
		}
		if err := verifyManagedArtifactAt(root, pluginManifestEntry{Target: "mods", Filename: name, SHA512: hash}); err != nil {
			return nil, &runtimeModArtifactError{errors.New("Runtime-owned mod changed during verification"), names}
		}
		out = append(out, trustedModComponent{Filename: name, SHA512: hash, Size: n, IDs: ids})
	}
	return out, nil
}

// Dependency and installed-content inventory use active mods only. Network's
// verifier still checks every suspended file and its private ownership evidence.
func suspendedRuntimeMods(id, directory, dataPath string, names []string) ([]string, error) {
	if _, err := os.Lstat(filepath.Join(directory, "network-before.json")); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	record, err := instanceRuntimes.readRecord(id)
	if err != nil || record.Storage.DataPath != dataPath {
		return nil, errors.New("Network mod storage binding could not be verified")
	}
	if !record.NetworkMember {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	out, err := instanceRuntimes.command(ctx, minecraftNetworkHelper, "backend-suspension-check", id)
	var suspended []string
	if err != nil || len(out) > 256 || instanceDecode(out, &suspended) != nil {
		return nil, errors.New("Network mod suspension could not be verified")
	}
	if record.SuspendedTranslation != "" {
		if !record.validSuspension() || !slices.Equal(suspended, []string{"floodgate-" + record.Runtime.Software + ".jar"}) {
			return nil, errors.New("Translated backend suspension could not be verified")
		}
	} else if len(suspended) != 0 && len(suspended) != 2 {
		return nil, errors.New("Network mod suspension could not be verified")
	}
	for _, name := range suspended {
		if name == "fabric-api.jar" || !slices.Contains(names, name) {
			return nil, errors.New("Network mod suspension does not match runtime ownership")
		}
	}
	return suspended, nil
}
