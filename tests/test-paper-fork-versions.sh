#!/usr/bin/bash
# Offline fixtures for exact official metadata and bounded recommendation search.
# This script is written for separate verification; it does not access an appliance.
set -Eeuo pipefail
trap 'printf "%s:%s: exit %s in %s (software=%s fixture=%s history=%s latest=%s catalog=%s)\n" "${BASH_SOURCE[0]}" "${LINENO}" "$?" "${BASH_COMMAND}" "${software:-unset}" "${fixture:-unset}" "${history_fixture:-unset}" "${latest_fixture:-unset}" "${catalog_fixture:-unset}" >&2' ERR
repo_root="$(cd -- "$(dirname -- "$0")/.." && pwd)"
source "${repo_root}/mjust/libexec/common.sh"
reject() {
    if "$@"; then
        printf 'Unexpected success for %s with fixture %s\n' "$*" "${fixture}" >&2
        exit 1
    fi
}
assert_json() {
    local label="$1" filter="$2" result="$3"
    if ! jq -e "${filter}" <<< "${result}" >/dev/null; then
        printf '%s: expected %s, got %s\n' "${label}" "${filter}" "${result}" >&2
        return 1
    fi
}
fixture=valid
curl() {
    [[ ${fixture} != offline ]] || return 22
    case "${*: -1}" in
        https://piston-meta.mojang.com/mc/game/version_manifest_v2.json)
            printf '%s' '{"latest":{"release":"26.3"},"versions":[{"id":"26.3","type":"release"},{"id":"1.21.10","type":"release"},{"id":"1.21.11","type":"release"},{"id":"1.21.8","type":"release"},{"id":"1.21.8-pre1","type":"snapshot"}]}' ;;
        'https://ci.pufferfish.host/api/json?tree=jobs%5Bname%5D')
            # Only published jobs may be queried; no invented 26.x job probes.
            if [[ ${fixture} == no-jobs ]]; then
                printf '%s' '{"jobs":[]}'
            else
                printf '%s' '{"jobs":[{"name":"Pufferfish-1.21"},{"name":"Pufferfish-1.20"},{"name":"Pufferfish-26.3/unsafe"},{"name":"Other"}]}'
            fi ;;
        https://ci.pufferfish.host/job/Pufferfish-1.21/lastSuccessfulBuild/api/json|https://ci.pufferfish.host/job/Pufferfish-1.21/39/api/json)
            case "${fixture}" in
                reobf|both|ambiguous|nonrelease|malformed|zero|negative|string|fractional|absolute|backslash)
                    jq -cn --arg fixture "${fixture}" '
                        {result:"SUCCESS",number:39,artifacts:[{fileName:"pufferfish-paperclip-1.21.10-R0.1-SNAPSHOT-mojmap.jar",relativePath:"pufferfish-server/build/libs/pufferfish-paperclip-1.21.10-R0.1-SNAPSHOT-mojmap.jar"}]} |
                        if $fixture == "reobf" then .artifacts |= map(.fileName |= sub("mojmap";"reobf") | .relativePath |= sub("mojmap";"reobf"))
                        elif $fixture == "both" then .artifacts += [(.artifacts[0] | .fileName |= sub("mojmap";"reobf") | .relativePath |= sub("mojmap";"reobf"))]
                        elif $fixture == "ambiguous" then .artifacts += [{fileName:"pufferfish-paperclip-1.21.8-R0.1-SNAPSHOT-reobf.jar",relativePath:"pufferfish-paperclip-1.21.8-R0.1-SNAPSHOT-reobf.jar"}]
                        elif $fixture == "nonrelease" then .artifacts |= map(.fileName |= sub("1.21.10";"1.21.9") | .relativePath |= sub("1.21.10";"1.21.9"))
                        elif $fixture == "malformed" then .artifacts[0].fileName="pufferfish-paperclip-latest.jar"
                        elif $fixture == "negative" then .number=-1
                        elif $fixture == "string" then .number="39"
                        elif $fixture == "zero" then .number=0
                        elif $fixture == "fractional" then .number=39.5
                        elif $fixture == "absolute" then .artifacts[0].relativePath="/" + .artifacts[0].relativePath
                        elif $fixture == "backslash" then .artifacts[0].relativePath="..\\" + .artifacts[0].fileName else . end' ;;
                empty) printf '%s' '{"result":"SUCCESS","number":39,"artifacts":[]}' ;;
                failed) printf '%s' '{"result":"FAILURE","number":39,"artifacts":[{"fileName":"pufferfish-paperclip-1.21.10-R0.1-SNAPSHOT-mojmap.jar","relativePath":"pufferfish-server/build/libs/pufferfish-paperclip-1.21.10-R0.1-SNAPSHOT-mojmap.jar"}]}' ;;
                unsafe) printf '%s' '{"result":"SUCCESS","number":39,"artifacts":[{"fileName":"pufferfish-paperclip-1.21.10-R0.1-SNAPSHOT-mojmap.jar","relativePath":"../pufferfish-paperclip-1.21.10-R0.1-SNAPSHOT-mojmap.jar"}]}' ;;
                *) printf '%s' '{"result":"SUCCESS","number":39,"artifacts":[{"fileName":"pufferfish-paperclip-1.21.10-R0.1-SNAPSHOT-mojmap.jar","relativePath":"pufferfish-server/build/libs/pufferfish-paperclip-1.21.10-R0.1-SNAPSHOT-mojmap.jar"}]}' ;;
            esac ;;
        'https://api.github.com/repos/Winds-Studio/Leaf/releases?per_page=100&page=1')
            jq -cn --arg fixture "${fixture}" '
                ["1.21.8","1.21.11","26.3","1.21.10"] | map(. as $game |
                    ("leaf-" + $game + "-17.jar") as $jar |
                    ("a"*64) as $hash |
                    {tag_name:("ver-"+$game), draft:false, prerelease:false,
                     assets:[{name:$jar,state:"uploaded",digest:("sha256:"+$hash),
                         browser_download_url:("https://github.com/Winds-Studio/Leaf/releases/download/ver-"+$game+"/"+$jar)}],
                     body:("### 🔒 Checksums\n| | " + $jar + " |\n|---|---|\n| SHA256 | " + $hash + " |" +
                         (if $game == "26.3" then "\n> [!WARNING]\n> This is the early dev build, only for testing usage."
                          elif $game == "1.21.10" then "\n> [!CAUTION]\n> This version of Leaf is unsupported."
                          else "" end))} |
                    if $fixture == "empty" then empty
                    elif $fixture == "failed" then .draft=true
                    elif $fixture == "unsafe" then .assets[0].digest="invalid"
                    elif $fixture == "mismatch" then .tag_name += "/unsafe"
                    elif $fixture == "wrong-artifact" then .assets[0].name="other.jar"
                    elif $fixture == "duplicate-download" then .assets += .assets
                    elif $fixture == "wrong-project" then .assets[0].browser_download_url="https://example.invalid/file"
                    elif $fixture == "missing-hash" then del(.assets[0].digest)
                    elif $fixture == "wrong-hash" then .assets[0].digest=("sha256:"+("b"*64))
                    elif $fixture == "unknown-channel" then .body |= (split("\n>") | first) + "\n> [!WARNING]\n> Unknown"
                    elif $fixture == "no-production" then .prerelease=true else . end)' ;;
        *) return 22 ;; # No unlisted upstream/version may acquire invented builds.
    esac
}
for software in pufferfish leaf; do
    version=1.21.11 image=java21
    [[ ${software} != pufferfish ]] || { version=1.21.10; image=java21; }
    validate_server_type "${software}"
    server_supports_bukkit_plugins "${software}"
    server_supports_viaversion "${software}"
    server_supports_managed_crossplay "${software}"
    reject server_is_mod_loader "${software}"
    validate_java_server_selection "${software}" pinned "${version}" '' "${image}"
    reject validate_java_server_selection "${software}" pinned "${version}" 0.1.0 "${image}"
    java_server_version_available "${software}" "${version}"
    reject java_server_version_available "${software}" "${version}" 0.1.0
    reject java_server_version_available "${software}" 26.4
    reject java_server_version_available "${software}" 1.21.8-pre1
    reject java_server_version_available "${software}" 1.21.9
    for fixture in empty failed unsafe offline; do
        reject java_server_version_available "${software}" "${version}"
        reject resolve_setup_java_runtime "${software}" recommended ''
    done
    fixture=valid
    selected="$(resolve_setup_java_runtime "${software}" recommended '')"
    jq -e --arg version "${version}" --arg image "${image}" '.game == $version and .loader == "" and .image == $image' <<< "${selected}" >/dev/null
    reject resolve_setup_java_runtime "${software}" pinned 1.21.9
    MINECRAFT_SERVER_TYPE=${software}
    [[ $(resolve_recommended_server_version) == "${version}" ]]
    if [[ ${software} == leaf ]]; then
        [[ $(resolve_latest_server_version) == 26.3 && $(server_version_channel "${version}") == PRODUCTION ]]
    else
        [[ $(resolve_latest_server_version) == "${version}" && $(server_version_channel "${version}") == RELEASE ]]
    fi
    for other in paper purpur pufferfish leaf; do
        server_allows_in_place_switch "${software}" "${other}"
        server_allows_in_place_switch "${other}" "${software}"
    done
    for other in spigot vanilla fabric forge neoforge quilt bedrock; do
        reject server_allows_in_place_switch "${software}" "${other}"
        reject server_allows_in_place_switch "${other}" "${software}"
        server_allows_in_place_switch "${other}" "${other}"
    done
    # The direct target needs no bridge. Without ViaVersion evidence, an older
    # fork release cannot be marked compatible.
    jv_managed_crossplay_compatible "${software}" 47.4.2 '' 47.4.2
    reject jv_managed_crossplay_compatible "${software}" 47.4.2 '' 47.7
    reject jv_managed_crossplay_compatible "${software}" invalid '' invalid
