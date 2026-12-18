# Cycle 3A cross-play experiment

Manual development VM only. No gameplay result has been established.

## Evidence and design

[Geyser supported versions](https://geysermc.org/wiki/geyser/supported-versions/)
recommends ViaProxy for older Fabric and NeoForge releases. The
[setup guide](https://geysermc.org/wiki/geyser/setup/) places Geyser-ViaProxy
in plugins, describes Bedrock TCP and UDP and says ViaProxy manages auth-type.
[Floodgate setup](https://geysermc.org/wiki/floodgate/setup/viaproxy/)
requires the backend key in plugins/Geyser. Treat it as an authentication secret.

* Java connects directly to the selected loader on TCP 25565 with online mode.
* Bedrock reaches Geyser inside ViaProxy on 19132. ViaProxy connects over a
  dedicated DNS-enabled Podman bridge to the backend with Floodgate. Only
  those game endpoints get host mappings. The bridge permits outbound downloads
  and authentication. Keep ViaProxy's own Java listener private.
* [ViaVersion](https://github.com/ViaVersion/ViaVersion) translates newer
  Java clients to older servers. [ViaProxy build source](https://github.com/ViaVersion/ViaProxy/blob/main/build.gradle)
  bundles ViaVersion. Main branch dependencies do not establish release support.
  [ViaProxy usage](https://github.com/ViaVersion/ViaProxy) documents CLI help
  and first-run config generation. The [Geyser build API](https://download.geysermc.org/v2/projects/geyser/versions/latest/builds/latest)
  supplied a viaproxy download and SHA-256 during research. Recheck each run.

## Automatic discovery and provisioning

Use a dedicated unprivileged development VM account with a private home outside
the checkout, local rootless Podman with memory limits, Python 3, ss and timeout.
Reserve ~/.jv-translation-PLATFORM-GAME exclusively for disposable experiments.
No appliance state, package installation, firewall or policy changes are needed.

```bash
bash tests/verify-crossplay-translation.sh discover neoforge 26.2
bash tests/verify-crossplay-translation.sh discover fabric 26.2
```

Discovery uses HTTPS publisher metadata and checksums for ViaProxy and Geyser.
It checks the local docker.io/library/gradle:jdk25 image identity and Java major.
Only Java runs inside the temporary network-isolated containers. No published
ports, Minecraft startup or EULA acceptance. The helper reads the verified
[CLI](https://github.com/ViaVersion/ViaProxy/blob/v3.5.0/src/main/java/net/raphimc/viaproxy/protocoltranslator/viaproxy/ViaProxyCLIConfig.java)
help and version list, generates [defaults](https://github.com/ViaVersion/ViaProxy/blob/v3.5.0/src/main/java/net/raphimc/viaproxy/protocoltranslator/viaproxy/ViaProxyConfig.java)
and loads the selected target to generate plugin settings. It reports checked
fields and removes the temporary containers and directory. Unsupported schemas
and missing exact versions block provisioning. Report these as diagnostic failures.
Optional inspect reports local capacity and publisher inventory.

Only after reading and accepting the [Minecraft EULA](https://aka.ms/MinecraftEULA)
use prepare. Substitute fabric or another published numeric release consistently.

```bash
poc=tests/verify-crossplay-translation.sh
bash "$poc" prepare neoforge 26.2 --accept-eula
bash "$poc" start neoforge 26.2
bash "$poc" status neoforge 26.2
bash "$poc" verify neoforge 26.2
bash "$poc" logs neoforge 26.2
bash "$poc" stop neoforge 26.2
bash "$poc" cleanup neoforge 26.2
```

Prepare pulls missing docker.io/itzg/minecraft-server Java tags for the Mojang
release and proxy (Java 25), records image IDs and digests, and repeats discovery
with the selected proxy image. It checks Modrinth SHA-512 for Floodgate and
resolves Fabric API when required by publisher dependencies or the mod descriptor.
The [exact Fabric endpoint](https://meta.fabricmc.net/v2/versions/loader/26.2)
scopes candidates by game. The first stable numeric loader wins regardless of
the intermediary placeholder. Retry incomplete prepare with the same command.
Completed experiments are preserved.

The isolated experiment requires 2816 MiB available. Backend and gateway
have 1024 and 384 MiB
maximum heaps and 1536 and 768 MiB container limits respectively. These are
experimental budgets. Start checks Java online mode and provisions the backend
key privately before launching the gateway. The
[Geyser plugin](https://github.com/GeyserMC/Geyser/blob/master/bootstrap/viaproxy/src/main/java/org/geysermc/geyser/platform/viaproxy/GeyserViaProxyPlugin.java)
selects Floodgate from that key. The private Java listener stays on container
loopback. Host game ports default to Java 25575 and Bedrock 19142 on loopback.
For LAN gameplay add --bind with the VM's specific LAN IPv4 address to start.
Optional --java-port and --bedrock-port override external mappings only.

Stop removes owned containers and network while retaining data. Cleanup also
removes the marked experiment including credentials. Cached images remain.
After a partial start collect logs and stop before restarting. The ten-minute
wrapper timeout can interrupt cleanup. Never share private files or raw logs.

## Acceptance record still needed

1. Record selected versions, verified hashes, image IDs, actual loader banner,
   target and negotiated protocols, memory and mappings. Confirm plugin
   initialization and online mode locally. Status reports process state
   and log indicators. Logs gives matching line indices within recent output
   to avoid exporting credentials. Inspect private logs locally for exact
   errors. Name mentions and key equality alone cannot establish authentication.
2. Read the generated Bedrock transport. For NetherNet, verify both host
   publications, TCP connectivity, the in-container UDP socket and a bounded
   GET to `/v1/join` with a Bedrock version, positive protocol and onlineAuth
   enabled. Only RakNet uses a UDP ping and advertised pong protocol.
   Compare the client's actual protocol and the bundled codecs. Confirm an
   authenticated matching Java client can join directly.
3. Join using a signed-in Bedrock client. Correlate timestamp, Geyser login,
   ViaProxy negotiated source and different backend protocol, Floodgate
   identity and backend join with visible world interaction. Record translation
   and authenticated gameplay separately. Leave either unverified if evidence
   is absent. Redact identifiers, addresses and secrets before sharing.
4. Repeat independently for Fabric. Client-required mods, loader handshakes,
   chat signing and new Bedrock transports need separate validation.

This standalone experiment cannot establish Velocity compatibility. Keep the
experimental keys separate from production and Network identities.

## Integration status

Run `tests/verify-crossplay-translation-integration.sh` for offline fixtures.
Live discovery remains a separate manual operation. The experiment imports
the configuration and key helpers from `mjust/libexec/managed-crossplay-proxy.py`.
Keep the repository layout intact when copying the experiment.

The managed mod resolver's internal `candidate` operation requires an empty
private staging directory. It tries up to two native Geyser downloads before
evaluating proxy artifacts. A checksum or metadata integrity error stops
resolution. Discard the private candidate on failure. A `proxy-candidate`
result still needs isolated runtime capability and configuration checks.
It cannot authorize startup or a supported status.

The disposable NeoForge run showed NetherNet signaling with onlineAuth
enabled. Fabric discovery confirmed loader and configuration discovery only.
Authenticated player gameplay remains unverified. The production path below still needs VM acceptance.

## Standalone appliance integration

Translated instances use a dedicated systemd slice. Its MemoryMax equals
the configured container allocation. The backend keeps its individual limit
and heap settings. Discovery runs before backend launch in the same slice.
Both Quadlets use split cgroups. Startup checks the live kernel limit and
payload paths. A failed check blocks readiness.

On the development VM, run
`tests/verify-crossplay-resource-containment.sh LOCAL_IMAGE MIB` with a local
image containing sh, dd and sleep. The probe uses transient units, no ports
and a bounded synthetic workload. It checks the configured finite ceiling,
accounting, isolation, restart and cleanup. It does not test OOM behavior,
Minecraft workload stability or authenticated gameplay.

The existing Bedrock option selects a verified native installation first for
Fabric and NeoForge. A translated candidate must also pass isolated Java 25
discovery, exact backend version lookup and generated configuration checks.
The Agent stores the verified release digest in `runtime.translation_sha256`.
Existing records without this field retain their enabled or disabled behavior.
An explicit runtime reapply or a supported change to the game or loader can
select a different mode. Existing world and software change safeguards apply.

Java clients use the backend port with online authentication. The configured
Bedrock number remains reserved for both TCP and UDP. In translated mode
only the gateway publishes it. A dedicated bridge gives the gateway a private
`backend:25565` target. Its Java listener binds to loopback inside the gateway.
The backend retains Floodgate and, on Fabric, Fabric API. The gateway gets a
private copy of the backend key on each start. Its temporary working directory
is removed on stop.

The private cache under `/var/lib/justvoxel-crossplay` retains verified releases
for offline startup and rollback. Preview checks publisher artifacts and the exact
ViaVersion protocol field without running Java. Committed starts recheck the
artifact hashes and generate and validate fresh configuration in /run. Offline startup needs the cached release and
local Java image. Publisher downloads and authenticated gameplay still require
connectivity when their respective services are needed.

The Agent stages the backend, bridge, gateway and slice together. A pending
publication blocks startup. The first gateway start after a mode change keeps
rollback evidence until readiness succeeds. The failure service checks the
selected runtime and stopped state before restoring the earlier commitment.
A server created without an earlier commitment uses its existing setup or
start recovery flow.

### Network, backups and migration

Velocity eligibility uses the installed game and loader and the Network
forwarding checks. The standalone gateway gives no additional eligibility.
Joining parks the verified Floodgate mod, keeps Fabric API available, and
records the standalone release in the private instance configuration.
The Network transaction removes the standalone gateway, bridge and slice
definitions. Velocity owns public access while enrolled. Leaving or disabling
the Network restores the saved ports, startup preference and standalone
definitions. The gateway uses the instance key again on the next start.

Instance backups keep the key and managed backend files inside the protected
data archive. New translated backups bind the release digest to the data
directory in a tar PAX header. Older archives use the existing local ownership
checks. Restore validates the staged data before exchange. It requires the
matching instance commitment and private receipt. A suspended backup restored
after leaving the Network is unpacked into standalone form. An enrolled
destination keeps its own forwarding settings and requires a matching snapshot.

For a different appliance use portable migration. Export reconstructs a
standalone view, including the original key and active backend mods. Import
checks the exact game, loader, release and backend checksums against the
destination cache or an independently resolved publisher release. It creates
a destination-bound receipt and uses destination ports, storage and limits.
The archive cannot grant ownership by itself. If publisher selection no longer
reproduces the exact release and the destination lacks a verified copy, import
stops before activation. Retry when the release is available. No gateway
container, host service, cache directory or Network membership transfers.

Run `tests/verify-crossplay-cycle3c.sh` from the source root for the combined
source suites. Ownership fixtures use rootless Podman user namespaces.
The runner does not start Minecraft or perform the real containment test.

The offline wrapper uses a rootless user namespace for ownership fixtures and
runs targeted Go tests serially. It never depends on the experimental
containers. VM acceptance should include reboot, both directions of a mode
change, an interrupted activation, a failed gateway start, deletion, an
offline restart with cached artifacts, and authenticated Java and Bedrock
joins on each loader.
