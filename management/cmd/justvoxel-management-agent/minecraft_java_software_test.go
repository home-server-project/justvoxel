package main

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

func TestJavaServerCapabilities(t *testing.T) {
	for _, tc := range []struct {
		software, upstream     string
		plugins, mods, managed bool
	}{
		{"paper", "PAPER", true, false, true},
		{"purpur", "PURPUR", true, false, true},
		{"pufferfish", "PUFFERFISH", true, false, true},
		{"leaf", "LEAF", true, false, true},
		{"vanilla", "VANILLA", false, false, false},
		{"spigot", "SPIGOT", true, false, false},
		{"forge", "FORGE", false, true, false},
		{"neoforge", "NEOFORGE", false, true, false},
		{"fabric", "FABRIC", false, true, false},
		{"quilt", "QUILT", false, true, false},
	} {
		c, ok := javaServerSoftware(tc.software)
		if !ok || !validSetupServerType(tc.software) || c.Type != tc.upstream || c.BukkitPlugins != tc.plugins || c.ModLoader != tc.mods || c.PluginsWorkspace != (tc.plugins) || c.ManagedCrossplay != (tc.software == "paper" || tc.software == "purpur" || tc.software == "pufferfish" || tc.software == "leaf" || tc.software == "spigot" || tc.software == "fabric" || tc.software == "neoforge") {
			t.Fatalf("capabilities for %s: %#v", tc.software, c)
		}
		if instanceDefaultName(tc.software) != "JV "+c.Name {
			t.Fatalf("default name for %s", tc.software)
		}
		for _, target := range []string{"paper", "purpur", "pufferfish", "leaf", "vanilla", "spigot", "forge", "neoforge", "fabric", "quilt", "bedrock"} {
			want := tc.software == target || tc.managed && (target == "paper" || target == "purpur" || target == "pufferfish" || target == "leaf")
			if javaServerAllowsSwitch(tc.software, target) != want {
				t.Fatalf("unsafe switch %s -> %s", tc.software, target)
			}
		}
	}
	if !validSetupServerType("bedrock") {
		t.Fatal("Bedrock must be a valid JustVoxel server type")
	}
	if _, ok := javaServerSoftware("bedrock"); ok {
		t.Fatal("Bedrock must not have Java server capabilities")
	}
	if !javaServerAllowsSwitch("bedrock", "bedrock") {
		t.Fatal("Bedrock must allow retaining its server type")
	}
	if javaServerAllowsSwitch("bedrock", "paper") || javaServerAllowsSwitch("paper", "bedrock") {
		t.Fatal("Bedrock and Java server types must not allow switching between each other")
	}
	for _, unknown := range []string{"", "SPIGOT", "bukkit", "future"} {
		if validSetupServerType(unknown) || javaServerAllowsSwitch(unknown, unknown) {
			t.Fatalf("accepted unknown software %q", unknown)
		}
	}
}

