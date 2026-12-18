#!/usr/bin/bash
set -euo pipefail
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fixture_dir="$(mktemp -d)"
trap 'rm -rf -- "${fixture_dir}"' EXIT
# Keep the production publisher and compatibility helpers together with their dependencies.
sed -n '/^resolve_bedrock_release() {/,/^}/p; /^verify_bedrock_release_artifact() (/,/^)$/p' \
    "${repo_root}/mjust/libexec/common.sh" > "${fixture_dir}/bedrock-release.sh"
sed -n '/^readonly JV_MINECRAFT_IMAGE_REPO=/p; /^readonly JV_GEYSER_VERSIONS_URL=/p; /^readonly JV_PAPER_USER_AGENT=/p; /^geyser_supported_java_version_from_json() {/,/^render_runtime_files() {/p' \
    "${repo_root}/mjust/libexec/common.sh" | sed '$d' > "${fixture_dir}/common.sh"
sed -e "s|/usr/libexec/justvoxel/mjust/managed-crossplay-mods|${fixture_dir}/fixture-mods|g" \
    -e 's/^jv_crossplay_artifact_state()/fixture_actual_artifact_state()/' \
    "${repo_root}/mjust/libexec/managed-crossplay.sh" > "${fixture_dir}/managed-crossplay.sh"
# Route the real mod preparer through an offline publisher transport.
sed -E '/^import .*\burllib\.request\b/a from fixture_mod_publisher import urlopen\nurllib.request.urlopen = urlopen' \
    "${repo_root}/mjust/libexec/managed-crossplay-mods" > "${fixture_dir}/prepare-mods"
grep -Fxq 'urllib.request.urlopen = urlopen' "${fixture_dir}/prepare-mods"
cat > "${fixture_dir}/fixture-mods" <<'STUB'
#!/usr/bin/bash
set -euo pipefail
printf '%s %s %s\n' "$1" "$2" "$3" >> "${CROSSPLAY_CALLS}"
PYTHONDONTWRITEBYTECODE=1 PYTHONPATH="${STATUS_FIXTURE_DIR}:${STATUS_REPO_TESTS}" exec bash "${STATUS_FIXTURE_DIR}/prepare-mods" "$@"
STUB
chmod 0755 "${fixture_dir}/fixture-mods"
# Candidate resolution is independent of installed and Switch artifact checks.
cat > "${fixture_dir}/resolver" <<'STUB'
#!/usr/bin/bash
set -eu
[[ $# == 4 && ( $1 == resolve || $1 == preview ) && ( $2 == fabric || $2 == neoforge ) && -n $3 && -n $4 ]]
printf '%s %s %s\n' "$2" "$3" "$4" >> "${CROSSPLAY_CALLS}"
[[ $3 == "${TARGET}" ]] || exit 8
case "${RESOLVER_PROOF:-native}" in
    native) echo native ;;
    translated) printf '%064d\n' 1 ;;
    incompatible) exit 8 ;;
    *) exit 1 ;;
esac
STUB
chmod 0755 "${fixture_dir}/resolver"
cat > "${fixture_dir}/fixture_mod_publisher.py" <<'PY'
import hashlib
import io
import json
import os
import sys
import urllib.parse
import zipfile

from managed_crossplay_protocol_fixture import PROTOCOL_CLASS, protocol_class

GEYSER = 'https://download.geysermc.org/v2/projects/geyser'
FLOODGATE = 'bWrNNfkb'
FABRIC_API = 'P7dR8mSH'


def jar(platform, identity, game, loader):
    stream = io.BytesIO()
    with zipfile.ZipFile(stream, 'w') as archive:
        if platform == 'fabric':
            content = json.dumps({'id': identity, 'depends': {'minecraft': game, 'fabricloader': loader}})
            archive.writestr(zipfile.ZipInfo('fabric.mod.json'), content)
        else:
            content = f'''[[mods]]
modId = "{identity}"
[[dependencies.{identity}]]
modId = "minecraft"
versionRange = "[{game}]"
[[dependencies.{identity}]]
modId = "neoforge"
versionRange = "[{loader}]"
'''
            archive.writestr(zipfile.ZipInfo('META-INF/neoforge.mods.toml'), content)
        if identity.startswith('geyser'):
            archive.writestr(zipfile.ZipInfo(PROTOCOL_CLASS), protocol_class(2259, platform=platform))
    return stream.getvalue()


def publisher_body(url):
    platform = sys.argv[1]
    game = os.environ['TARGET']
    loader = os.environ['FABRIC_LOADER'] if platform == 'fabric' else f'{game}.12'
    supported = os.environ['GEYSER_SUPPORT']
    if url == 'https://raw.githubusercontent.com/GeyserMC/GeyserWebsite/refs/heads/master/src/data/versions.json':
        return {'java': {'supported': supported}, 'bedrock': {'latest': {'id': 2259, 'name': '26.70'}}}

    identity = 'geyser-fabric' if platform == 'fabric' else 'geyser_neoforge'
    geyser = jar(platform, identity, game, loader)
    if url.startswith('https://api.modrinth.com/v2/project/wKkoqHrH/version?'):
        if urllib.parse.parse_qs(urllib.parse.urlsplit(url).query)['game_versions'] != [json.dumps([game])]:
            return []
        return [{'project_id': 'wKkoqHrH', 'id': 'geyserFixture', 'version_type': 'release',
                 'version_number': '2.99.0-b19', 'game_versions': [game],
                 'loaders': [platform], 'date_published': '2026-10-22'}]
    if url == f'{GEYSER}/versions/2.99.0/builds/19':
        return {'project_id': 'geyser', 'version': '2.99.0', 'build': 19, 'channel': 'default',
                'downloads': {platform: {'sha256': hashlib.sha256(geyser).hexdigest()}}}
    if url == f'{GEYSER}/versions/2.99.0/builds/19/downloads/{platform}':
        return geyser if os.getenv('MOD_PROOF', 'yes') == 'yes' else b'wrong artifact'

    suffix = 'Fabric' if platform == 'fabric' else 'Neoforge'
    projects = [(FLOODGATE, f'Floodgate-{suffix}-fixture.jar', 'floodgate')]
    if platform == 'fabric':
        projects.append((FABRIC_API, 'fabric-api.jar', 'fabric-api'))
    parsed = urllib.parse.urlsplit(url)
    for project, filename, identity in projects:
        artifact_url = f'https://cdn.modrinth.com/data/{project}/versions/AbCd1234/{filename}'
        artifact = jar(platform, identity, game, loader)
        if url == artifact_url:
            return b'wrong artifact' if os.getenv('MOD_FAILURE') == identity else artifact
        if url.startswith(f'https://api.modrinth.com/v2/project/{project}/version?'):
            query = {'loaders': [json.dumps([platform])], 'game_versions': [json.dumps([game])]}
            if project == FLOODGATE:
                query['include_changelog'] = ['false']
            received = urllib.parse.parse_qs(parsed.query)
            if received.get('game_versions') == [json.dumps([os.environ['OLDER']])]:
                return []
            if received != query:
                break
            return [{'project_id': project, 'id': 'AbCd1234', 'version_number': '2.99.0',
                     'date_published': '2026-10-22', 'version_type': 'release', 'status': 'listed',
                     'game_versions': [game], 'loaders': [platform],
                     'files': [{'filename': filename, 'primary': True, 'url': artifact_url,
                                'hashes': {'sha512': hashlib.sha512(artifact).hexdigest()}}]}]
    with open(os.path.join(os.environ['STATUS_FIXTURE_DIR'], 'unexpected-requests'), 'a') as log:
        print(url, file=log)
    raise ValueError('Unexpected mod publisher request')


def urlopen(request, *, timeout):
    body = publisher_body(request.full_url)
    response = io.BytesIO(body if isinstance(body, bytes) else json.dumps(body).encode())
    response.url = request.full_url
    response.length = None
    return response
PY
cat >> "${fixture_dir}/managed-crossplay.sh" <<'STUB'
# Installed component state is a separate runtime boundary.
jv_crossplay_artifact_state() {
    if [[ ${3:-} == network || $(jv_crossplay_directory) == mods ]]; then
        fixture_actual_artifact_state "$@"
    elif [[ $1 == geyser && -n ${GEYSER_COMPONENT_STATE:-} ]]; then
        printf '%s' "${GEYSER_COMPONENT_STATE}"
    else
        printf '%s' "${COMPONENT_STATE:-up_to_date}"
    fi
}
STUB
sed -e "s|^source /usr/libexec/justvoxel/mjust/common.sh$|source ${fixture_dir}/common.sh|" \
    -e "s|/usr/libexec/justvoxel/mjust/managed-crossplay-proxy.py|${fixture_dir}/resolver|g" \
    -e "s|^source /usr/libexec/justvoxel/mjust/managed-crossplay.sh$|source ${fixture_dir}/managed-crossplay.sh|" \
    -e '\|^source /usr/libexec/justvoxel/mjust/update-policy.sh$|d' \
    -e "s|/usr/libexec/justvoxel/mjust/instance-context.sh|${fixture_dir}/instance-context.sh|g" \
    -e "s|/etc/justvoxel/instances|${fixture_dir}/instances|g" \
    -e "s|/run/justvoxel-setup-versions|${fixture_dir}/setup-versions|g" \
    "${repo_root}/mjust/libexec/admin-version-status-json" > "${fixture_dir}/status"
