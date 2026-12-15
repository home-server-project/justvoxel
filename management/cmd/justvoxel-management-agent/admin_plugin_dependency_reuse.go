package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
)

type pluginDependencyVisitor func(project, version, parent string, depth int) error

type pluginDependencyGraph struct {
	ctx             context.Context
	plan            *pluginInstallPlan
	root            *os.File
	manifest        pluginManifest
	runtime         []trustedModComponent
	runtimeReleases map[string]pluginCatalogVersion
	serverVerified  map[string]bool
	visitors        map[string]pluginDependencyVisitor
	seen            map[string]int
	active          map[string]bool
	aliases         map[string]pluginDependencyAlias
	filenames       map[string]bool
	total           int64
	names           []string
	scanned         bool
	descriptors     map[string][]byte
	proofBytes      int64
}

type pluginDependencyAlias struct {
	Requested       pluginInstallArtifact
	Hash, SHA256    string
	Owner           string
	Parent          string
	Pin             string
	ComparedVersion string
}

type pluginDependencyRequest struct {
	Source, Project, Pin, Parent string
}

func resolvePluginDependencyGraph(ctx context.Context, plan pluginInstallPlan, project, version string) (pluginInstallPlan, error) {
	target := javaServerContentKind(plan.Server.ServerType)
	if !plan.Server.Supported || target == "" || plan.Server.MinecraftVersion == "" || !filepath.IsAbs(plan.DataPath) || !validPluginIdentity(plan.Source, project) || !validPluginIdentity(plan.Source, version) {
		return plan, errors.New("A supported server, exact Minecraft version and configured data path are required")
	}
	manifest, _, err := readPluginManifest(plan.DataPath)
	if err != nil {
		return plan, errors.New("Plugin ownership manifest is unsafe or malformed")
	}
	root, err := openContentDirectory(plan.DataPath, target)
	if err != nil {
		return plan, errors.New("Content target must be an existing real directory")
	}
	defer root.Close()
	g := pluginDependencyGraph{
		ctx: ctx, plan: &plan, root: root, manifest: manifest,
		visitors: map[string]pluginDependencyVisitor{}, seen: map[string]int{}, active: map[string]bool{},
		aliases: map[string]pluginDependencyAlias{}, filenames: map[string]bool{}, descriptors: map[string][]byte{},
		runtimeReleases: map[string]pluginCatalogVersion{}, serverVerified: map[string]bool{},
	}
	if target == "mods" {
		g.runtime, err = runtimeOwnedModComponents(plan.Server, plan.DataPath)
		if err != nil {
			return plan, err
		}
	}
	if err := g.visit(plan.Source, project, version, "", 0); err != nil {
		return plan, err
	}
	if err := coalescePluginDependencies(&plan); err != nil {
		return plan, err
	}
	sort.Slice(plan.Artifacts, func(i, j int) bool {
		return pluginArtifactKey(plan.Artifacts[i]) < pluginArtifactKey(plan.Artifacts[j])
	})
	for i := range plan.Artifacts {
		a := &plan.Artifacts[i]
		sort.Strings(a.RequiredBy)
		a.RequiredBy = slices.Compact(a.RequiredBy)
		if a.Satisfied == "" && a.CurseForgeFileEvidence != "" {
			if err := resolveRestrictedCurseForgeDownload(ctx, a, plan.Server); err != nil {
				return plan, err
			}
		}
	}
	sort.Slice(plan.DisplayDependencies, func(i, j int) bool {
		a, _ := json.Marshal(plan.DisplayDependencies[i])
		b, _ := json.Marshal(plan.DisplayDependencies[j])
		return bytes.Compare(a, b) < 0
	})
	plan.DisplayDependencies = slices.Compact(plan.DisplayDependencies)
	plan.Fingerprint = fingerprintPluginPlan(plan)
	return plan, nil
}

func pluginArtifactKey(a pluginInstallArtifact) string {
	return pluginIdentity(a.Source, a.ProjectID)
}