done
fixture=valid
reject java_server_version_available pufferfish 1.21.8 # artifact proves 1.21.10 only
for fixture in mismatch wrong-artifact duplicate-download wrong-project missing-hash wrong-hash unknown-channel; do
    reject java_server_version_available leaf 26.3
    reject resolve_setup_java_runtime leaf recommended ''
done
fixture=valid
catalog="$(leaf_release_catalog)"
jq -e 'map(.game) == ["26.3","1.21.11","1.21.10","1.21.8"]' <<< "${catalog}" >/dev/null
jq -e '.game == "1.21.11" and .channel == "PRODUCTION"' <<< "$(resolve_setup_java_runtime leaf recommended '')" >/dev/null
jq -e '.game == "26.3" and .channel == "TESTING" and .image == "java25"' <<< "$(resolve_setup_java_runtime leaf latest '')" >/dev/null
jq -e '.channel == "UNSUPPORTED"' <<< "$(resolve_setup_java_runtime leaf pinned 1.21.10)" >/dev/null
fixture=no-production
reject resolve_setup_java_runtime leaf recommended ''
fixture=valid
specific="$(resolve_setup_java_runtime pufferfish pinned 1.21.10)"
jq -e '.game == "1.21.10" and .pufferfish_build == 39' <<< "${specific}" >/dev/null
MINECRAFT_PUFFERFISH_BUILD=39 java_server_version_available pufferfish 1.21.10
MINECRAFT_PUFFERFISH_BUILD=40 reject java_server_version_available pufferfish 1.21.10
reject java_server_version_available pufferfish 26.3
reject resolve_setup_java_runtime pufferfish pinned 26.3
# A single usable identity, official release, safe path and positive integer
# build are mandatory even when another archived JAR looks plausible.
for fixture in both ambiguous nonrelease malformed zero negative string fractional absolute backslash; do
    reject resolve_setup_java_runtime pufferfish recommended ''
    reject java_server_version_available pufferfish 1.21.10