func TestJavaServerSelectionRequiresExplicitCompatiblePins(t *testing.T) {
	for _, software := range []string{"spigot", "forge", "neoforge", "fabric", "quilt"} {
		loader, image := "0.16.10", "java21"
		if software == "spigot" {
			loader, image = "", "java21-jdk"
		}
		for _, game := range []string{"1.20.5", "1.20.6", "1.21", "1.21.11", "26.1", "26.1.1", "26.2"} {
			selectedImage := image
			if strings.HasPrefix(game, "26.") {
				selectedImage = strings.Replace(image, "21", "25", 1)
			}
			if err := validateJavaServerSelection(software, "pinned", game, loader, selectedImage, false); err != nil {
				t.Fatalf("%s %s: %v", software, game, err)
			}
		}
		for _, bad := range []struct {
			policy, game, loader, image string
			bedrock                     bool
		}{
			{"latest", "1.21.1", loader, image, false},
			{"recommended", "1.21.1", loader, image, false},
			{"", "1.21.1", loader, image, false},
			{"pinned", "LATEST", loader, image, false},
			{"pinned", "1.21.1-pre1", loader, image, false},
			{"pinned", "1.20.1", loader, image, false},
			{"pinned", "26.1", loader, image, false},
			{"pinned", "1.20.4", loader, image, false},
			{"pinned", "1.20.7", loader, image, false},
			{"pinned", "1.21.12", loader, image, false},
			{"pinned", "1.21.1", loader, "stable", false},
			{"pinned", "1.21.1", loader, "java25", false},
		} {
			if validateJavaServerSelection(software, bad.policy, bad.game, bad.loader, bad.image, bad.bedrock) == nil {
				t.Fatalf("%s accepted %#v", software, bad)
			}
		}
		java25Image := "java25"
		wrongImage := "java25-jdk"
		if software == "spigot" {
			java25Image, wrongImage = "java25-jdk", "java25"
		}
		if validateJavaServerSelection(software, "pinned", "26.1", loader, wrongImage, false) == nil {
			t.Fatal("accepted incorrect JDK image selection")
		}
		for _, policy := range []string{"", "latest", "recommended"} {
			if validateJavaServerSelection(software, policy, "26.1", loader, java25Image, false) == nil {
				t.Fatal("accepted unpinned 26.x selection")
			}
		}
		for _, game := range []string{"26.1-snapshot-1", "26.1-pre-1", "26.1-rc-1", "26w01a", "26", "26.0", "26.01", "26.1.01", "26.1.1.1", "27.1", "1.21.999999999999999999999999999999"} {
			if validateJavaServerSelection(software, "pinned", game, loader, java25Image, false) == nil {
				t.Fatalf("accepted game version %q", game)
			}
		}
		if (software == "forge" || software == "quilt") && validateJavaServerSelection(software, "pinned", "26.1", loader, java25Image, true) == nil {
			t.Fatal("accepted managed Bedrock for 26.x")
		}
		if software != "spigot" {
			for _, game := range []string{"1.21.1", "26.1"} {
				selectedImage := image
				if game == "26.1" {
					selectedImage = java25Image
				}
				for _, bad := range []string{"", "latest", "recommended", "beta", "0.16.10\nTYPE=PAPER", "https://example.org/loader.jar"} {
					if validateJavaServerSelection(software, "pinned", game, bad, selectedImage, false) == nil {
						t.Fatalf("accepted loader %q", bad)
					}
				}
			}
		}
	}
	// Deployed types retain their original version and image policies.
	for _, software := range []string{"paper", "purpur", "vanilla"} {
		for _, policy := range []string{"", "latest", "recommended", "pinned"} {
			if err := validateJavaServerSelection(software, policy, "LATEST", "", "stable", false); err != nil {
				t.Fatal(err)
			}
		}
		if validateJavaServerSelection(software, "pinned", "1.21.1", "0.16.10", "stable", false) == nil {
			t.Fatal("loader accepted on non-loader software")
		}
	}
}