func (g *pluginDependencyGraph) visit(source, project, version, parent string, depth int) error {
	if depth > pluginMaxDepth {
		return errors.New("Required dependency depth exceeds the safe limit")
	}
	if parent != "" {
		g.plan.dependencyRequests = append(g.plan.dependencyRequests, pluginDependencyRequest{source, project, version, pluginParentIdentity(parent)})
	}
	visitor := g.visitors[source]
	if visitor == nil {
		var err error
		switch source {
		case "Modrinth":
			visitor, err = g.visitModrinth()
		case "CurseForge":
			visitor, err = g.visitCurseForge()
		case "Hangar":
			visitor, err = g.visitHangar()
		default:
			return errors.New("Unsupported plugin provider")
		}
		if err != nil {
			return err
		}
		g.visitors[source] = visitor
	}
	err := visitor(project, version, parent, depth)
	if err != nil && parent != "" && !errors.Is(err, errPluginNotInstallable) {
		if owner := g.owner(pluginIdentity(source, project)); owner != nil {
			var diagnostic *pluginProviderDiagnosticError
			if errors.As(err, &diagnostic) {
				return err
			}
			return &pluginProviderDiagnosticError{reason: err.Error(), underlying: err, values: map[string]string{
				"dependency_project_id": project, "dependency_release_id": version,
				"installed_provider": source, "installed_version": modDisplayText(owner.VersionNumber),
			}}
		}
	}
	return err
}

func (g *pluginDependencyGraph) owner(key string) *pluginManifestEntry {
	for i := range g.manifest.Artifacts {
		e := &g.manifest.Artifacts[i]
		if pluginTarget(e.Target) == javaServerContentKind(g.plan.Server.ServerType) && pluginIdentity(e.Source, e.ProjectID) == key {
			return e
		}
	}
	return nil
}

func (g *pluginDependencyGraph) installedVersion(source, project string) string {
	if owner := g.owner(pluginIdentity(source, project)); owner != nil {
		return owner.VersionID
	}
	return ""
}

func (g *pluginDependencyGraph) seenDependency(key, pin, parent, selected string) (bool, error) {
	alias, redirected := g.aliases[key]
	if redirected {
		if pin != "" && (alias.Requested.VersionID != pin || alias.ComparedVersion != "") {
			// A separately pinned release needs independent byte evidence.
			return false, nil
		}
		if g.active[alias.Owner] {
			return true, errors.New("Required dependency cycle detected")
		}
		alias.Parent = pluginParentIdentity(parent)
		g.plan.dependencyAliases = append(g.plan.dependencyAliases, alias)
		key, pin, selected = alias.Owner, "", ""
		parent = alias.Parent
	}
	index, ok := g.seen[key]
	if !ok {
		return false, nil
	}
	a := &g.plan.Artifacts[index]
	if (pin != "" && a.VersionID != pin) || (selected != "" && a.VersionID != selected) {
		return true, errors.New("Required dependencies request conflicting versions")
	}
	if parent != "" && (redirected && alias.ComparedVersion != "" || !redirected && pin == "" && a.ExistingOwner != nil) {
		known, compatible, constrained, err := g.checkDependencyVersion(parent, a.ExistingIdentity)
		different := redirected && alias.ComparedVersion != a.ExistingIdentity.Version
		if err != nil || known && !compatible || (!known && !redirected) || different && (!known || !constrained) {
			return true, dependencyVersionConflict(*a, a.ExistingIdentity.Version, alias.ComparedVersion, "version_requirement")
		}
	}
	if parent != "" && !slices.ContainsFunc(a.RequiredBy, func(p string) bool { return pluginParentIdentity(p) == pluginParentIdentity(parent) }) {
		a.RequiredBy = append(a.RequiredBy, parent)
	}
	return true, nil
}