done

for fixture in valid reobf; do
    java_server_version_available pufferfish 1.21.10
    selected="$(resolve_setup_java_runtime pufferfish recommended '')"
    jq -e '.game == "1.21.10" and .pufferfish_build == 39' <<< "${selected}" >/dev/null
done

fixture=no-jobs
reject resolve_setup_java_runtime pufferfish recommended ''

# The exact matrix lookup requires both an absent endpoint and a valid
# authoritative catalog that lists other Pufferfish jobs.
curl() {
    local exact=no
    if [[ ${1:-} == --write-out ]]; then exact=yes; shift 2; fi
    local latest='{"number":39,"result":"SUCCESS","artifacts":[{"fileName":"pufferfish-paperclip-1.21.10-R0.1-SNAPSHOT-mojmap.jar","relativePath":"pufferfish-server/build/libs/pufferfish-paperclip-1.21.10-R0.1-SNAPSHOT-mojmap.jar"}]}'
    local older='{"number":32,"result":"SUCCESS","artifacts":[{"fileName":"pufferfish-paperclip-1.21.8-R0.1-SNAPSHOT-reobf.jar","relativePath":"build/libs/pufferfish-paperclip-1.21.8-R0.1-SNAPSHOT-reobf.jar"}]}'
    case "${latest_fixture:-valid}" in
        empty) latest="$(jq -c '.artifacts=[]' <<< "${latest}")" ;;
        malformed) latest="$(jq -c '.artifacts=[null]' <<< "${latest}")" ;;
        both) latest="$(jq -c '.artifacts += [(.artifacts[0] | .fileName |= sub("mojmap";"reobf") | .relativePath |= sub("mojmap";"reobf"))]' <<< "${latest}")" ;;
    esac
    case "${*: -1}" in
        */version_manifest_v2.json)
            printf '%s' '{"latest":{"release":"26.45.7"},"versions":[{"id":"26.45.7","type":"release"},{"id":"26.3","type":"release"},{"id":"1.21.11","type":"release"},{"id":"1.21.10","type":"release"},{"id":"1.21.8","type":"release"}]}' ;;
        https://ci.pufferfish.host/job/Pufferfish-26.3/lastSuccessfulBuild/api/json)
            printf '\n404'
            return 22 ;;
        'https://ci.pufferfish.host/api/json?tree=jobs%5Bname%5D')
            case "${catalog_fixture:-valid}" in
                valid) printf '%s' '{"jobs":[{"name":"Pufferfish-1.21"},{"name":"Pufferfish-26.45"}]}' ;;
                listed) printf '%s' '{"jobs":[{"name":"Pufferfish-1.21"},{"name":"Pufferfish-26.3"}]}' ;;
                incomplete) printf '%s' '{"jobs":[]}' ;;
                malformed) printf '%s' '{"jobs":[{"name":4}]}' ;;
                timeout) printf '\n000'; return 28 ;;
            esac ;;
        https://ci.pufferfish.host/job/Pufferfish-1.21/lastSuccessfulBuild/api/json)
            printf '%s' "${latest}" ;;
        https://ci.pufferfish.host/job/Pufferfish-1.21/api/json)
            case "${history_fixture:-incomplete}" in
                incomplete|complete|changed|ambiguous)
                    jq -nc --argjson latest "${latest}" --argjson older "${older}" --arg history "${history_fixture:-incomplete}" '
                        {name:"Pufferfish-1.21",firstBuild:{number:32},lastBuild:{number:39},builds:[$latest,$older]} |
                        if $history == "incomplete" then .firstBuild.number=1
                        elif $history == "changed" then .builds[0].artifacts=[]
                        elif $history == "ambiguous" then .builds[1].artifacts += .builds[1].artifacts
                        else . end' ;;
                malformed) printf '%s' '{"name":"different-job","builds":[]}' ;;
                timeout) printf '\n000'; return 28 ;;
            esac ;;
        https://ci.pufferfish.host/job/Pufferfish-26.3/api/json)
            jq -nc '{name:"Pufferfish-26.3",firstBuild:{number:1},lastBuild:{number:80},builds:([range(16;81)|{number:.,result:"SUCCESS",artifacts:[]}]|reverse)}' ;;
        https://ci.pufferfish.host/job/Pufferfish-26.45/lastSuccessfulBuild/api/json)
            printf '%s' '{"result":"SUCCESS","number":87,"artifacts":[{"fileName":"pufferfish-paperclip-26.45.7-R0.1-SNAPSHOT-mojmap.jar","relativePath":"build/libs/pufferfish-paperclip-26.45.7-R0.1-SNAPSHOT-mojmap.jar"}]}' ;;
        *) return 22 ;;
    esac
    if [[ ${exact} == yes ]]; then printf '\n200'; fi
}
jq -e '.outcome == "UNSUPPORTED"' <<< "$(resolve_switch_matrix_java_release pufferfish 26.3)" >/dev/null
jq -e '.outcome == "AVAILABLE" and .runtime.pufferfish_build == 39' <<< "$(resolve_switch_matrix_java_release pufferfish 1.21.10)" >/dev/null
jq -e '.verification == "publisher_selection_unverified"' <<< "$(resolve_switch_matrix_java_release pufferfish 1.21.11)" >/dev/null
jq -e '.outcome == "UNAVAILABLE"' <<< "$(history_fixture=complete resolve_switch_matrix_java_release pufferfish 1.21.11)" >/dev/null
jq -e '.outcome == "AVAILABLE" and .runtime.game == "1.21.8" and .runtime.pufferfish_build == 32' \
    <<< "$(history_fixture=complete resolve_switch_matrix_java_release pufferfish 1.21.8)" >/dev/null
