package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

func dependencyVersionConflict(a pluginInstallArtifact, installed, required, detail string) error {
	return &pluginProviderDiagnosticError{reason: modDependencyConflict, values: map[string]string{
		"provider": pluginSource(a.Source), "dependency_project_id": a.ProjectID, "dependency_release_id": a.VersionID,
		"dependency_state": "conflicting", "installed_version": modDisplayText(installed),
		"required_version": modDisplayText(required), "compatibility_evidence": detail,
	}}
}

func (g *pluginDependencyGraph) parentModDescriptor(parent string) ([]byte, error) {
	key := pluginParentIdentity(parent)
	if raw, found := g.descriptors[key]; found {
		return raw, nil
	}
	index, found := g.seen[key]
	if !found {
		return nil, errors.New(modDependencyConflict)
	}
	a := g.plan.Artifacts[index]
	var file *os.File
	var err error
	if a.Satisfied != "" {
		file, err = openPluginAt(g.root, a.ExistingFilename)
	} else if a.URL != "" && !a.UploadRequired {
		dir, createErr := os.MkdirTemp("", "justvoxel-dependency-review-")
		if createErr != nil {
			return nil, createErr
		}
		defer os.RemoveAll(dir)
		if err := g.downloadDependencyEvidence(a, dir); err != nil {
			return nil, err
		}
		file, err = os.Open(filepath.Join(dir, a.Filename))
	} else {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var before unix.Stat_t
	if a.Satisfied != "" && unix.Fstat(int(file.Fd()), &before) != nil {
		return nil, errors.New(modDependencyConflict)
	}
	var raw []byte
	if _, err := inspectMod(file, a.Filename, g.plan.Server.ServerType, &raw); err != nil {
		return nil, err
	}
	if a.Satisfied != "" {
		if hash, err := verifiedDependencyHash(g.root, file, a.ExistingFilename, before); err != nil || hash != a.ExistingHash {
			return nil, errors.New(modDependencyConflict)
		}
	}
	g.descriptors[key] = raw
	return raw, nil
}

func (g *pluginDependencyGraph) checkDependencyVersion(parent string, installed pluginDependencyIdentity) (known, compatible, constrained bool, err error) {
	if len(installed.IDs) == 0 {
		// Bukkit-family catalog edges and plugin descriptors do not pin versions.
		return true, true, false, nil
	}
	raw, err := g.parentModDescriptor(parent)
	if err != nil || raw == nil {
		return false, false, false, err
	}
	allowed, understood, constrained := modDependencyVersion(raw, g.plan.Server.ServerType, installed)
	return understood, allowed, constrained, nil
}

// Compare only literal constraints that can be established from the selected
// loader's descriptor. Leave ranges, substitutions and compound expressions
// to exact artifact evidence or a conservative conflict.
func modDependencyVersion(raw []byte, loader string, installed pluginDependencyIdentity) (allowed, known, constrained bool) {
	switch loader {
	case "fabric":
		fields := modDisplayJSONObject(raw)
		if fields == nil {
			return false, false, false
		}
		value, found := fields["depends"]
		if !found {
			return true, true, false
		}
		deps := modDisplayJSONObject(value)
		if deps == nil {
			return false, false, false
		}
		matched := false
		for _, id := range installed.IDs {
			predicate, ok := deps[id]
			if !ok {
				continue
			}
			ok, known := literalModDependencyPredicate(predicate, installed.Version)
			if !ok {
				return false, known, true
			}
			matched = matched || modDisplayJSONString(predicate) != "*"
		}
		return true, true, matched
	case "quilt":
		fields := modDisplayJSONObject(modDisplayJSONObject(raw)["quilt_loader"])
		if fields == nil {
			return false, false, false
		}
		value, found := fields["depends"]
		if !found {
			return true, true, false
		}
		var deps []json.RawMessage
		if json.Unmarshal(value, &deps) != nil || deps == nil {
			return false, false, false
		}
		matched := false
		for _, dep := range deps {
			if id := modDisplayJSONString(dep); id != "" {
				continue
			}
			fields := modDisplayJSONObject(dep)
			id := modDisplayJSONString(fields["id"])
			if id == "" {
				return false, false, false
			}
			if !slices.Contains(installed.IDs, id) {
				continue
			}
			if _, guarded := fields["unless"]; guarded {
				return false, false, true
			}
			predicate, constrained := fields["versions"]
			if !constrained {
				continue
			}
			ok, known := literalModDependencyPredicate(predicate, installed.Version)
			if !ok {
				return false, known, true
			}
			matched = matched || modDisplayJSONString(predicate) != "*"
		}
		return true, true, matched
	case "forge", "neoforge":
		return forgeDependencyVersion(raw, installed)
	}
	return false, false, false
}

func literalModDependencyPredicate(raw json.RawMessage, version string) (allowed, known bool) {
	if value := modDisplayJSONString(raw); value != "" {
		if value == "*" {
			return true, true
		}
		value = strings.TrimPrefix(value, "=")
		if version != "" && modDisplayVersionPattern.MatchString(value) {
			return value == version, true
		}
		if version != "" && (value == ">="+version || value == "<="+version) {
			return true, true
		}
	}
	return false, false
}

func forgeDependencyVersion(raw []byte, installed pluginDependencyIdentity) (allowed, known, constrained bool) {
	table, multiline := false, ""
	fields := map[string]string{}
	check := func() (bool, bool, bool) {
		id := fields["modId"]
		if id == "" {
			return false, false, false
		}
		if !slices.Contains(installed.IDs, id) || fields["side"] == "CLIENT" || fields["type"] == "optional" || fields["mandatory"] == "false" {
			return true, true, false
		}
		value, ok := fields["versionRange"]
		if !ok {
			return true, true, false
		}
		if value == "" || value == "(,)" {
			return true, true, false
		}
		exact := strings.TrimSuffix(strings.TrimPrefix(value, "["), "]")
		if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") && modDisplayVersionPattern.MatchString(exact) && installed.Version != "" {
			return installed.Version == exact, true, true
		}
		return false, false, true
	}
	matched := false
	for _, line := range append(strings.Split(string(raw), "\n"), "[end]") {
		line = strings.TrimSpace(line)
		if multiline != "" {
			if forgeMultilineClosed(line, multiline) {
				multiline = ""
			}
			continue
		}
		if strings.HasPrefix(line, "[") {
			if table {
				ok, known, constrained := check()
				if !ok {
					return false, known, constrained
				}
				matched = matched || constrained
			}
			header, _, _ := strings.Cut(line, "#")
			header = strings.TrimSpace(header)
			if strings.Contains(header, "\\") || strings.Contains(header, "dependencies") && !strings.HasPrefix(header, "[[dependencies.") {
				return false, false, false
			}
			table = strings.HasPrefix(header, "[[dependencies.") && strings.HasSuffix(header, "]]")
			clear(fields)
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		key, value = strings.Trim(strings.TrimSpace(key), "\"'"), strings.TrimSpace(value)
		for _, delimiter := range []string{"\"\"\"", "'''"} {
			if strings.HasPrefix(value, delimiter) && !forgeMultilineClosed(value[len(delimiter):], delimiter) {
				multiline = delimiter
			}
		}
		if table && slices.Contains([]string{"modId", "versionRange", "side", "type", "mandatory"}, key) {
			if _, exists := fields[key]; exists {
				return false, false, false
			}
			if key == "mandatory" {
				literal, _, _ := strings.Cut(value, "#")
				fields[key] = strings.TrimSpace(literal)
			} else {
				if !modDisplayTOMLLiteral.MatchString(value) {
					return false, false, true
				}
				fields[key] = modDisplayTOMLString(value)
			}
		}
	}
	return multiline == "", multiline == "", matched
}