func (g *pluginDependencyGraph) addArtifact(a *pluginInstallArtifact, pin, parent string, depth int) (bool, error) {
	key := pluginArtifactKey(*a)
	if a.Satisfied == "" {
		if owner := g.owner(key); owner != nil {
			if a.Requested && !pluginBatchMayReuseRoot(g.ctx) {
				return false, errors.New("Plugin already installed; plugin updates are not available in Stage 2")
			}
			if owner.VersionID != a.VersionID || (a.Requested && owner.Filename != a.Filename) {
				return false, errors.New("Installed dependency requires an update; Stage 2 cannot upgrade dependencies")
			}
			if err := g.reuseManaged(a, *owner); err != nil {
				return false, err
			}
			if pin == "" && parent != "" {
				known, compatible, _, err := g.checkDependencyVersion(parent, a.ExistingIdentity)
				if err != nil || !known || !compatible {
					return false, dependencyVersionConflict(*a, a.ExistingIdentity.Version, "", "version_requirement")
				}
			}
		} else if !a.Requested {
			match, err := g.findDependency(*a, pin, parent)
			if err != nil {
				return false, err
			}
			if match.filename != "" && match.comparedVersion == "" && (pluginSource(a.Source) == "Modrinth" || a.CurseForgeServerCapable) {
				g.serverVerified[match.hash] = true
			}
			if match.owner != nil || match.runtime != nil && match.comparedVersion != "" {
				var source, project, version string
				if match.owner != nil {
					source, project, version = pluginSource(match.owner.Source), match.owner.ProjectID, match.owner.VersionID
				} else {
					mapped, ok := g.runtimeModrinthRelease(*match.runtime)
					if !ok {
						return false, dependencyVersionConflict(*a, match.identity.Version, match.comparedVersion, "runtime_release_evidence")
					}
					source, project, version = "Modrinth", mapped.ProjectID, mapped.ID
				}
				alias := pluginDependencyAlias{Requested: *a, Hash: fingerprintPluginHash(*a), SHA256: a.SHA256, Owner: pluginIdentity(source, project), Parent: pluginParentIdentity(parent), Pin: pin, ComparedVersion: match.comparedVersion}
				previous, known := g.aliases[key]
				if known && previous.Owner != alias.Owner {
					return false, errors.New("Required dependencies request conflicting versions")
				}
				if !known && len(g.seen)+len(g.aliases) >= pluginMaxArtifacts {
					return false, errors.New("Required dependency graph exceeds the safe artifact limit")
				}
				g.active[key] = true
				err := g.visit(source, project, version, alias.Parent, depth)
				delete(g.active, key)
				if err != nil {
					return false, err
				}
				index, found := g.seen[alias.Owner]
				if !found {
					return false, errors.New(modDependencyConflict)
				}
				actual := &g.plan.Artifacts[index]
				if actual.ExistingFilename != match.filename || actual.ExistingHash != match.hash || match.owner != nil && actual.ExistingOwner == nil || match.runtime != nil && actual.Satisfied != runtimeModSatisfied {
					return false, errors.New(modDependencyConflict)
				}
				if !known {
					if len(g.seen)+len(g.aliases) >= pluginMaxArtifacts {
						return false, errors.New("Required dependency graph exceeds the safe artifact limit")
					}
					g.aliases[key] = alias
				}
				g.plan.dependencyAliases = append(g.plan.dependencyAliases, alias)
				return true, nil
			}
			if _, known := g.aliases[key]; known {
				return false, errors.New("Required dependencies request conflicting versions")
			}
			if match.runtime != nil {
				if err := g.reuseRuntimeMod(a, *match.runtime); err != nil {
					return false, err
				}
			} else if match.filename != "" {
				if err := g.verifyDependencyServerEligibility(*a, match.hash); err != nil {
					return false, err
				}
				a.Satisfied, a.ExistingFilename, a.ExistingHash = "Unmanaged", match.filename, match.hash
				a.ExistingIdentity = match.identity
			}
		}
	}
	filename := a.Filename
	if a.Satisfied != "" {
		filename = a.ExistingFilename
		a.UploadRequired = false
	}
	if len(g.seen)+len(g.aliases) >= pluginMaxArtifacts {
		return false, errors.New("Required dependency graph exceeds the safe artifact limit")
	}
	normalized := strings.ToLower(filename)
	if g.filenames[normalized] {
		previous := slices.IndexFunc(g.plan.Artifacts, func(b pluginInstallArtifact) bool { return b.ExistingFilename == filename })
		if a.Satisfied == "" || previous < 0 || g.plan.Artifacts[previous].Satisfied != a.Satisfied || g.plan.Artifacts[previous].ExistingHash != a.ExistingHash {
			return false, errors.New("Required releases collide on a filename")
		}
		if g.active[pluginArtifactKey(g.plan.Artifacts[previous])] {
			return false, errors.New("Required dependency cycle detected")
		}
	}
	if a.Satisfied == "" {
		var st unix.Stat_t
		err := unix.Fstatat(int(g.root.Fd()), filename, &st, unix.AT_SYMLINK_NOFOLLOW)
		if !errors.Is(err, unix.ENOENT) && (err != nil || !slices.ContainsFunc(g.runtime, func(c trustedModComponent) bool { return c.Filename == filename })) {
			return false, errors.New("Content target filename already exists or cannot be safely checked")
		}
		g.total += a.Size
		if g.total > pluginMaxDownload {
			return false, errors.New("Combined plugin download exceeds the safe limit")
		}
	}
	g.filenames[normalized] = true
	g.seen[key] = len(g.plan.Artifacts)
	g.plan.Artifacts = append(g.plan.Artifacts, *a)
	return false, nil
}

