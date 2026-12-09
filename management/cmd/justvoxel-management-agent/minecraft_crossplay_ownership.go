package main

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
)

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
	root, err := openContentDirectory(dataPath, "mods")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for name, expected := range manifest.Artifacts {
		if !safePluginFilename(name) || len(expected) != 64 || strings.Trim(expected, "0123456789abcdef") != "" {
			return nil, errors.New("Invalid runtime mod artifact evidence")
		}
		jar, err := openPluginAt(root, name)
		if err != nil {
			return nil, errors.New("Runtime-owned mod missing or unsafe")
		}
		h := sha256.New()
		h512 := sha512.New()
		n, hashErr := io.Copy(io.MultiWriter(h, h512), io.LimitReader(jar, pluginMaxJar+1))
		ids, inspectErr := modArtifactIdentities(jar, name, server.ServerType)
		jar.Close()
		hash := hex.EncodeToString(h512.Sum(nil))
		if hashErr != nil || n <= 0 || n > pluginMaxJar || hex.EncodeToString(h.Sum(nil)) != expected || inspectErr != nil {
			return nil, errors.New("Runtime-owned mod hash or loader identity differs from ownership")
		}
		if err := verifyManagedArtifactAt(root, pluginManifestEntry{Target: "mods", Filename: name, SHA512: hash}); err != nil {
			return nil, errors.New("Runtime-owned mod changed during verification")
		}
		out = append(out, trustedModComponent{Filename: name, SHA512: hash, Size: n, IDs: ids})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Filename < out[j].Filename })
	return out, nil
}
