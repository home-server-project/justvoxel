# JustVoxel server migration

## Shared Management API status

Server migration **Export, Import, and Recovery** now share the authoritative Management API/backend. The Agent owns reviewed planning and fingerprints, the exclusive server-migration operation family, persistent operation tracking, player interruption requirements, source and destination revalidation, temporary local/configured-backup/device/NFS/SMB transport handling, transactional execution, verification, rollback state, and conservative restart/interruption recovery.

`mjust export`, `mjust import`, `mjust migration-recover`, and the Administrator
WebUI Server Migration workflows are thin frontends over the same shared
Management API. Every workflow first binds one existing immutable `jv-…`
instance. Import preserves the supported source choices without returning mount,
storage, rollback, or Minecraft lifecycle authority to either frontend. Export,
Import, Recovery, persistent operation state, reconnect behavior, and recovery
handoff are shared through the Management Agent.

### WebUI Server Migration

Administrators can open **Storage & Backups → Server Migration** in the WebUI. Its normal tabs are **Export**, **Import**, and **Switch**. Recovery is contextual through existing operation links when Export or Import needs attention. Export, Import, and Recovery use the same Agent discovery, reviewed planning, fingerprints, Apply endpoints, persistent operation journal, rollback semantics, and needs-attention state used by `mjust`.

The WebUI does not mount filesystems, manipulate Minecraft data, execute migration
helpers, or implement storage policy directly. Temporary SMB credentials are
supplied only for the current planning or Apply request. Export and source SMB
passwords are Apply-only. They are not stored in reviewed plans, URLs, hidden
persistent state, or the operation journal.

After a successful Export, **Done** returns to a fresh Export screen and clears the completed operation from the workspace URL. It keeps the operation journal and diagnostic log. Export success and failure views offer **Logs**, opening System → Logs → Migration and selecting that operation's log when it exists. The log records the reviewed normalized bundle filename, destination, and destination type, and repeats them after successful completion; existing secret and host-identity redaction still applies.

Refreshing or reopening a migration reconnects to the selected instance's current
persistent Agent operation. If Import reaches `needs_attention`, the WebUI exposes
the Agent-owned Recovery handoff for that same instance. Browser file upload is
intentionally outside migration v1; imported data must already be reachable
through a supported local, configured-backup, device/USB, NFS, or SMB source.

JustVoxel migration moves the **complete persistent Minecraft server state** to another JustVoxel installation. It is separate from normal JustVoxel Backup/Restore.

- **Backup / Restore** protects the current appliance and uses its configured backup destination.
- **Export / Import** is for reinstall, VM-to-VM, VM-to-physical-hardware, physical-hardware-to-VM, another machine, or an existing external Paper server.

The normal commands are:

```text
mjust export
mjust import
```

Every valid registered JustVoxel server instance can be exported. Native Export uses the software and runtime configuration of the selected instance. A native JustVoxel export is one portable `justvoxel-migration-*.tar.gz` file. It contains the portable Minecraft data tree, a versioned source manifest, and a SHA-256 integrity index. SHA-256 detects corruption; it does **not** prove who created the file or make an untrusted bundle trusted.

## Supported Import sources in migration v1

Native Import restores every valid registered JustVoxel server type to a destination running the same software. The verified manifest supplies the exact Minecraft release and, for mod loaders, the loader version. Cross-software native imports require a supported conversion. External source detection and import support are narrower.

For a Fabric or NeoForge member of Minecraft Network, native Export streams a
standalone archive while the source is stopped. It preserves the original
standalone Bedrock preference, Geyser and Floodgate JARs, Fabric API when in use,
configuration, Floodgate keys, and player data. It restores the standalone
forwarding configuration and writes online mode for Java players authenticated by
Velocity. The source data tree and membership stay intact.

Review and confirm the native Import on a compatible standalone destination.
That confirmation authorizes the exact indexed executable content. JustVoxel
validates the staged files, checks matching publisher metadata when available,
and records destination-local ownership for the exact imported artifacts. An
unavailable publisher does not require replacing historical JARs or downloading
new ones. When enabling Bedrock on a destination that has no assigned Bedrock
port, the import plan reserves the destination's reviewed TCP and UDP port.
Legacy portable schema 4 suspension data can be reconstructed in a reviewed
native Import when the export includes a consistent standalone online-mode
representation and the expected artifacts and configuration. Historical Network
exports that recorded `online-mode=false` cannot establish authenticated player
identity for standalone Import. Ordinary full backups retain same-instance
recovery behavior.