func (g *pluginDependencyGraph) runtimeModrinthRelease(component trustedModComponent) (pluginCatalogVersion, bool) {
	if version, cached := g.runtimeReleases[component.SHA512]; cached {
		return version, version.ID != ""
	}
	version, ok := runtimeModrinthVersion(g.ctx, g.plan.Server, component)
	if !ok {
		version = pluginCatalogVersion{}
	}
	g.runtimeReleases[component.SHA512] = version
	return version, ok
}

func (g *pluginDependencyGraph) reuseRuntimeMod(a *pluginInstallArtifact, component trustedModComponent) error {
	f, err := openPluginAt(g.root, component.Filename)
	if err != nil {
		return errors.New(modDependencyConflict)
	}
	defer f.Close()
	var before unix.Stat_t
	if unix.Fstat(int(f.Fd()), &before) != nil {
		return errors.New(modDependencyConflict)
	}
	identity, err := readPluginDependencyIdentity(f, component.Filename, g.plan.Server.ServerType)
	if err != nil || !slices.Equal(identity.IDs, component.IDs) {
		return errors.New(modDependencyConflict)
	}
	if hash, err := verifiedDependencyHash(g.root, f, component.Filename, before); err != nil || hash != component.SHA512 {
		return errors.New(modDependencyConflict)
	}
	if err := g.verifyDependencyServerEligibility(*a, component.SHA512); err != nil {
		return err
	}
	a.Satisfied, a.ExistingFilename, a.ExistingHash, a.ExistingIdentity = runtimeModSatisfied, component.Filename, component.SHA512, identity
	return nil
}

func (g *pluginDependencyGraph) verifyDependencyServerEligibility(a pluginInstallArtifact, hash string) error {
	loader := g.plan.Server.ServerType
	if pluginSource(a.Source) != "CurseForge" || loader != "quilt" && loader != "neoforge" || a.CurseForgeServerCapable || g.serverVerified[hash] {
		return nil
	}
	// These loaders have no supported side field in the JAR descriptor.
	// A second provider can establish side support for these exact bytes.
	version, err := exactCurseForgeModrinthVersion(g.ctx, a, g.plan.Server)
	if err != nil || version == nil || version.Files[0].Hashes.SHA512 != hash {
		return errors.New(modDependencyConflict)
	}
	g.serverVerified[hash] = true
	return nil
}

func (g *pluginDependencyGraph) reuseManaged(a *pluginInstallArtifact, owner pluginManifestEntry) error {
	state, err := resolveManagedContentLocation(g.plan.DataPath, owner)
	if err != nil || state != "enabled" {
		return errors.New("Managed dependency no longer matches its ownership manifest")
	}
	f, err := openPluginAt(g.root, owner.Filename)
	if err != nil {
		return err
	}
	defer f.Close()
	var before unix.Stat_t
	if unix.Fstat(int(f.Fd()), &before) != nil || !pluginDependencyArtifactMatches(f, *a) {
		return errors.New("Installed dependency differs from authoritative provider artifact")
	}
	identity, err := readPluginDependencyIdentity(f, owner.Filename, g.plan.Server.ServerType)
	if err != nil {
		return err
	}
	if hash, err := verifiedDependencyHash(g.root, f, owner.Filename, before); err != nil || hash != owner.SHA512 {
		return errors.New("Managed dependency no longer matches its ownership manifest")
	}
	if !a.Requested {
		if err := g.verifyDependencyServerEligibility(*a, owner.SHA512); err != nil {
			return err
		}
	}
	if pluginTarget(a.Target) == "plugins" {
		if err := g.scanActiveDependencyJars(); err != nil {
			return err
		}
		for _, name := range g.names {
			if name == owner.Filename {
				continue
			}
			jar, err := openPluginAt(g.root, name)
			if err != nil {
				return errors.New(modDependencyConflict)
			}
			other, err := readPluginDependencyIdentity(jar, name, g.plan.Server.ServerType)
			jar.Close()
			if err == nil && identity.overlaps(other) {
				return dependencyVersionConflict(*a, identity.Version, "", "ambiguous_identity")
			}
		}
	}
	state = "Managed by Plugins"
	if pluginSource(a.Source) == "CurseForge" {
		state = "Managed content"
	}
	a.Satisfied, a.ExistingFilename, a.ExistingHash = state, owner.Filename, owner.SHA512
	a.PluginName, a.Main, a.ExistingOwner, a.ExistingIdentity = owner.PluginName, owner.Main, &owner, identity
	return nil
}

