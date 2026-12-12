# Contributing to JustVoxel

We welcome bug reports, feature proposals, code contributions, documentation
improvements, translations, and testing. Choose the development tools,
environment, infrastructure, and workflow that suit you. Responsible
AI-assisted contributions are welcome. A human must review and understand any
generated changes before submission.

## Report a bug or propose a feature

Choose the issue template that matches your bug report or use **Feature
request** for a proposal. [Open the GitHub issue template chooser](https://github.com/home-server-project/justvoxel/issues/new/choose).
For private vulnerability reporting, see [SECURITY.md](SECURITY.md).

Maintainers determine issue priority and final classification during triage.
See [Issue classification and triage](README-DEV.md#issue-classification-and-triage).

## Submit a change

Open pull requests to upstream JustVoxel against the upstream `testing` branch.
Independent forks can choose their own development and release workflows.
See the [upstream development workflow](README-DEV.md#upstream-development-workflow)
for how maintainers integrate and validate changes.

Keep each commit focused on one purpose. Prefer descriptive subjects using the
lightweight [commit message conventions](README-DEV.md#commit-message-conventions).
Existing descriptive subjects remain supported.

Run the automated tests relevant to your change. For changes that affect
appliance runtime, have a human validate the behavior on a development or
testing image using a VM or physical appliance. Documentation-only changes can
skip appliance runtime testing and image builds.

## Project guidance

- Architecture, development principles, AI-assisted development, branches, and build channels are covered in the [developer guide](README-DEV.md).
- Technical guidance and protected functionality are documented in [AGENTS.md](AGENTS.md) and the [repository skills](.agents/skills/).
- Contributions must [preserve existing working functionality](README-DEV.md#preserve-working-functionality) and avoid introducing regressions.
- The existing [CurseForge distribution behavior](README-DEV.md#protected-curseforge-integration) is a protected product invariant and must not be modified without explicit maintainer approval.
- Build and validation mechanics are covered in the [build guide](docs/BUILD.md).
- Project direction and planned functionality are listed in the [roadmap](docs/ROADMAP.md).
- Community expectations are set out in the [Code of Conduct](CODE_OF_CONDUCT.md).
- Licensing terms are in [LICENSE](LICENSE) and [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