Supported Import sources:

- JustVoxel native migration bundle for the same software or a supported conversion
- existing JustVoxel `minecraft-*.tar.gz` backup
- Paper server directory/archive
- `itzg/minecraft-server` using `TYPE=PAPER`
- vanilla server -> Paper/Purpur, with an explicit conversion warning

Generic import formats:

- directory
- `.tar.gz` / `.tgz`
- normal `.tar`
- `.zip`

ZIP uses Python's built-in ZIP support already present in JustVoxel; no additional archive package is installed. 7z and RAR are not supported.

External sources without automatic import support include:

- Spigot
- Fabric
- Forge
- NeoForge
- Quilt
- native Bedrock
- modpacks and arbitrary modded launchers
- arbitrary custom Minecraft launchers

If one of those is detected, JustVoxel stops before live data is changed.

## What migration preserves

Migration copies the complete persistent server directory rather than rebuilding a world from selected pieces. That includes, when present:

- Overworld, Nether and End
- player data, inventories and positions
- advancements and statistics
- whitelist, bans and ops
- plugins and plugin configuration
- Geyser/Floodgate configuration
- Floodgate keys
- `server.properties`
- other persistent Minecraft/Paper data

Destination-machine state is deliberately recreated rather than blindly copied. Disk UUIDs, old mount paths, old backup paths, system accounts, SSH configuration, WebUI credentials, host identity, bootc state, firewall machine state and the old RCON password are not imported as destination configuration.

The source Java/Bedrock ports are hints. Destination ports are checked locally. Memory and UID/GID belong to the destination machine. RCON credentials are regenerated.

## Minecraft version safety

Migration is **not** a Minecraft upgrade.

JustVoxel determines the exact source Minecraft version from native metadata or recognizable Paper/itzg server evidence. The first imported start is pinned to that version. It never switches an imported world to `LATEST` automatically.

If the source version cannot be determined, the administrator must provide the
exact source version. If JustVoxel cannot confirm that exact version for the
selected destination, import stops before activation.

After a migration succeeds and gameplay has been checked, a later version change is a separate operation:

```text
mjust update-minecraft
```

Opening a world with a newer Minecraft version can modify it irreversibly, which is why migration and upgrade remain separate.

## Java online-mode / player identity safety

Java imports require `online-mode=true`. Native Bedrock imports validate the Bedrock world tree.

If the source reports `online-mode=false`, automatic complete migration is refused. Online-mode and offline-mode can assign different UUID identities, which can disconnect the correct player from inventory, position, advancement, whitelist, ops and plugin data.

For Java sources, if identity mode cannot be determined, JustVoxel requires the administrator to explicitly confirm that the source used `online-mode=true` before activation. If a native manifest and `server.properties` disagree, the import is refused.

Geyser/Floodgate Bedrock identity is handled separately and does not make an offline-mode Java migration safe.

## Imported plugins are executable code

For an external Paper/itzg import, JustVoxel warns when plugin JARs are present. Minecraft plugins are executable server code and will run inside the Minecraft container.

JustVoxel preserves them; it does not silently remove or disable them. Only import plugins from a source you trust.

Native JustVoxel-to-JustVoxel migration does not repeat the external-code warning as an alarm on every move.

## EULA

A source server may contain `eula.txt`. That file is server data, not destination
administrator consent. Import targets an already-created instance whose reviewed
setup recorded its own EULA acceptance; JustVoxel never infers destination
acceptance from an imported `eula.txt`.

## Transport choices

`mjust import` and `mjust export` can use:

- a local path
- an already-mounted filesystem
- an attached disk/partition
- USB/removable media
- the currently configured JustVoxel backup location
- a one-time NFS share
- a one-time SMB/CIFS share

Temporary NFS/SMB migration mounts do not add `/etc/fstab` entries. Temporary SMB credentials are created only below `/run/justvoxel-migration`, mode `0600`, and are deleted during cleanup.

### Temporary removable-media filesystems

Migration v1 allows temporary mounts of these existing filesystems:

- ext4
- XFS
- Btrfs
- exFAT
- FAT32/vfat

The actual mount is attempted by the running JustVoxel kernel. If a filesystem is recognized on the media but is not mountable by the running image/kernel, migration fails clearly without formatting or modifying the media. This is important for Btrfs/exFAT because kernel capability can vary by appliance/kernel build.