type pluginDependencyMatch struct {
	filename, hash, comparedVersion string
	owner                           *pluginManifestEntry
	runtime                         *trustedModComponent
	identity                        pluginDependencyIdentity
}

type pluginDependencyIdentity struct {
	IDs                 []string
	Name, Main, Version string
}

func readPluginDependencyIdentity(f *os.File, filename, loader string) (pluginDependencyIdentity, error) {
	if javaServerContentKind(loader) == "plugins" {
		p, err := inspectServerPlugin(f, filename, loader)
		id := pluginDependencyIdentity{Name: strings.ToLower(p.Name), Main: p.Main, Version: p.Version}
		if p.Management == "justvoxel" {
			return pluginDependencyIdentity{}, errors.New(modDependencyConflict)
		}
		if !modDisplayVersionPattern.MatchString(id.Version) || len(id.Version) > modDisplayLimit {
			id.Version = ""
		}
		return id, err
	}
	ids, err := modArtifactIdentities(f, filename, loader)
	if err != nil {
		return pluginDependencyIdentity{}, err
	}
	if err := inspectDedicatedModSide(f, loader); err != nil {
		return pluginDependencyIdentity{}, err
	}
	var descriptor []byte
	if _, err := inspectMod(f, filename, loader, &descriptor); err != nil {
		return pluginDependencyIdentity{}, err
	}
	var version string
	if loader == "fabric" || loader == "quilt" {
		fields := modDisplayJSONObject(descriptor)
		if loader == "quilt" {
			fields = modDisplayJSONObject(fields["quilt_loader"])
		}
		if len(ids) != 1 || modDisplayJSONString(fields["id"]) != ids[0] {
			return pluginDependencyIdentity{}, errors.New(modDependencyConflict)
		}
		version = modDisplayJSONString(fields["version"])
	} else {
		_, version = modDisplayTOML(descriptor)
	}
	if len(version) > modDisplayLimit || !modDisplayVersionPattern.MatchString(version) {
		version = ""
	}
	return pluginDependencyIdentity{IDs: ids, Version: version}, nil
}

func (i pluginDependencyIdentity) overlaps(other pluginDependencyIdentity) bool {
	return modIDsOverlap(i.IDs, other.IDs) || i.Name != "" && (i.Name == other.Name || i.Main != "" && i.Main == other.Main)
}

func (i pluginDependencyIdentity) same(other pluginDependencyIdentity) bool {
	return i.overlaps(other) && slices.Equal(i.IDs, other.IDs) && i.Name == other.Name && i.Main == other.Main
}

func pluginDependencyArtifactMatches(f *os.File, a pluginInstallArtifact) bool {
	st, err := f.Stat()
	if err != nil || st.Size() != a.Size || a.Size <= 0 || a.Size > pluginMaxJar {
		return false
	}
	reader := io.NewSectionReader(f, 0, a.Size+1)
	switch pluginSource(a.Source) {
	case "Modrinth":
		h := sha512.New()
		n, err := io.Copy(h, reader)
		return err == nil && n == a.Size && hex.EncodeToString(h.Sum(nil)) == a.SHA512
	case "Hangar":
		h := sha256.New()
		n, err := io.Copy(h, reader)
		return err == nil && n == a.Size && hex.EncodeToString(h.Sum(nil)) == a.SHA256
	case "CurseForge":
		h := sha1.New()
		n, err := io.Copy(h, reader)
		return err == nil && n == a.Size && hex.EncodeToString(h.Sum(nil)) == a.SHA1
	}
	return false
}