jq -e '.game == "1.21.8" and .pufferfish_build == 32' \
    <<< "$(history_fixture=complete resolve_setup_java_runtime pufferfish pinned 1.21.8)" >/dev/null
assert_json 'exact release found in a retained history prefix' '.outcome == "AVAILABLE" and .runtime.pufferfish_build == 32' \
    "$(resolve_switch_matrix_java_release pufferfish 1.21.8)"
assert_json 'empty latest archive with an older exact artifact' '.outcome == "AVAILABLE" and .runtime.pufferfish_build == 32' \
    "$(latest_fixture=empty history_fixture=complete resolve_switch_matrix_java_release pufferfish 1.21.8)"
assert_json 'empty latest archive and complete nonmatching history' '.outcome == "UNAVAILABLE"' \
    "$(latest_fixture=empty history_fixture=complete resolve_switch_matrix_java_release pufferfish 1.21.10)"
assert_json 'empty latest archive and incomplete history' '.outcome == "UNVERIFIED" and .verification == "publisher_selection_unverified"' \
    "$(latest_fixture=empty resolve_switch_matrix_java_release pufferfish 1.21.10)"
for issue in both malformed; do
    assert_json "latest archive fixture ${issue}" '.outcome == "UNVERIFIED" and .verification == "publisher_response_invalid"' \
        "$(latest_fixture=${issue} history_fixture=complete resolve_switch_matrix_java_release pufferfish 1.21.8)"
