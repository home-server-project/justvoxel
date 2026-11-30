package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type switchDefinitionVerificationKey struct{}
type switchSourceSoftwareProofKey struct{}
type switchSourceSoftwareProof struct {
	config    minecraftInstanceRuntimeConfig
	installed string
}
type switchTargetSoftwareProofKey struct{}

func (b *instanceRuntimeBackend) switchTargetConfig(ctx context.Context, source minecraftInstanceRuntimeConfig, p minecraftSwitchPlan, forClone bool) (minecraftInstanceRuntimeConfig, error) {
	c := source
	c.Software, c.Version, c.VersionPolicy = p.Target, p.Version, "pinned"
	c.LoaderVersion, c.PufferfishBuild = p.Runtime.LoaderVersion, p.Runtime.PufferfishBuild
	c.SwitchPublisherBuild = p.Runtime.SwitchPublisherBuild
	c.MatrixLeafBuild, c.SwitchLeafBuild = "", ""
	if c.MatrixFixture {
		c.MatrixLeafBuild = p.MatrixLeafBuild
	} else {
		c.SwitchLeafBuild = p.MatrixLeafBuild
	}
	c.ImageTag, c.ImageDigest = p.Runtime.ImageTag, p.RuntimeDigest
	c.PreserveContent = true
	c.BedrockEnabled = p.Runtime.CrossplayEnabled
	c.BedrockTCPPort, c.BedrockUDPStart, c.BedrockUDPEnd = 0, 0, 0
	if !c.BedrockEnabled {
		c.BedrockPort = 0
	}
	expectedCrossplay := source.BedrockEnabled && javaServerCrossplay(c.Software)
	if forClone && p.CrossplayChoice != "" {
		if !source.BedrockEnabled || (p.CrossplayChoice != "java" && p.CrossplayChoice != "preserve") ||
			p.CrossplayChoice == "preserve" && !javaServerCrossplay(c.Software) {
			return c, errInstanceRecovery
		}
		expectedCrossplay = p.CrossplayChoice == "preserve"
	}
	if !switchStructuralPath(source.Software, c.Software) || c.Version == "LATEST" ||
		c.BedrockEnabled != expectedCrossplay ||
		!operationFingerprintPattern.MatchString(c.ImageDigest) || !validPufferfishBuild(c.Software, c.PufferfishBuild) {
		return c, errInstanceRecovery
	}
	c.PaperChannel = "default"
	if c.Software == "paper" && p.Runtime.CandidateChannel != "STABLE" {
		if p.Runtime.CandidateChannel == "" {
			// A plan without channel evidence must use the ordinary verifier.
			channel, err := b.command(ctx, instanceRuntimeHelper, "channel", c.Software, c.Version, c.VersionPolicy)
			if err != nil {
				return c, switchSoftwareDiagnostic("target", err)
			}
			c.PaperChannel = strings.TrimSpace(string(channel))
		} else {
			c.PaperChannel = "experimental"
		}
	}
	return c, nil
}

func (b *instanceRuntimeBackend) prepareSwitchTarget(ctx context.Context, source instanceRuntimeRecord, p minecraftSwitchPlan, clone bool) (instanceRuntimeRecord, minecraftInstanceRuntimeContext, error) {
	snapshot, _, _, err := b.snapshot(ctx)
	if err != nil {
		return instanceRuntimeRecord{}, snapshot, err
	}
	if p.Target == "pufferfish" {
		if err := verifySwitchPufferfishCache(source.Storage.DataPath); err != nil {
			return instanceRuntimeRecord{}, snapshot, err
		}
	}
	records, err := b.records()
	if err != nil {
		return instanceRuntimeRecord{}, snapshot, err
	}
	next := source
	next.Runtime, err = b.switchTargetConfig(ctx, source.Runtime, p, clone)
	if err != nil {
		return next, snapshot, err
	}
	candidate, storageCheck := "", "preflight"
	if clone {
		var id [6]byte
		if _, err = rand.Read(id[:]); err != nil {
			return next, snapshot, err
		}
		secret, err := newInstanceRCONPassword()
		if err != nil {
			return next, snapshot, err
		}
		candidate, storageCheck = "jv-"+hex.EncodeToString(id[:]), "preflight-new"
		c := &next.Runtime
		c.ID, c.RCONPassword, c.StartOnBoot = candidate, secret, false
		c.SwitchCloneExclusions = c.SwitchCloneExclusions || p.RequiresExclusionConsent
		if err = switchClonePorts(records, c); err != nil {
			return next, snapshot, err
		}
		snapshot.StorageRoot, snapshot.MountPoint, snapshot.ExpectedUUID, snapshot.ExpectedSource = source.Storage.Root, source.Storage.MountPoint, source.Storage.UUID, source.Storage.Source
		if source.Backups != nil {
			snapshot.BackupPlacement = source.Backups
			snapshot.BackupPath = source.Backups.Root
		}
		next = instanceRuntimeRecord{SchemaVersion: 1, Runtime: *c, Storage: instanceStorageFor(snapshot, candidate),
			Backups: instanceBackupsFor(snapshot, candidate), Firewall: []instanceFirewallRule{}}
	}
	if _, err = b.renderCandidate(snapshot, instanceReplaceRecord(records, next), candidate); err != nil {
		return next, snapshot, err
	}
	if err = b.storage(ctx, storageCheck, next); err != nil {
		return next, snapshot, err
	}
	if _, ok := ctx.Value(switchSourceSoftwareProofKey{}).(switchSourceSoftwareProof); !ok {
		if err = b.validateSoftware(ctx, next.Runtime); err != nil {
			return next, snapshot, switchSoftwareDiagnostic("target", err)
		}
	}
	return next, snapshot, nil
}

