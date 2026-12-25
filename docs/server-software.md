# Minecraft server software

Add Server Simple Setup uses three states in the existing card: family, software,
then server name and game mode. It leads to the shared Review page. Advanced Setup
retains Server, Cross-play, Memory, Storage, Backups and Review, with software
grouped by capability. All ten Java server types and native Bedrock are selectable.

Add Server offers three family lanes: Plugins (Paper, Purpur, Spigot, Pufferfish, Leaf), Mods
(Fabric, NeoForge, Forge, Quilt), and Vanilla Java · Bedrock. Advanced Setup uses
these same three software lanes in its Server step.

The Minecraft Servers Add Server action opens or reuses one dedicated wizard tab
and starts fresh. Refreshing that wizard preserves the current step. A submitted
or partially completed creation retains its existing Review/recovery path.
Cancel and Review's Return to Minecraft Servers clear the Add Server draft and
review, focus the original tab when available, and try to close the wizard tab.
If the browser prevents closing, the wizard shows a message and Close tab button.

Setup resolves an exact stable Minecraft release. Spigot derives its JDK image
from that release: java21-jdk for 1.20.5–1.21.11 and java25-jdk for 26.x. Mod loaders
resolve a stable exact loader/build from their publisher metadata for
Recommended, while Latest and Specific on Fabric and NeoForge fall back to
verified prerelease (`beta`/`alpha`) loaders when no stable loader exists yet
for that Minecraft release (labeled `Beta`/`Alpha`). JustVoxel verifies the
exact game/loader pair using the existing upstream artifact verifier. The draft
carries these pins through Review/Create. No manual loader control is needed.
New server types use a pinned runtime; this does not enable ongoing game updates.

Initial Setup and Add Server resolve the selected container channel for the
appliance's platform. Setup reuses the exact image when it is already cached
and downloads it by digest when needed. The new server keeps the verified digest
and the selected channel so Container Update can check that channel later.

Leaf Setup and Version use verified JARs from the official Winds-Studio/Leaf
GitHub releases. Recommended selects the newest production Minecraft version.
Latest selects the numerically newest verified version, including early
development builds. Specific lists verified versions with their Leaf status.
Bedrock compatibility is checked against the selected Minecraft version.

Simple Setup enables managed cross-play only when compatibility is proven for its
exact runtime. Missing cross-play evidence leaves Java setup available with
cross-play disabled. Advanced Setup validates an enabled cross-play choice
separately; disabling it permits a valid Java server to continue. Fabric and
NeoForge require exact platform compatibility; Forge, Quilt and Vanilla are Java
only. Existing storage, backup and port safety remain authoritative.

Advanced Setup makes Cross-play available for a valid Java selection on software
with a managed Cross-play path. Enabling it checks the selected release against
the current published Geyser Java target. Paper, Purpur, Pufferfish, Leaf, and
Spigot can use the current target directly. Older releases can use managed
ViaVersion when Modrinth lists a usable Paper-compatible ViaVersion build
covering both the selected Minecraft version and the current Geyser target,
preferring `release` builds and falling back to listed `beta` builds
(`MODRINTH_ALLOWED_VERSION_TYPE=beta` in the runtime environment; `alpha` builds
are not accepted).

Minecraft Update → Version and Server Migration → Switch use the same
compatibility check. Recommended follows the server software's release
recommendation. Version checks an imported server's configured Specific
version, and Switch checks the target software at the exact installed version.
Version uses the newest stable loader release for Recommended on Fabric and
NeoForge, while Latest (and Specific) can also select a newer Minecraft release
that currently only has a verified prerelease (`beta`/`alpha`) loader. Forge,
Quilt, Spigot, and Pufferfish share Setup's verified release for both
Recommended and Latest. For Spigot, Version saves the release
preference separately and maintains components for the exact installed game
version. It does not apply Spigot game-version changes. The individual status
fields can still show verified game or component information when the overall
update cannot be verified.

Fabric and NeoForge are verified independently for the exact Minecraft and
loader versions against the managed mod artifacts. If verification fails, Setup
shows a verified compatible release for the chosen software when one is
available. Users can choose that release or turn Cross-play off to continue
with their original Java selection.

