# JustVoxel developer guide

This repository contains the shared appliance source, build definitions, documentation, and final JustVoxel VM and HWS images. Upstream development integrates on `testing`. Reviewed changes reach `main` through [protected promotion](#stable-promotion).

For installation and a product overview, see the [JustVoxel README](README.md).

## What JustVoxel is

JustVoxel is a complete server appliance, not an RPM, a shell script, or a container bundle that is installed on top of an arbitrary existing Linux system.

The operating system, management layer, update model, storage safety rules, backup/recovery logic, and container runtime integration are built and versioned together. The goal is to give users a predictable system that can be installed, configured, operated, updated, and recovered without requiring deep knowledge of the technologies underneath it.

Under the hood, JustVoxel is built on [Home Server Base 10](https://github.com/home-server-project/home-server-base-10), which provides the shared Minimal Plus bootc foundation based on AlmaLinux OS 10. AlmaLinux OS 10 remains the upstream Enterprise Linux source for the kernel and core operating-system packages. JustVoxel uses standard Linux components such as Podman, systemd, NetworkManager, firewalld, and SELinux, but normal users are not expected to manage those pieces directly.

For the technical design and the reasons behind it, see [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md).

## Minecraft workloads are separate from the OS

JustVoxel does **not** ship Minecraft server binaries, Mojang server software, a pre-created world, or pre-accepted Minecraft EULA state inside the operating-system image.

The JustVoxel image provides the appliance operating system, management tools,
runtime templates, and safety mechanisms. During first setup, the administrator
accepts the Minecraft EULA and JustVoxel creates the first independent Minecraft
server instance. More instances can be added later, and several instances can run
at the same time when host memory and ports allow it.

Current setup supports Paper, Purpur, Spigot, Fabric, NeoForge, Forge, Quilt,
Vanilla Java, and native Bedrock. Capability checks remain software-specific:
plugins, mods, managed Java-to-Bedrock cross-play, version selection, and safe
software changes are offered only where the implementation proves support.

Minecraft runtime maintenance is intentionally separate from JustVoxel
operating-system maintenance.

For the runtime boundary and implementation details, see [`docs/MINECRAFT_RUNTIME.md`](docs/MINECRAFT_RUNTIME.md).

## Who JustVoxel is for

The main audience is an advanced home user rather than a professional Linux administrator.

If you can install Windows or Linux yourself, create a VM, write an ISO to a USB drive, follow installation instructions, and understand basic ideas such as an IP address and a disk, JustVoxel is intended to handle the deeper appliance work for you.

Experienced administrators are not locked out. JustVoxel remains a normal immutable EL10 server built on Home Server Base 10 / AlmaLinux OS 10, and standard Linux administration tools remain available when deeper control or troubleshooting is wanted.

## Development principles

**Simple. Safe. Stable. Secure.**

JustVoxel is designed as an appliance that hides unnecessary technical complexity from its users.

When contributing, prefer small, understandable changes that reuse existing architecture, preserve established functionality, and maintain appliance security and recovery boundaries.

See [AGENTS.md](AGENTS.md) for repository guidance.

See [CONTRIBUTING.md](CONTRIBUTING.md) for ways to contribute and what to verify before opening a pull request.

### Preserve working functionality

**Working functionality must remain working.**

Bug fixes, repairs, new features, refactoring, and improvements must not break, remove, or unnecessarily alter existing working functionality.

Changes must remain within their intended scope. Relevant regression testing must verify that affected existing functionality continues to work.

If a proposed change requires modifying another established working feature, obtain explicit maintainer approval for that additional scope before proceeding.

See [AGENTS.md](AGENTS.md#known-working-behavior) for the authoritative requirements.

### Protected CurseForge integration

The existing handling of CurseForge `allowModDistribution` is a protected JustVoxel product invariant.

Contributors must not modify, override, reinterpret, or introduce new restrictions on this behavior without explicit maintainer approval.

The existing artifact verification, compatibility checks, and installation safety mechanisms must remain intact.

See [AGENTS.md](AGENTS.md#curseforge-distribution-permission-is-protected) for the authoritative development requirements.

## Issue classification and triage

Maintainers determine priority during triage based on verified impact, who is
affected, and available workarounds. Reported impact helps inform triage and
does not automatically assign a priority. Assign exactly one priority label to
each triaged issue. Priority indicates urgency without promising a completion
date. Feature requests may receive a higher priority when the evidence justifies it.

| Priority | Criteria |
| --- | --- |
| `P0 - Critical` | Data loss, critical security vulnerability, or widespread system failure. |
| `P1 - High` | Essential functionality broken with no reasonable workaround. |
| `P2 - Medium` | Significant functional problem with limited impact or a workaround. |
| `P3 - Low` | Minor bugs, usability problems, and noncritical improvements. |
| `P4 - Backlog` | Optional enhancements, feature requests, and cosmetic improvements. |

### Component labels

Apply a label for each affected component. Multiple component labels may apply
to a single issue.

| Label | Scope |
| --- | --- |
| `Minecraft` | Server management and game runtime. |
| `Plugins & Mods` | Catalogs, installation, and compatibility. |
| `Minecraft Network` | Velocity, lobby, and connected servers. |
| `WebUI` | Control Center functionality. |
| `Management Agent` | Backend and Management API. |
| `System` | Operating system and services. |
| `Networking` | Network, VPN, tunneling, and routers. |
| `Storage` | Disks, mounts, and data management. |
| `Backup & Migration` | Backups, restore, import, and export. |
| `Installer` | ISO, installation, and first boot. |
| `HWS` | Physical hardware, UPS, and laptop controls. |
| `VM` | Virtual machine edition. |
| `AI & API` | MCP, REST, and external integrations. |

### Cross-component labels

| Label | Scope |
| --- | --- |
| `UX` | User experience and interface usability. |
| `security` | Security-related work. |
| `performance` | Speed and resource consumption. |
| `regression` | Previously working functionality is broken. |
| `translation` | Localization and language corrections. |
| `build` | Image composition and packaging. |
| `ci` | GitHub Actions and automation. |
| `refactor` | Internal restructuring. |
| `maintenance` | Dependencies and general maintenance. |

The `regression` label identifies failures covered by the existing requirement
to [preserve working functionality](#preserve-working-functionality).
Report suspected security vulnerabilities privately using the instructions in
[SECURITY.md](SECURITY.md).

### Development status labels

| Label | Meaning |
| --- | --- |
| `needs triage` | Awaiting maintainer assessment. |
| `more info needed` | Additional diagnostics required. |
| `confirmed` | Problem reproduced or verified. |
| `in progress` | Someone is actively working on it. |
| `testing required` | Implementation requires human validation. |
| `PR opened` | A related pull request exists. |
| `blocked` | Waiting for another change or dependency. |

The normal lifecycle is New issue → Triage → Investigation → Implementation →
Human validation → Resolution.

Keep status labels aligned with verified progress and remove obsolete labels as
the issue advances. Apply `confirmed` only after reproducing the problem or
obtaining sufficient supporting evidence. Track implementation completion
separately from runtime verification. Verify the outcome before marking an issue
resolved. For appliance runtime changes, have a human validate the result in the
affected environment.

### Standard labels

Keep the existing GitHub standard labels, including `bug`, `enhancement`,
`documentation`, `accessibility`, `good first issue`, `help wanted`, `duplicate`,
`invalid`, `question`, and `wontfix`.

## AI-assisted development

AI-assisted development and contributions are welcome. Contributors are free to choose their preferred development tools, environment, and workflow.

The repository provides [AGENTS.md](AGENTS.md) and task-specific guidance under [.agents/skills/](.agents/skills/) to help both developers and AI coding agents understand the architecture, conventions, security boundaries, and protected functionality of JustVoxel.

All contributions, whether developed manually or with AI assistance, are subject to the same review, quality, and validation expectations.

### JustVoxel development workflow

Research the change, get human approval for its scope, and have the
implementation independently reviewed and verified. Follow the
[upstream development workflow](#upstream-development-workflow) for branch
selection and integration. External contributors can choose how they work
before [submitting a change](CONTRIBUTING.md#submit-a-change).

## Image composition

`Containerfile.dev` builds the Development showcase. `Containerfile` builds VM and HWS from a private common stage based on signed Home Server Base 10. Both products receive the current checkout’s WebUI and shared Management Agent. HWS adds physical-hardware support before each product receives its own identity and image trust configuration.

See [package composition](docs/PACKAGES.md) for the common dependencies and [the HWS package list](build_files/packages-hws.env) for the hardware delta.

## Operate the appliance with mjust

`mjust` is JustVoxel's built-in administration interface.

Run `mjust` with no arguments to open the interactive terminal interface and choose what you want to do. It is designed so common appliance operations can be completed without knowing the Linux commands underneath them.

The interface covers first setup, server selection, Minecraft configuration and
lifecycle control, players and whitelists, backups and restore, server migration,
storage, supported Minecraft and container updates, Minecraft Network, appliance
health/status, operating-system maintenance, UPS, system resources, validation,
and recovery tasks. Additional-server creation is currently provided by the
WebUI's **Add Minecraft Server** workflow.

The underlying safety checks remain active whether an operation is started from the menu or from a direct `mjust` command.

The interaction model is inspired by Universal Blue's `ujust` / `ugum` work in [ublue-os/packages](https://github.com/ublue-os/packages), while JustVoxel uses its own server-focused implementation.

For the complete interface and command reference, see [`docs/MJUST.md`](docs/MJUST.md).

## Web management

The WebUI source and the privileged Management Agent source are maintained in this repository and built/tested from the same appliance source commit. That source consolidation does not collapse the runtime security boundary: the browser-facing WebUI remains unprivileged and reaches approved privileged operations only through Management API v1 over the local Unix socket.

JustVoxel WebUI is intended for administration from a trusted local network. By default, Web management uses plain HTTP on TCP port `8099`, allowing direct access from the appliance LAN address without a self-signed certificate warning.

The default administrator is `voxel`. In the recommended/default **System account** authentication mode, the same real Linux `voxel` password is used by the WebUI, local console, and SSH password login when SSH password authentication is enabled. Authentication is performed through the AlmaLinux/RHEL PAM stack by the privileged JustVoxel Management Agent; the unprivileged WebUI does not keep a synchronized copy of that password.

An optional **Separate WebUI password** mode is available for administrators who intentionally want browser authentication to differ from the Linux/SSH password.

Because the default local WebUI does not use TLS, administrator credentials and sessions should only be used on a network you trust. Do not forward TCP port `8099` directly to the public Internet.

For the local-access, authentication, and security model, see [`docs/WEBUI.md`](docs/WEBUI.md).

**AI Agents & API Connections** provides a primary-administrator **AI & API Connections** workspace to manage independent AI agent and automation connections through the standard MCP and REST interfaces on the existing WebUI listener. Each connection has a live access level and instance scope; tokens and external OAuth bindings stay authoritative in the Management Agent. The local default remains unencrypted; use trusted HTTPS or private VPN access for protected remote connections. See [`docs/AI-API-CONNECTIONS.md`](docs/AI-API-CONNECTIONS.md).

## Storage, backups, and recovery

JustVoxel separates Minecraft data from backup storage so users can choose a layout that fits their machine or hypervisor.

The appliance can use supported local storage or network storage for backups, and Minecraft data can remain on the system filesystem or be migrated to supported local storage later.

Storage operations are guarded with device validation and exact typed confirmations for destructive actions. Backup and restore workflows use their own validation and safety checks rather than relying on the user to assemble commands manually.

See:

- [`docs/STORAGE.md`](docs/STORAGE.md) for storage and migration
- [`docs/RESTORE.md`](docs/RESTORE.md) for selected-instance full-data recovery

## Updates

JustVoxel keeps operating-system updates and Minecraft workload updates separate.

The appliance operating system is updated through bootc and can be managed through `mjust` system-management commands.

JustVoxel disables rpm-ostree package layering by default to keep deployed systems aligned with the tested appliance image. This does not affect system updates. For more details, see [rpm-ostree package layering](docs/SYSTEM.md#rpm-ostree-package-layering).

Each Minecraft workload has its own supported update flow, backup safeguards,
version policy, and rollback handling.

See [`docs/SYSTEM.md`](docs/SYSTEM.md) for operating-system maintenance and [`docs/MJUST.md`](docs/MJUST.md) for the Minecraft update workflow.

## Documentation

Start with the document that matches what you are trying to do:

- [Installation guide](docs/INSTALLER.md) and [installer design](docs/INSTALLER-DESIGN.md) — install JustVoxel on a VM or physical machine
- [`docs/MJUST.md`](docs/MJUST.md) — operate the appliance
- [`docs/MINECRAFT_RUNTIME.md`](docs/MINECRAFT_RUNTIME.md) — current multi-instance runtime design and implementation history
- [`docs/server-software.md`](docs/server-software.md) — supported Java and Bedrock server software and capability rules
- [`docs/plugin-workspace.md`](docs/plugin-workspace.md) — plugin discovery, installation, lifecycle, add-ons, and provider configuration
- [`docs/minecraft-network.md`](docs/minecraft-network.md) — optional Velocity entrance, lobby, membership, and network whitelist
- [`docs/STATUS.md`](docs/STATUS.md) — understand the appliance health dashboard
- [`docs/SYSTEM.md`](docs/SYSTEM.md) — OS status, updates, resources, reboot, poweroff, and firmware controls
- [`docs/NETWORKING.md`](docs/NETWORKING.md) — LAN management and supported remote-access providers
- [`docs/UPS.md`](docs/UPS.md) — conditional NUT/UPS monitoring, protection, and sharing
- [`docs/STORAGE.md`](docs/STORAGE.md) — storage choices, provisioning, mounts, and migration
- [`docs/RESTORE.md`](docs/RESTORE.md) — selected-instance full-data recovery
- [`docs/MIGRATION.md`](docs/MIGRATION.md) — import, export, and server migration
- [`docs/START_OVER.md`](docs/START_OVER.md) — retire all managed servers while preserving data and backups
- [`docs/AI-API-CONNECTIONS.md`](docs/AI-API-CONNECTIONS.md) — MCP/REST connections, tokens, OAuth, access levels and revocation
- [`docs/WEBUI.md`](docs/WEBUI.md) — WebUI authentication, access, and security model
- [`docs/MANAGEMENT.md`](docs/MANAGEMENT.md) — management layers and native Linux administration
- [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) — why JustVoxel is built as an immutable appliance
- [`docs/PACKAGES.md`](docs/PACKAGES.md) — package groups included in the common image and their purpose
- [`docs/BUILD.md`](docs/BUILD.md) — image composition, signing, CI, branches, and release mechanics
- [`docs/ROADMAP.md`](docs/ROADMAP.md) — current priorities, future features, and project non-goals

## Branches and builds

JustVoxel is open source. Developers are free to clone, fork, modify, build, test, and distribute their own versions using their preferred tools, infrastructure, and workflows, subject to the applicable licenses.

### Local development

Developers can clone or fork JustVoxel and work locally using their preferred development environment and tools. Source code, build scripts, Containerfiles, and validation tools are available in this repository.

Local development can include source testing, building appliance images, and testing on virtual machines or physical hardware. The existing build scripts can be adapted to suit individual development environments.

### GitHub development and contributions

Developers can use GitHub forks, branches, and GitHub Actions for their own development, builds, and testing. The existing workflows can be adapted to individual projects and environments.

External contributors submit pull requests targeting upstream `testing`.
Applicable PRs to `testing` run existing source checks and Development image
validation in GitHub Actions without publishing images.

Documentation-only changes covered by the workflow path filters do not trigger an automatic Development image build.

### Upstream development workflow

Keep `testing` usable as the shared integration branch. Choose the branch based
on regression risk regardless of diff size. If uncertain, propose a separate
branch.

- **Routine maintenance** includes small, contained, low-risk fixes and
  improvements, plus documentation and translation corrections. Maintainers
  can use reviewed direct commits to `testing` or an optional PR to `testing`.
  Both paths require relevant verification and human approval.
- **Major development** includes substantial new features, major reworks of
  existing working functionality, architectural changes, and high-risk changes
  involving persistent state, storage, backup, restore, recovery,
  authentication, or security boundaries. Start a temporary branch from current
  `testing` with a descriptive name such as `feat/name` or `rework/name`. Run
  relevant source tests, local or CI image builds, and applicable runtime
  validation before merging a PR to `testing`. Incorporate intervening `testing`
  changes and revalidate affected functionality before merging. Delete the
  temporary branch after successful integration with human approval.

Scope approval, branch creation and switching, commits, pushes, merges, and
promotion remain human-controlled. The existing requirements for protected
functionality and security apply to both paths.

### Official upstream build channels

| Channel | Purpose | Build source and trigger | Published tags |
| --- | --- | --- | --- |
| Development | Full WebUI showcase and development integration testing | Manual dispatch from `testing` for publication | `justvoxel-dev:testing` |
| Testing | Final VM and HWS appliance testing | Manual dispatch from `testing` | `justvoxel-vm:testing`, `justvoxel-hws:testing` |
| Stable | Official VM and HWS appliance releases | Validated `main` revision after an applicable promotion push, manual dispatch on `main`, or dispatch from a successful Home Server Base 10 Stable build | `justvoxel-vm:stable`, `justvoxel-hws:stable` |

Home Server Base 10 owns the schedule. After a successful Stable build on
`main`, its `trigger-justvoxel` job dispatches the JustVoxel Stable workflow on
`main` to rebuild the existing validated source.
[Home Server Base 10 dispatch job](https://github.com/home-server-project/home-server-base-10/blob/b985645df22c997830ffe0189fd958bae5c81f78/.github/workflows/build-stable.yml#L376-L386)

Development and Testing use Home Server Base 10 stable and share the verified testing-channel Management Agent package. Stable uses its separate verified stable Management Agent package. Official publishing signs and verifies image digests with Cosign.

### Stable promotion

These branch protections and release policies govern official upstream JustVoxel releases. Independent forks can choose their own development and release policies.

Both development paths converge on `testing`. For runtime-affecting changes,
verify relevant source checks, successful Testing VM and HWS builds for the
`testing` revision being promoted, and human runtime acceptance in the relevant
environment. If `testing` advances, revalidate affected changes before
promotion. Documentation-only changes can skip appliance runtime testing and
unnecessary image builds.

Promote exclusively through `testing` -> PR -> `main` within this repository.
Use a merge commit so `sync-testing-after-main` can fast-forward `testing`
using the preserved ancestry. The **Protect main** ruleset requires a pull
request and a passing `promotion` check, blocks force pushes and branch
deletion, and has no bypass actors. The `promotion` check verifies the PR's
source branch and repository. Image and runtime acceptance require their own
evidence.

The official Stable workflow publishes and verifies both images under a shared
`stable-YYYYMMDD-SHORTSHA-RUN_ID-RUN_ATTEMPT` tag and updates the moving
`:stable` channels. A separate job uses the same tag for the GitHub release.
A maintainer publishes the first release using the exact build metadata in the
workflow summary. Later releases use Git history between published releases
and report the versions installed in the completed VM and HWS images. The
online ISO has its own workflow and artifact.

See the [build guide](docs/BUILD.md#official-stable-releases) for the first
release procedure and publication recovery.

### Commit message conventions

Use `type(optional-scope): short descriptive subject` where practical. Scopes
are optional. Prefer one coherent purpose per commit and describe the actual
change. Existing descriptive subjects remain supported, including historical
commits.

Supported types are `feat`, `fix`, `improve`, `perf`, `security`, `docs`,
`i18n`, `refactor`, `deps`, `build`, `ci`, `test`, `chore`, and `revert`.

```text
feat(network): add managed MikroTik port forwarding
fix(minecraft): resolve current container image
improve(webui): simplify server management dialogs
docs: update project comparison
i18n: improve Ukrainian translations
security(api): strengthen token validation
build: update Go toolchain
test: extend migration regression coverage
```

Mark a breaking change with `!` immediately before the colon, as in
`feat(api)!: change the token format`, or add a
`BREAKING CHANGE: description` footer that explains the impact.
`BREAKING-CHANGE:` is also accepted as a footer marker. The release notes
generator uses these conventions to group changes.

## License

Apache-2.0. See [LICENSE](LICENSE).

Minecraft, Mojang software, supported server projects, plugins, and other
third-party components retain their own licenses and distribution terms.
JustVoxel does not embed upstream Minecraft server binaries or Mojang server
software in its bootc images.
