package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
)

const resetNetworkHelper = "/usr/libexec/justvoxel/mjust/minecraft-network-runtime"

// Crossplay and Network stages are intentionally checked before runtime or
// data retirement. After that boundary, neither may appear in the instance.
func (b *instanceRuntimeBackend) validateResetInstanceState(ctx context.Context, j instanceDeleteJournal, allowMissing, retry bool) error {
	dir, _, _ := b.paths(j.ID)
	handle, err := b.privateDirectory(dir, false)
	if allowMissing && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return resetVerification(resetMetadata, j.ID)
	}
	defer handle.Close()
	files, err := handle.ReadDir(-1)
	if err != nil {
		return resetVerification(resetMetadata, j.ID)
	}
	if j.Record.NetworkMember {
		return resetVerification(resetNetwork, j.ID)
	}
	mode := "check"
	if retry && j.Stage == "runtime_retired" {
		mode = "resume"
	}
	hasNetworkStage, hasCrossplay := false, false
	for _, f := range files {
		name := f.Name()
		switch name {
		case "network-before", "network-before.json":
			return resetVerification(resetNetwork, j.ID)
		case "network-staging", "network-retiring":
			if (j.Stage != "intent" && j.Stage != "runtime_retired") || name == "network-retiring" && mode != "resume" {
				return resetVerification(resetNetwork, j.ID)
			}
			hasNetworkStage = true
		case "crossplay-staging":
			return resetVerification(resetCrossplay, j.ID)
		case "crossplay-mods.json":
			if j.Stage != "intent" && j.Stage != "runtime_retired" {
				return resetVerification(resetCrossplay, j.ID)
			}
			hasCrossplay = true
		case "factory-reset.json":
			if !retry || j.ResetPolicy != "delete" && j.ResetPolicy != "preserve" {
				return resetVerification(resetMetadata, j.ID)
			}
			fallthrough
		default:
			if name != "factory-reset.json" && !instanceDeleteKnownState(name) {
				return resetVerification(resetMetadata, j.ID)
			}
			if _, err := b.readPrivate(filepath.Join(dir, name)); err != nil {
				return resetVerification(resetMetadata, j.ID)
			}
		}
	}
	if hasCrossplay {
		if err := b.storage(ctx, "validate", j.Record); err != nil {
			return resetVerification(resetStorage, j.ID)
		}
		if err := b.checkResetCrossplayOwnership(ctx, j, "retire-check"); err != nil {
			return err
		}
	}
	if hasNetworkStage {
		if err := b.checkResetNetworkStage(ctx, j.ID, mode); err != nil {
			return err
		}
	}
	return nil
}

func (b *instanceRuntimeBackend) checkResetNetworkStage(ctx context.Context, id, mode string) error {
	if _, err := b.command(ctx, "nsenter", "--mount=/proc/1/ns/mnt", "--", resetNetworkHelper, "backend-retire-stage", id, mode); err != nil {
		return resetVerification(resetNetwork, id)
	}
	return nil
}

func (b *instanceRuntimeBackend) checkResetCrossplayOwnership(ctx context.Context, j instanceDeleteJournal, mode string) error {
	r := j.Record
	if r.Runtime.Software != "fabric" && r.Runtime.Software != "neoforge" {
		return resetVerification(resetCrossplay, j.ID)
	}
	dir, _, _ := b.paths(j.ID)
	args := []string{"--mount=/proc/1/ns/mnt", "--", matrixCrossplayOwnershipHelper, mode, r.Runtime.Software,
		r.Storage.DataPath, filepath.Join(dir, "crossplay-mods.json"), strconv.FormatBool(r.Runtime.BedrockEnabled)}
	if _, err := b.command(ctx, "nsenter", args...); err != nil {
		return resetVerification(resetCrossplay, j.ID)
	}
	return nil
}

func (b *instanceRuntimeBackend) retireResetInstanceMetadata(ctx context.Context, j instanceDeleteJournal) error {
	dir, _, _ := b.paths(j.ID)
	hasMetadata := false
	for _, name := range []string{"crossplay-mods.json", "crossplay-staging", "network-staging", "network-retiring", "network-before", "network-before.json"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			hasMetadata = true
			break
		}
	}
	if !hasMetadata {
		return nil
	}
	if err := b.deleteStopped(ctx, j.ID, true); err != nil {
		return resetRuntimeCheck(err, j.ID)
	}
	if err := b.validateResetInstanceState(ctx, j, false, true); err != nil {
		return err
	}
	identity, err := b.deleteStorage(ctx, "inspect", j)
	if err != nil || identity != j.DataIdentity {
		return resetVerification(resetStorage, j.ID)
	}
	for _, name := range []string{"network-staging", "network-retiring"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			if err := b.checkResetNetworkStage(ctx, j.ID, "apply"); err != nil {
				return err
			}
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return resetVerification(resetNetwork, j.ID)
		}
	}
	path := filepath.Join(dir, "crossplay-mods.json")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return resetVerification(resetCrossplay, j.ID)
	}
	if err := b.checkResetCrossplayOwnership(ctx, j, "retire-remove"); err != nil {
		return err
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return resetVerification(resetCrossplay, j.ID)
	}
	return nil
}
