#!/usr/bin/bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
source "${repo_root}/tests/helpers/webui-i18n.sh"
fixture_dir="$(mktemp -d)"
trap 'rm -rf "${fixture_dir}"' EXIT

cat > "${fixture_dir}/common.sh" <<'EOF'
JV_PAPER_USER_AGENT=JustVoxel-fixture
require_root() { :; }
require_config() { :; }
curl() { return 1; }
resolve_latest_stable_paper_version() { printf '%s' "${STABLE_VERSION}"; }
resolve_latest_available_paper_version() { printf '%s' "${NEWEST_VERSION}"; }
resolve_geyser_supported_java_version() { printf '%s' "${GEYSER_VERSION-${STABLE_VERSION}}"; }
paper_version_has_stable_build() { [[ $1 == "${STABLE_VERSION}" ]]; }
paper_version_build_channel() {
    case "$1" in
        "${STABLE_VERSION}") printf STABLE ;;
        "${NEWEST_VERSION}") printf ALPHA ;;
        *) return 1 ;;
    esac
}
bedrock_crossplay_supports_version() { [[ $1 == "$2" ]]; }
systemctl() { echo runtime-check >> "${DATA_PATH}.checks"; return 1; }
minecraft_image_ref() { echo runtime-check >> "${DATA_PATH}.checks"; printf 'docker.io/itzg/minecraft-server:stable'; }
jv_remote_platform_digest() { return 1; }
podman() { echo runtime-check >> "${DATA_PATH}.checks"; return 1; }
jv_crossplay_metadata() { echo runtime-check >> "${DATA_PATH}.checks"; return 1; }
jv_crossplay_artifact_state() { printf unavailable; }
EOF
# Use the shared compatibility resolver with fixture publisher responses.
sed -n '/^jv_crossplay_viaversion_supports() {/,/^paper_version_has_stable_build() {/p' "${repo_root}/mjust/libexec/common.sh" | sed '$d' >> "${fixture_dir}/common.sh"
sed -n '/^java_exact_publisher_response() {/,/^paper_version_build_channel() {/p' "${repo_root}/mjust/libexec/common.sh" | sed '$d' > "${fixture_dir}/publisher-helpers.sh"
cat "${fixture_dir}/publisher-helpers.sh" >> "${fixture_dir}/common.sh"
sed -n '/^validate_server_type() {/,/^render_runtime_files() {/p' "${repo_root}/mjust/libexec/common.sh" | sed '$d' >> "${fixture_dir}/common.sh"
cat > "${fixture_dir}/resolver" <<'STUB'
#!/usr/bin/bash
set -eu
[[ $# == 4 && ( $1 == resolve || $1 == preview ) && ( $2 == fabric || $2 == neoforge ) && -n $3 && -n $4 ]]
printf '%s %s %s\n' "$2" "$3" "$4" >> "${DATA_PATH}.${RESOLVER_LOG:-mod-checks}"
[[ $3 != "${NEWER:-}" ]] || exit 8
case "${CROSSPLAY_VERIFIED:-no}" in
    yes) echo native ;;
    malformed) echo proxy-candidate ;;
    translated) printf '%064d\n' 1 ;;
    no) exit 8 ;;
    *) exit 1 ;;
esac
STUB
chmod +x "${fixture_dir}/resolver"
sed -e "s|/usr/libexec/justvoxel/mjust/managed-crossplay-proxy.py|${fixture_dir}/resolver|g" \
    -e "s|^source /usr/libexec/justvoxel/mjust/common.sh$|source ${fixture_dir}/common.sh|" \
    -e '\|^source /usr/libexec/justvoxel/mjust/managed-crossplay.sh$|d' \
    -e '\|^source /usr/libexec/justvoxel/mjust/update-policy.sh$|d' \
    -e "s|/run/justvoxel-setup-versions|${fixture_dir}/setup-versions|g" \
    "${repo_root}/mjust/libexec/admin-version-status-json" > "${fixture_dir}/status"
export STABLE_VERSION=26.2 NEWEST_VERSION=26.3 DATA_PATH="${fixture_dir}/data"
export MINECRAFT_VERSION_MODE=recommended MINECRAFT_VERSION="${STABLE_VERSION}" MINECRAFT_IMAGE_TAG=stable

recommended="$(bash "${fixture_dir}/status" recommended '' no)"
jq -e --arg stable "${STABLE_VERSION}" --arg newest "${NEWEST_VERSION}" \
    '.selected_candidate == $stable and .available == $newest and .available_channel == "ALPHA"' <<< "${recommended}" >/dev/null

bedrock="$(bash "${fixture_dir}/status" recommended '' yes)"
jq -e --arg stable "${STABLE_VERSION}" '.selected_candidate == $stable and .crossplay_compatible == true' <<< "${bedrock}" >/dev/null

latest="$(bash "${fixture_dir}/status" latest '' no)"
jq -e --arg newest "${NEWEST_VERSION}" '.selected_candidate == $newest and .candidate_channel == "ALPHA"' <<< "${latest}" >/dev/null