export STATUS_REPO_TESTS="${repo_root}/tests"
export OLDER=26.2 TARGET=26.3 CROSSPLAY_CALLS="${fixture_dir}/crossplay-calls"
export STATUS_FIXTURE_DIR="${fixture_dir}"
cat >> "${fixture_dir}/common.sh" <<'STUB'
source "${STATUS_FIXTURE_DIR}/bedrock-release.sh"
require_root() { :; }
require_config() { echo "Legacy config loaded" >&2; exit 91; }
systemctl() { printf 'systemctl %s\n' "$*" >> "${RUNTIME_CALLS}"; return "${SERVICE_STATUS:-1}"; }
timeout() {
    if [[ $1 == --kill-after=2s && $2 == 15s && $3 == podman ]]; then
        shift 2
        "$@"
    else
        command timeout "$@"
    fi
}
minecraft_image_ref() { printf 'docker.io/itzg/minecraft-server:%s' "${MINECRAFT_IMAGE_TAG}"; }
validate_minecraft_image_tag() { [[ $1 != missing && $1 != deprecated ]]; }
jv_remote_platform_digest() { [[ ${IMAGE_STATE:-current} != unavailable ]] && printf 'sha256:%064d' "${REMOTE_DIGEST_NUMBER:-1}"; }
jv_normalize_arch() { printf amd64; }
podman() {
    printf 'podman %s\n' "$*" >> "${RUNTIME_CALLS}"
    local started='2026-09-16T17:20:00.000000000Z'
    if [[ ${BEDROCK_TIMESTAMP_FIXTURE:-no} == yes || ${LOADER_SESSION_FIXTURE:-no} == yes ]]; then
        started='2026-12-05T23:53:33.182032963-05:00'
    fi
    if [[ $# == 4 && $1 == inspect && $2 == --type && $3 == container ]]; then
        [[ ${SERVICE_STATUS:-1} == 0 || ${RETAINED_CONTAINER:-no} == yes ]] || return 1
        local number=7 running=false
        [[ $4 == minecraft-jv-aaaaaa || $4 == "$(printf '%064d' 7)" ]] || return 1
        if [[ ${MALFORMED_CONTAINER_INSPECT:-no} == yes ]]; then
            printf 'image-id\n'
            return
        fi
        [[ ${SERVICE_STATUS:-1} != 0 ]] || running=true
        if [[ $4 == minecraft-jv-aaaaaa && -f ${STATUS_FIXTURE_DIR}/container-changed ]]; then
            case "${CONTAINER_CHANGE:-}" in
                replaced) number=9 ;;
                restarted) started='2026-12-05T23:53:34.182032963-05:00' ;;
                stopped) running=false ;;
            esac
        fi
        jq -cn --arg id "$(printf '%064d' "${number}")" --arg started "${started}" --argjson running "${running}" \
            '[{Id:$id,State:{StartedAt:$started,Running:$running}}]'
        return
    fi
    if [[ $* == "inspect --type container --format {{.Id}} {{.State.StartedAt}} {{.State.Running}} minecraft-jv-aaaaaa" ]]; then
        local running=false
        [[ ${SERVICE_STATUS:-1} != 0 ]] || running=true
        if [[ ${BEDROCK_TIMESTAMP_FIXTURE:-no} == yes || ${LOADER_SESSION_FIXTURE:-no} == yes ]]; then started='2026-12-05 23:53:33.182032963 -0500 EST'; fi
        printf '%064d %s %s\n' 7 "${started}" "${running}"
        return
    fi
    if [[ $* == "inspect --type container --format {{.Id}} minecraft-jv-aaaaaa" ]]; then
        [[ ${SERVICE_STATUS:-1} == 0 || ${RETAINED_CONTAINER:-no} == yes ]] || return 1
        printf '%064d' 7
        return
    fi
    if [[ $* == "inspect --type container --format {{.State.StartedAt}} $(printf '%064d' 7)" ]]; then
        if [[ ${BEDROCK_TIMESTAMP_FIXTURE:-no} == yes ]]; then started='2026-12-05 23:53:33.182032963 -0500 EST'; fi
        printf '%s\n' "${started}"
        return
    fi
    if [[ $1 == logs ]]; then
        if [[ ${LOADER_SESSION_FIXTURE:-no} == yes ]]; then
            [[ $* == "logs --since ${started} $(printf '%064d' 7)" ]] || return 1
        else
            [[ $* == "logs --since ${started} --tail 4096 $(printf '%064d' 7)" ]] || return 1
        fi
        printf '%s\n' "${CONTAINER_BANNER:-}"
        return
    fi
    if [[ $# == 3 && $1 == image && $2 == inspect && $3 == "${JV_MINECRAFT_IMAGE_REPO}@"* ]]; then
        local digest="${3#*@}" ref="$3"
        case "${IMMUTABLE_IMAGE_STATE:-present}" in
            absent) return 1 ;;
            pullable) [[ -f ${STATUS_FIXTURE_DIR}/pulled-image ]] || return 1 ;;
            wrong_digest) digest="$(printf 'sha256:%064d' 3)" ;;
            wrong_repository) ref="example.invalid/other@${digest}" ;;
        esac
        jq -cn --arg digest "${digest}" --arg ref "${ref}" --arg arch "${IMMUTABLE_ARCH:-amd64}" \
            --arg java "${IMMUTABLE_JAVA:-25}" \
            '[{Digest:$digest,RepoDigests:[$ref],Os:"linux",Architecture:$arch,Config:{Env:["JAVA_VERSION=jdk-"+$java+".0.1+8"]}}]'
        return
    fi
    if [[ $1 == pull ]]; then
        [[ ${IMMUTABLE_IMAGE_STATE:-} == pullable && $2 == --quiet && $3 == --platform && $4 == linux/amd64 &&
            $5 == "${JV_MINECRAFT_IMAGE_REPO}@"* ]] || return 1
        touch "${STATUS_FIXTURE_DIR}/pulled-image"
        return
    fi
    if [[ $* == *'.Digest'* ]]; then printf 'sha256:%064d' "${LOCAL_DIGEST_NUMBER:-1}";
    else printf '%s' "${LOCAL_ID:-image-id}"; fi
}
journalctl() {
    printf 'journalctl %s\n' "$*" >> "${RUNTIME_CALLS}"
    [[ " $* " == *' CONTAINER_NAME=minecraft-jv-aaaaaa _UID=0 '* ]] || return 1
    if [[ " $* " == *' --output=json '* ]]; then
        jq -cn --arg id "$(printf '%064d' 8)" '{CONTAINER_ID_FULL:$id}'
        return
    fi
    local number=8
    if [[ ${SERVICE_STATUS:-1} == 0 || ${RETAINED_CONTAINER:-no} == yes ]]; then number=7; fi
    [[ ${*: -1} == "CONTAINER_ID_FULL=$(printf '%064d' "${number}")" ]] || return 1
    if [[ ( ${BEDROCK_TIMESTAMP_FIXTURE:-no} == yes || ${LOADER_SESSION_FIXTURE:-no} == yes ) && ${number} == 7 ]]; then
        local cutoff='2026-12-06 04:53:33.182032 UTC'
        [[ ${LOADER_SESSION_FIXTURE:-no} != yes ]] || cutoff='2026-12-06 04:53:33.182033 UTC'
        if [[ " $* " != *" --since ${cutoff} "* ]]; then
            printf '%s\n' "${STALE_JOURNAL_BANNER:-}"
            return
        fi
        [[ -z ${CONTAINER_CHANGE:-} ]] || touch "${STATUS_FIXTURE_DIR}/container-changed"
    fi
    printf '%s\n' "${JOURNAL_BANNER:-}"
}
fixture_versions() {
    jq -cn --arg older "${OLDER}" --arg target "${TARGET}" --arg exists "${TARGET_EXISTS:-yes}" \
        '[if $exists == "yes" then $target else empty end, $older]'
}
fixture_game_available() {
    [[ $1 == "${OLDER}" || ( $1 == "${TARGET}" && ${TARGET_EXISTS:-yes} == yes ) ]]
}
fixture_publisher_body() {
    local url="${*: -1}" game digest branch="${OLDER%.*}" artifact channel
    case "${url}" in
        https://hub.spigotmc.org/versions/*|https://meta.fabricmc.net/*|https://meta.quiltmc.org/*|https://files.minecraftforge.net/*|https://maven.minecraftforge.net/*|https://maven.neoforged.net/*)
            [[ ${JAVA_ARTIFACTS:-available} != unavailable ]] || return 1 ;;
    esac
    case "${url}" in
        "${JV_GEYSER_VERSIONS_URL}")
            [[ ${GEYSER_SUPPORT:-${OLDER}} != unavailable ]] || return 1
            jq -cn --arg v "${GEYSER_SUPPORT:-${OLDER}}" '{java:{supported:$v}}' ;;
        https://download.geysermc.org/v2/projects/geyser/versions/latest/builds/latest|https://download.geysermc.org/v2/projects/floodgate/versions/latest/builds/latest)
            [[ ${COMPONENT_STATE:-up_to_date} != unavailable ]] || return 1
            local project="${url#*/projects/}"
            project="${project%%/*}"
            digest="$(printf '%s fixture %s' "${project}" "${ARTIFACT_REVISION:-1}" | sha256sum)"
            jq -cn --arg p "${project}" --arg digest "${digest%% *}" '
                {project_id:$p,version:"2.99.0",build:19,channel:"default",
                 downloads:{spigot:{name:($p + ".jar"),sha256:$digest}}}' ;;
        https://api.modrinth.com/v2/project/P1OZGk5p/version)
            printf 'ViaVersion\n' >> "${CROSSPLAY_CALLS}"
            [[ " $* " == *' loaders=["paper"] '* && " $* " == *" game_versions=[\"${OLDER}\"] "* ]] || return 1
            case "${VIA_MODE:-no_match}" in
                offline) return 1 ;;
                invalid_json) printf '[bad JSON'; return ;;
                wrong_schema) printf '{"game_versions":[]}'; return ;;
            esac
            digest="$(printf 'ViaVersion fixture' | sha512sum)"
            jq -cn --arg older "${OLDER}" --arg target "${TARGET}" --arg mode "${VIA_MODE:-no_match}" --arg digest "${digest%% *}" '
                [{project_id:"P1OZGk5p",id:"Via12345",date_published:"2026-10-22",dependencies:[],
                  status:"listed",version_type:"release",loaders:["paper"],
                  game_versions:(if $mode == "no_match" then [$older] else [$older,$target] end),
                  files:(if $mode == "missing_artifact" then [] else [{primary:true,filename:"ViaVersion.jar",size:18,
                    url:"https://cdn.modrinth.com/data/P1OZGk5p/versions/Via12345/ViaVersion.jar",
                    hashes:{sha512:(if $mode == "bad_digest" then "bad" else $digest end)}}] end)}]' ;;
        https://fill.papermc.io/v3/projects/paper)
            fixture_versions | jq -c --arg latest "${PAPER_AVAILABLE:-${TARGET}}" --arg older "${OLDER}" '
                {versions:{fixture:map(select(. == $latest or . == $older))}}' ;;
        https://fill.papermc.io/v3/projects/paper/versions/*/builds)
            game="${url%/builds}"; game="${game##*/}"
            fixture_game_available "${game}" || { printf '[]'; return; }
            channel=STABLE
            if [[ ${game} == "${TARGET}" && ${game} != "${PAPER_STABLE:-${TARGET}}" ]]; then channel=ALPHA; fi
            digest="$(printf 'Paper %s fixture' "${game}" | sha256sum)"
            jq -cn --arg channel "${channel}" --arg d "${digest%% *}" --argjson b "${PAPER_BUILD:-29}" '
                [{$channel,id:$b,downloads:{"server:default":{url:"https://fixture.invalid/paper.jar",checksums:{sha256:$d}}}}]' ;;
        https://api.purpurmc.org/v2/purpur)
            jq -cn --arg v "${OLDER}" --argjson versions "$(fixture_versions)" '{metadata:{current:$v},versions:$versions}' ;;
        https://api.purpurmc.org/v2/purpur/*)
            game="${url##*/}"
            fixture_game_available "${game}" || return 1
            jq -cn --arg v "${game}" --arg b "${PURPUR_BUILD:-41}" '{project:"purpur",version:$v,builds:{latest:$b,all:[$b]}}' ;;
        https://piston-meta.mojang.com/mc/game/version_manifest_v2.json)
            fixture_versions | jq -c '{latest:{release:.[0]},versions:map({id:.,type:"release"})}' ;;
        'https://api.github.com/repos/Winds-Studio/Leaf/releases?per_page=100&page=1')
            digest="$(printf 'Leaf fixture' | sha256sum)"
            fixture_versions | jq -c --arg older "${OLDER}" --arg d "${digest%% *}" '
                map(. as $game | ("leaf-" + $game + "-17.jar") as $jar |
                    {tag_name:("ver-" + $game),draft:false,prerelease:($game != $older),
                     body:("Checksums\n| | "+$jar+" |\n| SHA256 | "+$d+" |"),
                     assets:[{name:$jar,state:"uploaded",digest:("sha256:"+$d),
                         browser_download_url:("https://github.com/Winds-Studio/Leaf/releases/download/ver-"+$game+"/"+$jar)}]})' ;;
        'https://ci.pufferfish.host/api/json?tree=jobs%5Bname%5D')
            jq -cn --arg name "Pufferfish-${branch}" '{jobs:[{name:$name}]}' ;;
        "https://ci.pufferfish.host/job/Pufferfish-${branch}/lastSuccessfulBuild/api/json")
            artifact="pufferfish-paperclip-${OLDER}-R0.1-SNAPSHOT-mojmap.jar"
            jq -cn --arg jar "${artifact}" '{number:31,result:"SUCCESS",artifacts:[{fileName:$jar,relativePath:$jar}]}' ;;
        "https://hub.spigotmc.org/versions/${OLDER}.json")
            jq -cn --arg ref "$(printf '%040d' 1)" '{javaVersions:[69],refs:{BuildData:$ref,Bukkit:$ref,CraftBukkit:$ref,Spigot:$ref}}' ;;
        "https://hub.spigotmc.org/versions/${TARGET}.json")
            [[ ${SPIGOT_TARGET:-no} == yes ]] || return 1
            jq -cn --arg ref "$(printf '%040d' 1)" '{javaVersions:[69],refs:{BuildData:$ref,Bukkit:$ref,CraftBukkit:$ref,Spigot:$ref}}' ;;
        "https://meta.fabricmc.net/v2/versions/loader/${TARGET}"|"https://meta.fabricmc.net/v2/versions/loader/${OLDER}")
            jq -cn --arg v "${FABRIC_LOADER}" '[{loader:{version:$v,stable:true}}]' ;;
        "https://meta.fabricmc.net/v2/versions/loader/${TARGET}/${FABRIC_LOADER:-}/server/json"|"https://meta.fabricmc.net/v2/versions/loader/${OLDER}/${FABRIC_LOADER:-}/server/json")
            game="${url#*/loader/}"; game="${game%%/*}"
            fixture_game_available "${game}" || return 1
            jq -cn --arg game "${game}" --arg v "${FABRIC_LOADER}" '
                {inheritsFrom:$game,mainClass:"net.fabricmc.loader.impl.launch.knot.KnotServer",libraries:[{name:("net.fabricmc:fabric-loader:"+$v)}]}' ;;
        https://maven.neoforged.net/releases/net/neoforged/neoforge/maven-metadata.xml)
            printf '<metadata><versioning><versions><version>%s.12</version></versions></versioning></metadata>' "${TARGET}" ;;
        "https://maven.neoforged.net/releases/net/neoforged/neoforge/${TARGET}.12/neoforge-${TARGET}.12-installer.jar.sha1"|"https://maven.neoforged.net/releases/net/neoforged/neoforge/${OLDER}.12/neoforge-${OLDER}.12-installer.jar.sha1")
            printf '%040d' 1 ;;
        https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json)
            jq -cn --arg game "${OLDER}" '{promos:{($game+"-recommended"):"61.1.0"}}' ;;
        "https://maven.minecraftforge.net/net/minecraftforge/forge/${OLDER}-61.1.0/forge-${OLDER}-61.1.0-installer.jar.sha1")
            printf '%040d' 1 ;;
        "https://meta.quiltmc.org/v3/versions/loader/${TARGET}")
            printf '[]' ;;
        "https://meta.quiltmc.org/v3/versions/loader/${OLDER}")
            printf '[{"loader":{"version":"0.29.0"}}]' ;;
        "https://meta.quiltmc.org/v3/versions/loader/${OLDER}/0.29.0/server/json")
            jq -cn --arg game "${OLDER}" '{inheritsFrom:$game,mainClass:"org.quiltmc.loader.impl.launch.knot.KnotServer",libraries:[{name:"org.quiltmc:quilt-loader:0.29.0"}]}' ;;
        *) printf '%s\n' "${url}" >> "${STATUS_FIXTURE_DIR}/unexpected-requests"; return 1 ;;
    esac
}
curl() {
    if [[ ${BEDROCK_STATUS_FIXTURE:-no} == yes ]]; then
        printf '%s\n' "${*: -1}" >> "${STATUS_FIXTURE_DIR}/bedrock-requests"
        if [[ ${*: -1} == https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-*.zip ]]; then
            local user_agent=''
            while (( $# > 1 )); do
                case $1 in
                    -A) user_agent="$2"; shift ;;
                    -D) printf 'ETag: "artifact"\r\nContent-Range: bytes 0-3/100\r\n' > "$2"; shift ;;
                    -o) printf 'PK\003\004' > "$2"; shift ;;
                esac
                shift
            done
            [[ ${user_agent} == itzg/minecraft-bedrock-server ]] || return 22
            printf '206'
            return
        fi
        [[ ${*: -1} == https://net.web.minecraft-services.net/api/v1.0/download/links && -n ${OFFICIAL_BEDROCK_RELEASE} ]] || return 1
        jq -cn --arg version "${OFFICIAL_BEDROCK_RELEASE}" '
            {result:{links:[{downloadType:"serverBedrockLinux",
             downloadUrl:("https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-"+$version+".zip")}]}}'
        return
    fi
    fixture_publisher_body "$@" || return "$?"
    if [[ " $* " == *' --write-out '* ]]; then printf '\n200'; fi
}
STUB
# Use the real instance loader and commitment validator in temporary paths.
# Match the ownership-only fixture shim used by test-instance-runtime-activation.
mkdir -p "${fixture_dir}/instances" "${fixture_dir}/registry" "${fixture_dir}/quadlets" "${fixture_dir}/bin"
chmod 0700 "${fixture_dir}/instances" "${fixture_dir}/registry"
real_stat="$(command -v stat)"
cat > "${fixture_dir}/bin/stat" <<STUB
#!/usr/bin/bash
if [[ \$2 == '%u:%g:%a' ]]; then
    mode="\$("${real_stat}" -c '%a' -- "\${!#}")" || exit 1
    printf '0:0:%s\n' "\${mode}"
else
    exec "${real_stat}" "\$@"
fi
STUB
sed -e "s|/etc/justvoxel/instances|${fixture_dir}/instances|g" \
    -e "s|/var/lib/justvoxel/instances|${fixture_dir}/registry|g" \
    -e "s|/etc/containers/systemd|${fixture_dir}/quadlets|g" \
    -e "s|/var/lib/justvoxel-instance-runtime|${fixture_dir}/transactions|g" \
    -e 's/\$EUID == 0 \&\& //' \
    "${repo_root}/mjust/libexec/validate-instance-runtime-commit" > "${fixture_dir}/guard"
sed -e "s|/etc/justvoxel/instances|${fixture_dir}/instances|g" \
    -e "s|/usr/libexec/justvoxel/mjust/validate-instance-runtime-commit|${fixture_dir}/guard|g" \
    "${repo_root}/mjust/libexec/instance-context.sh" > "${fixture_dir}/instance-context.sh"
chmod 0755 "${fixture_dir}/bin/stat" "${fixture_dir}/guard"
export PATH="${fixture_dir}/bin:${PATH}" RUNTIME_CALLS="${fixture_dir}/runtime-calls"
export DATA_PATH="${fixture_dir}/storage/minecraft-instances/jv-aaaaaa/data"
export MINECRAFT_VERSION_MODE=recommended MINECRAFT_VERSION=26.2 MINECRAFT_IMAGE_TAG=stable BEDROCK_ENABLED=yes
for id in jv-aaaaaa jv-bbbbbb; do
    dir="${fixture_dir}/instances/${id}"
    data="${fixture_dir}/storage/minecraft-instances/${id}/data"
    mkdir -p "${dir}" "${data}/logs"
    chmod 0700 "${dir}"
    printf 'Starting minecraft server version 26.2\n' > "${data}/logs/latest.log"
    printf 'fixture environment\n' > "${dir}/minecraft.env"
    printf '[Container]\nContainerName=minecraft-%s\n' "${id}" > "${fixture_dir}/quadlets/minecraft-${id}.container"
    env_hash="$(sha256sum "${dir}/minecraft.env")"
    quadlet_hash="$(sha256sum "${fixture_dir}/quadlets/minecraft-${id}.container")"
    jq -n --arg id "${id}" --arg root "${fixture_dir}/storage" --arg data "${data}" \
        --arg env "${env_hash%% *}" --arg quadlet "${quadlet_hash%% *}" \
        '{schema_version:1,runtime:{id:$id,software:"paper",image_tag:"stable",version:"26.2",version_policy:"recommended",uid:1000,gid:1000,bedrock_enabled:true},
          storage:{root:$root,data_path:$data},environment_sha256:$env,quadlet_sha256:$quadlet}' > "${dir}/config.json"
    jq -n --arg id "${id}" '{id:$id}' > "${fixture_dir}/registry/${id}.json"
    chmod 0600 "${dir}/config.json" "${dir}/minecraft.env" "${fixture_dir}/quadlets/minecraft-${id}.container" "${fixture_dir}/registry/${id}.json"
done
printf 'Starting minecraft server version 9.9\n' > "${fixture_dir}/storage/minecraft-instances/jv-bbbbbb/data/logs/latest.log"
# A readable legacy configuration must never select a runtime or affect preview.
export JV_CONFIG="${fixture_dir}/legacy.conf"
printf 'exit 92\n' > "${JV_CONFIG}"
reject_status() {
    : > "${RUNTIME_CALLS}"
    if bash "${fixture_dir}/status" "$@" > "${fixture_dir}/rejected" 2> "${fixture_dir}/error"; then
        echo 'Unsafe runtime status accepted' >&2; exit 1
    fi
    [[ ! -s ${RUNTIME_CALLS} && ! -s ${fixture_dir}/rejected ]]
}
for invalid in minecraft friendly-name '../jv-aaaaaa' jv-a jv-AAAAAA; do
    reject_status --instance "${invalid}" recommended
done
reject_status --instance
reject_status --instance jv-cccccc recommended
# A retained config with a retired registry identity also fails closed.
mv "${fixture_dir}/registry/jv-bbbbbb.json" "${fixture_dir}/retired.json"
reject_status --instance jv-bbbbbb recommended
mv "${fixture_dir}/retired.json" "${fixture_dir}/registry/jv-bbbbbb.json"
mkdir "${fixture_dir}/transactions"
printf '{}' > "${fixture_dir}/transactions/delete-jv-bbbbbb.json"
reject_status --instance jv-bbbbbb recommended
rm "${fixture_dir}/transactions/delete-jv-bbbbbb.json"
reject_status
reject_status recommended
reject_status pinned 26.2
reject_status --server-type purpur recommended
reject_status --image-tag latest recommended

: > "${RUNTIME_CALLS}"
selected="$(SERVICE_STATUS=0 DATA_PATH="${fixture_dir}/storage/minecraft-instances/jv-bbbbbb/data" MINECRAFT_SERVER_TYPE=vanilla MINECRAFT_IMAGE_TAG=wrong bash "${fixture_dir}/status" --instance jv-aaaaaa recommended)"
jq -e '.installed == "26.2" and .configured_server_type == "paper" and .configured_image_tag == "stable"' <<< "${selected}" >/dev/null
grep -Fxq 'systemctl is-active --quiet minecraft-jv-aaaaaa.service' "${RUNTIME_CALLS}"
grep -Fxq "podman inspect minecraft-jv-aaaaaa --format {{.Image}}" "${RUNTIME_CALLS}"
grep -Fxq "podman image inspect docker.io/itzg/minecraft-server:stable --format {{.Id}}" "${RUNTIME_CALLS}"
! grep -Eq 'jv-bbbbbb|minecraft\.service|podman inspect minecraft ' "${RUNTIME_CALLS}"
[[ $(wc -l < "${RUNTIME_CALLS}") == 4 ]]
: > "${RUNTIME_CALLS}"
preview="$(bash "${fixture_dir}/status" recommended '' yes)"
jq -e '.installed == "" and .selected_candidate == "26.3" and .stack_state == "not_applicable"' <<< "${preview}" >/dev/null
[[ ! -s ${RUNTIME_CALLS} ]]

export PAPER_STABLE=26.2
recommended="$(bash "${fixture_dir}/status" --instance jv-aaaaaa recommended)"
jq -e '.installed == "26.2" and .available == "26.3" and .recommended == "26.2" and
    .selected_candidate == "26.2" and .configured_version == "26.2" and .policy == "recommended" and
    .update_available == false and .stack_state == "waiting_for_compatibility" and
    .minecraft_state == "up_to_date" and .paper_supported and .crossplay_compatible and
    .viaversion_state == "managed_automatically" and
    (.reason | contains("Minecraft 26.3 is available") and contains("released cross-play support") and contains("No action is needed"))' <<< "${recommended}" >/dev/null
# The software's recommendation is independent of the Geyser target.
advanced="$(GEYSER_SUPPORT=26.3 bash "${fixture_dir}/status" --instance jv-aaaaaa recommended)"
jq -e '.recommended == "26.2" and .selected_candidate == "26.2" and .crossplay_supported_version == "26.3" and .stack_state == "unavailable"' <<< "${advanced}" >/dev/null
advanced="$(PAPER_STABLE=26.3 GEYSER_SUPPORT=26.3 bash "${fixture_dir}/status" --instance jv-aaaaaa recommended)"
jq -e '.recommended == "26.3" and .selected_candidate == "26.3" and .stack_state == "updates_available" and .update_available' <<< "${advanced}" >/dev/null
# Component-only maintenance leaves the game version unchanged.
components="$(COMPONENT_STATE=updates_available bash "${fixture_dir}/status" --instance jv-aaaaaa recommended)"
jq -e '.installed == .selected_candidate and .minecraft_state == "up_to_date" and .stack_state == "updates_available" and .update_available and .geyser_state == "updates_available" and (.reason | contains("No action") | not)' <<< "${components}" >/dev/null
current="$(PAPER_AVAILABLE=26.2 PAPER_STABLE=26.2 bash "${fixture_dir}/status" --instance jv-aaaaaa recommended)"
jq -e '.stack_state == "up_to_date" and (.update_available | not)' <<< "${current}" >/dev/null
for setting in 'COMPONENT_STATE=unavailable' 'GEYSER_SUPPORT=unavailable' 'IMAGE_STATE=unavailable'; do
    unknown="$(env "${setting}" bash "${fixture_dir}/status" --instance jv-aaaaaa recommended)"
    jq -e '.stack_state == "unavailable" and .minecraft_state == "up_to_date" and (.update_available | not) and (.reason | contains("No action") | not)' <<< "${unknown}" >/dev/null
done
unknown="$(GEYSER_COMPONENT_STATE=unavailable LOCAL_DIGEST_NUMBER=2 bash "${fixture_dir}/status" --instance jv-aaaaaa recommended)"
jq -e '.stack_state == "unavailable" and .minecraft_state == "up_to_date" and .geyser_state == "unavailable" and
    .floodgate_state == "up_to_date" and .image_state == "updates_available" and (.update_available | not)' <<< "${unknown}" >/dev/null
latest="$(bash "${fixture_dir}/status" --instance jv-aaaaaa latest)"
jq -e '.policy == "latest" and .selected_candidate == "26.3" and .paper_supported and (.crossplay_compatible | not) and (.reason | contains("could not be confirmed"))' <<< "${latest}" >/dev/null
pinned="$(bash "${fixture_dir}/status" --instance jv-aaaaaa pinned 26.2)"
jq -e '.policy == "pinned" and .selected_candidate == "26.2" and .paper_supported and .crossplay_compatible' <<< "${pinned}" >/dev/null
pinned_incompatible="$(bash "${fixture_dir}/status" --instance jv-aaaaaa pinned 26.3)"
jq -e '.policy == "pinned" and .selected_candidate == "26.3" and (.crossplay_compatible | not) and .stack_state == "unavailable"' <<< "${pinned_incompatible}" >/dev/null
rm "${DATA_PATH}/logs/latest.log"
unknown="$(bash "${fixture_dir}/status" --instance jv-aaaaaa recommended)"
jq -e '.installed == "" and .configured_version == "26.2" and (.update_available | not) and .stack_state == "unavailable" and
    .minecraft_state == "unavailable" and .geyser_state == "up_to_date" and .floodgate_state == "up_to_date" and .image_state == "up_to_date"' <<< "${unknown}" >/dev/null
without_crossplay="$(PAPER_STABLE=26.3 bash "${fixture_dir}/status" recommended '' no)"
jq -e '.recommended == "26.3" and .selected_candidate == "26.3" and .geyser_state == "not_applicable" and .stack_state == "not_applicable"' <<< "${without_crossplay}" >/dev/null

# First-run preview remains usable with no installed game or managed binaries,
# and with local image/component checks deliberately unavailable.
preview="$(PAPER_STABLE=26.2 COMPONENT_STATE=unavailable IMAGE_STATE=unavailable bash "${fixture_dir}/status" recommended '' yes)"
jq -e '.installed == "" and .recommended == "26.2" and .selected_candidate == "26.2" and .crossplay_compatible and .paper_supported and .stack_state == "not_applicable" and (.reason | contains("Server update information could not be verified") | not)' <<< "${preview}" >/dev/null
preview_incompatible="$(COMPONENT_STATE=unavailable IMAGE_STATE=unavailable bash "${fixture_dir}/status" pinned 26.3 yes)"
jq -e '.selected_candidate == "26.3" and (.crossplay_compatible | not) and .stack_state == "not_applicable" and (.reason | contains("could not be confirmed"))' <<< "${preview_incompatible}" >/dev/null

purpur="$(MINECRAFT_SERVER_TYPE=purpur bash "${fixture_dir}/status" recommended '' yes)"
jq -e '.server_type == "purpur" and .server_software == "Purpur" and .recommended == "26.2" and .available == "26.3" and .server_supported and .crossplay_compatible and (.paper_supported | not)' <<< "${purpur}" >/dev/null
vanilla="$(MINECRAFT_SERVER_TYPE=vanilla BEDROCK_ENABLED=no bash "${fixture_dir}/status" latest '' no)"
jq -e '.server_software == "Vanilla" and .selected_candidate == "26.3" and .server_supported and .viaversion_state == "not_applicable" and (.crossplay_enabled | not)' <<< "${vanilla}" >/dev/null
preview="$(MINECRAFT_SERVER_TYPE=vanilla BEDROCK_ENABLED=no bash "${fixture_dir}/status" recommended '' yes)"
jq -e '.server_supported and .crossplay_enabled and (.managed_crossplay_available | not) and (.crossplay_compatible | not)' <<< "${preview}" >/dev/null

# A software-only change is actionable, and its review cannot authorize a different target.
printf 'Starting minecraft server version 26.2\n' > "${DATA_PATH}/logs/latest.log"
paper="$(PAPER_AVAILABLE=26.2 PAPER_STABLE=26.2 bash "${fixture_dir}/status" --instance jv-aaaaaa recommended)"
switch="$(bash "${fixture_dir}/status" --instance jv-aaaaaa --server-type purpur recommended)"
jq -e '.server_type == "purpur" and .server_software == "Purpur" and .stack_state == "updates_available" and .crossplay_compatible' <<< "${switch}" >/dev/null
[[ $(jq -r '.plan_fingerprint' <<< "${switch}") != "$(jq -r '.plan_fingerprint' <<< "${paper}")" ]]
preview="$(bash "${fixture_dir}/status" --server-type vanilla recommended '' no)"
jq -e '.server_type == "vanilla" and .server_supported and (.crossplay_enabled | not)' <<< "${preview}" >/dev/null
if bash "${fixture_dir}/status" --instance jv-aaaaaa --server-type vanilla recommended; then echo 'In-place Vanilla status accepted' >&2; exit 1; fi

# Combined previews bind both selections and image identity without writing state.
export JV_CONFIG="${fixture_dir}/config"
printf 'fixture administrator configuration\n' > "${JV_CONFIG}"
before="$(sha256sum "${JV_CONFIG}" "${DATA_PATH}/logs/latest.log")"
combined="$(bash "${fixture_dir}/status" --instance jv-aaaaaa --server-type purpur --image-tag latest recommended)"
jq -e '.configured_server_type == "paper" and .configured_image_tag == "stable" and
    .server_type == "purpur" and .image_tag == "latest" and .runtime_update_required and .update_available' <<< "${combined}" >/dev/null
channel="$(bash "${fixture_dir}/status" --instance jv-aaaaaa --image-tag latest recommended)"
jq -e '.update_available and (.runtime_update_required | not) and .image_state == "up_to_date"' <<< "${channel}" >/dev/null
custom="$(bash "${fixture_dir}/status" --instance jv-aaaaaa --image-tag release_1.2-3 recommended)"
for other in "${paper}" "${switch}" "${channel}" "${custom}"; do
    [[ $(jq -r '.plan_fingerprint' <<< "${combined}") != "$(jq -r '.plan_fingerprint' <<< "${other}")" ]]
done
repeat="$(bash "${fixture_dir}/status" --instance jv-aaaaaa --server-type purpur --image-tag latest recommended)"
[[ $(jq -r '.plan_fingerprint' <<< "${repeat}") == "$(jq -r '.plan_fingerprint' <<< "${combined}")" ]]
identity="$(LOCAL_ID=other-image bash "${fixture_dir}/status" --instance jv-aaaaaa --server-type purpur --image-tag latest recommended)"
[[ $(jq -r '.plan_fingerprint' <<< "${identity}") != "$(jq -r '.plan_fingerprint' <<< "${combined}")" ]]
changed_digest="$(LOCAL_DIGEST_NUMBER=2 bash "${fixture_dir}/status" --instance jv-aaaaaa --server-type purpur --image-tag latest recommended)"
[[ $(jq -r '.plan_fingerprint' <<< "${changed_digest}") != "$(jq -r '.plan_fingerprint' <<< "${combined}")" ]]
for invalid in '../bad' '-bad' 'tag:other' missing deprecated "$(printf 'a%.0s' {1..129})"; do
    if bash "${fixture_dir}/status" --instance jv-aaaaaa --image-tag "${invalid}" recommended; then echo 'Unsafe custom preview accepted' >&2; exit 1; fi
done
[[ $(sha256sum "${JV_CONFIG}" "${DATA_PATH}/logs/latest.log") == "${before}" ]]

# Exercise the actual fixed-repository registry/deprecation validation too.
sed -n '/^validate_minecraft_image_tag() {/,/^resolve_latest_itzg_release() {/p' "${repo_root}/mjust/libexec/common.sh" | sed '$d' > "${fixture_dir}/tag-validation"
(
    source "${fixture_dir}/tag-validation"
    JV_MINECRAFT_IMAGE_REPO=docker.io/itzg/minecraft-server
    JV_ITZG_IMAGES_URL=https://fixture.invalid/catalog
    skopeo() { [[ $1 == inspect && $2 == docker://docker.io/itzg/minecraft-server:* && $2 != *:missing ]]; }
    curl() { printf '[{"tag":"deprecated","deprecated":true},{"tag":"stable","deprecated":false}]'; }
    for valid in stable latest release_1.2-3; do validate_minecraft_image_tag "${valid}"; done
    for invalid in missing deprecated '../bad' 'repo:tag'; do
        if validate_minecraft_image_tag "${invalid}"; then echo 'Registry/deprecation validation bypassed' >&2; exit 1; fi
    done
)

# Use the same catalog snapshot for an existing instance and a setup preview.
config="${fixture_dir}/instances/jv-aaaaaa/config.json"
leaf_config="$(jq '.runtime.software="leaf" | .runtime.image_tag="java25"' "${config}")"
printf '%s\n' "${leaf_config}" > "${config}"
# Switch installed evidence depends on neither a running service nor Leaf's
# publisher catalogue. Unavailable log evidence must stay blank.
for service in 0 1; do
    : > "${RUNTIME_CALLS}"
    installed="$(SERVICE_STATUS="${service}" bash "${fixture_dir}/status" --instance jv-aaaaaa --switch-installed)"
    jq -e '. == {installed:"26.2"}' <<< "${installed}" >/dev/null
    [[ ! -s ${RUNTIME_CALLS} ]]
done
log="${DATA_PATH}/logs/latest.log"
mv -- "${log}" "${log}.saved"
installed="$(bash "${fixture_dir}/status" --instance jv-aaaaaa --switch-installed)"
jq -e '. == {installed:""}' <<< "${installed}" >/dev/null
mv -- "${log}.saved" "${log}"
reject_status --switch-installed
reject_status --instance jv-aaaaaa --switch-installed pinned 26.2

for policy in recommended latest pinned; do
    args=("${policy}" 26.3)
    preview="$(GEYSER_SUPPORT=26.3 bash "${fixture_dir}/status" --server-type leaf "${args[@]}" yes)"
    status="$(GEYSER_SUPPORT=26.3 bash "${fixture_dir}/status" --instance jv-aaaaaa "${args[@]}")"
    jq -e --argjson preview "${preview}" '
        .selected_candidate == $preview.selected_candidate and .selected_candidate != "" and
        .candidate_channel == $preview.candidate_channel and .leaf_versions == $preview.leaf_versions and
        .crossplay_compatible == $preview.crossplay_compatible and
        (if .policy == "recommended" then .stack_state == "unavailable" else .update_available end)' <<< "${status}" >/dev/null
done

export OLDER=26.7.1 TARGET=26.7.2 FABRIC_LOADER=0.19.5 VIA_MODE=match
export PAPER_STABLE="${OLDER}" PAPER_AVAILABLE="${TARGET}" GEYSER_SUPPORT="${TARGET}"
for mode in no_match offline invalid_json missing_artifact; do
    case "${mode}" in
        no_match) reason=viaversion_exact_release_unsupported ;;
        offline) reason=viaversion_request_failed ;;
        invalid_json) reason=viaversion_response_invalid ;;
        missing_artifact) reason=viaversion_release_unverified ;;
    esac
    diagnostic="$(VIA_MODE="${mode}" bash -c '
        source "$1"
        jv_managed_crossplay_check paper "${OLDER}" "" "${TARGET}" || :
    ' _ "${fixture_dir}/common.sh")"
    [[ ${diagnostic} == "${reason}" ]]