NTFS is intentionally unsupported in migration v1. JustVoxel does not add an NTFS package or use a fallback userspace driver automatically.

Normal migration **never formats removable media**.

For media JustVoxel mounts itself:

- import uses read-only mounting where possible, with `nodev,nosuid,noexec`;
- export uses a writable mount with `nodev,nosuid,noexec`;
- the media is unmounted after completion;
- JustVoxel reports when it is safe to remove a USB device.

If the administrator mounted the filesystem before starting migration, JustVoxel uses that existing mount and does **not** unmount it afterward.

FAT32/vfat has a single-file size limit of 4 GiB minus 1 byte. Export performs a conservative preflight and refuses a migration that cannot safely be guaranteed to fit as one file.

## JustVoxel -> JustVoxel

On the source JustVoxel, select the instance to export:

```text
mjust export
```

Choose a destination such as local storage, USB, configured backup storage, temporary NFS or temporary SMB. Export acquires the normal Minecraft maintenance lock, checks players, gracefully stops a running server, captures the full persistent data tree, creates the manifest/integrity index, verifies the completed `.partial` archive, atomically renames it to the final `.tar.gz`, then restarts Minecraft only if export stopped it.

Move the resulting file to the destination JustVoxel.

On the destination, first create and select the destination instance:

```text
mjust import
```

Select the bundle. JustVoxel verifies SHA-256 integrity, source compatibility and
exact Minecraft version before replacing that instance's data. Migration never
selects a destination by archive name or friendly server name.

## Existing JustVoxel backup

An existing completed JustVoxel backup such as:

```text
minecraft-2026-09-15-043000.tar.gz
```

or a current backup named `minecraft-paper-2026-10-09-1506.tar.gz` can also be selected by `mjust import`. Current native exports use names like `justvoxel-migration-minecraft-paper-2026-10-09-1506.tar.gz`. Naming does not change archive contents or import compatibility.

If its `.meta.json` sidecar is present, migration uses useful metadata. Older valid JustVoxel backups without the sidecar remain usable when the Minecraft data itself can be identified safely.

This does not rename Backup/Restore into Migration. Normal `mjust restore` and `mjust restore-full` remain same-appliance recovery operations.

## Existing itzg Docker Paper server

These instructions assume `TYPE=PAPER` and persistent `/data`.

1. Find the container and confirm that the persistent server data is mounted at `/data`:

```text
docker inspect <container-name>
```

Look in `Mounts` for the entry whose destination is `/data`. Identify its bind-mount source or Docker volume.

2. Stop the Minecraft container cleanly:

```text
docker stop <container-name>
```

3. Archive the **complete `/data` contents**, not only the world directory. If `/srv/minecraft/data` is the host bind mount, for example:

```text
tar -C /srv/minecraft/data -czf paper-server.tar.gz .
```

A normal ZIP archive of the same complete server directory is also accepted.

4. Move the archive to JustVoxel by local copy, attached disk, USB, NFS or SMB.

5. Run:

```text
mjust import
```

JustVoxel should identify the server as `itzg/minecraft-server + Paper` when its Paper data markers are present. It does not require a JustVoxel manifest.

Do not restart the original server and continue playing after taking the migration archive unless you intentionally plan to discard those later changes.

## Existing itzg Podman Paper server

The process is the same, using Podman:

```text
podman inspect <container-name>
podman stop <container-name>
```

Find the persistent mount whose container destination is `/data`. Archive the complete host bind-mount directory or volume contents:

```text
tar -C /path/to/persistent/data -czf paper-server.tar.gz .
```

Then transfer the archive and run `mjust import` on JustVoxel.

For a Quadlet deployment, the persistent host path is also normally visible in the Quadlet `Volume=...:/data...` entry.

## Native / normal Paper server

Stop Paper cleanly using the normal console/service method for that server.

Archive the **server working directory** containing `server.properties`, the world directories, `plugins/`, whitelist/ops/bans and Paper configuration. Example:

```text
tar -C /srv/paper -czf paper-server.tar.gz .
```

Move that archive to JustVoxel and select it with `mjust import`.

Do not archive only `world/`; that would not be a complete server migration.

## Crafty Controller

Stop the individual Minecraft server in Crafty before exporting it.

Use the server's normal Crafty export/download when it contains the complete Minecraft server working directory. If Crafty provides a normal `.zip`, JustVoxel can import that ZIP directly; no ZIP -> tar.gz conversion is required.