latest_bedrock="$(bash "${fixture_dir}/status" latest '' yes)"
jq -e --arg newest "${NEWEST_VERSION}" --arg stable "${STABLE_VERSION}" \
    '.selected_candidate == $newest and .geyser_supported_version == $stable and .crossplay_enabled == true and .crossplay_compatible == false' <<< "${latest_bedrock}" >/dev/null

specific_bedrock="$(bash "${fixture_dir}/status" pinned "${NEWEST_VERSION}" yes)"
jq -e --arg newest "${NEWEST_VERSION}" --arg stable "${STABLE_VERSION}" \
    '.selected_candidate == $newest and .geyser_supported_version == $stable and .crossplay_enabled == true and .crossplay_compatible == false' <<< "${specific_bedrock}" >/dev/null

stable="$(bash "${fixture_dir}/status" pinned "${STABLE_VERSION}" no)"
jq -e --arg stable "${STABLE_VERSION}" '.selected_candidate == $stable and .paper_supported == true' <<< "${stable}" >/dev/null

alpha="$(bash "${fixture_dir}/status" pinned "${NEWEST_VERSION}" no)"
jq -e --arg newest "${NEWEST_VERSION}" '.selected_candidate == $newest and .candidate_channel == "ALPHA" and .paper_supported == true' <<< "${alpha}" >/dev/null

missing="$(bash "${fixture_dir}/status" pinned 9.9 no)"
jq -e '.selected_candidate == "" and .paper_supported == false' <<< "${missing}" >/dev/null

# Setup compatibility never depends on a local appliance runtime or JARs.
[[ ! -e ${DATA_PATH} && ! -e ${DATA_PATH}.checks ]]
for preview in "${recommended}" "${bedrock}" "${latest}" "${latest_bedrock}" "${specific_bedrock}"; do
    jq -e '.stack_state == "not_applicable" and .image_state == "not_applicable" and .installed == "" and .plan_fingerprint == "" and (.update_available | not) and (.reason | contains("Server update information could not be verified") | not)' <<< "${preview}" >/dev/null
done
jq -e '.recommended == "26.2" and .crossplay_compatible and .paper_supported' <<< "${bedrock}" >/dev/null
jq -e --arg stable "${STABLE_VERSION}" '.crossplay_supported_version == $stable' <<< "${specific_bedrock}" >/dev/null

# Exercise the shared Paper metadata resolver with stable, pre-release, and
# unusable build records. A build without a server download is not installable.
source "${repo_root}/mjust/libexec/common.sh"
curl() {
    case "${*: -1}" in
        */versions/26.2/builds) printf '[{"channel":"ALPHA","downloads":{"server:default":{"url":"https://example.invalid/alpha.jar"}}},{"channel":"STABLE","downloads":{"server:default":{"url":"https://example.invalid/stable.jar"}}},{"channel":"BETA","downloads":{"server:default":{"url":"https://example.invalid/beta.jar"}}}]' ;;
        */versions/26.3/builds) printf '[{"channel":"ALPHA","downloads":{}},{"channel":"ALPHA","downloads":{"server:default":{"url":"https://example.invalid/alpha.jar"}}},{"channel":"BETA","downloads":{"server:default":{"url":"https://example.invalid/beta.jar"}}}]' ;;
        */versions/26.3-rc-3/builds) printf '[{"channel":"ALPHA","downloads":{"server:default":{"url":"https://example.invalid/rc.jar"}}}]' ;;
        */versions/26.1/builds) printf '[{"channel":"RECOMMENDED","downloads":{"server:default":{"url":"https://example.invalid/recommended.jar"}}}]' ;;
        */versions/9.9/builds) printf '[{"channel":"ALPHA","downloads":{}}]' ;;
        */projects/paper) printf '{"versions":{"26":["26.3","26.3-rc-3","26.2"]}}' ;;
        *) return 1 ;;
    esac
}
[[ $(resolve_latest_stable_paper_version) == "${STABLE_VERSION}" ]]
[[ $(resolve_latest_available_paper_version) == "${NEWEST_VERSION}" ]]
[[ $(paper_version_build_channel "${NEWEST_VERSION}") == ALPHA ]]
[[ $(paper_version_build_channel "${STABLE_VERSION}") == STABLE ]]
if paper_version_has_stable_build 26.1; then exit 1; fi
if paper_version_build_channel 9.9 >/dev/null; then exit 1; fi