done
base_config="$(jq -c --arg older "${OLDER}" '.runtime |= (.version=$older | .version_policy="pinned")' "${config}")"
set_fixture_runtime() {
    local tag=stable
    case "$1" in
        spigot) tag=java25-jdk ;;
        fabric|forge|neoforge|quilt) tag=java25 ;;
    esac
    jq -c --arg software "$1" --arg game "$2" --arg loader "${3:-}" --arg tag "${tag}" '
        .runtime |= (.software=$software | .version=$game | .loader_version=$loader | .image_tag=$tag)' <<< "${base_config}" > "${config}"
    printf 'Starting minecraft server version %s\n' "$2" > "${DATA_PATH}/logs/latest.log"
}

for software in paper purpur pufferfish leaf spigot; do
    set_fixture_runtime "${software}" "${OLDER}"
    : > "${CROSSPLAY_CALLS}"
    status="$(bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e --arg game "${OLDER}" --arg software "${software}" '
        .server_type == $software and .policy == "pinned" and
        .installed == $game and .configured_version == $game and .selected_candidate == $game and
        .crossplay_enabled and .crossplay_compatible and .server_supported and .crossplay_supported_version == ""' <<< "${status}" >/dev/null
    [[ $(cat "${CROSSPLAY_CALLS}") == ViaVersion ]]
    jq -e '.stack_state == "up_to_date" and .minecraft_state == "up_to_date"' <<< "${status}" >/dev/null
