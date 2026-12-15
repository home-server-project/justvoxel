package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestPluginDependencyReuse(t *testing.T) {
	t.Run("same provider keeps older compatible release", func(t *testing.T) {
		f := newPluginInstallFixture(t)
		f.addJar(t, "dependency", "old", "old.jar", "Dependency", "example.Dependency")
		f.addJar(t, "dependency", "latest", "latest.jar", "Dependency", "example.Dependency")
		latest := f.versions["latest"]
		latest.Published = "2026-11-01T00:00:00Z"
		f.versions["latest"] = latest
		owner := installedDependencyFixture(t, f, "", "plugins", "dependency", "old", "old.jar", "Dependency", "example.Dependency")
		setReuseFixtureDependencies(f, "release", pluginDependency{ProjectID: owner.ProjectID, Type: "required"})
		plan := f.plan(t)
		assertReusedDependency(t, plan, owner, "root")
	})

	t.Run("same-provider missing or disabled dependency", func(t *testing.T) {
		for _, state := range []string{"missing", "disabled"} {
			t.Run(state, func(t *testing.T) {
				f := newPluginInstallFixture(t)
				f.addJar(t, "library", "librel", "library.jar", "Dependency", "example.Dependency")
				owner := installedDependencyFixture(t, f, "", "plugins", "library", "librel", "library.jar", "Dependency", "example.Dependency")
				setReuseFixtureDependencies(f, "release", pluginDependency{ProjectID: owner.ProjectID, Type: "required"})
				active := filepath.Join(f.data, "plugins", owner.Filename)
				if state == "disabled" {
					dir, err := openDisabledPluginDirectory(f.data, true)
					if err != nil {
						t.Fatal(err)
					}
					dir.Close()
					if err := os.Rename(active, filepath.Join(f.data, ".justvoxel", "disabled-plugins", owner.Filename)); err != nil {
						t.Fatal(err)
					}
				} else if err := os.Remove(active); err != nil {
					t.Fatal(err)
				}
				server := pluginContentContext("paper")
				server.InstanceID, server.MinecraftVersion = batchTestInstance, "1.21.8"
				if plan, err := resolveProviderPluginInstallPlan(context.Background(), server, f.data, "Modrinth", "root", "release"); err == nil {
					t.Fatal("inactive dependency was treated as satisfied", plan)
				}
			})
		}
	})

	for _, loader := range []string{"fabric", "quilt", "forge", "neoforge"} {
		t.Run(loader+" descriptor match across providers", func(t *testing.T) {
			f, server := curseForgeCatalogFixture(t, loader)
			target := server.ContentKind
			addComponentRelease(t, f, loader, "localdep", "localrelease", "original.jar", "library")
			addComponentRelease(t, f, loader, "helper", "helperrelease", "helper.jar", "helper_lib")
			setReuseFixtureDependencies(f, "localrelease", pluginDependency{ProjectID: "helper", VersionID: "helperrelease", Type: "required"})
			owner := installedDependencyFixture(t, f, "Modrinth", target, "localdep", "localrelease", "original.jar", "mod-localdep", "")
			f.jars["root.jar"] = componentModJar(t, loader, "parent_mod")
			other := alternateReuseFixtureJar(t, loader, "library", "1")
			f.jars["mirror.jar"] = other
			root := curseForgeReuseFixtureFile(server, 10, 20, "root.jar", f.jars["root.jar"])
			root.Dependencies = []curseForgeDependency{{ModID: 11, Relation: 3}}
			mirror := curseForgeReuseFixtureFile(server, 11, 21, "mirror.jar", other)
			mirror.Dependencies = []curseForgeDependency{{ModID: 99, Relation: 3}} // The installed release has a different requirement.
			withReuseCurseForgeFiles(t, f, server, root, mirror)

			plan, err := resolveProviderPluginInstallPlan(context.Background(), server, f.data, "CurseForge", "10", "20")
			if err != nil || !plan.InstallAvailable || len(plan.Artifacts) != 3 {
				t.Fatal(plan, err)
			}
			assertReusedDependency(t, plan, owner, "CurseForge:10")
			if !slices.ContainsFunc(plan.Artifacts, func(a pluginInstallArtifact) bool {
				return a.ProjectID == "helper" && slices.Contains(a.RequiredBy, "localdep")
			}) {
				t.Fatal("actual release's required dependency was not resolved", plan.Artifacts)
			}
		})
	}

	t.Run("Angry Blocks reuses Modrinth Fabric API", func(t *testing.T) {
		f, server := curseForgeCatalogFixtureFor(t, "fabric", "26.4", 10267411)
		addComponentRelease(t, f, "fabric", "P7dR8mSH", "fabricApiRelease", "installed-fabric-api.jar", "fabric-api")
		version := f.versions["fabricApiRelease"]
		version.Number = "0.169.4+26.4"
		version.GameVersions = []string{"26.4"}
		f.versions[version.ID] = version
		f.jars["installed-fabric-api.jar"] = componentModJarVersion(t, "fabric", "fabric-api", version.Number)
		updateReuseFixtureModrinthHash(f, version.ID)
		owner := installedDependencyFixture(t, f, "Modrinth", "mods", version.ProjectID, version.ID, "installed-fabric-api.jar", "mod-P7dR8mSH", "")
		raw := alternateReuseFixtureJar(t, "fabric", "fabric-api", version.Number)
		f.jars["candidate-fabric-api.jar"] = raw
		f.jars["angry-blocks.jar"] = componentModJar(t, "fabric", "angry_blocks")
		root := curseForgeReuseFixtureFile(server, 1871445, 10267411, "angry-blocks.jar", f.jars["angry-blocks.jar"])
		root.Dependencies = []curseForgeDependency{{ModID: 306612, Relation: 3}}
		withReuseCurseForgeFiles(t, f, server, root, curseForgeReuseFixtureFile(server, 306612, 10273003, "candidate-fabric-api.jar", raw))

		plan, err := resolveProviderPluginInstallPlan(context.Background(), server, f.data, "CurseForge", "1871445", "10267411")
		if err != nil || !plan.InstallAvailable {
			t.Fatal(plan, err)
		}
		assertReusedDependency(t, plan, owner, "CurseForge:1871445")
		journal := f.execute(t, plan, false)
		if journal.State != operationSucceeded {
			t.Fatal(journal.Status)
		}
		manifest, _, err := readPluginManifest(f.data)
		if err != nil || len(manifest.Artifacts) != 2 {
			t.Fatal(manifest, err)
		}
		owner.RequiredBy = append(owner.RequiredBy, "CurseForge:1871445")
		if !slices.ContainsFunc(manifest.Artifacts, func(entry pluginManifestEntry) bool { return reflect.DeepEqual(entry, owner) }) {
			t.Fatal("original provider ownership or dependent relationship lost", manifest)
		}
		if _, err := resolvePluginManagePlan(context.Background(), server, f.data, "remove", owner.ProjectID, owner.Source); err == nil || !strings.Contains(err.Error(), "requires this mod") {
			t.Fatal("managed removal did not honor the cross-provider relationship", err)
		}
	})

	for _, kind := range []string{"exact pin", "different hash with pin", "incompatible version", "same title different mod ID", "modified", "missing", "unmanaged exact", "unmanaged different hash"} {
		t.Run("Modrinth to CurseForge "+kind, func(t *testing.T) {
			f, server := curseForgeCatalogFixture(t, "fabric")
			addComponentRelease(t, f, "fabric", "root", "release", "root.jar", "parent_mod")
			addComponentRelease(t, f, "fabric", "library", "candidate", "candidate.jar", "library")
			installed := f.jars["candidate.jar"]
			switch kind {
			case "different hash with pin", "unmanaged different hash":
				installed = alternateReuseFixtureJar(t, "fabric", "library", "1")
			case "incompatible version":
				installed = componentModJarVersion(t, "fabric", "library", "2")
			case "same title different mod ID":
				f.jars["candidate.jar"] = alternateReuseFixtureJar(t, "fabric", "library", "1")
				updateReuseFixtureModrinthHash(f, "candidate")
				installed = alternateReuseFixtureJar(t, "fabric", "different_library", "1")
			}
			f.jars["original.jar"] = installed
			const originalProject, originalRelease = "10", "20"
			var owner pluginManifestEntry
			if strings.HasPrefix(kind, "unmanaged") {
				if err := os.WriteFile(filepath.Join(f.data, "mods", "original.jar"), installed, 0644); err != nil {
					t.Fatal(err)
				}
			} else {
				owner = installedDependencyFixture(t, f, "CurseForge", "mods", originalProject, originalRelease, "original.jar", "mod-10", "")
			}
			withReuseCurseForgeFiles(t, f, server, curseForgeReuseFixtureFile(server, 10, 20, "original.jar", installed))
			dependency := pluginDependency{ProjectID: "library", Type: "required"}
			if strings.Contains(kind, "pin") {
				dependency.VersionID = "candidate"
			}
			if kind == "modified" || kind == "missing" {
				if kind == "modified" {
					if err := os.WriteFile(filepath.Join(f.data, "mods", "original.jar"), alternateReuseFixtureJar(t, "fabric", "library", "1"), 0644); err != nil {
						t.Fatal(err)
					}
				} else {
					if err := os.Remove(filepath.Join(f.data, "mods", "original.jar")); err != nil {
						t.Fatal(err)
					}
				}
			}
			setReuseFixtureDependencies(f, "release", dependency)
			baseDownload := pluginDownloadClient.Transport
			pluginDownloadClient.Transport = pluginTestTransport(func(r *http.Request) (*http.Response, error) {
				if kind == "exact pin" && filepath.Base(r.URL.Path) == "candidate.jar" {
					t.Fatal("provider artifact downloaded despite an exact installed match")
				}
				return baseDownload.RoundTrip(r)
			})
			plan, err := resolveProviderPluginInstallPlan(context.Background(), server, f.data, "Modrinth", "root", "release")
			switch kind {
			case "different hash with pin", "incompatible version", "modified", "unmanaged different hash":
				if err == nil {
					t.Fatal("unproven dependency satisfied", plan)
				}
			case "exact pin":
				if err != nil {
					t.Fatal(err)
				}
				assertReusedDependency(t, plan, owner, "Modrinth:root")
			case "unmanaged exact":
				if err != nil || !slices.ContainsFunc(plan.Artifacts, func(a pluginInstallArtifact) bool {
					return a.ProjectID == "library" && a.Satisfied == "Unmanaged" && a.ExistingFilename == "original.jar"
				}) {
					t.Fatal(plan, err)
				}
				if j := f.execute(t, plan, false); j.State != operationSucceeded {
					t.Fatal(j.Status)
				}
				manifest, _, err := readPluginManifest(f.data)
				if err != nil || len(manifest.Artifacts) != 1 || manifest.Artifacts[0].ProjectID != "root" {
					t.Fatal("unmanaged JAR was adopted", manifest, err)
				}
			case "missing", "same title different mod ID":
				if err != nil || len(plan.Artifacts) != 2 || slices.ContainsFunc(plan.Artifacts, func(a pluginInstallArtifact) bool { return a.Satisfied != "" }) {
					t.Fatal("different or missing installed content was considered satisfied", plan, err)
				}
			}
		})
	}

	for _, direction := range []string{"Modrinth to Hangar", "Hangar to Modrinth"} {
		t.Run(direction, func(t *testing.T) {
			f := newHangarInstallFixture(t, "paper")
			f.add(t, 2, 20, "hangar-dep.jar", "Dependency", "example.Dependency")
			f.pluginInstallFixture.addJar(t, "mrdep", "mrdepver", "modrinth-dep.jar", "Dependency", "example.Dependency")
			f.jars["modrinth-dep.jar"] = f.jars["hangar-dep.jar"]
			updateReuseFixtureModrinthHash(f.pluginInstallFixture, "mrdepver")
			base := pluginCatalogClient.Transport
			pluginCatalogClient.Transport = pluginTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "api.modrinth.com" {
					return base.RoundTrip(r)
				}
				parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/"), "/")
				var payload any
				switch parts[0] {
				case "version":
					payload = f.versions[parts[1]]
				case "project":
					payload = map[string]any{"id": parts[1], "title": "Dependency", "loaders": []string{"paper"}}
					if len(parts) == 3 {
						payload = []pluginCatalogVersion{f.versions["mrdepver"]}
					}
				}
				return reuseFixtureResponse(payload)
			})
			server := pluginContentContext("paper")
			server.InstanceID, server.MinecraftVersion = batchTestInstance, "1.21.8"
			if direction == "Modrinth to Hangar" {
				owner := installedDependencyFixture(t, f.pluginInstallFixture, "Hangar", "plugins", "2", "20", "hangar-dep.jar", "Dependency", "example.Dependency")
				setReuseFixtureDependencies(f.pluginInstallFixture, "release", pluginDependency{ProjectID: "mrdep", Type: "required"})
				plan, err := resolveProviderPluginInstallPlan(context.Background(), server, f.data, "Modrinth", "root", "release")
				if err != nil {
					t.Fatal(err)
				}
				assertReusedDependency(t, plan, owner, "Modrinth:root")
			} else {
				owner := installedDependencyFixture(t, f.pluginInstallFixture, "Modrinth", "plugins", "mrdep", "mrdepver", "modrinth-dep.jar", "Dependency", "example.Dependency")
				parent := f.releases["1"]
				dependency := int64(2)
				parent.PluginDependencies["PAPER"] = []hangarDependency{{ProjectID: &dependency, Required: true, Name: "Dependency"}}
				f.releases["1"] = parent
				plan, err := resolveProviderPluginInstallPlan(context.Background(), server, f.data, "Hangar", "1", "10")
				if err != nil {
					t.Fatal(err)
				}
				assertReusedDependency(t, plan, owner, "Hangar:1")
			}
		})
	}

	t.Run("loader version constraints", func(t *testing.T) {
		for _, test := range []struct {
			loader, descriptor string
		}{
			{"fabric", `{"id":"parent","depends":{"library":"=1.0"}}`},
			{"quilt", `{"quilt_loader":{"id":"parent","depends":[{"id":"library","versions":"=1.0"}]}}`},
			{"forge", "[[dependencies.parent]]\nmodId='library'\nmandatory=true\nversionRange='[1.0]'\n"},
			{"neoforge", "[[dependencies.parent]]\nmodId='library'\ntype='required'\nversionRange='[1.0]'\n"},
		} {
			for _, version := range []string{"1.0", "2.0"} {
				allowed, known, constrained := modDependencyVersion([]byte(test.descriptor), test.loader, pluginDependencyIdentity{IDs: []string{"library"}, Version: version})
				if !known || !constrained || allowed != (version == "1.0") {
					t.Fatal(test.loader, version, allowed, known, constrained)
				}
			}
		}
	})

	t.Run("shared dependency and rollback", func(t *testing.T) {
		f, server := curseForgeCatalogFixture(t, "paper")
		f.addJar(t, "shared", "sharedrel", "shared.jar", "Dependency", "example.Dependency")
		f.addJar(t, "middle", "middlerel", "middle.jar", "Middle", "example.Middle")
		owner := installedDependencyFixture(t, f, "CurseForge", "plugins", "10", "20", "shared.jar", "Dependency", "example.Dependency")
		withReuseCurseForgeFiles(t, f, server, curseForgeReuseFixtureFile(server, 10, 20, "shared.jar", f.jars["shared.jar"]))
		setReuseFixtureDependencies(f, "release", pluginDependency{ProjectID: "middle", Type: "required"}, pluginDependency{ProjectID: "shared", Type: "required"})
		setReuseFixtureDependencies(f, "middlerel", pluginDependency{ProjectID: "shared", Type: "required"})
		plan := f.plan(t)
		assertReusedDependency(t, plan, owner, "Modrinth:root", "Modrinth:middle")
		_, before, err := readPluginManifest(f.data)
		if err != nil {
			t.Fatal(err)
		}
		f.failVerify = true
		if j := f.execute(t, plan, false); j.State != operationRolledBack || !f.backup {
			t.Fatal(j.Status)
		}
		_, after, err := readPluginManifest(f.data)
		raw, readErr := os.ReadFile(filepath.Join(f.data, "plugins", owner.Filename))
		if err != nil || readErr != nil || !bytes.Equal(before, after) || !bytes.Equal(raw, f.jars["shared.jar"]) {
			t.Fatal("rollback changed preexisting dependency ownership or file", err, readErr)
		}
	})

	t.Run("dependency changed between Review and Apply", func(t *testing.T) {
		f, server := curseForgeCatalogFixture(t, "paper")
		f.addJar(t, "shared", "sharedrel", "shared.jar", "Dependency", "example.Dependency")
		owner := installedDependencyFixture(t, f, "CurseForge", "plugins", "10", "20", "shared.jar", "Dependency", "example.Dependency")
		withReuseCurseForgeFiles(t, f, server, curseForgeReuseFixtureFile(server, 10, 20, "shared.jar", f.jars["shared.jar"]))
		setReuseFixtureDependencies(f, "release", pluginDependency{ProjectID: "shared", Type: "required"})
		plan := f.plan(t)
		assertReusedDependency(t, plan, owner, "Modrinth:root")
		if err := os.Remove(filepath.Join(f.data, "plugins", owner.Filename)); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(pluginInstallApplyRequest{ProjectID: "root", VersionID: "release", PlanFingerprint: plan.Fingerprint})
		response := httptest.NewRecorder()
		f.s.adminPluginInstall(response, pluginTestRequest(http.MethodPost, "/", string(body)))
		if response.Code != http.StatusConflict || f.backup {
			t.Fatal(response.Code, response.Body.String())
		}
	})

	t.Run("sequential batch reuses earlier cross-provider installation", func(t *testing.T) {
		f, server := curseForgeCatalogFixture(t, "paper")
		oldExclusion := instanceRestoreExclusionPath
		instanceRestoreExclusionPath = filepath.Join(t.TempDir(), "restore-exclusion.lock")
		t.Cleanup(func() { instanceRestoreExclusionPath = oldExclusion })
		f.addJar(t, "localdep", "mirrorrel", "p1.jar", "Plugin1", "example.Plugin1")
		f.addJar(t, "p2", "v2", "p2.jar", "Plugin2", "example.Plugin2")
		setReuseFixtureDependencies(f, "v2", pluginDependency{ProjectID: "localdep", Type: "required"})
		withReuseCurseForgeFiles(t, f, server, curseForgeReuseFixtureFile(server, 10, 20, "p1.jar", f.jars["p1.jar"]))
		batchTestStartup(t, f, "", false)
		selections := []pluginBatchSelection{
			{pluginInstallRequest{Source: "CurseForge", ProjectID: "10", VersionID: "20"}, "plugins"},
			{pluginInstallRequest{Source: "Modrinth", ProjectID: "p2", VersionID: "v2"}, "plugins"},
		}
		id, _ := batchTestReview(t, f, selections)
		_, lock := batchTestBegin(t, f, id)
		f.s.runPluginBatch(id, lock, false, session{})
		batchTestResult(t, f, id, "completed_successfully", "installed", "installed")
		manifest, _, err := readPluginManifest(f.data)
		if err != nil || len(manifest.Artifacts) != 2 || !slices.ContainsFunc(manifest.Artifacts, func(e pluginManifestEntry) bool {
			return e.Source == "CurseForge" && e.ProjectID == "10" && slices.Contains(e.RequiredBy, "Modrinth:p2")
		}) {
			t.Fatal("batch lost original owner or dependency edge", manifest, err)
		}
	})
}