func (g *pluginDependencyGraph) scanActiveDependencyJars() error {
	if !g.scanned {
		names, err := g.root.Readdirnames(1025)
		if err != nil && err != io.EOF {
			return err
		}
		if len(names) > 1024 {
			return errors.New("Too many active content artifacts")
		}
		sort.Strings(names)
		for _, name := range names {
			if !safePluginFilename(name) || javaServerContentKind(g.plan.Server.ServerType) == "plugins" && managedPluginIdentity(name, "") != "" {
				continue
			}
			g.names = append(g.names, name)
		}
		g.scanned = true
	}
	return nil
}

func (g *pluginDependencyGraph) findDependency(a pluginInstallArtifact, pin, parent string) (pluginDependencyMatch, error) {
	var match pluginDependencyMatch
	if err := g.scanActiveDependencyJars(); err != nil {
		return match, err
	}
	if len(g.names) == 0 {
		return match, nil
	}
	loader := g.plan.Server.ServerType
	var required pluginDependencyIdentity
	// No bytes are retrieved when the local artifact matches provider hash evidence.
	for _, name := range g.names {
		f, err := openPluginAt(g.root, name)
		if err != nil {
			return match, errors.New(modDependencyConflict)
		}
		exact := pluginDependencyArtifactMatches(f, a)
		if exact {
			required, err = readPluginDependencyIdentity(f, name, loader)
		}
		f.Close()
		if exact {
			if err != nil {
				return match, err
			}
			break
		}
	}
	if len(required.IDs) == 0 && required.Name == "" {
		// Manual-upload releases retain their existing download/upload path.
		if a.UploadRequired || a.URL == "" {
			return match, nil
		}
		dir, err := os.MkdirTemp("", "justvoxel-dependency-review-")
		if err != nil {
			return match, err
		}
		defer os.RemoveAll(dir)
		if err := g.downloadDependencyEvidence(a, dir); err != nil {
			return match, err
		}
		f, err := os.Open(filepath.Join(dir, a.Filename))
		if err != nil {
			return match, err
		}
		required, err = readPluginDependencyIdentity(f, a.Filename, loader)
		f.Close()
		if err != nil {
			return match, err
		}
	}
	for _, name := range g.names {
		f, err := openPluginAt(g.root, name)
		if err != nil {
			return match, errors.New(modDependencyConflict)
		}
		var before unix.Stat_t
		if unix.Fstat(int(f.Fd()), &before) != nil {
			f.Close()
			return match, errors.New(modDependencyConflict)
		}
		installed, err := readPluginDependencyIdentity(f, name, loader)
		if err != nil || !required.overlaps(installed) {
			f.Close()
			continue
		}
		exact := pluginDependencyArtifactMatches(f, a)
		hash, err := verifiedDependencyHash(g.root, f, name, before)
		f.Close()
		if err != nil {
			return match, err
		}
		var owner *pluginManifestEntry
		for i := range g.manifest.Artifacts {
			e := &g.manifest.Artifacts[i]
			if pluginTarget(e.Target) != pluginTarget(a.Target) {
				continue
			}
			if e.Filename == name {
				owner = e
			} else if e.SHA512 == hash {
				return match, dependencyVersionConflict(a, installed.Version, required.Version, "artifact_ownership")
			}
		}
		var runtime *trustedModComponent
		for i := range g.runtime {
			if g.runtime[i].Filename == name {
				runtime = &g.runtime[i]
				break
			}
		}
		if runtime != nil && (owner != nil || runtime.SHA512 != hash) {
			return match, dependencyVersionConflict(a, installed.Version, required.Version, "artifact_ownership")
		}
		if match.filename != "" || !required.same(installed) {
			return match, dependencyVersionConflict(a, installed.Version, required.Version, "ambiguous_identity")
		}
		if owner != nil && owner.SHA512 != hash {
			return match, dependencyVersionConflict(a, installed.Version, required.Version, "artifact_integrity")
		}
		if !exact {
			if pin != "" {
				return match, dependencyVersionConflict(a, installed.Version, required.Version, "pinned_release")
			}
			if owner == nil && runtime == nil {
				return match, dependencyVersionConflict(a, installed.Version, required.Version, "artifact_integrity")
			}
			if installed.Version == "" || required.Version == "" {
				return match, dependencyVersionConflict(a, installed.Version, required.Version, "descriptor_version")
			}
			known, compatible, constrained, err := g.checkDependencyVersion(parent, installed)
			// A project-only catalog edge permits a different descriptor version
			// only when the parent actually declares a matching version constraint.
			if err != nil || known && !compatible || installed.Version != required.Version && (!known || !constrained) {
				return match, dependencyVersionConflict(a, installed.Version, required.Version, "version_requirement")
			}
		}
		match = pluginDependencyMatch{filename: name, hash: hash, owner: owner, runtime: runtime, identity: installed}
		if !exact {
			match.comparedVersion = required.Version
		}
	}
	return match, nil
}