done

mkdir -p "${DATA_PATH}/plugins"
printf 'floodgate fixture 1' > "${DATA_PATH}/plugins/floodgate-spigot.jar"
for software in paper purpur pufferfish leaf; do
    set_fixture_runtime "${software}" "${OLDER}"
    jq -c '.network_member=true' "${config}" > "${fixture_dir}/member"
    cat "${fixture_dir}/member" > "${config}"
    before="$(sha256sum "${config}")"
    status="$(GEYSER_SUPPORT=unavailable bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e '.stack_state == "up_to_date" and .geyser_state == "managed_by_network" and
        .floodgate_state == "managed_by_network" and .network_floodgate_state == "up_to_date" and
        (.crossplay_enabled or .managed_crossplay_available or .update_available | not)' <<< "${status}" >/dev/null
    status="$(ARTIFACT_REVISION=2 bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e '.stack_state == "network_update_available" and .network_floodgate_state == "updates_available" and
        (.update_available | not)' <<< "${status}" >/dev/null
    status="$(COMPONENT_STATE=unavailable bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e '.network_floodgate_state == "unavailable" and .geyser_state == "managed_by_network"' <<< "${status}" >/dev/null
    status="$(REMOTE_DIGEST_NUMBER=2 bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e --arg game "${OLDER}" '
        .configured_version == $game and .selected_candidate == $game and .minecraft_state == "up_to_date" and
        .image_state == "updates_available" and .network_floodgate_state == "up_to_date" and
        .stack_state == "container_update_available" and .reason == "Container image update available. Use the Container tab." and
        (.update_available or .runtime_update_required | not)' <<< "${status}" >/dev/null
    status="$(ARTIFACT_REVISION=2 REMOTE_DIGEST_NUMBER=2 bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e '.stack_state == "network_update_available" and .network_floodgate_state == "updates_available" and
        .image_state == "updates_available" and (.update_available or .runtime_update_required | not)' <<< "${status}" >/dev/null
    printf 'Starting minecraft server version %s\n' "${TARGET}" > "${log}"
    status="$(REMOTE_DIGEST_NUMBER=2 bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e '.minecraft_state == "updates_available" and .image_state == "updates_available" and
        .stack_state == "update_unsupported" and (.update_available or .runtime_update_required | not)' <<< "${status}" >/dev/null
    [[ $(sha256sum "${config}") == "${before}" ]]
