package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstalledRuntimeModOwnership(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("runtime ownership requires root-private evidence")
	}
	const selected = "jv-a1b2c3"
	const sibling = "jv-d4e5f6"
	const fabricAPI = "fabric-api.jar"
	fabric := map[string]string{fabricAPI: "fabric-api", "Geyser-Fabric.jar": "geyser-fabric", "floodgate-fabric.jar": "floodgate"}
	neoforge := map[string]string{"Geyser-NeoForge.jar": "geyser_neoforge", "floodgate-neoforge.jar": "floodgate"}
	apiOnly := map[string]string{fabricAPI: "fabric-api"}

	for _, tc := range []struct {
		name, platform       string
		components           map[string]string
		schema               int
		receiptOwner         string
		artifactChange       string
		genericFilename      string
		wantManagement       string
		wantAttention        bool
		wantInventoryWarning bool
	}{
		{name: "Fabric", platform: "fabric", components: fabric, schema: 1, receiptOwner: selected, wantManagement: "justvoxel"},
		{name: "NeoForge", platform: "neoforge", components: neoforge, schema: 1, receiptOwner: selected, wantManagement: "justvoxel"},
		{name: "version-bound Fabric", platform: "fabric", components: fabric, schema: 2, receiptOwner: selected, wantManagement: "justvoxel"},
		{name: "version-bound NeoForge", platform: "neoforge", components: neoforge, schema: 2, receiptOwner: selected, wantManagement: "justvoxel"},
		{name: "retained Fabric API with cross-play off", platform: "fabric", components: apiOnly, schema: 1, receiptOwner: selected, wantManagement: "justvoxel"},
		{name: "no receipt with matching filename and ID", platform: "fabric", components: fabric, wantManagement: "manual"},
		{name: "no receipt with matching ID only", platform: "fabric", components: map[string]string{"another-name.jar": "fabric-api"}, wantManagement: "manual"},
		{name: "no receipt with matching filename only", platform: "fabric", components: map[string]string{fabricAPI: "different_mod"}, wantManagement: "manual"},
		{name: "unsafe receipt permissions", platform: "fabric", components: apiOnly, schema: 1, receiptOwner: selected, artifactChange: "permissions", wantManagement: "manual", wantInventoryWarning: true},
		{name: "modified hash", platform: "fabric", components: apiOnly, schema: 1, receiptOwner: selected, artifactChange: "changed", wantManagement: "manual", wantAttention: true},
		{name: "missing artifact", platform: "fabric", components: apiOnly, schema: 1, receiptOwner: selected, artifactChange: "missing", wantManagement: "manual", wantAttention: true},
		{name: "unsafe artifact", platform: "fabric", components: apiOnly, schema: 1, receiptOwner: selected, artifactChange: "symlink", wantManagement: "manual", wantAttention: true},
		{name: "Plugins-owned Fabric API", platform: "fabric", components: apiOnly, genericFilename: fabricAPI, wantManagement: "plugins"},
		{name: "selected instance ignores sibling receipt", platform: "fabric", components: apiOnly, schema: 1, receiptOwner: sibling, wantManagement: "manual"},
		{name: "overlapping ownership of the same JAR", platform: "fabric", components: apiOnly, schema: 1, receiptOwner: selected, genericFilename: fabricAPI, wantManagement: "manual", wantAttention: true},
		{name: "overlapping loader identity in another owned JAR", platform: "fabric", components: apiOnly, schema: 1, receiptOwner: selected, genericFilename: "another-name.jar", wantManagement: "justvoxel"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game := "1.21.8"
			if tc.platform == "neoforge" {
				game = "26.3"
			}
			data := pluginTestDataFor(t, tc.platform, game)
			record, err := instanceRuntimes.readRecord(selected)
			if err != nil || record.Storage.DataPath != data || record.Runtime.BedrockEnabled {
				t.Fatal("expected isolated selected runtime with cross-play disabled", err)
			}
			mods := filepath.Join(data, "mods")
			if err := os.MkdirAll(mods, 0700); err != nil {
				t.Fatal(err)
			}
			write := func(path string, data []byte, mode os.FileMode) {
				t.Helper()
				if err := os.WriteFile(path, data, mode); err != nil {
					t.Fatal(err)
				}
			}
			hashes := map[string]string{}
			for filename, id := range tc.components {
				raw := componentModJar(t, tc.platform, id)
				write(filepath.Join(mods, filename), raw, 0644)
				sum := sha256.Sum256(raw)
				hashes[filename] = hex.EncodeToString(sum[:])
			}
			if tc.receiptOwner != "" {
				path := filepath.Join(instanceRuntimes.root, tc.receiptOwner, "crossplay-mods.json")
				receipt := map[string]any{"schema": tc.schema, "platform": tc.platform, "artifacts": hashes}
				if tc.schema == 2 {
					receipt["game"], receipt["loader"] = game, "1.0.0"
				}
				raw, err := json.Marshal(receipt)
				if err != nil {
					t.Fatal(err)
				}
				mode := os.FileMode(0600)
				if tc.artifactChange == "permissions" {
					mode = 0644
				}
				write(path, raw, mode)
				if err := os.Chown(path, 0, 0); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(path, mode); err != nil {
					t.Fatal(err)
				}
			}
			artifact := filepath.Join(mods, fabricAPI)
			switch tc.artifactChange {
			case "changed":
				write(artifact, componentModJarVersion(t, tc.platform, "fabric-api", "2"), 0644)
			case "missing", "symlink":
				if err := os.Remove(artifact); err != nil {
					t.Fatal(err)
				}
				if tc.artifactChange == "symlink" {
					if err := os.Symlink("missing.jar", artifact); err != nil {
						t.Fatal(err)
					}
				}
			}
			if tc.genericFilename != "" {
				path := filepath.Join(mods, tc.genericFilename)
				if _, exists := tc.components[tc.genericFilename]; !exists {
					write(path, componentModJar(t, tc.platform, "fabric-api"), 0644)
				}
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				hash := sha512.Sum512(raw)
				manifest := pluginManifest{SchemaVersion: "v1", Artifacts: []pluginManifestEntry{{
					Target: "mods", Source: "Modrinth", ProjectID: "P7dR8mSH", VersionID: "fabricrelease",
					VersionNumber: "1", Filename: tc.genericFilename, SHA512: hex.EncodeToString(hash[:]),
					PluginName: "fabric-api", Requested: true, RequiredBy: []string{},
				}}}
				if _, err := commitPluginManifest(data, nil, manifest); err != nil {
					t.Fatal(err)
				}
			}

			for _, path := range []string{
				filepath.Join(instanceRuntimes.root, selected, "crossplay-mods.json"),
				filepath.Join(instanceRuntimes.root, sibling, "crossplay-mods.json"),
				filepath.Join(data, ".justvoxel", "plugins.json"),
			} {
				before, err := os.ReadFile(path)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				beforeStat, statErr := os.Lstat(path)
				if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
					t.Fatal(statErr)
				}
				t.Cleanup(func() {
					after, err := os.ReadFile(path)
					if beforeStat == nil {
						if !errors.Is(err, os.ErrNotExist) {
							t.Errorf("inventory created %s", path)
						}
						return
					}
					afterStat, statErr := os.Lstat(path)
					if err != nil || statErr != nil || !bytes.Equal(before, after) || !os.SameFile(beforeStat, afterStat) ||
						beforeStat.Mode() != afterStat.Mode() || !beforeStat.ModTime().Equal(afterStat.ModTime()) {
						t.Errorf("inventory changed ownership evidence at %s", path)
					}
				})
			}
			oldCatalog, oldDownload := pluginCatalogClient, pluginDownloadClient
			t.Cleanup(func() { pluginCatalogClient, pluginDownloadClient = oldCatalog, oldDownload })
			blocked := &http.Client{Transport: pluginTestTransport(func(*http.Request) (*http.Response, error) {
				t.Fatal("local inventory contacted a provider")
				return nil, nil
			})}
			pluginCatalogClient, pluginDownloadClient = blocked, blocked

			req := pluginTestRequest(http.MethodGet, "/v1/minecraft/instances/"+selected+"/plugins/installed", "")
			if tc.receiptOwner == sibling {
				req = req.WithContext(withPluginInstance(req.Context(), sibling))
			}
			res := httptest.NewRecorder()
			surfaceTestServer(t, roleAdministrator).adminPluginsInstalled(res, req)
			var out pluginInventory
			if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &out) != nil {
				t.Fatal(res.Code, res.Body.String())
			}
			if out.Server.InstanceID != selected || (out.Server.Message != "") != tc.wantInventoryWarning {
				t.Fatalf("unexpected selected server: %+v", out.Server)
			}
			want := make(map[string]string, len(tc.components))
			for filename := range tc.components {
				want[filename] = tc.wantManagement
			}
			if tc.genericFilename != "" && tc.genericFilename != fabricAPI {
				want[tc.genericFilename] = "manual"
			}
			if len(out.Plugins) != len(want) {
				t.Fatalf("inventory: %+v, want %v", out.Plugins, want)
			}
			for _, item := range out.Plugins {
				conflict := tc.receiptOwner == selected && item.Filename == tc.genericFilename
				attention := tc.wantAttention || conflict
				if item.Management != want[item.Filename] || (item.State == "attention") != attention ||
					strings.HasPrefix(item.UpdateStatus, "Attention:") != attention ||
					(conflict && !strings.Contains(item.UpdateStatus, "evidence conflicts")) {
					t.Fatalf("unexpected inventory item: %+v", item)
				}
				if item.Management == "justvoxel" && (item.ProjectID != "" || item.MetadataStatus != "Loader descriptor verified") {
					t.Fatalf("runtime ownership changed display evidence: %+v", item)
				}
				delete(want, item.Filename)
			}
		})
	}
}