grep -Fq 'resolve_latest_server_version' "${repo_root}/mjust/libexec/admin-setup-plan-json"
grep -Fq 'server_version_available "${version}"' "${repo_root}/mjust/libexec/admin-setup-plan-json"
grep -Fq 'AdminSetupVersionPreview' "${repo_root}/webui/internal/server/setup_wizard.go"
grep -Fq 'form?.dataset.versionPreviewUrl || "/setup/version-preview"' "${repo_root}/webui/internal/server/static/settings.js"
grep -Fq 'new URLSearchParams({ policy, version, bedrock_enabled:' "${repo_root}/webui/internal/server/static/settings.js"
grep -Fq 'data-version-preview-url="{{$wizard.BasePath}}/version-preview"' "${repo_root}/webui/internal/server/templates/setup_wizard.html"
grep -Fq '"GET /setup/version-preview", a.setupWizardVersionPreview' "${repo_root}/webui/internal/server/setup_wizard.go"
grep -Eq '"GET /version-preview":[[:space:]]+a.setupWizardVersionPreview' "${repo_root}/webui/internal/server/add_server_wizard.go"
grep -Fq 'bedrock, draft.Minecraft.ServerType)' "${repo_root}/webui/internal/server/setup_wizard.go"
grep -Fq 'status.selected_candidate' "${repo_root}/webui/internal/server/static/settings.js"
grep -Fq 'next.disabled = !status.selected_candidate || (crossplayEnabled && !status.crossplay_compatible)' "${repo_root}/webui/internal/server/static/settings.js"
catalog_text_used "${repo_root}/webui/internal/server/templates/setup_review.html" 'Minecraft version' '<dt>{{t "' '"}}</dt><dd>{{.Plan.Normalized.Minecraft.Version}}</dd>'
catalog_text_used "${repo_root}/webui/internal/server/templates/setup_review.html" 'Version policy' '<dt>{{t "' '"}}</dt><dd>{{ts .VersionPolicyLabel}}</dd>'
if grep -Fq 'Version: LATEST' "${repo_root}/webui/internal/server/templates/setup_review.html"; then exit 1; fi

# Exercise the planner separately from the browser preview. The selected policy
# and Bedrock choice must survive a compatible plan; mismatches must be errors.
cat > "${fixture_dir}/planner-common.sh" <<'EOF'
JV_PAPER_USER_AGENT=JustVoxel-fixture
require_root() { :; }
curl() { return 1; }
resolve_minecraft_ids() { printf '1000 1000 fixture\n'; }
validate_nonroot_id() { [[ $1 -ge 1000 ]]; }
validate_simple_text() { [[ $1 != *$'\n'* ]]; }
validate_positive_int() { [[ $1 =~ ^[1-9][0-9]*$ ]]; }
validate_game_mode() { [[ $1 == survival ]]; }
validate_memory() { [[ $1 =~ ^[1-9][0-9]*G$ ]]; }
memory_to_mib() { printf '%s' "$((${1%G} * 1024))"; }
validate_port() { [[ $1 -ge 1 && $1 -le 65535 ]]; }
validate_minecraft_image_tag() { :; }
resolve_geyser_supported_java_version() { printf '%s' "${GEYSER_VERSION:-26.2}"; }
resolve_latest_stable_paper_version() { printf '26.2'; }
resolve_latest_available_paper_version() { printf '%s' "${PLANNER_LATEST_VERSION:-26.3}"; }
paper_version_has_stable_build() { [[ $1 == 26.2 ]]; }
paper_version_build_channel() { [[ $1 == 26.2 || $1 == 26.3 ]] && printf STABLE; }
bedrock_crossplay_supports_version() { [[ $1 == "$2" ]]; }
normalize_daily_backup_time() { printf '%s' "$1"; }
daily_backup_schedule_from_time() { printf '*-*-* %s:00' "$1"; }
EOF
sed -n '/^jv_crossplay_viaversion_supports() {/,/^paper_version_has_stable_build() {/p' "${repo_root}/mjust/libexec/common.sh" | sed '$d' >> "${fixture_dir}/planner-common.sh"
# Keep the exact release helpers wired to the fixture curl responses below.
cat "${fixture_dir}/publisher-helpers.sh" >> "${fixture_dir}/planner-common.sh"
sed -n '/^validate_server_type() {/,/^render_runtime_files() {/p' "${repo_root}/mjust/libexec/common.sh" | sed '$d' >> "${fixture_dir}/planner-common.sh"
touch "${fixture_dir}/planner-storage.sh"
cat > "${fixture_dir}/planner-crossplay.sh" <<'STUB'
export RESOLVER_LOG=planner-crossplay-checks
STUB
sed -e "s|/usr/libexec/justvoxel/mjust/managed-crossplay-proxy.py|${fixture_dir}/resolver|g" \
    -e "s|^source /usr/libexec/justvoxel/mjust/common.sh$|source ${fixture_dir}/planner-common.sh|" \
    -e "s|^source /usr/libexec/justvoxel/mjust/storage-common-base.sh$|source ${fixture_dir}/planner-storage.sh|" \
    -e "s|source /usr/libexec/justvoxel/mjust/managed-crossplay.sh|source ${fixture_dir}/planner-crossplay.sh|" \
    -e '/^request="$(cat)"$/i system_memory_mib() { printf 8192; }\nport_in_use() { return 1; }' \
    "${repo_root}/mjust/libexec/admin-setup-plan-json" > "${fixture_dir}/planner"
