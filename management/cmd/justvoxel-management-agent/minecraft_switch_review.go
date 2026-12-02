package main

import (
	"context"
	"errors"
)

type switchDiagnosticError struct {
	code  string
	cause error
}

func (e *switchDiagnosticError) Error() string {
	var safe *instanceRuntimeSafeError
	if errors.As(e.cause, &safe) {
		return safe.Error()
	}
	return e.code
}
func (e *switchDiagnosticError) Unwrap() error { return e.cause }

func switchFailure(code string, cause error) error {
	return &switchDiagnosticError{code: code, cause: cause}
}

func switchPublisherDiagnostic(code string) string {
	switch code {
	case "target_publisher_unsupported", "target_publisher_timeout", "target_publisher_transient",
		"target_publisher_request_failed", "target_publisher_invalid", "target_publisher_unverified",
		"target_artifact_unavailable", "target_stable_artifact_unavailable", "target_image_unverified",
		"target_crossplay_unverified", "target_crossplay_publisher_transient",
		"target_immutable_image_unavailable", "target_immutable_image_mismatch":
		return code
	default:
		return ""
	}
}

type minecraftSwitchReviewEvidence struct {
	Selection, Publisher, Source, Inventory, World, Decisions string
}

func switchReviewEvidence(source instanceRuntimeRecord, p minecraftSwitchPlan) minecraftSwitchReviewEvidence {
	type executableDecision struct {
		Component, SHA256, SHA512 string
		Dependencies              []switchDependencyDecision
	}
	dependencies := make([]executableDecision, len(p.Content))
	for i, item := range p.Content {
		dependencies[i] = executableDecision{item.Component, item.SHA256, item.SHA512, item.DependencyProof}
	}
	return minecraftSwitchReviewEvidence{
		Selection: instanceHash(mustSwitchJSON([]string{p.InstanceID, p.Current, p.Target, p.Version, p.CrossplayChoice})),
		Publisher: instanceHash(mustSwitchJSON(struct {
			Fingerprint, Digest, Image, Loader, Channel, LeafBuild, LeafDigest, Build string
			PufferfishBuild                                                           int
			Crossplay                                                                 bool
			Artifacts                                                                 map[string]switchManagedArtifact
		}{p.Runtime.PlanFingerprint, p.RuntimeDigest, p.Runtime.ImageTag, p.Runtime.LoaderVersion, p.Runtime.CandidateChannel,
			p.MatrixLeafBuild, p.Runtime.SwitchLeafDigest, p.Runtime.SwitchPublisherBuild, p.Runtime.PufferfishBuild, p.Runtime.CrossplayEnabled, p.ManagedArtifacts})),
		Source:    instanceHash(mustSwitchJSON(source)),
		Inventory: instanceHash(mustSwitchJSON([]string{p.ContentFingerprint, p.ManifestHash})),
		World:     switchReviewWorldEvidence(p.WorldFingerprint, p.InitializationFingerprint),
		Decisions: instanceHash(mustSwitchJSON(struct {
			Convert, Clone, Exclusions, Uninitialized bool
			Content                                   []switchContent
			Dependencies                              []executableDecision
			Install                                   []switchCrossplayInstall
		}{p.Convert, p.Clone, p.RequiresExclusionConsent, p.SourceUninitialized, p.Content, dependencies, p.CrossplayInstall})),
	}
}

func switchReviewWorldEvidence(layout, initialization string) string {
	return instanceHash(mustSwitchJSON([]string{layout, initialization}))
}

func (e minecraftSwitchReviewEvidence) fingerprint() string {
	return "sha256:" + instanceHash(mustSwitchJSON(e))
}

func compareSwitchReview(approved, refreshed minecraftSwitchReviewEvidence) error {
	switch {
	case approved.Selection != refreshed.Selection:
		return switchFailure("review_selection_changed", nil)
	case approved.Source != refreshed.Source:
		return switchFailure("review_source_configuration_changed", nil)
	case approved.World != refreshed.World:
		return switchFailure("review_world_evidence_changed", nil)
	case approved.Inventory != refreshed.Inventory:
		return switchFailure("review_content_inventory_changed", nil)
	case approved.Publisher != refreshed.Publisher:
		return switchFailure("review_publisher_evidence_changed", nil)
	case approved.Decisions != refreshed.Decisions:
		return switchFailure("review_content_or_eligibility_changed", nil)
	default:
		return nil
	}
}

func revalidateSwitchReview(ctx context.Context, j operationJournal, r minecraftSwitchRequest, p minecraftSwitchPlan, source instanceRuntimeRecord) error {
	if !r.Confirm || r.Target != p.Target || r.Fingerprint != p.Fingerprint ||
		r.Crossplay != "" && r.Crossplay != p.CrossplayChoice ||
		j.PlanFingerprint != switchActionFingerprint(r) || j.InstanceID != p.InstanceID ||
		!operationFingerprintPattern.MatchString(p.Fingerprint) {
		return switchFailure("review_authorization_invalid", nil)
	}
	evidence := switchReviewEvidence(source, p)
	if p.ReviewEvidence.Source != evidence.Source {
		return switchFailure("review_source_configuration_changed", nil)
	}
	if evidence != p.ReviewEvidence || evidence.fingerprint() != p.Fingerprint {
		return switchFailure("review_authorization_invalid", nil)
	}
	ctx = context.WithValue(ctx, switchRuntimeImageKey{}, switchRuntimeImageBinding{p.Runtime.ImageTag, p.RuntimeDigest})
	refreshed, err := reviewMinecraftSwitch(ctx, j.InstanceID, p.Target, p.CrossplayChoice)
	if err != nil {
		return switchFailure("review_local_evidence_unverified", err)
	}
	if refreshed.Diagnostic != "" {
		return switchFailure(refreshed.Diagnostic, nil)
	}
	if refreshed.Fingerprint == "" {
		return switchFailure("review_eligibility_unverified", nil)
	}
	if refreshed.WorldFingerprint != p.WorldFingerprint && p.WorldFingerprint != "" &&
		switchWorldLayoutMatches(p.WorldFingerprint, refreshed.worldMoves) {
		refreshed.ReviewEvidence.World = switchReviewWorldEvidence(p.WorldFingerprint, refreshed.InitializationFingerprint)
		refreshed.Fingerprint = refreshed.ReviewEvidence.fingerprint()
	}
	if err := compareSwitchReview(evidence, refreshed.ReviewEvidence); err != nil {
		return err
	}
	if refreshed.Fingerprint != p.Fingerprint || !switchReviewAllows(refreshed, r) {
		return switchFailure("review_authorization_changed", nil)
	}
	return nil
}

func switchReviewAllows(p minecraftSwitchPlan, r minecraftSwitchRequest) bool {
	return r.Action == "convert" && p.Convert && !r.AcceptExclusions ||
		r.Action == "clone" && p.Clone && (!p.RequiresExclusionConsent || r.AcceptExclusions)
}

func switchSoftwareDiagnostic(side string, err error) error {
	var exit interface{ ExitCode() int }
	code := "software_version_unverified"
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 3:
			code = "software_release_unsupported"
		case 4, 10:
			code = "software_publisher_transient"
		case 5:
			code = "software_publisher_request_failed"
		case 6:
			code = "software_publisher_evidence_invalid"
		case 8:
			code = "software_artifact_unavailable"
		}
	}
	if side != "" {
		code = side + "_" + code
	}
	return switchFailure(code, instanceRuntimeFailure("Selected Minecraft software/version could not be verified."))
}