func coalescePluginDependencies(plan *pluginInstallPlan) error {
	// Multiple providers may identify one verified JAR without a Plugins owner.
	// Keep a single physical artifact and retain each catalog requirement.
	keys := map[string]string{}
	indexes := map[string]int{}
	artifacts := make([]pluginInstallArtifact, 0, len(plan.Artifacts))
	for _, a := range plan.Artifacts {
		key := pluginArtifactKey(a)
		if a.Satisfied != "" && a.ExistingOwner == nil {
			if index, ok := indexes[a.ExistingFilename]; ok {
				keys[key] = pluginArtifactKey(artifacts[index])
				artifacts[index].RequiredBy = append(artifacts[index].RequiredBy, a.RequiredBy...)
				plan.dependencyAliases = append(plan.dependencyAliases, pluginDependencyAlias{
					Requested: a, Hash: fingerprintPluginHash(a), SHA256: a.SHA256, Owner: keys[key],
				})
				continue
			}
			indexes[a.ExistingFilename] = len(artifacts)
		}
		artifacts = append(artifacts, a)
	}
	children := map[string][]string{}
	for i := range artifacts {
		a := &artifacts[i]
		for j, p := range a.RequiredBy {
			parent := pluginParentIdentity(p)
			if canonical := keys[parent]; canonical != "" {
				parent = canonical
				a.RequiredBy[j] = canonical
			}
			children[parent] = append(children[parent], pluginArtifactKey(*a))
		}
	}
	// Check the complete graph after coalescing, including deeper paths through
	// a shared node which the provider visitor has already resolved.
	path := map[string]bool{}
	var walk func(string, int) error
	walk = func(key string, depth int) error {
		if path[key] {
			return errors.New("Required dependency cycle detected")
		}
		if depth > pluginMaxDepth {
			return errors.New("Required dependency depth exceeds the safe limit")
		}
		path[key] = true
		for _, child := range children[key] {
			if err := walk(child, depth+1); err != nil {
				return err
			}
		}
		delete(path, key)
		return nil
	}
	if err := walk(pluginIdentity(plan.Source, plan.ProjectID), 0); err != nil {
		return err
	}
	plan.Artifacts = artifacts
	return nil
}

func (g *pluginDependencyGraph) downloadDependencyEvidence(a pluginInstallArtifact, directory string) error {
	g.proofBytes += a.Size
	if g.proofBytes > pluginMaxDownload {
		return errors.New("Combined plugin download exceeds the safe limit")
	}
	_, err := downloadVerifiedPluginArtifact(g.ctx, a, directory)
	return err
}