done

rm "${DATA_PATH}/plugins/floodgate-spigot.jar"
set_fixture_runtime paper "${OLDER}"
before="$(sha256sum "${config}")"
components="$(GEYSER_COMPONENT_STATE=updates_available bash "${fixture_dir}/status" --instance jv-aaaaaa)"
jq -e --arg older "${OLDER}" '
    .policy == "pinned" and .configured_version == $older and .selected_candidate == $older and
    .crossplay_compatible and .minecraft_state == "up_to_date" and
    .stack_state == "updates_available" and .update_available and .runtime_update_required and
    .geyser_state == "updates_available" and .floodgate_state == "up_to_date" and .reason == ""' <<< "${components}" >/dev/null
recommended="$(bash "${fixture_dir}/status" --instance jv-aaaaaa recommended)"
jq -e --arg older "${OLDER}" --arg target "${TARGET}" '
    .recommended == $older and .selected_candidate == $older and .available == $target and
    .crossplay_compatible and .reason == ""' <<< "${recommended}" >/dev/null
for mode in no_match offline invalid_json wrong_schema; do
    status="$(VIA_MODE="${mode}" bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e --arg older "${OLDER}" --arg target "${TARGET}" '
        .selected_candidate == $older and .crossplay_enabled and (.crossplay_compatible | not) and
        .stack_state == "unavailable" and .minecraft_state == "up_to_date" and (.update_available | not) and
        .crossplay_supported_version == $target and (.reason | contains("could not be confirmed"))' <<< "${status}" >/dev/null
done
for missing in TARGET_EXISTS=no GEYSER_SUPPORT=unavailable; do
    status="$(env "${missing}" VIA_MODE=no_match bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e '(.crossplay_compatible | not) and .crossplay_supported_version == ""' <<< "${status}" >/dev/null
done
[[ $(sha256sum "${config}") == "${before}" ]]