planner_request='{"server":{"motd":"Family","max_players":10,"bedrock_enabled":true,"timezone":"America/Toronto"},"minecraft":{"java_memory":"2G","container_memory":"3G","java_port":49165,"bedrock_port":49166,"image_tag":"stable","version_policy":"recommended","version":"","game_mode":"survival"},"storage":{"type":"system","path":"/var/lib/justvoxel/minecraft","device":"","mount_point":""},"backups":{"automatic":true,"daily_time":"04:30","keep":7,"type":"system","path":"/var/lib/justvoxel/backups","device":"","mount_point":"","source":"","username":"","domain":""}}'
recommended_plan="$(env JV_CONFIG="${fixture_dir}/absent-config" JV_QUADLET="${fixture_dir}/absent-quadlet" bash "${fixture_dir}/planner" <<< "${planner_request}")"
jq -e '.ok == true and .normalized.server.bedrock_enabled == true and .normalized.minecraft.version_policy == "recommended" and .normalized.minecraft.version == "26.2"' <<< "${recommended_plan}" >/dev/null
compatible_latest_request="$(jq -c '.minecraft.version_policy="latest"' <<< "${planner_request}")"
compatible_latest_plan="$(env JV_CONFIG="${fixture_dir}/absent-config" JV_QUADLET="${fixture_dir}/absent-quadlet" PLANNER_LATEST_VERSION=26.2 bash "${fixture_dir}/planner" <<< "${compatible_latest_request}")"
jq -e '.ok == true and .normalized.server.bedrock_enabled == true and .normalized.minecraft.version_policy == "latest" and .normalized.minecraft.version == "26.2" and ([.warnings[].code] | index("bedrock_moving_version") == null)' <<< "${compatible_latest_plan}" >/dev/null
for policy in latest pinned; do
    incompatible_request="$(jq -c --arg policy "${policy}" '.minecraft.version_policy=$policy | .minecraft.version="26.3"' <<< "${planner_request}")"
    incompatible_plan="$(env JV_CONFIG="${fixture_dir}/absent-config" JV_QUADLET="${fixture_dir}/absent-quadlet" bash "${fixture_dir}/planner" <<< "${incompatible_request}")"
    jq -e '.ok == false and .code == "bedrock_version_unsupported" and (.error | contains("compatibility could not be confirmed"))' <<< "${incompatible_plan}" >/dev/null
done

cat >> "${fixture_dir}/planner-common.sh" <<'STUB'
curl() {
    case "${*: -1}" in
        */v2/purpur) printf '{"metadata":{"current":"26.2"},"versions":["26.2","26.3"]}' ;;
        */version_manifest_v2.json) printf '{"latest":{"release":"26.2"},"versions":[{"id":"26.2","type":"release"}]}' ;;
        *) return 1 ;;
    esac
}
STUB
for software in paper purpur vanilla; do
    for bedrock in true false; do
        request="$(jq -c --arg software "${software}" --argjson bedrock "${bedrock}" '.minecraft.server_type=$software | .server.bedrock_enabled=$bedrock' <<< "${planner_request}")"
        result="$(env JV_CONFIG="${fixture_dir}/absent-config" JV_QUADLET="${fixture_dir}/absent-quadlet" bash "${fixture_dir}/planner" <<< "${request}")"
        if [[ ${software} == vanilla && ${bedrock} == true ]]; then jq -e '.ok == false and .code == "invalid_minecraft"' <<< "${result}" >/dev/null
        else jq -e --arg software "${software}" '.ok and .normalized.minecraft.server_type == $software' <<< "${result}" >/dev/null
        fi
    done
done
for software in fabric neoforge; do
    request="$(jq -c --arg software "${software}" '.minecraft.server_type=$software' <<< "${planner_request}")"
    result="$(env JV_CONFIG="${fixture_dir}/absent-config" JV_QUADLET="${fixture_dir}/absent-quadlet" bash "${fixture_dir}/planner" <<< "${request}")"
    jq -e '.ok == false and .code == "invalid_minecraft"' <<< "${result}" >/dev/null
done
for invalid in false null '""' '"PAPER"'; do
    request="$(jq -c --argjson invalid "${invalid}" '.minecraft.server_type=$invalid' <<< "${planner_request}")"
    result="$(env JV_CONFIG="${fixture_dir}/absent-config" JV_QUADLET="${fixture_dir}/absent-quadlet" bash "${fixture_dir}/planner" <<< "${request}")"
    jq -e '.ok == false and .code == "schema_error"' <<< "${result}" >/dev/null
done