func verifiedDependencyHash(root, f *os.File, filename string, before unix.Stat_t) (string, error) {
	if before.Size <= 0 || before.Size > pluginMaxJar {
		return "", errors.New("Satisfied dependency changed during verification")
	}
	h := sha512.New()
	n, err := io.Copy(h, io.NewSectionReader(f, 0, before.Size+1))
	var current, opened unix.Stat_t
	if err != nil || n != before.Size ||
		unix.Fstat(int(f.Fd()), &opened) != nil || unix.Fstatat(int(root.Fd()), filename, &current, unix.AT_SYMLINK_NOFOLLOW) != nil ||
		current.Mode&unix.S_IFMT != unix.S_IFREG || before.Dev != current.Dev || before.Ino != current.Ino ||
		before.Size != opened.Size || before.Size != current.Size || before.Mtim != opened.Mtim || before.Mtim != current.Mtim ||
		before.Ctim != opened.Ctim || before.Ctim != current.Ctim {
		return "", errors.New("Satisfied dependency changed during verification")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func verifyPluginDependencyReuse(root *os.File, plan pluginInstallPlan, manifestRaw []byte) error {
	if !slices.ContainsFunc(plan.Artifacts, func(a pluginInstallArtifact) bool { return a.Satisfied != "" }) {
		return nil
	}
	if slices.ContainsFunc(plan.Artifacts, func(a pluginInstallArtifact) bool { return a.Satisfied == runtimeModSatisfied }) {
		if err := verifyRuntimeModReuse(plan); err != nil {
			return err
		}
	}
	manifest, current, err := readPluginManifest(plan.DataPath)
	if err != nil || !bytes.Equal(current, manifestRaw) {
		return errors.New("Plugin plan or server context changed; review again")
	}
	for _, a := range plan.Artifacts {
		if a.Satisfied == "" {
			continue
		}
		f, err := openPluginAt(root, a.ExistingFilename)
		if err != nil {
			return errors.New("Satisfied dependency changed during verification")
		}
		var before unix.Stat_t
		err = unix.Fstat(int(f.Fd()), &before)
		var hash string
		if err == nil {
			hash, err = verifiedDependencyHash(root, f, a.ExistingFilename, before)
		}
		f.Close()
		if err != nil || hash != a.ExistingHash {
			return errors.New("Satisfied dependency changed during verification")
		}
		index := slices.IndexFunc(manifest.Artifacts, func(e pluginManifestEntry) bool {
			return pluginTarget(e.Target) == pluginTarget(a.Target) && strings.EqualFold(e.Filename, a.ExistingFilename)
		})
		if a.ExistingOwner != nil {
			if index < 0 || !reflect.DeepEqual(manifest.Artifacts[index], *a.ExistingOwner) {
				return errors.New("Plugin plan or server context changed; review again")
			}
			if state, err := resolveManagedContentLocation(plan.DataPath, *a.ExistingOwner); err != nil || state != "enabled" {
				return errors.New("Managed dependency no longer matches its ownership manifest")
			}
		} else if index >= 0 && a.Satisfied == "Unmanaged" {
			return errors.New("Plugin plan or server context changed; review again")
		}
	}
	return nil
}

func applyPluginInstallOwnership(manifest *pluginManifest, plan pluginInstallPlan) error {
	// Relationships through a node without a Plugins owner still protect its
	// managed dependencies while an owning ancestor is active.
	nonOwners := map[string][]string{}
	for _, a := range plan.Artifacts {
		if a.Satisfied != "" && a.ExistingOwner == nil {
			nonOwners[pluginArtifactKey(a)] = a.RequiredBy
		}
	}
	var parentsFor func([]string, int) []string
	parentsFor = func(parents []string, depth int) []string {
		result := []string{}
		if depth > pluginMaxDepth {
			return result
		}
		for _, parent := range parents {
			if next, ok := nonOwners[pluginParentIdentity(parent)]; ok {
				result = append(result, parentsFor(next, depth+1)...)
			} else if !slices.ContainsFunc(result, func(p string) bool { return pluginParentIdentity(p) == pluginParentIdentity(parent) }) {
				result = append(result, parent)
			}
		}
		return result
	}
	for _, a := range plan.Artifacts {
		parents := parentsFor(a.RequiredBy, 0)
		if a.Satisfied == "" {
			a.RequiredBy = parents
			manifest.Artifacts = append(manifest.Artifacts, pluginManifestArtifact(a))
			continue
		}
		if a.ExistingOwner == nil {
			continue
		}
		index := slices.IndexFunc(manifest.Artifacts, func(entry pluginManifestEntry) bool {
			return contentManifestIdentity(entry) == contentManifestIdentity(*a.ExistingOwner)
		})
		if index < 0 || !reflect.DeepEqual(manifest.Artifacts[index], *a.ExistingOwner) {
			return errors.New("Plugin plan or server context changed; review again")
		}
		entry := &manifest.Artifacts[index]
		for _, parent := range parents {
			if !slices.ContainsFunc(entry.RequiredBy, func(p string) bool { return pluginParentIdentity(p) == pluginParentIdentity(parent) }) {
				entry.RequiredBy = append(entry.RequiredBy, parent)
			}
		}
	}
	return nil
}