for pair in paper:purpur purpur:leaf leaf:paper; do
    set_fixture_runtime "${pair%:*}" "${OLDER}"
    target="${pair#*:}"
    # Paper-family Migration Switch uses the installed Version path.
    status="$(bash "${fixture_dir}/status" --instance jv-aaaaaa --server-type "${target}" pinned "${OLDER}")"
    jq -e --arg older "${OLDER}" '
        .selected_candidate == $older and .installed == $older and .crossplay_enabled and
        .crossplay_compatible and .stack_state == "updates_available" and .minecraft_state == "up_to_date"' <<< "${status}" >/dev/null

    args=(--instance jv-aaaaaa --switch-preview yes --server-type "${target}" pinned "${OLDER}")
    compatible="$(bash "${fixture_dir}/status" "${args[@]}")"
    jq -e --arg older "${OLDER}" --arg geyser "${TARGET}" --arg type "${target}" '
        .selected_candidate == $older and .installed == $older and .server_type == $type and .server_supported and
        .crossplay_enabled and .crossplay_compatible and .geyser_supported_version == $geyser and
        (has("crossplay_supported_version") | not) and
        (.plan_fingerprint | test("^sha256:[a-f0-9]{64}$")) and
        (.managed_artifacts | keys == ["floodgate","geyser"] and all(.[]; .sha256 | test("^[a-f0-9]{64}$"))) and
        (if $type == "leaf" then .candidate_channel == "PRODUCTION" and .switch_leaf_build == "17" and
            (.switch_leaf_digest | test("^sha256:[a-f0-9]{64}$"))
         elif $type == "paper" then .candidate_channel == "STABLE" and .switch_publisher_build == "29"
         else .switch_publisher_build == "41" end)' <<< "${compatible}" >/dev/null
    # Retained ViaVersion requires compatibility evidence, with no replacement digest.
    retained="$(VIA_MODE=bad_digest bash "${fixture_dir}/status" "${args[@]}")"
    [[ $(jq -er .plan_fingerprint <<< "${compatible}") == "$(jq -er .plan_fingerprint <<< "${retained}")" ]]
    revised="$(ARTIFACT_REVISION=2 bash "${fixture_dir}/status" "${args[@]}")"
    [[ $(jq -er .plan_fingerprint <<< "${compatible}") != "$(jq -er .plan_fingerprint <<< "${revised}")" ]]
    blocked="$(VIA_MODE=no_match bash "${fixture_dir}/status" "${args[@]}")"
    jq -e '. == {switch_verification:"target_crossplay_unverified"}' <<< "${blocked}" >/dev/null
    blocked="$(VIA_MODE=no_match TARGET_EXISTS=no bash "${fixture_dir}/status" "${args[@]}")"
    jq -e '. == {switch_verification:"target_crossplay_unverified"}' <<< "${blocked}" >/dev/null
    # Installed Version still supplies guidance for an incompatible selection.
    status="$(VIA_MODE=no_match bash "${fixture_dir}/status" --instance jv-aaaaaa --server-type "${target}" pinned "${OLDER}")"
    jq -e --arg older "${OLDER}" --arg target "${TARGET}" '
        .selected_candidate == $older and .crossplay_enabled and (.crossplay_compatible | not) and
        .crossplay_supported_version == $target' <<< "${status}" >/dev/null
    status="$(VIA_MODE=no_match TARGET_EXISTS=no bash "${fixture_dir}/status" --instance jv-aaaaaa --server-type "${target}" pinned "${OLDER}")"
    jq -e '(.crossplay_compatible | not) and .crossplay_supported_version == ""' <<< "${status}" >/dev/null
    if bash "${fixture_dir}/status" "${args[@]:0:7}" "${TARGET}"; then
        echo 'Switch preview accepted a different Minecraft version' >&2
        exit 1
    fi
done

# Switching from a loader to Paper requires a verified new ViaVersion artifact.
set_fixture_runtime fabric "${OLDER}" "${FABRIC_LOADER}"
args=(--instance jv-aaaaaa --switch-preview yes --switch-crossplay preserve --server-type paper pinned "${OLDER}")
replacement="$(bash "${fixture_dir}/status" "${args[@]}")"
via_digest="$(printf 'ViaVersion fixture' | sha512sum)"
jq -e --arg digest "${via_digest%% *}" '
    .crossplay_enabled and .crossplay_compatible and .switch_publisher_build == "29" and
    (.managed_artifacts | keys == ["floodgate","geyser","viaversion"] and .viaversion.sha512 == $digest)
' <<< "${replacement}" >/dev/null
revised="$(PAPER_BUILD=30 bash "${fixture_dir}/status" "${args[@]}")"
jq -e '.switch_publisher_build == "30"' <<< "${revised}" >/dev/null
[[ $(jq -er .plan_fingerprint <<< "${replacement}") != "$(jq -er .plan_fingerprint <<< "${revised}")" ]]
blocked="$(VIA_MODE=bad_digest bash "${fixture_dir}/status" "${args[@]}")"
jq -e '. == {switch_verification:"target_crossplay_unverified"}' <<< "${blocked}" >/dev/null

set_fixture_runtime paper "${OLDER}"
pufferfish="$(bash "${fixture_dir}/status" --instance jv-aaaaaa --switch-preview yes --server-type pufferfish pinned "${OLDER}")"
jq -e '.server_supported and .crossplay_compatible and .pufferfish_build == 31' <<< "${pufferfish}" >/dev/null

# Matrix discovery and the shared production review see different tag heads.
image_a="$(bash "${fixture_dir}/status" matrix-image java25)"
image_b="$(printf 'sha256:%064d' 2)"
java_review=(--instance jv-aaaaaa --switch-preview yes --switch-crossplay java --server-type vanilla)
bound_image=(--switch-image "java25@${image_a}")
original="$(bash "${fixture_dir}/status" "${java_review[@]}" pinned "${OLDER}")"
: > "${RUNTIME_CALLS}"
bound="$(REMOTE_DIGEST_NUMBER=2 IMMUTABLE_IMAGE_STATE=pullable bash "${fixture_dir}/status" "${java_review[@]}" "${bound_image[@]}" pinned "${OLDER}")"
[[ $(jq -er .managed_image_digest <<< "${bound}") == "${image_a}" ]]
[[ $(jq -er .plan_fingerprint <<< "${bound}") == "$(jq -er .plan_fingerprint <<< "${original}")" ]]
grep -Fxq "podman pull --quiet --platform linux/amd64 docker.io/itzg/minecraft-server@${image_a}" "${RUNTIME_CALLS}"
: > "${RUNTIME_CALLS}"
worker="$(REMOTE_DIGEST_NUMBER=2 IMMUTABLE_IMAGE_STATE=pullable bash "${fixture_dir}/status" "${java_review[@]}" "${bound_image[@]}" pinned "${OLDER}")"
[[ ${worker} == "${bound}" ]]
! grep -Fq 'podman pull' "${RUNTIME_CALLS}"
fresh="$(REMOTE_DIGEST_NUMBER=2 bash "${fixture_dir}/status" "${java_review[@]}" pinned "${OLDER}")"
[[ $(jq -er .managed_image_digest <<< "${fresh}") == "${image_b}" ]]
[[ $(jq -er .plan_fingerprint <<< "${fresh}") != "$(jq -er .plan_fingerprint <<< "${bound}")" ]]
for state in wrong_repository wrong_digest absent; do
    refused="$(IMMUTABLE_IMAGE_STATE="${state}" bash "${fixture_dir}/status" "${java_review[@]}" "${bound_image[@]}" pinned "${OLDER}")"
    reason=target_immutable_image_mismatch
    if [[ ${state} == absent ]]; then reason=target_immutable_image_unavailable; fi
    jq -e --arg reason "${reason}" '. == {switch_verification:$reason}' <<< "${refused}" >/dev/null
done
for substitution in IMMUTABLE_ARCH=arm64 IMMUTABLE_JAVA=21; do
    refused="$(env "${substitution}" bash "${fixture_dir}/status" "${java_review[@]}" "${bound_image[@]}" pinned "${OLDER}")"
    jq -e '. == {switch_verification:"target_immutable_image_mismatch"}' <<< "${refused}" >/dev/null
done
refused="$(bash "${fixture_dir}/status" "${java_review[@]}" --switch-image "java21@${image_a}" pinned "${OLDER}")"
jq -e '. == {switch_verification:"target_immutable_image_mismatch"}' <<< "${refused}" >/dev/null
reject_status --instance jv-aaaaaa "${bound_image[@]}" pinned "${OLDER}"
reject_status "${java_review[@]}" --switch-image "example.invalid/image@${image_a}" pinned "${OLDER}"

# The Agent supplies this private preview only after verifying initial data.
set_fixture_runtime leaf "${TARGET}"
args=(--instance jv-aaaaaa --switch-preview uninitialized --switch-crossplay java --server-type fabric)
reject_status "${args[@]}" pinned "${TARGET}"
mv -- "${log}" "${log}.saved"
status="$(bash "${fixture_dir}/status" "${args[@]}" pinned "${TARGET}")"
jq -e --arg game "${TARGET}" '
    .installed == "" and .selected_candidate == $game and .server_supported and
    .server_type == "fabric" and (.crossplay_enabled | not) and .managed_artifacts == {}' <<< "${status}" >/dev/null
blocked="$(TARGET_EXISTS=no bash "${fixture_dir}/status" "${args[@]}" pinned "${TARGET}")"
jq -e '. == {switch_verification:"target_publisher_unsupported"}' <<< "${blocked}" >/dev/null
reject_status "${args[@]}" pinned "${OLDER}"
reject_status "${args[@]}" recommended "${TARGET}"
reject_status --instance jv-aaaaaa --switch-preview yes --server-type fabric pinned "${TARGET}"
mv -- "${log}.saved" "${log}"