done
assert_json 'history archive is ambiguous' '.outcome == "UNVERIFIED" and .verification == "publisher_response_invalid"' \
    "$(history_fixture=ambiguous resolve_switch_matrix_java_release pufferfish 1.21.8)"
assert_json 'history disagrees with the latest successful build' '.outcome == "UNVERIFIED" and .verification == "publisher_selection_unverified"' \
    "$(history_fixture=changed resolve_switch_matrix_java_release pufferfish 1.21.8)"
for issue in malformed timeout; do
    case "${issue}" in
        malformed) reason=publisher_response_invalid ;;
        timeout) reason=publisher_request_timeout ;;
    esac
    jq -e --arg reason "${reason}" '.outcome == "UNVERIFIED" and .verification == $reason' \
        <<< "$(history_fixture=${issue} resolve_switch_matrix_java_release pufferfish 1.21.11)" >/dev/null
done
recommended="$(resolve_setup_java_runtime pufferfish recommended '')"
jq -e --argjson recommended "${recommended}" '
    .outcome == "AVAILABLE" and .runtime == $recommended and .runtime.game == "26.45.7" and .runtime.pufferfish_build == 87' \
    <<< "$(resolve_switch_matrix_java_release pufferfish 26.45.7)" >/dev/null
for issue in listed incomplete malformed timeout; do
    case "${issue}" in
        listed|incomplete) reason=publisher_selection_unverified ;;
        malformed) reason=publisher_response_invalid ;;
        timeout) reason=publisher_request_timeout ;;
    esac
    jq -e --arg reason "${reason}" '.outcome == "UNVERIFIED" and .verification == $reason' \
        <<< "$(catalog_fixture=${issue} resolve_switch_matrix_java_release pufferfish 26.3)" >/dev/null
done
