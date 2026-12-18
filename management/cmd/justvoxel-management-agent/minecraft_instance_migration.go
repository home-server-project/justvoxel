package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// The portable data contract may replace Minecraft settings; the selected
// destination retains identity, ports, limits, boot policy and backup ownership.
// This is consumed by the root publication preflight and the final publisher.
func (b *instanceRuntimeBackend) migrationPortableSettings(previous instanceRuntimeRecord, transaction string) (instanceRuntimeRecord, error) {
	next := previous
	if filepath.Dir(transaction) != filepath.Dir(previous.Storage.DataPath) || !strings.HasPrefix(filepath.Base(transaction), ".justvoxel-import-") {
		return next, errInstanceID
	}
	data, err := b.readPrivate(filepath.Join(transaction, "evidence.json"))
	if err != nil {
		return next, instanceRuntimeFailure("Migration evidence private-file validation failed.")
	}
	var evidence struct {
		Schema         int    `json:"schema"`
		InstanceID     string `json:"instance_id"`
		DataPath       string `json:"data_path"`
		Transaction    string `json:"transaction"`
		ConfigIdentity string `json:"config_identity"`
		DataIdentity   string `json:"data_identity"`
		StagedIdentity string `json:"staged_identity"`
		StagedInode    string `json:"staged_inode,omitempty"`
		SourceIdentity string `json:"source_identity"`
		WasRunning     bool   `json:"was_running"`
	}
	if instanceDecode(data, &evidence) != nil || evidence.Schema != 1 || evidence.InstanceID != previous.Runtime.ID || evidence.DataPath != previous.Storage.DataPath || evidence.Transaction != transaction {
		return next, errInstanceRecovery
	}
	dir, _, _ := b.paths(previous.Runtime.ID)
	config, err := b.readPrivate(filepath.Join(dir, "config.json"))
	if err != nil || instanceHash(config) != evidence.ConfigIdentity {
		return next, instanceRuntimeFailure("Destination runtime snapshot validation failed.")
	}
	data, err = b.readPrivate(filepath.Join(transaction, "portable.json"))
	if err != nil {
		return next, instanceRuntimeFailure("Migration portable settings private-file validation failed.")
	}
	var portable struct {
		InstanceID       string `json:"instance_id"`
		SourceSoftware   string `json:"source_software"`
		Version          string `json:"version"`
		LoaderVersion    string `json:"loader_version"`
		PufferfishBuild  int    `json:"pufferfish_build,omitempty"`
		GameMode         string `json:"game_mode"`
		Difficulty       string `json:"difficulty"`
		Whitelist        bool   `json:"whitelist"`
		EnforceWhitelist bool   `json:"enforce_whitelist"`
		MaxPlayers       int    `json:"max_players"`
		MOTD             string `json:"motd"`
		Translation      string `json:"translation_sha256,omitempty"`
		BedrockEnabled   *bool  `json:"bedrock_enabled,omitempty"`
		BedrockPort      int    `json:"bedrock_port,omitempty"`
	}
	if instanceDecode(data, &portable) != nil || portable.InstanceID != previous.Runtime.ID {
		return next, errInstanceRecovery
	}
	if portable.BedrockEnabled == nil && (previous.Runtime.Translation != "" || portable.Translation != "") {
		return next, errInstanceRecovery
	}
	if portable.BedrockEnabled != nil {
		if previous.NetworkMember || previous.Runtime.Software != portable.SourceSoftware ||
			(portable.SourceSoftware != "fabric" && portable.SourceSoftware != "neoforge") {
			return next, errInstanceRecovery
		}
		next.Runtime.Translation = portable.Translation
		next.Runtime.PreserveContent = false
		next.Runtime.BedrockEnabled = *portable.BedrockEnabled
		next.Runtime.BedrockPort = portable.BedrockPort
		if (next.Runtime.BedrockEnabled && previous.Runtime.BedrockPort != 0 && previous.Runtime.BedrockPort != portable.BedrockPort) ||
			!next.Runtime.validTranslation() || !instanceCrossplayValid(next.Runtime) {
			return next, errInstanceRecovery
		}
	}
	if portable.Version != "" {
		if portable.SourceSoftware != "" {
			if !javaServerAllowsSwitch(portable.SourceSoftware, previous.Runtime.Software) {
				return next, errInstanceRecovery
			}
			if portable.SourceSoftware == "pufferfish" && previous.Runtime.Software == "pufferfish" {
				if portable.PufferfishBuild > 0 {
					next.Runtime.PufferfishBuild = portable.PufferfishBuild
				} else if portable.PufferfishBuild < 0 || portable.Version != previous.Runtime.Version || previous.Runtime.PufferfishBuild <= 0 {
					return next, errInstanceRecovery
				}
			}
			next.Runtime.LoaderVersion = portable.LoaderVersion
			next.Runtime.PreserveContent = portable.BedrockEnabled == nil
		} else if previous.Runtime.Software != "paper" && previous.Runtime.Software != "purpur" {
			return next, errInstanceRecovery
		}
		if portable.Version != previous.Runtime.Version {
			next.Runtime.SwitchLeafBuild, next.Runtime.SwitchPublisherBuild = "", ""
		}
		next.Runtime.Version = portable.Version
		next.Runtime.VersionPolicy = "pinned"
		if portable.Version == "LATEST" || validateJavaServerSelection(next.Runtime.Software, "pinned", portable.Version, next.Runtime.LoaderVersion, next.Runtime.ImageTag, next.Runtime.BedrockEnabled) != nil {
			return next, errInstanceRecovery
		}
	}
	next.Runtime.GameMode = portable.GameMode
	next.Runtime.Difficulty = portable.Difficulty
	next.Runtime.Whitelist = portable.Whitelist
	next.Runtime.EnforceWhitelist = portable.EnforceWhitelist
	next.Runtime.MaxPlayers = portable.MaxPlayers
	next.Runtime.MOTD = portable.MOTD
	return next, nil
}