# Each publisher can select a different release from the Mojang head. Preserve
# the exact discovered loader even when the installed runtime pins another pair.
for software in spigot fabric forge neoforge quilt; do
    installed_loader='' candidate_loader='' release="${OLDER}"
    case "${software}" in
        fabric) installed_loader="${FABRIC_LOADER}"; candidate_loader="${FABRIC_LOADER}"; release="${TARGET}" ;;
        forge) installed_loader=61.1.0; candidate_loader=61.1.0 ;;
        neoforge) installed_loader="${OLDER}.12"; candidate_loader="${TARGET}.12"; release="${TARGET}" ;;
        quilt) installed_loader=0.29.0; candidate_loader=0.29.0 ;;
    esac
    set_fixture_runtime "${software}" "${OLDER}" "${installed_loader}"
    jq -c '.runtime.bedrock_enabled=false' "${config}" > "${fixture_dir}/java-config"
    cat "${fixture_dir}/java-config" > "${config}"
    for policy in recommended latest; do
        status="$(bash "${fixture_dir}/status" --instance jv-aaaaaa "${policy}" '')"
        jq -e --arg game "${release}" --arg loader "${candidate_loader}" --arg installed "${OLDER}" '
            .installed == $installed and .available == $game and .recommended == $game and
            .selected_candidate == $game and .loader_version == $loader and .server_supported and
            .candidate_channel == "RELEASE" and .available_channel == "RELEASE" and
            .geyser_state == "disabled" and .floodgate_state == "disabled" and
            .minecraft_state == (if $game == $installed then "up_to_date" else "updates_available" end)
        ' <<< "${status}" >/dev/null
        resolved="$(MINECRAFT_SERVER_TYPE="${software}" bash -c 'source "$1"; "resolve_${2}_server_version"' _ "${fixture_dir}/common.sh" "${policy}")"
        [[ ${resolved} == "${release}" ]]
    done
    unknown="$(JAVA_ARTIFACTS=unavailable bash "${fixture_dir}/status" --instance jv-aaaaaa latest '')"
    jq -e '.available == "" and .recommended == "" and .selected_candidate == "" and
        .minecraft_state == "unavailable" and .image_state == "up_to_date" and (.update_available | not)' <<< "${unknown}" >/dev/null
    wrong_tag=java21
    if [[ ${software} == spigot ]]; then wrong_tag=java21-jdk; fi
    wrong_java="$(bash "${fixture_dir}/status" --instance jv-aaaaaa --image-tag "${wrong_tag}" latest '')"
    jq -e '.stack_state == "unavailable" and (.update_available | not)' <<< "${wrong_java}" >/dev/null
    if [[ ${software} != spigot ]]; then
        jq -e '.selected_candidate != ""' <<< "${wrong_java}" >/dev/null
    fi
    if [[ ${software} == neoforge ]]; then
        pinned_target="$(bash "${fixture_dir}/status" --instance jv-aaaaaa pinned "${TARGET}")"
        jq -e --arg game "${TARGET}" --arg loader "${candidate_loader}" '.available == $game and .selected_candidate == $game and
            .loader_version == $loader and .minecraft_state == "updates_available" and
            .stack_state == "updates_available" and .update_available and .runtime_update_required' <<< "${pinned_target}" >/dev/null
    fi
    if [[ ${software} != spigot ]]; then
        status="$(REMOTE_DIGEST_NUMBER=2 bash "${fixture_dir}/status" --instance jv-aaaaaa)"
        jq -e '.minecraft_state == "up_to_date" and .image_state == "updates_available" and
            .stack_state == "container_update_available" and (.update_available or .runtime_update_required | not)' <<< "${status}" >/dev/null
        if [[ ${release} != "${OLDER}" ]]; then
            status="$(bash "${fixture_dir}/status" --instance jv-aaaaaa latest '')"
            jq -e --arg game "${release}" '.selected_candidate == $game and .minecraft_state == "updates_available" and
                .stack_state == "updates_available" and .update_available and .runtime_update_required' <<< "${status}" >/dev/null
            jq -c '.runtime.image_tag="java21"' "${fixture_dir}/java-config" > "${config}"
            auto_java="$(bash "${fixture_dir}/status" --instance jv-aaaaaa latest '')"
            jq -e --arg game "${release}" '.selected_candidate == $game and .image_tag == "java25" and
                .stack_state == "updates_available" and .update_available and .runtime_update_required' <<< "${auto_java}" >/dev/null
            cat "${fixture_dir}/java-config" > "${config}"
        fi
        jq -c 'if .runtime.software == "fabric" or .runtime.software == "neoforge" then .runtime.bedrock_enabled=true else . end |
            .network_member=true' "${config}" > "${fixture_dir}/member"
        cat "${fixture_dir}/member" > "${config}"
        status="$(GEYSER_SUPPORT=unavailable REMOTE_DIGEST_NUMBER=2 bash "${fixture_dir}/status" --instance jv-aaaaaa)"
        jq -e '.stack_state == "container_update_available" and .geyser_state == "managed_by_network" and
            .floodgate_state == "managed_by_network" and .network_floodgate_state == "" and
            (.crossplay_enabled or .managed_crossplay_available or .update_available | not)' <<< "${status}" >/dev/null
        if [[ ${release} != "${OLDER}" ]]; then
            status="$(bash "${fixture_dir}/status" --instance jv-aaaaaa latest '')"
            jq -e '.stack_state == "update_unsupported" and (.update_available or .runtime_update_required | not)' <<< "${status}" >/dev/null
        fi
        cat "${fixture_dir}/java-config" > "${config}"
    fi
    if [[ ${software} == spigot ]]; then
        newer="$(SPIGOT_TARGET=yes bash "${fixture_dir}/status" --instance jv-aaaaaa latest '')"
        jq -e --arg game "${TARGET}" --arg installed "${OLDER}" '.available == $game and .selected_candidate == $installed and
            .minecraft_state == "up_to_date" and .update_available and (.runtime_update_required | not)' <<< "${newer}" >/dev/null
        different="$(SPIGOT_TARGET=yes bash "${fixture_dir}/status" --instance jv-aaaaaa pinned "${TARGET}")"
        jq -e '.stack_state == "unavailable" and (.update_available | not)' <<< "${different}" >/dev/null

        # A reloaded record supplies the saved preference. Review binds the
        # selection and the difference between metadata and component work.
        for saved in '' recommended latest pinned; do
            jq -c --arg saved "${saved}" --arg digest "sha256:$(printf '%064d' 1)" '
                .runtime.image_digest=$digest | if $saved == "" then . else .preferred_version_policy=$saved end
            ' "${fixture_dir}/java-config" > "${config}"
            refreshed="$(REMOTE_DIGEST_NUMBER=2 bash "${fixture_dir}/status" --instance jv-aaaaaa)"
            jq -e --arg saved "${saved:-pinned}" '.policy == $saved and .stack_state == "up_to_date"' <<< "${refreshed}" >/dev/null
            for proposed in recommended latest pinned; do
                [[ ${saved} != "${proposed}" ]] || continue
                review="$(REMOTE_DIGEST_NUMBER=2 bash "${fixture_dir}/status" --instance jv-aaaaaa "${proposed}" "${OLDER}")"
                jq -e --arg policy "${proposed}" --arg installed "${OLDER}" --arg digest "sha256:$(printf '%064d' 1)" '
                    .policy == $policy and .selected_candidate == $installed and .managed_image_digest == $digest and
                    .image_state == "up_to_date" and .update_available and (.runtime_update_required | not)
                ' <<< "${review}" >/dev/null
                [[ $(jq -r .plan_fingerprint <<< "${review}") != "$(jq -r .plan_fingerprint <<< "${refreshed}")" || -z ${saved} ]]
            done
        done
        set_fixture_runtime spigot "${OLDER}"
        for proposed in recommended latest pinned; do
            review="$(GEYSER_COMPONENT_STATE=updates_available bash "${fixture_dir}/status" --instance jv-aaaaaa "${proposed}" "${OLDER}")"
            jq -e --arg policy "${proposed}" --arg installed "${OLDER}" '
                .policy == $policy and .selected_candidate == $installed and .crossplay_compatible and
                .geyser_state == "updates_available" and .floodgate_state == "up_to_date" and .runtime_update_required and .update_available
            ' <<< "${review}" >/dev/null
        done
    fi
done

# Quilt can report the loader's startup banner even if the generic Java
# version line was never retained. Running evidence belongs to the current start.
printf '[17:20:43] [main/INFO]: (Quilt Loader) Loading Minecraft %s with Quilt Loader 0.29.0\n' "${TARGET}" > "${log}"
status="$(bash "${fixture_dir}/status" --instance jv-aaaaaa)"
jq -e --arg game "${TARGET}" '.installed == $game' <<< "${status}" >/dev/null
quilt_banner="[main/INFO] Loading Minecraft ${OLDER} with Quilt Loader 0.29.0"
status="$(SERVICE_STATUS=0 LOADER_SESSION_FIXTURE=yes CONTAINER_BANNER="${quilt_banner}" bash "${fixture_dir}/status" --instance jv-aaaaaa)"
jq -e --arg game "${OLDER}" '.installed == $game' <<< "${status}" >/dev/null
rm "${log}"
status="$(JOURNAL_BANNER="${quilt_banner}" bash "${fixture_dir}/status" --instance jv-aaaaaa)"
jq -e --arg game "${OLDER}" '.installed == $game' <<< "${status}" >/dev/null
: > "${RUNTIME_CALLS}"
# Both the loader and generic banner probes reject the non-JSON inspect reply.
status="$(RETAINED_CONTAINER=yes MALFORMED_CONTAINER_INSPECT=yes JOURNAL_BANNER="${quilt_banner}" \
    bash "${fixture_dir}/status" --instance jv-aaaaaa 2>"${fixture_dir}/malformed-inspect.err")"
grep -q 'jq: parse error:' "${fixture_dir}/malformed-inspect.err"
jq -e '.installed == "" and .minecraft_state == "unavailable"' <<< "${status}" >/dev/null
if grep -q '^journalctl ' "${RUNTIME_CALLS}"; then
    echo 'Malformed container inspection allowed journal fallback' >&2
    exit 1
fi
status="$(bash "${fixture_dir}/status" --instance jv-aaaaaa)"
jq -e '.installed == "" and .minecraft_state == "unavailable"' <<< "${status}" >/dev/null

for software in fabric quilt forge neoforge; do
    case "${software}" in
        fabric) loader="${FABRIC_LOADER}"; banner="Loading Minecraft ${OLDER} with Fabric Loader ${FABRIC_LOADER}" ;;
        quilt) loader=0.29.0; banner="${quilt_banner}" ;;
        forge) loader=61.1.0; banner="Forge mod loading, version 61.1.0, for MC ${OLDER} with MCP" ;;
        neoforge) loader="${OLDER}.12"; banner="NeoForge mod loading, version ${OLDER}.12, for MC ${OLDER}" ;;
    esac
    set_fixture_runtime "${software}" "${OLDER}" "${loader}"
    jq -c '.runtime.bedrock_enabled=false' "${config}" > "${fixture_dir}/java-config"
    cat "${fixture_dir}/java-config" > "${config}"
    printf '[17:25:43] [Server thread/INFO]: Autosaved\n' > "${log}"
    status="$(SERVICE_STATUS=0 LOADER_SESSION_FIXTURE=yes CONTAINER_BANNER="${banner}" bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e --arg game "${OLDER}" '.installed == $game' <<< "${status}" >/dev/null
    printf 'Starting minecraft server version %s\n' "${OLDER}" > "${log}"
    status="$(SERVICE_STATUS=0 LOADER_SESSION_FIXTURE=yes STALE_JOURNAL_BANNER="${banner}" bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e '.installed == "" and .minecraft_state == "unavailable"' <<< "${status}" >/dev/null
done

set_fixture_runtime spigot 26.3
status="$(OLDER=26.3 SERVICE_STATUS=0 bash "${fixture_dir}/status" --instance jv-aaaaaa)"
jq -e '.installed == "26.3" and .server_type == "spigot"' <<< "${status}" >/dev/null