func TestNewJavaRuntimeIsolationAndIntegrations(t *testing.T) {
	for _, software := range []string{"spigot", "forge", "neoforge", "fabric", "quilt"} {
		for _, version := range []string{"1.21.1", "26.1"} {
			t.Run(software+"/"+version, func(t *testing.T) {
				store, ctx, configs := instanceRuntimeFixture(t)
				baseline, err := store.renderInstanceRuntimes(ctx, configs)
				if err != nil {
					t.Fatal(err)
				}
				c := &configs[0]
				c.Software, c.VersionPolicy, c.Version, c.ImageTag = software, "pinned", version, "java21"
				c.LoaderVersion = "0.16.10"
				if software == "spigot" {
					c.LoaderVersion, c.ImageTag = "", "java21-jdk"
				}
				if version == "26.1" {
					c.ImageTag = strings.Replace(c.ImageTag, "21", "25", 1)
				}
				if software == "neoforge" {
					c.LoaderVersion = "21.1.172"
					if version == "26.1" {
						c.LoaderVersion = "26.1.0.5-beta"
					}
				}
				files, err := store.renderInstanceRuntimes(ctx, configs)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(files[1], baseline[1]) {
					t.Fatal("another instance changed")
				}
				env, quadlet := string(files[0].Environment), string(files[0].Quadlet)
				if !strings.Contains(env, "TYPE="+strings.ToUpper(software)+"\n") || !strings.Contains(env, "VERSION="+version+"\n") || !strings.Contains(quadlet, "itzg/minecraft-server:"+c.ImageTag) {
					t.Fatal("missing exact software/game selection")
				}
				for _, forbidden := range []string{"MODRINTH_PROJECTS=", "MODRINTH_ALLOWED_VERSION_TYPE=", "PAPER_CHANNEL=", "GEYSER", "FLOODGATE", "PLUGINS="} {
					if strings.Contains(env, forbidden) && !(software == "spigot" && (forbidden == "MODRINTH_PROJECTS=" || forbidden == "MODRINTH_ALLOWED_VERSION_TYPE=")) {
						t.Fatalf("new type gained integration %s", forbidden)
					}
				}
				if (strings.Contains(quadlet, "instance-crossplay-start") != javaServerCrossplay(software)) || (!javaServerCrossplay(software) && !strings.Contains(quadlet, "validate-instance-start-memory "+c.ID)) || !strings.Contains(quadlet, "Volume="+files[0].DataPath+":/data:Z") {
					t.Fatal("incorrect startup isolation")
				}
				capability, _ := javaServerSoftware(software)
				if software == "spigot" {
					if !strings.Contains(env, "BUILD_FROM_SOURCE=TRUE\n") || strings.Contains(env, "DOWNLOAD_URL=") {
						t.Fatal("Spigot must build with BuildTools")
					}
				} else if !strings.Contains(env, capability.LoaderEnvironment+"="+c.LoaderVersion+"\n") {
					t.Fatal("missing loader pin")
				}
				// Deployed runtime records may still decode an independent timezone.
				if err := json.Unmarshal([]byte(`{"timezone":"UTC"}`), c); err != nil {
					t.Fatal(err)
				}
				if c.Timezone != "UTC" {
					t.Fatal("legacy runtime timezone did not decode")
				}
				settings := instancePublicSettings(*c)
				roundTrip := settings.runtime(c.ID, c.UID, c.GID, c.RCONPassword)
				if settings.LoaderVersion != c.LoaderVersion || roundTrip.LoaderVersion != c.LoaderVersion {
					t.Fatalf("loader pin changed: public %q, round trip %q, want %q", settings.LoaderVersion, roundTrip.LoaderVersion, c.LoaderVersion)
				}
				if settings.Timezone != "" || roundTrip.Timezone != "" {
					t.Fatal("legacy timezone carried forward as an independent per-server setting")
				}
				publicJSON, err := json.Marshal(settings)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(publicJSON), `"timezone"`) {
					t.Fatal("public settings expose an independent timezone")
				}
				for _, field := range []struct {
					name                   string
					public, restored, want any
				}{
					{"Software", settings.Software, roundTrip.Software, c.Software},
					{"Version", settings.Version, roundTrip.Version, c.Version},
					{"ImageTag", settings.ImageTag, roundTrip.ImageTag, c.ImageTag},
					{"JavaPort", settings.JavaPort, roundTrip.JavaPort, c.JavaPort},
					{"JavaMemory", settings.JavaMemory, roundTrip.JavaMemory, c.JavaMemory},
					{"ContainerMemory", settings.ContainerMemory, roundTrip.ContainerMemory, c.ContainerMemory},
					{"VersionPolicy", settings.VersionPolicy, roundTrip.VersionPolicy, c.VersionPolicy},
					{"PaperChannel", settings.PaperChannel, roundTrip.PaperChannel, c.PaperChannel},
					{"StartOnBoot", settings.StartOnBoot, roundTrip.StartOnBoot, c.StartOnBoot},
					{"EULAAccepted", settings.EULAAccepted, roundTrip.EULAAccepted, c.EULAAccepted},
					{"BedrockEnabled", settings.BedrockEnabled, roundTrip.BedrockEnabled, c.BedrockEnabled},
					{"BedrockPort", settings.BedrockPort, roundTrip.BedrockPort, c.BedrockPort},
					{"BedrockTCPPort", settings.BedrockTCPPort, roundTrip.BedrockTCPPort, c.BedrockTCPPort},
					{"BedrockUDPStart", settings.BedrockUDPStart, roundTrip.BedrockUDPStart, c.BedrockUDPStart},
					{"BedrockUDPEnd", settings.BedrockUDPEnd, roundTrip.BedrockUDPEnd, c.BedrockUDPEnd},
					{"GameMode", settings.GameMode, roundTrip.GameMode, c.GameMode},
					{"Difficulty", settings.Difficulty, roundTrip.Difficulty, c.Difficulty},
					{"MaxPlayers", settings.MaxPlayers, roundTrip.MaxPlayers, c.MaxPlayers},
					{"Whitelist", settings.Whitelist, roundTrip.Whitelist, c.Whitelist},
					{"EnforceWhitelist", settings.EnforceWhitelist, roundTrip.EnforceWhitelist, c.EnforceWhitelist},
					{"MOTD", settings.MOTD, roundTrip.MOTD, c.MOTD},
				} {
					if field.public != field.want || field.restored != field.want {
						t.Errorf("%s changed: public %v, round trip %v, want %v", field.name, field.public, field.restored, field.want)
					}
				}
				c.BedrockEnabled, c.BedrockPort = true, 19132
				if _, err := store.renderInstanceRuntimes(ctx, configs); (err == nil) != javaServerCrossplay(software) {
					t.Fatal("incorrect managed Bedrock capability")
				}
			})
		}
	}
}

