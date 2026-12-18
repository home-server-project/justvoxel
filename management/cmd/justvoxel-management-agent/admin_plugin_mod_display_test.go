package main

import (
	"bytes"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInstalledModDisplayFromExistingV1Manifest(t *testing.T) {
	data := pluginTestDataFor(t, "fabric", "1.21.8")
	mods := filepath.Join(data, "mods")
	plugins := filepath.Join(data, "plugins")
	for _, dir := range []string{mods, plugins} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	pluginTestJar(t, filepath.Join(plugins, "example.jar"), map[string]string{"plugin.yml": "name: ExamplePlugin\nversion: 2.0\n"})
	oldCatalog, oldDownload := pluginCatalogClient, pluginDownloadClient
	t.Cleanup(func() { pluginCatalogClient, pluginDownloadClient = oldCatalog, oldDownload })
	blocked := &http.Client{Transport: pluginTestTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("local inventory contacted a provider")
		return nil, nil
	})}
	pluginCatalogClient, pluginDownloadClient = blocked, blocked
	pluginsBefore, err := readPluginInventory(data)
	if err != nil || len(pluginsBefore) != 1 || pluginsBefore[0].Name != "ExamplePlugin" || pluginsBefore[0].MetadataStatus != "Metadata read" {
		t.Fatal(pluginsBefore, err)
	}

	cases := []struct {
		source, project, release, base, id, name, version, state string
	}{
		{"CurseForge", "1863976", "111", "another-corpse", "another_corpse", "Another Corpse Mod", "1.2", "installed"},
		{"Modrinth", "P7dR8mSH", "fabricrelease", "fabric-api", "fabric-api", "Fabric API", "0.130.0+1.21.8", "installed"},
		{"Modrinth", "Ha28R6CL", "kotlinrelease", "fabric-language-kotlin", "fabric-language-kotlin", "Fabric Language Kotlin", "1.13.0+kotlin.2.1.0", "installed"},
		{"CurseForge", "1869827", "222", "all-mob-heads", "all_mob_heads", "All Mob Heads", "2.0", "installed"},
		{"Modrinth", "Ohduvhlc", "veinrelease", "veinminer", "veinminer", "VeinMiner", "3.0", "installed"},
		{"Modrinth", "1eAoo2KR", "yaclrelease", "yacl", "yet_another_config_lib_v3", "YACL", "3.7.1", "installed"},
		{"Modrinth", "nameless", "namelessrelease", "no-display", "no_display", "", "$" + "{version}", "installed"},
		{"Modrinth", "changed", "changedrelease", "changed", "changed", "Changed", "1", "attention"},
		{"Modrinth", "missing", "missingrelease", "missing", "missing", "Missing", "1", "attention"},
		{"Modrinth", "unsafe", "unsaferelease", "unsafe", "unsafe", "Unsafe", "1", "attention"},
		{"Modrinth", "unverified", "unverifiedrelease", "unverified", "", "", "", "attention"},
	}
	manifest := pluginManifest{SchemaVersion: "v1"}
	for _, tc := range cases {
		filename := tc.base + ".jar"
		path := filepath.Join(mods, filename)
		descriptor, err := json.Marshal(map[string]string{"id": tc.id, "name": tc.name, "version": tc.version})
		if err != nil {
			t.Fatal(err)
		}
		pluginTestJar(t, path, map[string]string{"fabric.mod.json": string(descriptor)})
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		hash := sha512.Sum512(raw)
		entry := pluginManifestEntry{
			Target: "mods", Source: tc.source, ProjectID: tc.project, VersionID: tc.release,
			VersionNumber: "provider release", Filename: filename, SHA512: hex.EncodeToString(hash[:]),
			PluginName: "mod-" + tc.project, Requested: true, RequiredBy: []string{},
		}
		if tc.project == "P7dR8mSH" {
			entry.Requested = false
			entry.RequiredBy = []string{"CurseForge:1863976"}
		}
		manifest.Artifacts = append(manifest.Artifacts, entry)
		switch tc.base {
		case "changed":
			pluginTestJar(t, path, map[string]string{"fabric.mod.json": `{"id":"changed","name":"Replacement","version":"9"}`})
		case "missing", "unsafe":
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if tc.base == "unsafe" {
				if err := os.Symlink("fabric-api.jar", path); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if _, err := commitPluginManifest(data, nil, manifest); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(data, ".justvoxel", "plugins.json")
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	res := httptest.NewRecorder()
	surfaceTestServer(t, roleAdministrator).adminPluginsInstalled(res, pluginTestRequest(http.MethodGet, "/v1/minecraft/instances/jv-a1b2c3/plugins/installed", ""))
	var inventory pluginInventory
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &inventory) != nil || len(inventory.Plugins) != len(cases) {
		t.Fatal(res.Code, res.Body.String())
	}
	index := map[string]installedPlugin{}
	for _, item := range inventory.Plugins {
		index[item.Filename] = item
	}
	for _, tc := range cases {
		item := index[tc.base+".jar"]
		if item.Source != tc.source || item.ProjectID != tc.project || item.VersionID != tc.release || item.State != tc.state {
			t.Fatalf("%s identity/state: %+v", tc.base, item)
		}
		if tc.state == "attention" {
			if item.Name != item.Filename || item.Management != "manual" || !strings.HasPrefix(item.UpdateStatus, "Attention:") {
				t.Fatalf("%s lost attention state: %+v", tc.base, item)
			}
			continue
		}
		name, version := tc.name, tc.version
		if tc.base == "no-display" {
			name, version = item.Filename, "provider release"
		}
		if item.Name != name || item.Version != version || item.Management != "plugins" || item.MetadataStatus != "Loader descriptor verified" {
			t.Fatalf("%s display: %+v", tc.base, item)
		}
	}
	after, err := os.ReadFile(manifestPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("inventory changed the v1 ownership manifest", err)
	}
	pluginsAfter, err := readPluginInventory(data)
	if err != nil || !reflect.DeepEqual(pluginsBefore, pluginsAfter) {
		t.Fatal("plugin inventory changed", pluginsBefore, pluginsAfter, err)
	}
}

func TestManualInstalledModDescriptorDisplay(t *testing.T) {
	for _, tc := range []struct {
		label, loader, descriptor, name, version string
	}{
		{"fabric", "fabric", `{"id":"example","name":"My\u0000 Mod\u202e","version":"1.2.0-beta+mc1.21"}`, "My  Mod", "1.2.0-beta+mc1.21"},
		{"no adoption by name", "fabric", `{"id":"example","name":"Geyser-Fabric","version":"1"}`, "Geyser-Fabric", "1"},
		{"quilt", "quilt", `{"name":"Wrong","version":"9","quilt_loader":{"id":"example","version":"1.3","metadata":{"name":"Quilt Example"}}}`, "Quilt Example", "1.3"},
		{"forge", "forge", "displayName='Wrong'\n[[mods]] # Main mod\nmodId='example'\n'displayName'='Forge # Example' # comment\nversion=\"2.0\"\n[[dependencies.example]]\ndisplayName='Wrong'\nversion='9'\n", "Forge # Example", "2.0"},
		{"neoforge", "neoforge", "[[mods]]\nmodId='example'\ndisplayName=\"NeoForge \\\"Example\\\"\"\nversion='2.1+mc1.21'\n", "NeoForge \"Example\"", "2.1+mc1.21"},
		{"missing", "fabric", `{"id":"example"}`, "manual.jar", ""},
		{"wrong types", "fabric", `{"id":"example","name":{"text":"Wrong"},"version":[1]}`, "manual.jar", ""},
		{"duplicate name", "fabric", `{"id":"example","name":"First","name":"Second","version":"1"}`, "manual.jar", "1"},
		{"oversized name", "fabric", `{"id":"example","name":"` + strings.Repeat("é", 200) + `","version":"1"}`, "manual.jar", "1"},
		{"invalid quilt metadata", "quilt", `{"quilt_loader":{"id":"example","version":"1.3","metadata":[{"name":"Wrong"}]}}`, "manual.jar", "1.3"},
		{"placeholder version", "forge", "[[mods]]\nmodId='example'\ndisplayName='Forge Example'\nversion='$" + "{file.jarVersion}'\n", "Forge Example", ""},
		{"expression", "forge", "[[mods]]\nmodId='example'\ndisplayName='First' + 'Second'\nversion='2'\n", "manual.jar", "2"},
		{"array name", "forge", "[[mods]]\nmodId='example'\ndisplayName=['Wrong']\nversion='2'\n", "manual.jar", "2"},
		{"multiline description", "forge", "[[mods]]\nmodId='example'\ndescription='''\n[[mods]]\nmodId='fake'\ndisplayName='Wrong'\nversion='9'\n'''\ndisplayName='Real Name'\nversion='2.2'\n", "Real Name", "2.2"},
		{"multiline name", "neoforge", "[[mods]]\nmodId='example'\ndisplayName=\"\"\"\nIgnored\n\"\"\"\nversion='2.2'\n", "manual.jar", "2.2"},
		{"multiple mods", "forge", "[[mods]]\nmodId='example'\ndisplayName='First'\nversion='1'\n[[ 'mods' ]]\nmodId='another'\ndisplayName='Second'\n", "manual.jar", ""},
		{"duplicate version", "neoforge", "[[mods]]\nmodId='example'\ndisplayName='NeoForge Example'\nversion='1'\n\"version\"='2'\n", "NeoForge Example", ""},
		{"composite description", "forge", "[[mods]]\nmodId='example'\nextra=[ '''\n[[mods]]\nmodId='fake'\n''' ]\ndisplayName='Ambiguous'\n", "manual.jar", ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			data := t.TempDir()
			mods := filepath.Join(data, "mods")
			if err := os.Mkdir(mods, 0700); err != nil {
				t.Fatal(err)
			}
			pluginTestJar(t, filepath.Join(mods, "manual.jar"), map[string]string{modDescriptor(tc.loader): tc.descriptor})
			items, err := readModInventory(data, tc.loader)
			if err != nil || len(items) != 1 {
				t.Fatal(items, err)
			}
			item := items[0]
			if item.Name != tc.name || item.Version != tc.version || item.MetadataStatus != "Loader descriptor verified" {
				t.Fatalf("display: %+v, want name %q and version %q", item, tc.name, tc.version)
			}
			if item.Management != "manual" || item.State != "" || item.ProjectID != "" || item.VersionID != "" || !strings.HasPrefix(item.UpdateStatus, "Manual / unmanaged") {
				t.Fatalf("manual mod gained ownership: %+v", item)
			}
			if _, err := os.Stat(filepath.Join(data, ".justvoxel")); !os.IsNotExist(err) {
				t.Fatal("inventory created ownership state", err)
			}
		})
	}
}