The selected archive/directory must ultimately contain the server's `server.properties`, world data and other persistent Minecraft files. Do not export Crafty's entire application/database and assume that is a Minecraft server directory.

## PufferPanel

Stop the Minecraft instance in PufferPanel.

Identify that instance's Minecraft server data/working directory—the directory containing `server.properties`, worlds and plugins—and archive or copy that directory. Transfer it to JustVoxel and run `mjust import`.

PufferPanel application configuration itself is not the migration source; the Minecraft instance data is.

## AMP

Stop the Minecraft instance in AMP.

Export/copy the instance's Minecraft working directory containing `server.properties`, worlds and plugins. Transfer that directory/archive to JustVoxel and run `mjust import`.

AMP host identity, users and AMP service configuration are not imported into JustVoxel.

## VM migration examples

Useful transfer choices for a JustVoxel VM include:

- attach a second temporary virtual disk containing the migration archive;
- copy the archive to the VM and choose Local file;
- temporary NFS;
- temporary SMB/CIFS.

A disk used once as a migration source is mounted temporarily; selecting it for migration does not permanently adopt or reconfigure it as JustVoxel storage.

## Physical-hardware migration examples

Useful choices include:

- USB drive/stick;
- attached second disk/partition;
- local copied archive;
- temporary NFS;
- temporary SMB/CIFS.

For USB import, JustVoxel discovers devices, displays block-device details and requires an explicit selection. It does not pick a removable device automatically.

## Temporary NFS

Choose `Temporary NFS share` from Import or Export and enter a source such as:

```text
server:/srv/migration
```

The mount exists only for the operation. Import is mounted read-only; export is mounted writable. JustVoxel verifies the mounted source and unmounts it during cleanup. No permanent `/etc/fstab` entry is created.

## Temporary SMB/CIFS

Choose `Temporary SMB/CIFS share` and enter a source such as:

```text
//server/migration
```

Enter the temporary username/password when prompted. The password is not placed in `/etc/fstab` or on the command line. The temporary credential file lives below `/run/justvoxel-migration` with root-only permissions and is removed during success, cancellation or failure cleanup.

This is a useful migration path between an existing Linux/Windows/NAS host and a disposable JustVoxel VM.

## Import into a new JustVoxel appliance

Complete First Setup, or use **Add Minecraft Server**, to create the destination
instance before importing. Its setup establishes destination-owned storage,
memory, ports, backup policy, runtime credentials, immutable identity, and EULA
acceptance. Stop that instance, then open Server Migration and select it.

Import means **replace the selected instance's persistent Minecraft server
state**. It does not create an instance, adopt source disk paths or host identity,
or silently target a first/default server. The imported source Minecraft version
is pinned for its first start.

JustVoxel stages and validates the candidate before asking for the final exact confirmation:

```text
Type IMPORT to continue:
```

The existing destination server is protected until the imported server passes runtime and full JustVoxel validation.

## Transaction and automatic rollback

Import never extracts directly over the live Minecraft data directory.

The sequence is:

1. identify and validate source;
2. check archive/directory safety and available space;
3. copy/extract to staging;
4. identify server type, online-mode and exact Minecraft version;
5. determine destination-specific configuration;
6. acquire the shared Minecraft maintenance lock;
7. perform a final player check;
8. gracefully stop the selected Minecraft instance if required;
9. preserve the old live data and destination runtime/firewall state;
10. activate the staged server by same-filesystem rename;
11. apply destination ownership and SELinux `container_file_t` labels;
12. render destination runtime with a new RCON secret;
13. start Minecraft;
14. validate the selected runtime using Java readiness and software checks or native Bedrock player status;
15. run appliance validation;
16. remove transaction/safety data only after success.

If imported runtime validation fails, JustVoxel attempts to restore the selected
instance's old data, configuration, rendered environment, Quadlet/runtime files,
backup unit/timer state, and Java/Bedrock firewall state.

A successful rollback reports:

```text
Import failed.
Original server restored and validated.
```

JustVoxel automatically finalizes a verified rollback and keeps the Import
result and diagnostic log. A later Import can also finalize an older rolled-back
transaction after verifying its retained recovery evidence and destination
snapshot. This cleanup leaves the current Minecraft data, configuration, and
service state untouched.
If Minecraft was restored and validated but cleanup did not finish, the Import
requires attention. Use Migration Recovery to finish cleanup before starting
another Import.