# The WebUI sends a pinned resolved game, loader, and image. Keep the real
# selection validators and exact publisher metadata checks; stub only responses.
cat >> "${fixture_dir}/planner-common.sh" <<'STUB'
curl() {
    case "${*: -1}" in
        */version_manifest_v2.json) printf '{"versions":[{"id":"26.3","type":"release"}]}' ;;
        https://meta.fabricmc.net/v2/versions/loader/26.3/0.19.5/server/json)
            printf '{"inheritsFrom":"26.3","mainClass":"net.fabricmc.loader.impl.launch.knot.KnotServer","libraries":[{"name":"net.fabricmc:fabric-loader:0.19.5"}]}' ;;
        https://maven.neoforged.net/releases/net/neoforged/neoforge/26.3.0.99/neoforge-26.3.0.99-installer.jar.sha1)
            printf '%040d' 1 ;;
        *) echo 'Unexpected planner metadata request' >&2; return 1 ;;
    esac
}
STUB
for software in fabric neoforge; do
    case "${software}" in fabric) loader=0.19.5 ;; neoforge) loader=26.3.0.99 ;; esac
    resolved_request="$(jq -c --arg software "${software}" --arg loader "${loader}" '.minecraft += {server_type:$software,version_policy:"pinned",version:"26.3",loader_version:$loader,image_tag:"java25"}' <<< "${planner_request}")"
    for proof in yes translated no malformed offline; do
        rm -f "${DATA_PATH}.planner-crossplay-checks"
        result="$(env JV_CONFIG="${fixture_dir}/absent-config" JV_QUADLET="${fixture_dir}/absent-quadlet" GEYSER_VERSION=26.3 CROSSPLAY_VERIFIED="${proof}" bash "${fixture_dir}/planner" <<< "${resolved_request}")"
        if [[ ${proof} == yes || ${proof} == translated ]]; then
            jq -e --arg software "${software}" --arg loader "${loader}" '.ok and .normalized.server.bedrock_enabled and .normalized.minecraft.server_type == $software and .normalized.minecraft.version_policy == "pinned" and .normalized.minecraft.version == "26.3" and .normalized.minecraft.loader_version == $loader and .normalized.minecraft.image_tag == "java25"' <<< "${result}" >/dev/null
        elif [[ ${proof} == no ]]; then
            jq -e '.ok == false and .code == "bedrock_version_unsupported"' <<< "${result}" >/dev/null
        else
            jq -e '.ok == false and .code == "upstream_unavailable"' <<< "${result}" >/dev/null
        fi
        [[ $(cat "${DATA_PATH}.planner-crossplay-checks") == "${software} 26.3 ${loader}" ]]
    done
    rm "${DATA_PATH}.planner-crossplay-checks"
    java_request="$(jq -c '.server.bedrock_enabled=false' <<< "${resolved_request}")"
    result="$(env JV_CONFIG="${fixture_dir}/absent-config" JV_QUADLET="${fixture_dir}/absent-quadlet" GEYSER_VERSION=26.3 CROSSPLAY_VERIFIED=no bash "${fixture_dir}/planner" <<< "${java_request}")"
    jq -e --arg software "${software}" --arg loader "${loader}" '.ok and (.normalized.server.bedrock_enabled | not) and .normalized.minecraft.server_type == $software and .normalized.minecraft.version_policy == "pinned" and .normalized.minecraft.version == "26.3" and .normalized.minecraft.loader_version == $loader and .normalized.minecraft.image_tag == "java25"' <<< "${result}" >/dev/null
    [[ ! -e ${DATA_PATH}.planner-crossplay-checks ]]
done

# Keep the publisher resolver tests in test-setup-runtime-resolution.sh and
# test-paper-fork-versions.sh. This fixture isolates the setup preview contract
# using synthetic game versions, exact Java candidates, and raw API responses.
sed -n '/^geyser_supported_java_version_from_json() {/,/^bedrock_crossplay_supports_version() {/p' \
    "${repo_root}/mjust/libexec/common.sh" | sed '$d' > "${fixture_dir}/publishers.sh"
cat >> "${fixture_dir}/publishers.sh" <<'STUB'
JV_GEYSER_VERSIONS_URL=https://raw.githubusercontent.com/GeyserMC/GeyserWebsite/refs/heads/master/src/data/versions.json
resolve_latest_stable_paper_version() { printf '%s' "${OLDER}"; }
resolve_latest_available_paper_version() { printf '%s' "${NEWER}"; }
paper_version_build_channel() {
    case "$1" in
        "${OLDER}"|"${NEWER}") printf STABLE ;;
        "${TARGET}") [[ ${TARGET_EXISTS:-yes} == yes ]] && printf STABLE ;;
        *) return 1 ;;
    esac
}
purpur_metadata() {
    jq -cn --arg older "${OLDER}" --arg target "${TARGET}" --arg newer "${NEWER}" \
        '{metadata:{current:$older},versions:[$older,$target,$newer]}'
}
resolve_setup_java_runtime() {
    local game loader=''
    case "$2" in
        recommended) game="${OLDER}" ;;
        pinned) game="$3" ;;
        *) return 1 ;;
    esac
    case "${game}" in
        "${OLDER}"|"${NEWER}") ;;
        "${TARGET}") [[ ${TARGET_EXISTS:-yes} == yes ]] || return 1 ;;
        *) return 1 ;;
    esac
    case "$1" in
        fabric) loader=0.55.6 ;;
        neoforge) loader="${game}.12" ;;
    esac
    jq -cn --arg game "${game}" --arg loader "${loader}" '{game:$game,loader:$loader,image:"java25",pufferfish_build:31}' |
        jq -c --arg software "$1" 'if $software == "pufferfish" then . else del(.pufferfish_build) end'
}
leaf_release_catalog() {
    jq -cn --arg older "${OLDER}" --arg target "${TARGET}" --arg newer "${NEWER}" \
        '[$newer,$target,$older] | map({game:.,image:"java25",loader:"",channel:(if . == $older then "PRODUCTION" else "TESTING" end)})'
}