func TestInstalledBukkitOwnershipAcrossServerSoftware(t *testing.T) {
	const selected = "jv-a1b2c3"
	const sibling = "jv-d4e5f6"
	const filename = "ViaBackwards.jar"
	const main = "com.viaversion.viabackwards.BukkitPlugin"
	const descriptor = "name: ViaBackwards\nversion: 1.0\nmain: " + main + "\n"
	const projects = "MODRINTH_PROJECTS=paper:viaversion,paper:viabackwards\n"

	for _, software := range []string{"paper", "purpur", "pufferfish", "leaf", "spigot"} {
		t.Run(software, func(t *testing.T) {
			data := pluginTestDataFor(t, software, "1.21.8")
			root := filepath.Join(data, "plugins")
			if err := os.MkdirAll(root, 0700); err != nil {
				t.Fatal(err)
			}
			mainClasses := map[string]string{
				"Geyser-Spigot.jar":    "org.geysermc.geyser.platform.spigot.GeyserSpigotPlugin",
				"floodgate-spigot.jar": "org.geysermc.floodgate.SpigotPlugin",
				"ViaVersion.jar":       "com.viaversion.viaversion.ViaVersionPlugin",
			}
			for name, mainClass := range mainClasses {
				pluginTestJar(t, filepath.Join(root, name), map[string]string{
					"plugin.yml": "name: " + strings.TrimSuffix(name, ".jar") + "\nversion: 1.0\nmain: " + mainClass + "\n",
				})
			}
			jar := filepath.Join(root, filename)
			pluginTestJar(t, jar, map[string]string{"plugin.yml": descriptor})
			s := surfaceTestServer(t, roleAdministrator)
			readInstalled := func() []installedPlugin {
				t.Helper()
				req := pluginTestRequest(http.MethodGet, "/v1/minecraft/instances/"+selected+"/plugins/installed", "")
				req = req.WithContext(withPluginInstance(req.Context(), sibling))
				res := httptest.NewRecorder()
				s.adminPluginsInstalled(res, req)
				var out pluginInventory
				if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &out) != nil ||
					out.Server.InstanceID != selected || out.Server.ServerType != software || len(out.Plugins) != len(mainClasses)+1 {
					t.Fatal(res.Code, res.Body.String())
				}
				return out.Plugins
			}
			readInstalledItem := func(name string) installedPlugin {
				t.Helper()
				for _, item := range readInstalled() {
					if item.Filename == name {
						return item
					}
				}
				t.Fatalf("%s is missing from Installed", name)
				return installedPlugin{}
			}
			want := map[string]string{"Geyser-Spigot.jar": "justvoxel", "floodgate-spigot.jar": "justvoxel", "ViaVersion.jar": "justvoxel", filename: "justvoxel"}
			for _, item := range readInstalled() {
				if item.Management != want[item.Filename] {
					t.Fatalf("unexpected Bukkit ownership: %+v", item)
				}
				delete(want, item.Filename)
			}
			renamed := "renamed.jar"
			if err := os.Rename(jar, filepath.Join(root, renamed)); err != nil {
				t.Fatal(err)
			}
			if item := readInstalledItem(renamed); item.Name != "ViaBackwards" || item.Management != "justvoxel" {
				t.Fatalf("ViaBackwards descriptor identity did not survive a rename: %+v", item)
			}
			if err := os.Rename(filepath.Join(root, renamed), jar); err != nil {
				t.Fatal(err)
			}

			pluginTestJar(t, jar, map[string]string{"plugin.yml": descriptor + "main: [malformed]\n"})
			if item := readInstalledItem(filename); item.Management != "manual" {
				t.Fatalf("malformed descriptor established runtime ownership: %+v", item)
			}
			pluginTestJar(t, jar, map[string]string{"plugin.yml": descriptor})
			raw, err := os.ReadFile(jar)
			if err != nil {
				t.Fatal(err)
			}
			hash := sha512.Sum512(raw)
			entry := pluginManifestEntry{
				Target: "plugins", Source: "Modrinth", ProjectID: "plugin123", VersionID: "release1",
				VersionNumber: "1.0", Filename: filename, SHA512: hex.EncodeToString(hash[:]),
				PluginName: "ViaBackwards", Main: main, Requested: true, RequiredBy: []string{},
			}
			manifest := pluginManifest{SchemaVersion: "v1", Artifacts: []pluginManifestEntry{entry}}
			if _, err := commitPluginManifest(data, nil, manifest); err != nil {
				t.Fatal(err)
			}
			if item := readInstalledItem(filename); item.Management != "manual" || item.State != "attention" ||
				item.ProjectID != entry.ProjectID || !strings.Contains(item.UpdateStatus, "ownership evidence conflicts") {
				t.Fatalf("conflicting Plugins ownership was not surfaced: %+v", item)
			}
			pluginTestJar(t, jar, map[string]string{"plugin.yml": strings.Replace(descriptor, "version: 1.0", "version: 2.0", 1)})
			if item := readInstalledItem(filename); item.Management != "manual" || item.State != "attention" ||
				item.UpdateStatus != "Attention: JAR differs from plugin ownership manifest" {
				t.Fatalf("existing ownership attention was lost: %+v", item)
			}
			if err := os.WriteFile(jar, raw, 0600); err != nil {
				t.Fatal(err)
			}

			// Update the test fixtures' committed environment and its recorded digest.
			setEnvironment := func(id string, edit func(string) string) {
				t.Helper()
				record, err := instanceRuntimes.readRecord(id)
				if err != nil {
					t.Fatal(err)
				}
				dir, path, _ := instanceRuntimes.paths(id)
				before, err := instanceRuntimes.readPrivate(path)
				if err != nil {
					t.Fatal(err)
				}
				after := []byte(edit(string(before)))
				if bytes.Equal(before, after) {
					t.Fatal("expected test runtime configuration to change")
				}
				if err := instanceRuntimes.writePrivate(path, after, true); err != nil {
					t.Fatal(err)
				}
				record.EnvironmentSHA256 = instanceHash(after)
				if err := instanceRuntimes.writeJSON(filepath.Join(dir, "config.json"), record, true); err != nil {
					t.Fatal(err)
				}
			}
			setEnvironment(selected, func(environment string) string {
				return strings.Replace(environment, projects, "", 1)
			})
			if item := readInstalledItem(filename); item.Management != "plugins" || item.State != "enabled" || item.ProjectID != entry.ProjectID {
				t.Fatalf("absent ViaBackwards provisioning changed Plugins ownership: %+v", item)
			}
			setEnvironment(sibling, func(environment string) string {
				return strings.TrimRight(environment, "\n") + "\n" + projects
			})
			if item := readInstalledItem(filename); item.Management != "plugins" || item.State != "enabled" || item.ProjectID != entry.ProjectID {
				t.Fatalf("sibling runtime affected selected ownership: %+v", item)
			}
		})
	}
}