If rollback itself cannot be validated, JustVoxel reports a **CRITICAL** state and retains all recovery evidence under the `.justvoxel-import-*` transaction directory. Do not delete that recovery directory until the appliance is recovered.

## Guided migration recovery

Use `mjust migration-recover` when an Import leaves retained rollback/recovery evidence or an interrupted persistent migration operation requires administrator attention.

Recovery is owned by the Management Agent and uses the same exclusive
server-migration operation family as Export and Import. The Agent discovers
retained Import recovery state for the selected instance, validates that exact
configured destination, requires reviewed recovery confirmation, and removes
transaction evidence only after the rollback state is safely finalized.

If the Management Agent or appliance restarts during an active migration operation, the persistent operation journal is preserved conservatively as requiring attention rather than assuming success or silently restarting destructive work.

## After migration

After a successful import:

```text
mjust status
mjust validate
mjust backup
```

Also test the real clients you use, including Java and Bedrock when enabled, and reboot once to confirm normal persistence before decommissioning the source server.


## Switch server software

Software Switch moved from Minecraft Update into **Server Migration → Switch**.
Minecraft Update now owns Container and Version only. Switch reuses the selected
instance and Setup's eleven software cards and local artwork. It does not change
Export/Import transports or archive formats. All cards remain visible:

- **Current**: yellow, identifies current software, not selectable.
- **Available**: at least one supported structural action can be reviewed.
- **Not Supported**: dimmed and disabled; JustVoxel has no verified conversion path.

For initialized servers, Switch holds the exact installed Minecraft game version fixed. The installed
version comes from the selected server's startup log and can be reviewed while
the server is stopped. The destination runtime, loader and image are verified
for that same version. Changing Minecraft version is a separate Version
operation. The destination stays pinned to the reviewed Minecraft version,
loader, image digest and publisher build where the server software supports a
build pin. Apply checks the reviewed runtime and the current source evidence.
If either changes, refresh Switch and review the new plan.

A stopped Java source with an exact committed pin can also qualify for Clone
before its first Minecraft initialization. Switch verifies the registered
configuration and storage, checks retained startup history, and inspects the
entire data tree. A newly provisioned empty tree can qualify, as can a tree
containing only known initial files and allowed plugin, mod and configuration
content. Initialized or damaged worlds require verified installed-version
evidence.
World directories, damaged world data and other ambiguous evidence block this
path. The review shows the configured pin as the Minecraft version and the
installed-version evidence stays empty. Convert remains unavailable on this path.

The Switch capability table covers Paper, Purpur, Pufferfish, Leaf, Vanilla,
Fabric, NeoForge, Forge and Quilt. A destination can offer **Convert existing
server**, **Clone and convert**, or both. Incompatible content, unverified
content and missing required dependencies block Convert. Clone review shows
each affected plugin or mod by name, filename and folder, with a reason. Review
the files that will stay and explicitly accept the listed exclusions before
cloning. Publisher failures leave compatibility unverified. The Plugins & Mods
link opens that workspace for the selected source instance.

A cross-play source can offer a Java-only clone with the relevant managed
cross-play executables excluded. **Preserve cross-play** requires a verified
destination stack at the exact reviewed game version. Review lists the
destination artifacts that will be installed when a different stack is
required. Existing verified same-platform components can stay in place. An
unavailable preserve choice prevents that Clone from proceeding.

Convert preserves the immutable instance ID, data and backup locations, Java
port and boot preference. If the reviewed target uses Java only, Convert releases
the former cross-play port through normal firewall ownership handling. Switch
renders and validates the prospective runtime before player-aware shutdown or
backup creation. Convert uses a verified cold archive for rollback. Clone creates
a new ID through normal instance creation, uses a separate directory under the
source's configured Minecraft root and the same backup destination, allocates
new ports with existing reservation/binding checks, and derives its name from
the source and target software. No path, backup destination or port choice is
required. A running source stops only for a consistent backup/copy and resumes
its previous state before clone conversion/verification. Original settings are
restored after the copy. Verified clones are left stopped and support normal rename.
New reviews discover the current supported Java runtime image. Once Switch
accepts an operation, its worker revalidates and starts the reviewed image by
digest.

Modded-world moves are experimental and Clone-only when world safety cannot
be established. Mod-added blocks, items, entities and other world data can be
lost in the cloned world. Unsupported runtime or world transformations still
block Switch.