curl() {
    case "${*: -1}" in
        https://piston-meta.mojang.com/mc/game/version_manifest_v2.json)
            jq -cn --arg older "${OLDER}" --arg target "${TARGET}" --arg newer "${NEWER}" '
                {latest:{release:$newer},versions:([$newer,$target,$older] | map({id:.,type:"release"}))}'
            ;;
        "${JV_GEYSER_VERSIONS_URL}")
            printf 'geyser\n' >> "${DATA_PATH}.publisher-checks"
            [[ ${GEYSER_UNAVAILABLE:-no} != yes ]] || return 1
            jq -cn --arg target "${TARGET}" '{java:{supported:$target}}'
            ;;
        https://api.modrinth.com/v2/project/P1OZGk5p/version)
            printf 'viaversion\n' >> "${DATA_PATH}.publisher-checks"
            [[ " $* " == *' loaders=["paper"] '* && " $* " == *" game_versions=[\"${OLDER}\"] "* ]] || return 1
            case "${VIA_MODE-no_match}" in
                offline) return 1 ;;
                invalid_json) printf '[invalid json'; return ;;
                wrong_schema) printf '{"game_versions":[]}'; return ;;
            esac
            jq -cn --arg older "${OLDER}" --arg target "${TARGET}" --arg mode "${VIA_MODE-no_match}" '
                def entry($id; $vtype; $date; $sha; $games):
                    {project_id:"P1OZGk5p",id:$id,date_published:$date,dependencies:[],game_versions:$games,loaders:["paper"],
                     version_type:$vtype,status:"listed",files:[{primary:true,filename:"ViaVersion.jar",size:1234,
                     hashes:{sha512:$sha},
                     url:("https://cdn.modrinth.com/data/P1OZGk5p/versions/" + $id + "/ViaVersion.jar")}]};
                if $mode == "beta_match" then [entry("beta0001"; "beta"; "2026-12-25T09:00:00Z"; ("b" * 128); [$older,$target])]
                elif $mode == "alpha_only" then [entry("alph0001"; "alpha"; "2026-12-25T09:00:00Z"; ("a" * 128); [$older,$target])]
                elif $mode == "release_and_beta" then [
                    entry("beta0002"; "beta"; "2026-12-25T10:00:00Z"; ("b" * 128); [$older,$target]),
                    entry("rels0001"; "release"; "2026-12-16T10:00:00Z"; ("d" * 128); [$older,$target])
                ]
                else
                    [entry("fixture1"; "release"; "2026-12-16T10:00:00Z"; ("c" * 128); [$older,$target])]
                    | if $mode == "no_match" then .[0].game_versions = [$target]
                      elif $mode == "stale" then .[0].game_versions = [$older]
                      elif $mode == "wrong_platform" then .[0].loaders = ["fabric"]
                      elif $mode == "unlisted" then .[0].status = "unlisted"
                      elif $mode == "no_jar" then .[0].files = []
                      elif $mode == "wrong_project" then .[0].project_id = "other"
                      else . end
                end'
            ;;
        *) echo 'Unexpected network request in preview fixture' >&2; return 1 ;;
    esac
}
STUB
cat "${fixture_dir}/publishers.sh" >> "${fixture_dir}/common.sh"
cat "${fixture_dir}/publishers.sh" >> "${fixture_dir}/planner-common.sh"