func installedDependencyFixture(t *testing.T, f *pluginInstallFixture, source, target, project, release, name, identity, main string) pluginManifestEntry {
	t.Helper()
	raw := f.jars[name]
	if err := os.WriteFile(filepath.Join(f.data, target, name), raw, 0644); err != nil {
		t.Fatal(err)
	}
	version := "1.0"
	if v, ok := f.versions[release]; ok {
		version = v.Number
	}
	sum := sha512.Sum512(raw)
	owner := pluginManifestEntry{
		Source: source, Target: target, ProjectID: project, VersionID: release, VersionNumber: version,
		Filename: name, SHA512: hex.EncodeToString(sum[:]), PluginName: identity, Main: main,
		Requested: true, RequiredBy: []string{},
	}
	if _, err := commitPluginManifest(f.data, nil, pluginManifest{SchemaVersion: "v1", Artifacts: []pluginManifestEntry{owner}}); err != nil {
		t.Fatal(err)
	}
	return owner
}

func assertReusedDependency(t *testing.T, plan pluginInstallPlan, owner pluginManifestEntry, parents ...string) {
	t.Helper()
	count := 0
	for _, a := range plan.Artifacts {
		if pluginArtifactKey(a) == pluginIdentity(owner.Source, owner.ProjectID) && a.Satisfied != "" && a.ExistingFilename == owner.Filename && a.ExistingHash == owner.SHA512 && reflect.DeepEqual(a.ExistingOwner, &owner) {
			count++
			for _, parent := range parents {
				if !slices.Contains(a.RequiredBy, parent) {
					t.Fatal("dependent relationship missing", parent, a)
				}
			}
		}
	}
	if count != 1 {
		t.Fatal("expected exactly one plan entry for the original owner", owner, plan.Artifacts)
	}
}