Modern Paper-family world moves preserve wandering trader saved data when
present, including a file first written during source shutdown. If the file is
absent, the destination initializes it through its normal Minecraft lifecycle.
The other required world metadata must still be present.

After the existing Restore process verifies the archive, Switch checks the
restored executable bytes and ownership against the review. It moves reviewed
exclusions into the clone's private content staging and updates the clone's
ownership manifest before the first start. The clone keeps its automatic
content guard across later Version updates. Excluded bytes remain available in
the original and its backup. The review fingerprint binds the exact artifact
hashes, dependency decisions, exclusions and destination cross-play choice.
A changed inventory or an unsafe file blocks execution. Switch starts the
clone to verify it and then leaves it stopped. Existing creation, runtime and
Restore retirement handle failed clones. Use Switch recovery for retained
Switch operations. Recovery verifies or retires the affected clone without
retrying the conversion. Minecraft Network members must leave Network before
reviewing a standalone Switch.

For an uninitialized source, Switch binds its initial data and exact version to
the review and revalidates them before staging. The existing Backup and Restore
helpers carry a consistent worldless archive only for this internal Clone.
The source stays stopped and retains its data and configuration. The destination
keeps the applicable initial files, regenerates its RCON client files from its
own configuration, and applies reviewed executable exclusions before starting.
Switch verifies the exact runtime and the newly created world and leaves the
destination stopped. The world requirement still applies to ordinary Restore and
to initialized Switch archives.

After an interruption or reboot, recovery can restart an originally running
production source at the reviewed Minecraft version while preserving its saved
Start on Boot preference.

Switch keeps the attempted software card selected while following an operation
and showing its result. Opening Switch reconnects to work in progress or an
operation that requires recovery. Administrators can find Switch progress,
failure details and recovery results in **System Settings → Logs → Migration**.
Switch records which part of a review changed, which world-layout check refused
the move, and whether a publisher lookup or the maintenance lock blocked progress.
After a verified transient NeoForge installer download failure, Switch can start
the same runtime one more time if the failed invocation and terminal container
state are verified. Startup verification remains required after that attempt.

Spigot remains outside the verified Switch paths. Java and native Bedrock world
and runtime conversion is unsupported. See [server software](server-software.md)
for the upstream world and executable-content contracts.

When Leaf requires startup world migration, a reviewed Switch can answer the
server's console prompt after verifying the restored clone or the Convert
rollback backup. The current target session still has to pass exact runtime
verification. Switch recovery can cancel a pending prompt and retire an owned
clone that failed before its player console became available.

### Leaf installed-version diagnostics

If Switch cannot verify the installed version on a Leaf appliance, collect the
selected instance's service state, the retained log's startup markers and the
Version status helper's exit status. These commands work with the instance
stopped. Replace the ID with the affected instance.

```bash
id=jv-abcdef
helper=/usr/libexec/justvoxel/mjust/admin-version-status-json
config="/etc/justvoxel/instances/${id}/config.json"
systemctl show "minecraft-${id}.service" -p ActiveState -p SubState -p Result
data="$(sudo jq -er .storage.data_path "${config}")"
sudo stat -c '%F %s %y %n' -- "${data}/logs" "${data}/logs/latest.log"
sudo grep -Ei 'Starting minecraft server version|Loading Leaf|This server is running Leaf' -- "${data}/logs/latest.log" | head -n 12
status="$(sudo "${helper}" --instance "${id}" '' '')"
printf 'Version status exit code: %s\n' "$?"
if [[ -n ${status} ]]; then
    jq '{installed,configured_server_type,stack_state,reason}' <<< "${status}"
fi
```

With this Switch version deployed, also run
`sudo "$helper" --instance "$id" --switch-installed`. A valid version from the
installed-only check alongside a failed full status call isolates the failure
to full Version status. A missing or unreadable log points to retained runtime
evidence. A readable log with different startup markers provides the evidence
needed to investigate the parser.

### Switch matrix integration

The matrix parent uses the Management Agent operation journal and holds the
legacy backup restore-exclusion flock throughout its run. Instance startup
can acquire the normal maintenance flock during the systemd handoff. The
parent and its active child remain reserved if the Agent exits. On startup the
Agent records the interruption and preserves the evidence for explicit
recovery.