for series in 47 58; do
    # Each synthetic catalog represents a separate publisher snapshot.
    if [[ -d ${fixture_dir}/setup-versions ]]; then mv "${fixture_dir}/setup-versions" "${fixture_dir}/previous-$series"; fi
    export OLDER="${series}.4.2" TARGET="${series}.7" NEWER="${series}.9"
    for software in paper purpur spigot pufferfish leaf fabric neoforge; do
        rm -f "${DATA_PATH}.publisher-checks" "${DATA_PATH}.mod-checks"
        preview="$(bash "${fixture_dir}/status" --server-type "${software}" recommended '' no)"
        jq -e --arg older "${OLDER}" '.selected_candidate == $older and .server_supported and .managed_crossplay_available
            and (.crossplay_enabled | not) and (.crossplay_compatible | not) and .geyser_supported_version == ""' <<< "${preview}" >/dev/null
        [[ ! -e ${DATA_PATH}.publisher-checks && ! -e ${DATA_PATH}.mod-checks ]]
    done

    for software in paper purpur spigot pufferfish leaf; do
        rm -f "${DATA_PATH}.publisher-checks"
        preview="$(bash "${fixture_dir}/status" --server-type "${software}" pinned "${TARGET}" yes)"
        jq -e --arg target "${TARGET}" '.selected_candidate == $target and .geyser_supported_version == $target
            and .crossplay_enabled and .managed_crossplay_available and .crossplay_compatible' <<< "${preview}" >/dev/null
        [[ $(cat "${DATA_PATH}.publisher-checks") == geyser ]]

        preview="$(VIA_MODE=match bash "${fixture_dir}/status" --server-type "${software}" recommended '' yes)"
        jq -e --arg older "${OLDER}" '.selected_candidate == $older and .crossplay_enabled and .crossplay_compatible' <<< "${preview}" >/dev/null
        [[ $(tail -n1 "${DATA_PATH}.publisher-checks") == viaversion ]]

        preview="$(bash "${fixture_dir}/status" --server-type "${software}" recommended '' yes)"
        jq -e --arg older "${OLDER}" --arg target "${TARGET}" '.selected_candidate == $older and .crossplay_enabled and
            .managed_crossplay_available and (.crossplay_compatible | not) and .crossplay_supported_version == $target' <<< "${preview}" >/dev/null
    done

    for via_mode in no_match alpha_only offline invalid_json wrong_schema wrong_platform stale unlisted no_jar wrong_project; do
        preview="$(TARGET_EXISTS=no VIA_MODE="${via_mode}" bash "${fixture_dir}/status" --server-type paper recommended '' yes)"
        jq -e --arg older "${OLDER}" '.selected_candidate == $older and .crossplay_enabled and
            (.crossplay_compatible | not) and .crossplay_supported_version == ""' <<< "${preview}" >/dev/null
    done
    preview="$(VIA_MODE=beta_match bash "${fixture_dir}/status" --server-type paper recommended '' yes)"
    jq -e --arg older "${OLDER}" '.selected_candidate == $older and .crossplay_enabled and .crossplay_compatible' <<< "${preview}" >/dev/null
    artifact_json="$(VIA_MODE=release_and_beta bash -c 'source "$1"; jv_crossplay_viaversion_supports "$2" "$3" artifact' _ "${fixture_dir}/common.sh" "${OLDER}" "${TARGET}")"
    jq -e '.url | endswith("/versions/rels0001/ViaVersion.jar")' <<< "${artifact_json}" >/dev/null
    artifact_json="$(VIA_MODE=beta_match bash -c 'source "$1"; jv_crossplay_viaversion_supports "$2" "$3" artifact' _ "${fixture_dir}/common.sh" "${OLDER}" "${TARGET}")"
    jq -e '.url | endswith("/versions/beta0001/ViaVersion.jar")' <<< "${artifact_json}" >/dev/null
    preview="$(VIA_MODE=match bash "${fixture_dir}/status" --server-type paper latest '' yes)"
    jq -e --arg newer "${NEWER}" --arg older "${OLDER}" '.selected_candidate == $newer and (.crossplay_compatible | not)
        and .crossplay_supported_version == $older' <<< "${preview}" >/dev/null

    preview="$(GEYSER_UNAVAILABLE=yes bash "${fixture_dir}/status" --server-type leaf recommended '' yes)"
    jq -e '.candidate_channel == "PRODUCTION" and (.leaf_versions | length == 3) and .managed_crossplay_available and
        (.crossplay_compatible | not) and .crossplay_supported_version == ""' <<< "${preview}" >/dev/null
    preview="$(bash "${fixture_dir}/status" --server-type leaf latest '' no)"
    jq -e --arg newer "${NEWER}" '.selected_candidate == $newer and .candidate_channel == "TESTING"' <<< "${preview}" >/dev/null
    preview="$(bash "${fixture_dir}/status" --server-type pufferfish latest '' no)"
    jq -e --arg older "${OLDER}" '.selected_candidate == $older and .pufferfish_build == 31' <<< "${preview}" >/dev/null
    for software in spigot pufferfish fabric neoforge forge quilt; do
        preview="$(bash "${fixture_dir}/status" --server-type "${software}" latest '' no)"
        jq -e --arg older "${OLDER}" '.selected_candidate == $older and .server_supported' <<< "${preview}" >/dev/null
    done

    for software in fabric neoforge; do
        case "${software}" in fabric) loader=0.55.6 ;; neoforge) loader="${TARGET}.12" ;; esac
        for proof in yes translated no; do
            rm -f "${DATA_PATH}.publisher-checks" "${DATA_PATH}.mod-checks"
            preview="$(CROSSPLAY_VERIFIED="${proof}" bash "${fixture_dir}/status" --server-type "${software}" pinned "${TARGET}" yes)"
            jq -e --arg loader "${loader}" --arg proof "${proof}" '.loader_version == $loader and .server_supported
                and .managed_crossplay_available and .crossplay_enabled and .crossplay_compatible == ($proof != "no")' <<< "${preview}" >/dev/null
            if [[ ${proof} != no ]]; then
                [[ ! -e ${DATA_PATH}.publisher-checks ]]
            else
                [[ $(cat "${DATA_PATH}.publisher-checks") == geyser ]]
            fi
            [[ $(cat "${DATA_PATH}.mod-checks") == "${software} ${TARGET} ${loader}" ]]
        done
        rm -f "${DATA_PATH}.publisher-checks" "${DATA_PATH}.mod-checks"
        preview="$(CROSSPLAY_VERIFIED=yes bash "${fixture_dir}/status" --server-type "${software}" pinned "${NEWER}" yes)"
        jq -e --arg newer "${NEWER}" --arg target "${TARGET}" '.selected_candidate == $newer and (.crossplay_compatible | not)
            and .crossplay_supported_version == $target' <<< "${preview}" >/dev/null
        [[ $(cat "${DATA_PATH}.publisher-checks") == geyser ]]
        newer_loader="${loader}"
        [[ ${software} != neoforge ]] || newer_loader="${NEWER}.12"
        [[ $(cat "${DATA_PATH}.mod-checks") == "$(printf '%s %s %s\n' "${software}" "${NEWER}" "${newer_loader}" "${software}" "${TARGET}" "${loader}")" ]]
    done
    for software in vanilla forge quilt; do
        preview="$(bash "${fixture_dir}/status" --server-type "${software}" recommended '' no)"
        jq -e '(.managed_crossplay_available | not) and (.crossplay_enabled | not) and (.crossplay_compatible | not)' <<< "${preview}" >/dev/null
        if [[ ${software} == vanilla ]]; then
            jq -e --arg newer "${NEWER}" '.server_supported and .selected_candidate == $newer' <<< "${preview}" >/dev/null
        fi
    done