// Migration validates Minecraft after publication. Keep the same publication
// undo record until the enclosing data transaction commits.
func (b *instanceRuntimeBackend) rollbackMigrationPublication(ctx context.Context, current instanceRuntimeRecord, transaction string) error {
	if filepath.Dir(transaction) != filepath.Dir(current.Storage.DataPath) || !strings.HasPrefix(filepath.Base(transaction), ".justvoxel-import-") {
		return errInstanceRecovery
	}
	raw, err := b.readPrivate(filepath.Join(transaction, "runtime-publication.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var publication instanceActivationEvidence
	if err != nil || instanceDecode(raw, &publication) != nil || publication.SchemaVersion != 1 ||
		publication.ID != current.Runtime.ID ||
		(!reflect.DeepEqual(current, publication.Previous) && !reflect.DeepEqual(current, publication.Target)) {
		return errInstanceRecovery
	}
	previous, err := b.readPrivate(filepath.Join(transaction, "destination-state", "config.json"))
	var snapshot instanceRuntimeRecord
	if err != nil || instanceDecode(previous, &snapshot) != nil || !reflect.DeepEqual(snapshot, publication.Previous) {
		return errInstanceRecovery
	}
	dir, _, _ := b.paths(current.Runtime.ID)
	pending := filepath.Join(dir, "pending.json")
	data, err := b.readPrivate(pending)
	if errors.Is(err, os.ErrNotExist) {
		if err = b.writeJSON(pending, publication, false); err != nil {
			return err
		}
	} else {
		var existing instanceActivationEvidence
		if err != nil || instanceDecode(data, &existing) != nil || !reflect.DeepEqual(existing, publication) {
			return errInstanceRecovery
		}
	}
	return b.rollbackActivation(ctx, publication, false)
}