Exact release classification uses the Setup publisher resolvers and records
`AVAILABLE`, `UNSUPPORTED`, `UNAVAILABLE`, `NO_ELIGIBLE_STABLE_ARTIFACT`, or
`UNVERIFIED`. A publisher catalog containing only beta loader releases for the
exact version reports `NO_ELIGIBLE_STABLE_ARTIFACT` under the existing stable
loader selection policy. Request failures, invalid evidence and inconclusive
responses carry distinct `UNVERIFIED` diagnostics. Pufferfish exact pins can
use verified archived builds from the same Jenkins job. The search checks up to
64 retained builds in descending order. A complete inventory with no matching
artifact reports `UNAVAILABLE`. The oldest and newest retained build references
must corroborate the history before it can prove absence.
Setup and the matrix choose the numerically newest eligible stable Quilt loader
from the publisher catalog and verify the exact game and loader artifact.
Switch still verifies the running game and loader in the current session.

On the development appliance, open **Server Migration → Switch** as an
administrator. **Run Switch Test** is on the right side of the catalogue
legend. The test applies to the whole appliance and uses its own fixtures.
Changing the selected server, closing Switch, or refreshing the browser leaves
the run in place. Reopen Switch to reconnect to its status.

The test is available on `ghcr.io/home-server-project/justvoxel-dev:testing`
and on the local `justvoxel-dev:local` image built by `./jv-build.sh`.
VM and HWS product images exclude the runner and its execution routes and
controls. If a product image boots with unresolved test ownership, maintenance
remains reserved. Return to a JustVoxel development image and use
**Recover Switch Test** in Switch to recover it.

The matrix runner checks up to eight recent game releases per world
layout family. For each direction it selects the first common publisher-verified
release, with a separate selection for a managed cross-play stack when applicable.
The manifest records the candidate catalog, exact runtime and image selections,
and policy refusals before creating any fixtures. The appliance needs network
access to software publishers and container registries.

When the manifest includes an eligible Java-only Vanilla → Purpur Clone on an
exact release in the modern world layout family, the runner executes it first
as a smoke case. The runner continues with the remaining eligible cases after
verified closure, even if the smoke migration fails. When no smoke case is
eligible, the runner proceeds with the other eligible cases. The Migration log
records the selected smoke case when available, case and publisher verification
diagnostics, and any run-wide halt reason. Runtime failures
record fixed reasons for the failed check, such as a changed container session,
missing startup evidence, an image mismatch, or an unexpected published port.
Discovery records confirmed release absence separately from request failures
and unverified selections. For managed cross-play, the manifest records the
source and destination checks where applicable and distinguishes exact stack
incompatibility from inconclusive publisher and artifact checks. A confirmed
Geyser Java-version mismatch on Fabric or NeoForge is enough to rule out that
cross-play selection before resolving its loader. Java-only Clone eligibility
is assessed independently.

The runner records an execution failure before recovery and fixture retirement.
It can retry a classified transient shutdown or retirement-job check once under
the active maintenance reservation. The report preserves the original failure
and diagnostics alongside recovery and cleanup results. An isolated case
failure leaves unrelated pending cases eligible after verified closure. This
includes ownership refusals whose fixtures can be safely retired, as well as
publication, startup and verification failures. Compromised ownership evidence,
unverified journals and unsafe storage prevent continuation. Unresolved closure
retains the reservation for **Recover Switch Test**.

Cases run sequentially with a fresh source and at most one clone. Fixtures use
private local data and backup directories, loopback-only published ports, and no
firewall rules or boot enablement. Admission checks available storage and memory.
Each runtime has a 2.5 GiB memory limit, a two-CPU limit and bounded startup.
Leave 2.5 GiB available for a Convert fixture and 5 GiB for a Clone pair,
in addition to the appliance and existing server allocations. For each
admitted case, the Management Agent checks for at least 12 GiB of available
space and 4,096 free inodes at the fixture, backup, and container image
storage locations.
The runner restricts generation distance, checks the fixture's size before Switch
and after target startup, and uses the established backup and Restore capacity
checks.