done


# Review uses the same proof and keeps the exact selected Recommended release.
resolved_request="$(jq -c --arg game "${OLDER}" '.minecraft.version = $game' <<< "${planner_request}")"
result="$(env JV_CONFIG="${fixture_dir}/absent-config" JV_QUADLET="${fixture_dir}/absent-quadlet" VIA_MODE=match \
    bash "${fixture_dir}/planner" <<< "${resolved_request}")"
jq -e --arg older "${OLDER}" '.ok and .normalized.minecraft.version == $older and
    .normalized.minecraft.version_policy == "recommended" and .normalized.server.bedrock_enabled' <<< "${result}" >/dev/null

result="$(env JV_CONFIG="${fixture_dir}/absent-config" JV_QUADLET="${fixture_dir}/absent-quadlet" VIA_MODE=offline \
    bash "${fixture_dir}/planner" <<< "${resolved_request}")"
jq -e '(.ok | not) and .code == "bedrock_version_unsupported"' <<< "${result}" >/dev/null

stale_request="$(jq -c --arg game "${TARGET}" '.minecraft.version = $game' <<< "${resolved_request}")"
result="$(env JV_CONFIG="${fixture_dir}/absent-config" JV_QUADLET="${fixture_dir}/absent-quadlet" VIA_MODE=match \
    bash "${fixture_dir}/planner" <<< "${stale_request}")"
jq -e '(.ok | not) and .code == "bedrock_version_unsupported" and (.error | contains("does not match"))' <<< "${result}" >/dev/null

# A matrix probe uses the reviewed Java pin even on an appliance where Setup
# defaults to the "stable" tag. The same publisher failures remain visible.
cat >> "${fixture_dir}/common.sh" <<'STUB'
jv_crossplay_metadata() { [[ $1 != "${FAILED_ARTIFACT:-}" ]]; }
STUB
export OLDER=26.2 TARGET=26.3 NEWER=26.4 MINECRAFT_IMAGE_TAG=stable
for software in paper purpur; do
    result="$(VIA_MODE=match bash "${fixture_dir}/status" matrix-crossplay "${software}" "${OLDER}" '')"
    jq -e '.compatible and .reason == ""' <<< "${result}" >/dev/null
done
result="$(VIA_MODE=invalid_json bash "${fixture_dir}/status" matrix-crossplay paper "${OLDER}" '')"
jq -e '(.compatible | not) and .reason == "viaversion_response_invalid"' <<< "${result}" >/dev/null
result="$(FAILED_ARTIFACT=floodgate bash "${fixture_dir}/status" matrix-crossplay purpur "${TARGET}" '')"
jq -e '(.compatible | not) and .reason == "floodgate_artifact_unverified"' <<< "${result}" >/dev/null

# Verify Setup preview keeps Recommended stable-only while Latest resolves a
# newer beta-only NeoForge loader without cache collisions in setup-versions.
cat >> "${fixture_dir}/common.sh" <<'STUB'
resolve_setup_java_runtime() {
    if [[ $1 == neoforge && $2 == recommended && ${JV_ALLOW_PRERELEASE_LOADER:-0} == 1 ]]; then
        jq -cn '{game:"26.4.1",loader:"26.4.1.5-beta",image:"java25",channel:"BETA"}'
    elif [[ $1 == neoforge && $2 == recommended ]]; then
        jq -cn '{game:"26.3",loader:"26.3.0.119",image:"java25"}'
    else
        return 1
    fi
}
STUB
rm -rf "${fixture_dir}/setup-versions"
neo_rec="$(bash "${fixture_dir}/status" --server-type neoforge recommended '' no)"
neo_lat="$(bash "${fixture_dir}/status" --server-type neoforge latest '' no)"
jq -e '.selected_candidate == "26.3" and .loader_version == "26.3.0.119" and .candidate_channel == "RELEASE"' <<< "${neo_rec}" >/dev/null
jq -e '.selected_candidate == "26.4.1" and .loader_version == "26.4.1.5-beta" and .candidate_channel == "BETA"' <<< "${neo_lat}" >/dev/null
