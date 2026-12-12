---
name: justvoxel-ci
description: Change, review, or diagnose JustVoxel GitHub Actions workflows for source checks, bootc image builds, publishing, signing, workflow triggers, cleanup, stable/testing image flows, and CI failures.
---

# JustVoxel CI

Make CI truthful, minimal, deterministic, and easy to diagnose.

## Investigation

- Inspect the exact workflow definition and commit/run SHA that actually executed.
- Isolate the first real failing step before editing workflow logic.
- Distinguish source-test failure, image-build failure, publish/signing failure, and runtime acceptance.
- Do not claim CI is green while required jobs are pending, skipped unexpectedly, or failed.

## Workflow Rules

- Pin third-party actions to full commit SHAs with useful version comments.
- Use the least permissions required by each job.
- Preserve established image signing and verification.
- Reuse existing build logic when that reduces real duplication; do not create a parallel validation framework.
- Keep PR/source checks, testing image builds, stable image builds, and human runtime acceptance conceptually separate.
- Preserve Stable builds on applicable pushes to `main`, manual dispatch, and automatic dispatch from successful Home Server Base 10 Stable builds. Do not introduce a separate JustVoxel schedule or fake commits to trigger rebuilds.
- Do not use release/promotion workflows as a place to patch product code.

## Promotion Protection

- Use `testing -> pull request -> main` as the production/stable promotion path.
- Require the pull request to originate from this repository's `testing` branch.
- Require the `promotion` status check to pass before `main` can update. This check validates the source branch, not image or runtime acceptance.
- Verify successful Testing VM/HWS builds and applicable human runtime acceptance before promoting runtime-affecting changes.
- Use a merge commit for `testing` to `main` promotion to preserve ancestry for the existing synchronization workflow.
- Preserve the repository ruleset `Protect main`.
- Never bypass, disable, weaken, or rewrite that protection while troubleshooting CI.
- Require explicit human approval for any repository-protection settings change.
- Repair isolated, low-risk CI failures on `testing`. Major CI reworks require an explicitly approved temporary development branch and a reviewed PR to `testing`. Never patch `main` directly.

## Avoid Duplicate Validation

Do not repeatedly verify packages or facts guaranteed by Home Server Base unless JustVoxel has a specific integration dependency that needs its own check.

A check should prove a JustVoxel assumption, not re-prove the entire parent image.

## Trigger Hygiene

Agent instruction changes should not rebuild the appliance image.

Keep exclusions narrow:

- `AGENTS.md`
- `.agents/skills/**`

Do not broadly exclude application code, build files, tests, system files, or documentation that materially affects an image workflow.

Use source checks for source confidence, full image workflows for image confidence, and human VM testing for real runtime/visual acceptance.