func setReuseFixtureDependencies(f *pluginInstallFixture, release string, dependencies ...pluginDependency) {
	version := f.versions[release]
	version.Dependencies = dependencies
	f.versions[release] = version
}

func updateReuseFixtureModrinthHash(f *pluginInstallFixture, release string) {
	version := f.versions[release]
	raw := f.jars[version.Files[0].Filename]
	sum := sha512.Sum512(raw)
	version.Files[0].Hashes.SHA512 = hex.EncodeToString(sum[:])
	version.Files[0].Size = int64(len(raw))
	f.versions[release] = version
}

func alternateReuseFixtureJar(t *testing.T, loader, id, version string) []byte {
	t.Helper()
	var descriptor string
	switch loader {
	case "fabric":
		descriptor = `{"schemaVersion":1,"id":"` + id + `","version":"` + version + `","environment":"*","name":"Shared library"}`
	case "quilt":
		descriptor = `{"quilt_loader":{"id":"` + id + `","version":"` + version + `"}}`
	default:
		descriptor = "[[mods]]\nmodId='" + id + "'\nversion='" + version + "'\n"
	}
	return hangarTestJar(t, map[string]string{modDescriptor(loader): descriptor, "extra.txt": "alternate provider build"})
}

func curseForgeReuseFixtureFile(server pluginServerContext, project, release int64, filename string, raw []byte) curseForgeFile {
	_, loader := curseForgeLoader(server)
	if loader == "" {
		loader = "Bukkit"
	}
	file := curseForgeFile{ModID: project, ID: release, Game: 1, Available: true, Release: 1, Status: 4,
		Filename: filename, Size: int64(len(raw)), DisplayName: "Release 1", GameVersions: []string{server.MinecraftVersion, loader, "Server"},
		URL: "https://edge.forgecdn.net/files/1234/567/" + filename}
	sum := sha1.Sum(raw)
	file.Hashes = append(file.Hashes, struct {
		Value string `json:"value"`
		Algo  int    `json:"algo"`
	}{hex.EncodeToString(sum[:]), 1})
	return file
}