| Software | Plugins & Mods workspace | Managed Bedrock cross-play |
| --- | --- | --- |
| Paper, Purpur, Pufferfish, Leaf | Plugins: Modrinth, Hangar, configured CurseForge | Existing Spigot-family implementation |
| Spigot | Plugins: Modrinth and configured CurseForge with Bukkit compatibility | Spigot-family Geyser/Floodgate with managed ViaVersion |
| Fabric | Mods: Modrinth and configured CurseForge | Only a proven current Geyser-Fabric game/loader pair, Floodgate-Fabric and exact-version Fabric API |
| NeoForge | Mods: Modrinth and configured CurseForge | Only a proven current Geyser-NeoForge game/loader pair and Floodgate-NeoForge |
| Forge, Quilt | Mods: Modrinth and configured CurseForge | Unavailable |
| Vanilla | Unavailable | Unavailable |
| Native Bedrock | Unavailable | Native Bedrock clients; no Geyser/Floodgate |

Spigot's Hangar provider stays unavailable: the current Hangar platform mapping
only proves Paper compatibility. Modrinth releases must explicitly include
`spigot` or `bukkit` and the exact Minecraft version; installation also requires
a usable Bukkit `plugin.yml` descriptor. CurseForge exact file platform markers
must provide positive evidence for Compatible only; absent evidence stays unknown
and requires artifact validation. Platform inheritance and exact release checks
apply independently of Minecraft release number. Spigot proves installed plugin
activation from live RCON plugin inventory; the Paper family retains strict
PluginInitializerManager startup-log proof.

For Fabric and NeoForge, setup preview and installation resolve the same
publisher releases for the selected Minecraft version and loader. Geyser's
Modrinth catalog identifies release and beta candidates by game and platform. JustVoxel
downloads the corresponding exact build from the official GeyserMC download API
and checks its default channel, platform and SHA-256. The downloaded JAR must declare compatible Minecraft and
loader dependencies and register the Bedrock protocol currently advertised by
Geyser. A historical build may match Minecraft while supporting a different
Bedrock protocol.

Floodgate and Fabric API resolve independently from their fixed Modrinth
projects, using their own release catalogs, SHA-512 checksums and mod
descriptors. An unsupported combination and a publisher or verification failure
produce different results. The verified artifacts are staged together before
replacement in `mods`.

Run `tests/verify-managed-crossplay-live.sh` for an opt-in report on Minecraft 26.2
and 26.3 on both Fabric and NeoForge. Pass platform, Minecraft version and loader
version triples to add cases. The report includes exact artifact digests, dependency rules and Geyser
protocol evidence. Audit, preview and installation examine eligible releases
newest first. A temporary download failure or incompatible build permits
fallback within the search budget. Invalid metadata or checksum failures stop
verification. The report distinguishes a completed unsupported search from
an incomplete search where compatibility remains unknown. Neither counts as
a positive control. Verification errors, unresolved publisher failures or a
missing successful resolution and suspension inspection on either platform
cause the live check to exit with 1.

For isolated offline inspection, run
`python3 tests/managed_crossplay_evidence.py "$HOME"/justvoxel-evidence.*`
with one directory containing the four recorded Geyser samples. This checks
their pinned hashes, dependencies, protocol registrations and suspension
with a synthetic Floodgate companion. It cannot establish current publisher
availability or verify a complete live installation.

Managed mods have root-private per-instance ownership evidence. Unowned canonical
files, modified owned files and duplicate managed mod identities block replacement.
Interrupted replacement retains rollback evidence; disabling cross-play removes
only verified owned Geyser/Floodgate binaries and preserves configuration, identity
material and Fabric API, which other mods may also need.
The existing Podman data-mount labeling model remains unchanged.

For standalone Fabric and NeoForge, ordinary starts reuse a locally verified
set for the exact committed Minecraft and loader versions. The first
installation, a missing artifact, a changed version, an explicit managed update
or a reviewed Switch installation still requires verification with the official
publishers. The private ownership receipt keeps its schema-1 format for
previous images. JustVoxel publishes exact compatibility evidence as an
extended attribute of the same file. A receipt without the attribute can gain
it locally when its recorded hashes and mod descriptors prove the exact
runtime pair. If that proof is incomplete, startup requires fresh verification
and preserves the installed files if verification fails. The server's Runtime
journal identifies the component and failure category, including malformed
publisher metadata.

The configured Geyser numeric port is reserved and published over **both TCP and
UDP**, with firewall ownership tracked for both protocols. It cannot share a TCP
port with a Java server. The primary Geyser transport is NetherNet; this change
does not allocate another WebRTC port or install a signaling service.

Source checks do not establish runtime compatibility or visual acceptance. Verify
these changes in the development VM before release.

Publisher references used by this implementation:

- [Geyser supported versions](https://geysermc.org/wiki/geyser/supported-versions/)
- [Geyser setup, platform configuration and TCP/UDP requirements](https://geysermc.org/wiki/geyser/setup/)
- [Official Geyser download API](https://geysermc.org/wiki/api/downloads.geysermc.org/build-latest/)
- [Floodgate-Modded publisher project](https://modrinth.com/mod/floodgate)
- [Modrinth project-version API](https://docs.modrinth.com/api/operations/getprojectversions/)
- [Fabric API publisher project](https://modrinth.com/mod/fabric-api)

## Native Bedrock

Bedrock is a separate server runtime using
`docker.io/itzg/minecraft-bedrock-server:stable`, with per-instance persistent
storage mounted at `/data`. It has no Java image, Java heap, plugins, mod loaders,
or managed Geyser/Floodgate cross-play. Survival, Creative and Adventure are
available as initial game modes. Servers remain open to authenticated Bedrock
players; JustVoxel does not currently provide a Bedrock allow-list workflow.

Setup verifies the official Minecraft Services `serverBedrockLinux` release URL
and pins its exact numeric version. Preview releases and moving `LATEST` versions
are refused. An unavailable or changed release requires reviewing setup again.
Restarting a Bedrock container keeps the selected game version.
In Minecraft Update → Version, native Bedrock shows the installed version when
startup evidence is available and compares it with the official release. Geyser,
Floodgate, and ViaVersion are marked Not applicable. Recommended and Latest select
the official stable Bedrock release. Specific version checks for that exact
artifact at the official Linux release URL. Preview releases, unavailable artifacts,
and downgrades are refused. The selected preference is stored separately from the
exact game pin, and applying it leaves the stable container channel and committed
image selection in place.

Before activation, JustVoxel completes a cold backup and stages a copy using
the independent restore transaction. The new runtime opens the staged data while
the original directory is held for recovery. A failed activation restores the
original data and runtime together. An update succeeds only after Bedrock is
ready and its startup banner confirms the selected release.

An administrator can use the existing Management API configuration Apply
(`POST /v1/minecraft/instances/{id}/activate`) to correct the two legacy
settings for LAN discovery and the allow list on a stopped Bedrock server.
The WebUI settings review offers Apply only when displayed settings change.
Container image updates preserve the committed settings.

NetherNet uses one unique TCP signaling port (first candidate 19132) and a unique
contiguous UDP gameplay range (first candidate 19140), with at least one UDP port
per maximum player. Both active listeners and stopped instance reservations are
checked. Native containers use host networking so Bedrock advertises appliance
addresses without a guessed NAT address. LAN broadcast discovery is disabled;
connect using the appliance address and the server's TCP port. Routers and
external firewalls must allow the TCP port and complete UDP range as well.
JustVoxel tracks ownership of each firewall port, preserves pre-existing rules,
and removes only operation/instance-owned rules during rollback or deletion.

Simple Setup selects Bedrock through family, software, then name/game mode and
uses the shared Review. Advanced Setup retains six steps; its Cross-play step
shows the native connection and exact release, and Memory offers only a container
limit. The existing identity, lifecycle, boot preference, backup inventory and
cold-backup/transactional restore paths apply. Restore requires the same instance,
Bedrock software and exact version, and validates Bedrock world headers without
using Java NBT metadata. Java/Bedrock conversion is unsupported.

## Appliance timezone

Minecraft setup and Review have no independent timezone setting. New instance
configuration does not store one. Java and Bedrock containers inherit appliance
time through a read-only `/etc/localtime` mount; change the authoritative timezone
under System → Date & Time. Legacy timezone fields remain readable for deployed
records and recovery journals but are not used to generate new runtimes.

Upstream contracts:
[Bedrock image configuration](https://github.com/itzg/docker-minecraft-bedrock-server#nethernet),
[official release metadata](https://net.web.minecraft-services.net/api/v1.0/download/links).


## Software conversion in Server Migration

**Server Migration → Switch** replaces Minecraft Update's former Switch tab.
Minecraft Update contains Container and Version only. Switch shares Setup's
catalogue and artwork, keeping all eleven cards visible: Paper, Purpur, Spigot,
Pufferfish, Leaf, Fabric, NeoForge, Forge, Quilt, Vanilla Java and native Bedrock.
Current is yellow and not selectable; Available offers a review of at least one
implemented action; Not Supported is dimmed, disabled and remains visible.

The supported Paper family is **Paper / Purpur / Pufferfish / Leaf**, in all
directions where the exact game/runtime and required cross-play can be verified.
Vanilla-to-Paper-family and Vanilla-to-loader use the target runtime's normal
world loading. Paper-to-Vanilla and Paper-to-loader use verified, version-aware
layout relocation under the configured `level-name`: Overworld data files on
26.1+, and Nether/End directories on supported pre-26.1 releases. Unverifiable
or conflicting layouts block those actions.
Software conversion never upgrades or downgrades Minecraft. An unavailable exact
target build blocks conversion. The target remains at the reviewed exact pin;
Minecraft Version is the separate operation for release and policy changes.

Convert preserves the same immutable instance and its normal placement, ports
and backup destination. Clone and convert creates a separate immutable instance
with a new data directory under the same root, the same backup destination and
safe new ports allocated automatically. It preserves the original, uses a
consistent cold source copy and meaningful exact-runtime verification, and leaves
a successful clone stopped. Clone names derive from source name and target
software and can be renamed normally. Failures use existing transaction recovery
and cannot become successful merely because a container started.

Incompatible and unknown/unverified content blocks in-place Convert. Review
lists named blockers and links to the selected server's Plugins & Mods workspace.
Provider/catalogue failure does not mean compatible. No plugins or mods are
automatically removed, disabled, replaced, updated or downloaded by Switch.
Reopening or refreshing Switch re-evaluates current inventory. An experimental
clone may remain available when Convert is blocked, while preserving the original.
A target is Available whenever Convert or protected Clone is available.

Leaving any mod loader for another runtime offers protected experimental Clone
when the target is safe to attempt. Historic mod-added blocks, items, dimensions
and entities can be lost even when the mods directory is empty. RCON and world
startup evidence verify runtime readiness only. [Fabric mod compatibility](https://docs.fabricmc.net/players/installing-mods),
[Quilt loader compatibility](https://quiltmc.org/en/about/faq/),
[Forge registry handling](https://docs.minecraftforge.net/en/1.21.x/concepts/registries/),
[NeoForge server guidance](https://docs.neoforged.net/user/docs/server/).

For Vanilla to Paper, Paper documents automatic migration during startup.
The runtime image selects the server type and exact game release. For the
reverse direction, JustVoxel uses the configured level name, moves the separate
Nether and End directories for the supported pre-26.1 layout, and moves Paper's
five Overworld metadata files into the shared level data path for 26.1 and later.
Missing or ambiguous transformation paths block review. The moves preserve
neighboring data, including custom dimensions, but do not establish that the
target can interpret custom content. [Paper migration guidance](https://docs.papermc.io/paper/migration/),
[itzg Paper-family runtime options](https://docker-minecraft-server.readthedocs.io/en/latest/types-and-platforms/server-types/paper/).

Leaf supports optional Linear region formats. Switch checks the configured world
tree, including custom dimensions, for region file formats before leaving Leaf.
Linear or ambiguous region files block review until a compatible transformation
is available. Release metadata establishes what Leaf publishes for an exact
game version. It provides no portability guarantee for those worlds.
[Leaf region format guidance](https://www.leafmc.one/en/docs/how-to/optimize-leaf-server),
[Leaf releases](https://github.com/Winds-Studio/Leaf/releases).

Spigot stays outside the verified world transformations. Paper documents a
layout divergence with Spigot from Minecraft 26.1. Java and native Bedrock
conversion is unsupported. [Paper migration guidance](https://docs.papermc.io/paper/migration/).

Managed cross-play availability and installed artifact compatibility are
separate checks. Geyser publishes distinct Paper/Spigot, Fabric and NeoForge
artifacts. Paper-family Switch checks installed Geyser and Floodgate bytes
against the reviewed artifact hashes and verifies the active target stack.
Fabric and NeoForge also have private per-instance ownership evidence. The
inventory binds that evidence to installed bytes. An archive alone does not
carry that evidence. No current Switch direction between distinct runtimes has
a supported shared Fabric or NeoForge ownership platform. Review blocks a move
that would require managed replacements or execute unverified source-loader
mods on a Java-only target. Geyser verification does not exercise a real
Bedrock client. [Geyser platform downloads](https://geysermc.org/download),
[Geyser release support](https://geysermc.org/wiki/geyser/supported-versions/).

Switch keeps the content-preservation setting on the verified target to suppress
automatic executable downloads. Verification uses logs bounded to the active
container session, alongside exact version and image checks and successful RCON.
For enabled cross-play, verification also checks the managed runtime components
and UDP listener. Failed in-place conversions restore the cold archive through
the existing restore transaction. Interrupted operations keep the same recovery
authority and never retry conversion automatically.

The source configuration matrix uses fixture publisher responses, the production
planner and renderer, and real local port reservation checks. The root restore
fixtures use real temporary archives and production extraction and rollback.
These checks need to pass before real appliance acceptance. The previously
observed VM evidence covers historical failed-clone recovery and a Java-only
Vanilla-to-Purpur clone at Minecraft 26.3.