for software in fabric neoforge; do
    case "${software}" in
        fabric) loader="${FABRIC_LOADER}"; older_loader="${FABRIC_LOADER}" ;;
        neoforge) loader="${TARGET}.12"; older_loader="${OLDER}.12" ;;
    esac
    for proof in native translated incompatible unavailable; do
        : > "${CROSSPLAY_CALLS}"
        preview="$(RESOLVER_PROOF="${proof}" bash "${fixture_dir}/status" --server-type "${software}" pinned "${TARGET}" yes)"
        jq -e --arg proof "${proof}" --arg target "${TARGET}" --arg loader "${loader}" '
            .selected_candidate == $target and .loader_version == $loader and .server_supported and
            .managed_crossplay_available and .crossplay_enabled and
            (if $proof == "incompatible" then (.crossplay_compatible | not) and (.reason | contains("unavailable"))
             elif $proof == "unavailable" then (.crossplay_compatible | not) and (.reason | contains("could not be confirmed"))
             else .crossplay_compatible end)' <<< "${preview}" >/dev/null
        [[ $(cat "${CROSSPLAY_CALLS}") == "${software} ${TARGET} ${loader}" ]]
    done
    mkdir -p "${DATA_PATH}/mods" "${fixture_dir}/${software}-artifacts"
    "${fixture_dir}/fixture-mods" "${software}" "${TARGET}" "${loader}" "${fixture_dir}/${software}-artifacts"
    case "${software}" in
        fabric) geyser_file=Geyser-Fabric.jar; floodgate_file=floodgate-fabric.jar
            cp "${fixture_dir}/${software}-artifacts/fabric-api.jar" "${DATA_PATH}/mods/fabric-api.jar" ;;
        neoforge) geyser_file=Geyser-NeoForge.jar; floodgate_file=floodgate-neoforge.jar ;;
    esac
    cp "${fixture_dir}/${software}-artifacts/geyser.jar" "${DATA_PATH}/mods/${geyser_file}"
    cp "${fixture_dir}/${software}-artifacts/floodgate.jar" "${DATA_PATH}/mods/${floodgate_file}"
    for proof in yes no; do
        set_fixture_runtime "${software}" "${TARGET}" "${loader}"
        : > "${CROSSPLAY_CALLS}"
        status="$(MOD_PROOF="${proof}" bash "${fixture_dir}/status" --instance jv-aaaaaa)"
        jq -e --arg proof "${proof}" '.crossplay_enabled and .crossplay_compatible == ($proof == "yes") and
            .minecraft_state == "up_to_date" and .floodgate_state == "up_to_date" and
            .geyser_state == (if $proof == "yes" then "up_to_date" else "unavailable" end) and
            .stack_state == (if $proof == "yes" then "up_to_date" else "unavailable" end)' <<< "${status}" >/dev/null
        [[ $(cat "${CROSSPLAY_CALLS}") == "${software} ${TARGET} ${loader}" ]]

        : > "${CROSSPLAY_CALLS}"
        set_fixture_runtime paper "${TARGET}"
        status="$(MOD_PROOF="${proof}" bash "${fixture_dir}/status" --instance jv-aaaaaa --switch-preview yes --server-type "${software}" pinned "${TARGET}")"
        if [[ ${proof} == yes ]]; then
            jq -e --arg software "${software}" --arg loader "${loader}" '
                .loader_version == $loader and .crossplay_enabled and .crossplay_compatible and
                (.plan_fingerprint | test("^sha256:[a-f0-9]{64}$")) and
                (.managed_artifacts |
                    keys == (if $software == "fabric" then ["fabric-api","floodgate","geyser"] else ["floodgate","geyser"] end) and
                    all(.[]; .sha256 | test("^[a-f0-9]{64}$")))' <<< "${status}" >/dev/null
        else
            jq -e '. == {switch_verification:"target_crossplay_unverified"}' <<< "${status}" >/dev/null
        fi
        [[ $(cat "${CROSSPLAY_CALLS}") == "${software} ${TARGET} ${loader}" ]]
    done
    set_fixture_runtime "${software}" "${TARGET}" "${loader}"
    status="$(MOD_FAILURE=floodgate bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e '.geyser_state == "up_to_date" and .floodgate_state == "unavailable" and
        .minecraft_state == "up_to_date" and .stack_state == "unavailable" and (.update_available | not)' <<< "${status}" >/dev/null
    printf 'outdated fixture' > "${DATA_PATH}/mods/${floodgate_file}"
    status="$(bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e '.geyser_state == "up_to_date" and .floodgate_state == "updates_available" and
        .stack_state == "updates_available" and .update_available and .runtime_update_required' <<< "${status}" >/dev/null
    : > "${CROSSPLAY_CALLS}"
    set_fixture_runtime "${software}" "${OLDER}" "${older_loader}"
    status="$(bash "${fixture_dir}/status" --instance jv-aaaaaa)"
    jq -e --arg target "${TARGET}" '(.crossplay_compatible | not) and .crossplay_supported_version == $target' <<< "${status}" >/dev/null
    [[ $(cat "${CROSSPLAY_CALLS}") == "$(printf '%s %s %s\n' "${software}" "${OLDER}" "${older_loader}" "${software}" "${TARGET}" "${loader}")" ]]
done

if [[ -s ${fixture_dir}/unexpected-requests ]]; then
    cat "${fixture_dir}/unexpected-requests" >&2
    exit 1
fi

# Native Bedrock startup evidence is scoped to the selected container or its
# retained journal. No Java startup log, publisher or managed component is used.
export BEDROCK_TIMESTAMP_FIXTURE=yes
set_fixture_runtime bedrock 1.26.48.1
jq -c '.runtime.bedrock_enabled=false' "${config}" > "${fixture_dir}/bedrock-config"
cat "${fixture_dir}/bedrock-config" > "${config}"
check_bedrock_status() {
    local service="$1" banner="$2" installed="$3" official="$4" container_banner="${5:-}" result
    : > "${fixture_dir}/bedrock-requests"
    : > "${CROSSPLAY_CALLS}"
    : > "${RUNTIME_CALLS}"
    result="$(SERVICE_STATUS="${service}" JOURNAL_BANNER="${banner}" CONTAINER_BANNER="${container_banner}" OFFICIAL_BEDROCK_RELEASE="${official}" BEDROCK_STATUS_FIXTURE=yes \
        bash "${fixture_dir}/status" --instance jv-aaaaaa latest '')"
    jq -e --arg installed "${installed}" --arg release "${official}" '
        .server_type == "bedrock" and .server_software == "Bedrock" and
        .configured_version == "1.26.48.1" and .policy == "latest" and .installed == $installed and
        .available == $release and .recommended == $release and .selected_candidate == $release and
        (if $release == "" then .bedrock_release == null
         else .bedrock_release.url == ("https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-" + $release + ".zip")
         end) and
        .geyser_state == "not_applicable" and .floodgate_state == "not_applicable" and .viaversion_state == "not_applicable"' <<< "${result}" >/dev/null
    [[ $(head -n 1 "${fixture_dir}/bedrock-requests") == https://net.web.minecraft-services.net/api/v1.0/download/links ]]
    [[ ! -s ${CROSSPLAY_CALLS} ]]
    ! grep -q '^systemctl start' "${RUNTIME_CALLS}"
    if [[ ${service} == 0 || ${RETAINED_CONTAINER:-no} == yes ]]; then
        grep -Fq "CONTAINER_ID_FULL=$(printf '%064d' 7)" "${RUNTIME_CALLS}"
        grep -Fq -- '--since 2026-12-06 04:53:33.182032 UTC' "${RUNTIME_CALLS}"
    else
        grep -Fq "CONTAINER_ID_FULL=$(printf '%064d' 8)" "${RUNTIME_CALLS}"
    fi
}
check_bedrock_status 0 '[2026-09-16 17:20:43:532 INFO] Version: 1.26.50.01' 1.26.50.01 1.26.50.1
check_bedrock_status 1 '[2026-09-16 17:20:43:532 INFO] Version: 1.26.50' 1.26.50 1.26.50
check_bedrock_status 1 '[2026-09-16 17:20:43:532 INFO] Version: 1.26.50' 1.26.50 1.26.51.1
check_bedrock_status 1 '[2026-09-16 17:20:43:532 INFO] Version: 1.26.50.1.extra' '' 1.26.51.1
check_bedrock_status 0 '' '' 1.26.51.1
check_bedrock_status 1 '[2026-09-16 17:20:43:532 INFO] Version: 1.26.50' 1.26.50 ''
check_bedrock_status 0 '' 1.26.50 1.26.50 '[2026-09-16 17:20:43:532 INFO] Version: 1.26.50'
RETAINED_CONTAINER=yes check_bedrock_status 1 '' 1.26.50 1.26.50 '[2026-09-16 17:20:43:532 INFO] Version: 1.26.50'
live_bedrock_banner='[2026-12-05 23:53:33:634 INFO] Version: 1.26.66.1'
live_bedrock_logs="${live_bedrock_banner}"$'\n[2026-12-05 23:53:35:432 INFO] Server started.'
check_bedrock_status 0 '' 1.26.66.1 1.26.66.1 "${live_bedrock_logs}"
running_version="$(SERVICE_STATUS=0 CONTAINER_BANNER="${live_bedrock_logs}" \
    bash "${fixture_dir}/status" --instance jv-aaaaaa --bedrock-running-version)"
[[ ${running_version} == 1.26.66.1 ]]
stale_bedrock_banner='[2026-12-05 23:53:33:100 INFO] Version: 1.26.65.1'
STALE_JOURNAL_BANNER="${stale_bedrock_banner}" check_bedrock_status 0 '' '' 1.26.66.1
if SERVICE_STATUS=0 STALE_JOURNAL_BANNER="${stale_bedrock_banner}" \
    bash "${fixture_dir}/status" --instance jv-aaaaaa --bedrock-running-version; then
    echo 'Bedrock running-version verification accepted a stale startup banner' >&2
    exit 1
fi
for change in replaced restarted stopped; do
    if SERVICE_STATUS=0 CONTAINER_CHANGE="${change}" JOURNAL_BANNER="${live_bedrock_banner}" \
        bash "${fixture_dir}/status" --instance jv-aaaaaa --bedrock-running-version; then
        echo "Bedrock running-version verification accepted a container that ${change}" >&2
        exit 1
    fi
    rm -f "${fixture_dir}/container-changed"
done
if SERVICE_STATUS=1 RETAINED_CONTAINER=yes JOURNAL_BANNER='[2026-09-16 17:20:43:532 INFO] Version: 1.26.51.01' \
    bash "${fixture_dir}/status" --instance jv-aaaaaa --bedrock-running-version; then
    echo 'Bedrock running-version verification accepted a stopped container' >&2
    exit 1
fi
unset BEDROCK_TIMESTAMP_FIXTURE

set_fixture_runtime paper "${OLDER}"
jq -c '.runtime.bedrock_enabled=false | .preferred_version_policy="recommended"' "${config}" > "${fixture_dir}/preference-config"
cat "${fixture_dir}/preference-config" > "${config}"
status="$(PAPER_AVAILABLE="${OLDER}" bash "${fixture_dir}/status" --instance jv-aaaaaa pinned "${OLDER}")"
jq -e '.installed == .selected_candidate and .policy == "pinned" and .update_available and
    (.runtime_update_required | not) and (.plan_fingerprint | startswith("sha256:"))' <<< "${status}" >/dev/null