func withReuseCurseForgeFiles(t *testing.T, f *pluginInstallFixture, server pluginServerContext, files ...curseForgeFile) {
	t.Helper()
	base := curseForgeClient.Transport
	curseForgeClient.Transport = pluginTestTransport(func(r *http.Request) (*http.Response, error) {
		p, ok := strings.CutPrefix(r.URL.Path, "/v1/mods/")
		if !ok {
			return base.RoundTrip(r)
		}
		parts := strings.Split(p, "/")
		var releases []curseForgeFile
		for _, file := range files {
			if strconv.FormatInt(file.ModID, 10) == parts[0] {
				releases = append(releases, file)
			}
		}
		if len(releases) == 0 {
			return nil, errors.New("unknown fixture project")
		}
		switch len(parts) {
		case 1:
			class := int64(5)
			if server.ContentKind == "mods" {
				class = 6
			}
			return reuseFixtureResponse(map[string]any{"data": curseForgeProject{ID: releases[0].ModID, Game: 1, Class: class, Name: "Fixture project"}})
		case 2:
			return reuseFixtureResponse(map[string]any{"data": releases, "pagination": curseForgePagination{0, 25, len(releases), len(releases)}})
		case 3:
			for _, release := range releases {
				if parts[2] == strconv.FormatInt(release.ID, 10) {
					return reuseFixtureResponse(map[string]any{"data": release})
				}
			}
		}
		return nil, errors.New("unknown fixture release")
	})
	pluginDownloadClient.Transport = pluginTestTransport(func(r *http.Request) (*http.Response, error) {
		raw, ok := f.jars[filepath.Base(r.URL.Path)]
		if !ok {
			return nil, errors.New("unknown fixture JAR")
		}
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(raw)), Body: io.NopCloser(bytes.NewReader(raw))}, nil
	})
}

func reuseFixtureResponse(payload any) (*http.Response, error) {
	raw, err := json.Marshal(payload)
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(raw))}, err
}
