package main

import (
	"errors"
	"os"
	"slices"
	"sort"
	"strings"
)

const (
	runtimeModInventoryUnverified  = "Attention: JustVoxel mod ownership could not be verified"
	runtimeModInventoryConflict    = "Attention: JustVoxel and Plugins mod ownership evidence conflicts"
	runtimePluginInventoryConflict = "Attention: JustVoxel and Plugins ownership evidence conflicts for this JAR"
)

// The committed runtime uses a literal comma-separated project list.
func runtimeProvisionsViaBackwards(environment []byte) bool {
	var projects string
	found := false
	for line := range strings.Lines(string(environment)) {
		value, ok := strings.CutPrefix(line, "MODRINTH_PROJECTS=")
		if !ok {
			continue
		}
		if found {
			return false
		}
		projects, found = strings.TrimSpace(value), true
	}
	return slices.Contains(strings.Split(projects, ","), "paper:viabackwards")
}

func applyInstalledViaBackwardsOwnership(file *os.File, item *installedPlugin) {
	const main = "com.viaversion.viabackwards.BukkitPlugin"
	if !strings.EqualFold(item.Name, "ViaBackwards") || item.Main != main {
		return
	}
	identity, err := inspectStagedPlugin(file, item.Filename)
	if err != nil || !strings.EqualFold(identity.Name, "ViaBackwards") || identity.Main != main {
		return
	}
	if strings.HasPrefix(item.UpdateStatus, "Attention:") {
		item.State = "attention"
		return
	}
	if item.Management == "plugins" {
		item.Management, item.State, item.UpdateStatus = "manual", "attention", runtimePluginInventoryConflict
		return
	}
	item.Management = "justvoxel"
	item.UpdateStatus = "Managed by JustVoxel's existing server update mechanism"
}

// Apply runtime ownership only to the selected instance's Installed response.
func applyInstalledRuntimeModOwnership(dataPath string, inventory *pluginInventory) {
	owned, err := runtimeOwnedModComponents(inventory.Server, dataPath)
	if err != nil {
		markUnverifiedRuntimeModInventory(inventory, err)
		return
	}
	if len(owned) == 0 {
		return
	}

	byFilename := make(map[string]bool, len(owned))
	for _, component := range owned {
		byFilename[component.Filename] = true
	}
	root, rootErr := openContentDirectory(dataPath, "mods")
	if root != nil {
		defer root.Close()
	}
	for i := range inventory.Plugins {
		item := &inventory.Plugins[i]
		if byFilename[item.Filename] {
			if item.ProjectID != "" {
				item.Management, item.State, item.UpdateStatus = "manual", "attention", runtimeModInventoryConflict
			} else if rootErr == nil && item.MetadataStatus == "Loader descriptor verified" {
				item.Management = "justvoxel"
				if strings.HasPrefix(item.UpdateStatus, "Attention:") {
					item.State = "attention"
				} else {
					item.State, item.UpdateStatus = "installed", "Maintained by JustVoxel"
				}
			} else if !strings.HasPrefix(item.UpdateStatus, "Attention:") {
				item.State, item.UpdateStatus = "attention", runtimeModInventoryUnverified
			}
			continue
		}
		if item.Management != "plugins" {
			continue
		}
		// Generic lifecycle also rejects a different managed JAR with an
		// overlapping loader identity. The overlap never establishes ownership.
		if rootErr != nil {
			item.State, item.UpdateStatus = "attention", runtimeModInventoryUnverified
			continue
		}
		file, err := openPluginAt(root, item.Filename)
		if err != nil {
			item.State, item.UpdateStatus = "attention", runtimeModInventoryUnverified
			continue
		}
		ids, err := modArtifactIdentities(file, item.Filename, inventory.Server.ServerType)
		file.Close()
		if err != nil {
			item.State, item.UpdateStatus = "attention", runtimeModInventoryUnverified
			continue
		}
		for _, component := range owned {
			if modIDsOverlap(component.IDs, ids) {
				item.Management, item.State, item.UpdateStatus = "manual", "attention", runtimeModInventoryConflict
				break
			}
		}
	}
}

func markUnverifiedRuntimeModInventory(inventory *pluginInventory, err error) {
	var artifactErr *runtimeModArtifactError
	filenames := map[string]bool{}
	if errors.As(err, &artifactErr) {
		for _, name := range artifactErr.filenames {
			filenames[name] = true
		}
	} else {
		inventory.Server.Message = runtimeModInventoryUnverified
	}
	for i := range inventory.Plugins {
		item := &inventory.Plugins[i]
		if filenames[item.Filename] {
			delete(filenames, item.Filename)
			item.Management = "manual"
			if !strings.HasPrefix(item.UpdateStatus, "Attention:") {
				item.State, item.UpdateStatus = "attention", runtimeModInventoryUnverified
			}
		} else if item.Management == "plugins" {
			// Existing lifecycle verification blocks generic actions until
			// runtime ownership can be read safely.
			item.State, item.UpdateStatus = "attention", runtimeModInventoryUnverified
		}
	}
	if len(filenames) == 0 {
		return
	}
	for name := range filenames {
		inventory.Plugins = append(inventory.Plugins, installedPlugin{
			Filename: name, Name: modDisplayText(name), Management: "manual", State: "attention",
			MetadataStatus: "Runtime mod missing or unsafe", UpdateStatus: runtimeModInventoryUnverified,
		})
	}
	sort.Slice(inventory.Plugins, func(i, j int) bool {
		return inventory.Plugins[i].Filename < inventory.Plugins[j].Filename
	})
}