func TestJavaLoaderPlanFingerprintAndRuntimePropagation(t *testing.T) {
	var plan adminSetupPlanResponse
	if err := json.Unmarshal([]byte(validAdminSetupPlanResponse), &plan); err != nil {
		t.Fatal(err)
	}
	plan.Normalized.Minecraft.ServerType = "fabric"
	plan.Normalized.Minecraft.VersionPolicy = "pinned"
	plan.Normalized.Minecraft.Version = "1.21.1"
	plan.Normalized.Minecraft.ImageTag = "java21"
	plan.Normalized.Minecraft.LoaderVersion = "0.16.10"
	plan.Normalized.Server.BedrockEnabled = false
	first, err := adminSetupPlanFingerprint(plan.SchemaVersion, plan.Normalized, plan.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	plan.Normalized.Minecraft.LoaderVersion = "0.16.11"
	second, err := adminSetupPlanFingerprint(plan.SchemaVersion, plan.Normalized, plan.Requirements)
	if err != nil || first == second {
		t.Fatal("loader selection is not bound to the reviewed plan")
	}
	op := operationJournal{OperationType: operationTypeSetup, OperationID: "12345678-1234-4234-8234-123456789abc", PlanFingerprint: second}
	request, err := setupRuntimeRequestForOperation(op, plan.Normalized)
	if err != nil || request.Minecraft.LoaderVersion != "0.16.11" || !request.InstanceOnly {
		t.Fatalf("loader lost at runtime boundary: %v", err)
	}
}

func TestNewJavaSelectionRejectedBeforePlanningHelper(t *testing.T) {
	previous := runAdminSetupPlanHelper
	t.Cleanup(func() { runAdminSetupPlanHelper = previous })
	runAdminSetupPlanHelper = func(context.Context, []byte) ([]byte, error) {
		t.Fatal("unsafe request reached planner")
		return nil, nil
	}
	for _, software := range []string{"spigot", "forge", "neoforge", "fabric", "quilt"} {
		var request adminSetupPlanRequest
		if err := json.Unmarshal([]byte(validAdminSetupPlanRequest), &request); err != nil {
			t.Fatal(err)
		}
		request.Minecraft.ServerType = software
		if _, failure := authoritativeAdminSetupPlan(context.Background(), request); failure == nil {
			t.Fatalf("unsafe %s request accepted", software)
		}
	}
}

func TestPaperForkRuntimeAndPluginCompatibility(t *testing.T) {
	for _, software := range []string{"pufferfish", "leaf"} {
		store, ctx, configs := instanceRuntimeFixture(t)
		configs[0].Software = software
		configs[0].LoaderVersion = ""
		if software == "pufferfish" {
			configs[0].Version = "1.21.10"
			if _, err := store.renderInstanceRuntimes(ctx, configs); err == nil {
				t.Fatal("rendered unpinned Pufferfish")
			}
			configs[0].PufferfishBuild = 39
		}
		files, err := store.renderInstanceRuntimes(ctx, configs)
		if err != nil {
			t.Fatal(err)
		}
		env := string(files[0].Environment)
		if !strings.Contains(env, "TYPE="+strings.ToUpper(software)+"\n") || !strings.Contains(env, "VERSION="+configs[0].Version+"\n") || !strings.Contains(env, "MODRINTH_PROJECTS=paper:viaversion,paper:viabackwards") {
			t.Fatalf("missing native runtime/capabilities: %s", env)
		}
		if software == "pufferfish" {
			if !strings.Contains(env, "PUFFERFISH_BUILD=39\nPUFFERFISH_CONFIG_REPO=\n") {
				t.Fatal("missing exact Pufferfish runtime")
			}
		} else if strings.Contains(env, "PUFFERFISH_") {
			t.Fatal("Pufferfish settings leaked into Leaf")
		}
		if strings.Contains(env, "LOADER_VERSION=") || strings.Contains(env, "PAPER_CHANNEL=") {
			t.Fatal("fork gained a loader or Paper-only channel")
		}
		if validateJavaServerSelection(software, "pinned", "1.21.8", "0.1.0", "java21", false) == nil {
			t.Fatal("fork accepted a loader")
		}
		if platform, err := hangarPluginPlatform(software); err != nil || platform != "PAPER" {
			t.Fatal("missing Hangar mapping")
		}
		server := pluginServerContext{ServerType: software, MinecraftVersion: "1.21.8"}
		if !pluginVersionCompatible(pluginCatalogVersion{GameVersions: []string{"1.21.8"}, Loaders: []string{"paper"}}, server) || pluginVersionCompatible(pluginCatalogVersion{GameVersions: []string{"1.21.7"}, Loaders: []string{"paper"}}, server) || pluginVersionCompatible(pluginCatalogVersion{GameVersions: []string{"1.21.8"}, Loaders: []string{"fabric"}}, server) {
			t.Fatal("plugin compatibility must still verify both game and platform")
		}
	}
}

func TestPufferfishRuntimeIdentity(t *testing.T) {
	var legacy minecraftInstanceRuntimeConfig
	if err := instanceDecode([]byte(`{"software":"pufferfish","version":"1.21.10"}`), &legacy); err != nil || legacy.PufferfishBuild != 0 {
		t.Fatal("legacy runtime did not decode with unknown build", err)
	}
	var plan adminSetupPlanResponse
	if err := json.Unmarshal([]byte(validAdminSetupPlanResponse), &plan); err != nil {
		t.Fatal(err)
	}
	m := &plan.Normalized.Minecraft
	m.ServerType, m.VersionPolicy, m.Version, m.ImageTag = "pufferfish", "pinned", "1.21.10", "java21"
	m.PufferfishBuild = 38
	first, err := adminSetupPlanFingerprint("v1", plan.Normalized, plan.Requirements)
	if err != nil {
		t.Fatal(err)
	}
	m.PufferfishBuild = 39
	second, err := adminSetupPlanFingerprint("v1", plan.Normalized, plan.Requirements)
	if err != nil || first == second {
		t.Fatal("fingerprint lost the Jenkins build", err)
	}
	op := operationJournal{OperationType: operationTypeSetup, OperationID: "12345678-1234-4234-8234-123456789abc", PlanFingerprint: second}
	req, err := setupRuntimeRequestForOperation(op, plan.Normalized)
	if err != nil || req.Minecraft.PufferfishBuild != 39 {
		t.Fatal("transaction lost the reviewed build", err)
	}
}

func TestManagedModrinthProjectsOmitUnavailableRelease(t *testing.T) {
	renderEnv := func(t *testing.T, backend *instanceRuntimeBackend, prev instanceRuntimeRecord, c minecraftInstanceRuntimeConfig) (instanceRuntimeRecord, string) {
		t.Helper()
		store, ctx, _ := instanceRuntimeFixture(t)
		rec := instanceRuntimeRecord{SchemaVersion: 1, Runtime: c}
		if err := backend.selectTranslation(context.Background(), prev, &rec); err != nil {
			t.Fatalf("selectTranslation failed: %v", err)
		}
		files, err := store.renderInstanceRuntimes(ctx, []minecraftInstanceRuntimeConfig{rec.Runtime})
		if err != nil {
			t.Fatalf("renderInstanceRuntimes failed: %v", err)
		}
		return rec, string(files[0].Environment)
	}
	_, _, baseConfigs := instanceRuntimeFixture(t)

	t.Run("old-release-keeps-both", func(t *testing.T) {
		backend := &instanceRuntimeBackend{
			modrinthPaperProjectAvailable: func(_ context.Context, slug, version string) (bool, error) {
				if version != "26.3" {
					t.Fatalf("unexpected version %q", version)
				}
				return true, nil
			},
		}
		c := baseConfigs[0]
		c.Software, c.LoaderVersion, c.Version, c.VersionPolicy, c.ImageTag, c.BedrockEnabled = "spigot", "", "26.3", "pinned", "java25-jdk", false
		_, env := renderEnv(t, backend, instanceRuntimeRecord{}, c)
		if !strings.Contains(env, "\nMODRINTH_PROJECTS=paper:viaversion,paper:viabackwards\n") {
			t.Fatalf("expected both Modrinth projects, got:\n%s", env)
		}
		if !strings.Contains(env, "\nMODRINTH_ALLOWED_VERSION_TYPE=beta\n") {
			t.Fatalf("expected MODRINTH_ALLOWED_VERSION_TYPE=beta, got:\n%s", env)
		}
	})

	t.Run("spigot-missing-viabackwards", func(t *testing.T) {
		backend := &instanceRuntimeBackend{
			modrinthPaperProjectAvailable: func(_ context.Context, slug, _ string) (bool, error) {
				return slug == "viaversion", nil
			},
		}
		c := baseConfigs[0]
		c.Software, c.LoaderVersion, c.Version, c.VersionPolicy, c.ImageTag, c.BedrockEnabled = "spigot", "", "26.4.1", "pinned", "java25-jdk", false
		rec, env := renderEnv(t, backend, instanceRuntimeRecord{}, c)
		if !rec.Runtime.OmitViaBackwards || rec.Runtime.OmitViaVersion {
			t.Fatalf("unexpected flags: %+v", rec.Runtime)
		}
		if !strings.Contains(env, "\nMODRINTH_PROJECTS=paper:viaversion\n") {
			t.Fatalf("expected only paper:viaversion, got:\n%s", env)
		}
		if !strings.Contains(env, "\nMODRINTH_ALLOWED_VERSION_TYPE=beta\n") {
			t.Fatalf("expected MODRINTH_ALLOWED_VERSION_TYPE=beta, got:\n%s", env)
		}
	})

	t.Run("both-unavailable-no-bedrock-omits-line", func(t *testing.T) {
		backend := &instanceRuntimeBackend{
			modrinthPaperProjectAvailable: func(context.Context, string, string) (bool, error) { return false, nil },
		}
		c := baseConfigs[0]
		c.Software, c.LoaderVersion, c.Version, c.VersionPolicy, c.ImageTag, c.BedrockEnabled = "paper", "", "26.4.1", "pinned", "java25", false
		rec, env := renderEnv(t, backend, instanceRuntimeRecord{}, c)
		if !rec.Runtime.OmitViaBackwards || !rec.Runtime.OmitViaVersion {
			t.Fatalf("expected both omitted: %+v", rec.Runtime)
		}
		if strings.Contains(env, "MODRINTH_PROJECTS=") {
			t.Fatalf("expected MODRINTH_PROJECTS to be omitted, got:\n%s", env)
		}
		if strings.Contains(env, "MODRINTH_ALLOWED_VERSION_TYPE=") {
			t.Fatalf("expected MODRINTH_ALLOWED_VERSION_TYPE to be omitted, got:\n%s", env)
		}
	})

	t.Run("bedrock-enabled-retains-viaversion", func(t *testing.T) {
		backend := &instanceRuntimeBackend{
			modrinthPaperProjectAvailable: func(context.Context, string, string) (bool, error) { return false, nil },
		}
		c := baseConfigs[0]
		c.Software, c.LoaderVersion, c.Version, c.VersionPolicy, c.ImageTag, c.BedrockEnabled, c.BedrockPort = "paper", "", "26.4.1", "pinned", "java25", true, 19132
		rec, env := renderEnv(t, backend, instanceRuntimeRecord{}, c)
		if !rec.Runtime.OmitViaBackwards || rec.Runtime.OmitViaVersion {
			t.Fatalf("expected only viabackwards omitted with bedrock enabled: %+v", rec.Runtime)
		}
		if !strings.Contains(env, "\nMODRINTH_PROJECTS=paper:viaversion\n") {
			t.Fatalf("expected paper:viaversion retained, got:\n%s", env)
		}
		if !strings.Contains(env, "\nMODRINTH_ALLOWED_VERSION_TYPE=beta\n") {
			t.Fatalf("expected MODRINTH_ALLOWED_VERSION_TYPE=beta, got:\n%s", env)
		}
	})

	t.Run("lookup-error-fails-open", func(t *testing.T) {
		backend := &instanceRuntimeBackend{
			modrinthPaperProjectAvailable: func(context.Context, string, string) (bool, error) {
				return true, errors.New("upstream unavailable")
			},
		}
		c := baseConfigs[0]
		c.Software, c.LoaderVersion, c.Version, c.VersionPolicy, c.ImageTag, c.BedrockEnabled = "spigot", "", "26.4.1", "pinned", "java25-jdk", false
		_, env := renderEnv(t, backend, instanceRuntimeRecord{}, c)
		if !strings.Contains(env, "\nMODRINTH_PROJECTS=paper:viaversion,paper:viabackwards\n") {
			t.Fatalf("expected fail-open defaults, got:\n%s", env)
		}
		if !strings.Contains(env, "\nMODRINTH_ALLOWED_VERSION_TYPE=beta\n") {
			t.Fatalf("expected MODRINTH_ALLOWED_VERSION_TYPE=beta, got:\n%s", env)
		}
	})

	t.Run("unchanged-committed-record-skips-lookup", func(t *testing.T) {
		lookups := 0
		backend := &instanceRuntimeBackend{
			modrinthPaperProjectAvailable: func(context.Context, string, string) (bool, error) {
				lookups++
				return true, nil
			},
		}
		c := baseConfigs[0]
		c.Software, c.LoaderVersion, c.Version, c.VersionPolicy, c.ImageTag, c.BedrockEnabled = "spigot", "", "26.4.1", "pinned", "java25-jdk", false
		c.OmitViaBackwards = true
		prev := instanceRuntimeRecord{SchemaVersion: 1, EnvironmentSHA256: strings.Repeat("a", 64), Runtime: c}
		nextC := c
		nextC.MaxPlayers = 15
		rec, _ := renderEnv(t, backend, prev, nextC)
		if lookups != 0 || !rec.Runtime.OmitViaBackwards || rec.Runtime.OmitViaVersion {
			t.Fatalf("lookups=%d flags=%+v", lookups, rec.Runtime)
		}
	})
}

func TestModrinthPaperProjectHasRelease(t *testing.T) {
	oldClient := pluginCatalogClient
	defer func() { pluginCatalogClient = oldClient }()

	var responseBody string
	var responseErr error
	pluginCatalogClient = &http.Client{Transport: pluginTestTransport(func(r *http.Request) (*http.Response, error) {
		if responseErr != nil {
			return nil, responseErr
		}
		if r.URL.Path != "/v2/project/viabackwards/version" ||
			r.URL.Query().Get("game_versions") != `["26.4.1"]` ||
			r.URL.Query().Get("loaders") != `["paper"]` {
			t.Fatalf("unexpected Modrinth query: %s", r.URL.String())
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(responseBody)),
		}, nil
	})}

	responseBody = `[{"version_type":"release","files":[{"url":"https://cdn.modrinth.com/data/a/versions/b/ViaBackwards.jar"}]}]`
	if avail, err := modrinthPaperProjectHasRelease(context.Background(), "viabackwards", "26.4.1"); err != nil || !avail {
		t.Fatalf("expected available release, got avail=%v err=%v", avail, err)
	}

	responseBody = `[]`
	if avail, err := modrinthPaperProjectHasRelease(context.Background(), "viabackwards", "26.4.1"); err != nil || avail {
		t.Fatalf("expected unavailable for empty array, got avail=%v err=%v", avail, err)
	}

	responseBody = `[{"version_type":"beta","files":[{"url":"https://cdn.modrinth.com/data/a/versions/b/ViaBackwards.jar"}]}]`
	if avail, err := modrinthPaperProjectHasRelease(context.Background(), "viabackwards", "26.4.1"); err != nil || avail {
		t.Fatalf("expected unavailable for beta-only release, got avail=%v err=%v", avail, err)
	}

	responseBody = ""
	responseErr = errors.New("network offline")
	if avail, err := modrinthPaperProjectHasRelease(context.Background(), "viabackwards", "26.4.1"); err == nil || !avail {
		t.Fatalf("expected fail-open on transport error, got avail=%v err=%v", avail, err)
	}
}