// itzg can reuse a Pufferfish jar by filename even when the selected CI build
// changed. The filename contains the Minecraft release, not the CI build.
func verifySwitchPufferfishCache(data string) error {
	root, err := os.OpenRoot(data)
	if err != nil {
		return err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(10001)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if len(entries) > 10000 {
		return errInstanceRecovery
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "pufferfish-") && strings.HasSuffix(name, ".jar") {
			return instanceRuntimeFailure("A cached Pufferfish server JAR prevents verifying the exact target build.")
		}
	}
	return nil
}

func switchTargetSoftwareContext(ctx context.Context, candidate minecraftInstanceRuntimeConfig) context.Context {
	if _, ok := ctx.Value(switchSourceSoftwareProofKey{}).(switchSourceSoftwareProof); !ok {
		return ctx
	}
	return context.WithValue(ctx, switchTargetSoftwareProofKey{}, candidate)
}

func switchSourceSoftwareMatches(ctx context.Context, candidate minecraftInstanceRuntimeConfig, installed string) bool {
	proof, ok := ctx.Value(switchSourceSoftwareProofKey{}).(switchSourceSoftwareProof)
	if !ok || proof.installed != installed {
		return false
	}
	source := proof.config
	if source == candidate {
		return true
	}
	source.PreserveContent = true
	if source.Version == installed || source.Version == "LATEST" {
		source.Version, source.VersionPolicy = installed, "pinned"
	}
	return source == candidate
}

func switchTargetBuildMatches(c minecraftInstanceRuntimeConfig, p minecraftSwitchPlan) bool {
	leaf := c.SwitchLeafBuild
	if c.MatrixFixture {
		leaf = c.MatrixLeafBuild
	}
	return leaf == p.MatrixLeafBuild && c.SwitchPublisherBuild == p.Runtime.SwitchPublisherBuild &&
		c.PufferfishBuild == p.Runtime.PufferfishBuild
}

func verifyReviewedSwitchLeaf(path string, p minecraftSwitchPlan) error {
	if p.Target != "leaf" || p.Runtime.SwitchLeafDigest == "" {
		return nil
	}
	if err := verifySwitchLeafArtifact(path, p.Version, p.MatrixLeafBuild, p.Runtime.SwitchLeafDigest); err != nil {
		return switchFailure("target_leaf_artifact_identity_mismatch", err)
	}
	return nil
}

func verifySwitchLeafArtifact(path, game, build, digest string) error {
	if !instanceRuntimeVersionPattern.MatchString(game) || !switchMatrixBuildPattern.MatchString(build) ||
		!operationFingerprintPattern.MatchString(digest) {
		return errInstanceRecovery
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	name := "leaf-" + game + "-" + build + ".jar"
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256<<20 {
		return errInstanceRecovery
	}
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	current, err := file.Stat()
	if err != nil || !os.SameFile(info, current) {
		file.Close()
		return errInstanceRecovery
	}
	hash := sha256.New()
	n, copyErr := io.Copy(hash, io.LimitReader(file, (256<<20)+1))
	if errors.Join(copyErr, file.Close()) != nil || n != info.Size() ||
		"sha256:"+hex.EncodeToString(hash.Sum(nil)) != digest {
		return errInstanceRecovery
	}
	return nil
}

// itzg skips downloading a Leaf JAR when the target filename already exists.
// Prove its bytes before permitting that cache hit.
func verifySwitchLeafCache(path string, p minecraftSwitchPlan) error {
	if p.Target != "leaf" || p.Runtime.SwitchLeafDigest == "" {
		return nil
	}
	name := "leaf-" + p.Version + "-" + p.MatrixLeafBuild + ".jar"
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	_, err = root.Lstat(filepath.Base(name))
	root.Close()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return verifyReviewedSwitchLeaf(path, p)
}