The runner verifies exact current-session software, game, loader and applicable
managed cross-play components. Cross-play cases probe the Bedrock endpoint in
addition to checking the port mappings. The matrix records source and
destination cross-play independently, so a Java-only clone from a cross-play
source is reported as Java-only. The runner requests a force-loaded chunk in
each dimension and checks the actual loaded position and expected block.
Overworld, Nether and End marker writes, save confirmation and persistence
checks are required. The informational force-load reply can use the dimension
name supplied by that runtime.
The report records the marker stage, dimension and sanitized outcome when a
command fails. Clone cases also compare the reviewed
destination executable inventory after verification and check the original
source executable files, manifest, configuration, runtime, world markers and
running or stopped state. The full run adds two representative fixtures for an
uninitialized pinned source and a Paper-family source with verified plugin
JARs and ownership metadata. They exercise Convert refusal, Clone retention,
and exclusions for incompatible content and a missing dependency.
Authenticated Bedrock client play and compatibility
with custom modded worlds still require appliance acceptance.

**Open Logs** opens **System Settings → Logs → Migration** and selects the
matrix report when it is available. Download the JSON report for the
authoritative manifest and case results. Its counters distinguish failed
execution from unsupported and blocked cases. The unfinished count includes
interrupted, cancelled and not-run cases. **Stop Test** records the request
immediately. The admitted case completes or recovers and retires its fixtures
before the runner stops. After an Agent restart or appliance reboot, a
development build checks the committed manifest, the running Agent executable
and booted deployment identity, and the persistent maintenance reservation.
It verifies child recovery and fixture retirement before continuing the
original manifest. Completed rows and recorded failures are preserved. An
interrupted case with no recorded result can be retried once after verified
closure. A second interruption of the same case leaves it unfinished. The
report records interruption counts and recovery results. Each run allows
three automatic restart recovery attempts.

A recorded Stop Test request survives restart and closes the run after
verified cleanup. A shared infrastructure or admission failure, such as an
unverified common release catalog, insufficient fixture capacity, or unsafe
storage, stops admission and leaves pending cases unfinished. An uncommitted or
changed manifest, unverified or changed implementation, exhausted restart
recovery budget, inconsistent case evidence, or unresolved cleanup retains the
reservation and records the available recovery diagnostics.
**Recover Switch Test** remains available for exceptional cleanup, including
older reports with compatible recovery evidence. It closes the run and
preserves its recorded results. Reports from older implementations are
historical evidence only and do not establish acceptance of a newer build.

Switch Test preloads the exact Java runtime image digests recorded in its
manifest. Production Switch revalidates those images and uses them for
destination startup. If a recorded image cannot be retrieved or verified,
the report records the shared image failure and admission stops.

A stopped fixture can proceed to retirement after its transaction ownership,
committed definition and storage identities are verified. The recovery path
can restore an older Clone source's original empty firewall encoding when
the saved record reproduces the receipt exactly. It can also normalize an
older private managed cross-play receipt from the exact Management Agent
group after verifying the stopped instance, receipt, and installed artifact
hashes. New cross-play receipts and rollback publications are root-owned
with mode `0600`.

Fixture retirement uses the immutable instances recorded by the parent.
It verifies stopped state, committed configuration, storage identity and
managed Fabric or NeoForge ownership before removing metadata. It records an
inventory of exact archives and sidecars before removal and keeps rollback
archives until Switch and Restore evidence is terminal. The Agent then uses
ordinary journaled instance deletion. Ordinary Delete Server continues to
preserve backups.

### Targeted development Switch tests

Open **Server Migration → Switch** on the development appliance while signed in
as an administrator. In that tab's browser developer console, submit the
following same-origin request. It uses the active session and the form's CSRF
field automatically.

```js
const body = new URLSearchParams();
body.set("csrf", document.querySelector("[data-switch-csrf]").value);
body.append("case_id", "fabric.leaf.clone.26_1_plus.java.running");
const response = await fetch("/api/migration/switch-matrix/start", {
  method: "POST",
  credentials: "same-origin",
  body,
});
console.log(response.status, await response.json());
```

Use `fabric.leaf.clone.26_1_plus.java.stopped` for the stopped-source case.
Repeat the `case_id` field to request up to 16 distinct cases in order. IDs use
`source.target.action.world_layout_family.mode.source_state`, with
`pre_26_1` or `26_1_plus` for the family and `java` or `crossplay` for the
mode. For example, `neoforge.pufferfish.clone.pre_26_1.java.running` requires
a common publisher-verified release in the legacy layout family.

HTTP 202 returns the operation ID. The Migration log records `targeted: true`,
the selected rows and their outcomes. The runner records why each unavailable
selection was refused and executes the eligible selections in the requested
order. Use **Stop Test** and **Recover Switch Test** for cancellation or
recovery. **Run Switch Test** runs the full matrix and starts with its Vanilla →
Purpur smoke case when eligible.
