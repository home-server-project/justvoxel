#!/usr/bin/bash
# Offline setup discovery and exact authoritative runtime verification fixtures.
set -euo pipefail
repo_root="$(cd -- "$(dirname -- "$0")/.." && pwd)"
source "${repo_root}/mjust/libexec/common.sh"
reject() { if "$@"; then echo 'Unsafe setup resolution accepted' >&2; exit 1; fi; }
setup_fixture_curl() {
    [[ ${offline:-no} != yes ]] || return 22
    case "${*: -1}" in
        */version_manifest_v2.json)
            printf '%s' '{"latest":{"release":"26.3"},"versions":[{"id":"26.4","type":"snapshot"},{"id":"26.4-rc-1","type":"snapshot"},{"id":"26.3","type":"release"},{"id":"1.21.8","type":"release"}]}' ;;
        https://fill.papermc.io/v3/projects/paper/versions/26.3/builds)
            if [[ ${missing_build:-no} == yes ]]; then
                printf '%s' '[{"channel":"STABLE","downloads":{}}]'
            else
                printf '%s' '[{"channel":"STABLE","downloads":{"server:default":{"url":"https://example.invalid/paper-26.3.jar"}}}]'
            fi ;;
        https://api.purpurmc.org/v2/purpur)
            printf '%s' '{"metadata":{"current":"26.3"},"versions":["26.3"]}' ;;
        https://meta.fabricmc.net/v2/versions/loader/26.3)
            printf '%s' '[{"loader":{"version":"0.99.0","stable":false}},{"loader":{"version":"0.20.0"}},{"loader":{"version":"0.19.5","stable":true}},{"loader":{"version":"0.30.0","stable":true}}]' ;;
        https://meta.quiltmc.org/v3/versions/loader/1.21.8)
            printf '%s' '[{"loader":{"version":"0.99.0-beta"}},{"loader":{"version":"0.24.0"}},{"loader":{"version":"1.99.0","stable":false}},{"loader":{"version":"0.100.10"}},{"loader":{"version":"0.100.9.99","stable":true}},{"loader":{"version":"0.99.999","stable":true}},{"loader":{"version":"0.103.0-beta","stable":false}}]' ;;
        https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json)
            printf '%s' '{"promos":{"1.21.8-recommended":"58.0.1","1.21.8-latest":"58.0.2"}}' ;;
        https://maven.neoforged.net/releases/net/neoforged/neoforge/maven-metadata.xml)
            # Deliberately one line, with newer betas and a different game patch.
            printf '%s' '<metadata><versioning><versions><version>26.1.0.0-alpha.1+snapshot-1</version><version>0.25w14craftmine.3-beta</version><version>0.25w14craftmine.4-beta</version><version>0.25w14craftmine.5-beta</version><version>21.8.1</version><version>26.3.0.99</version><version>26.3.0.9</version><version>26.3.0.100-beta</version><version>26.3.1.999</version></versions></versioning></metadata>' ;;
        https://meta.fabricmc.net/v2/versions/loader/26.3/0.19.5/server/json)
            [[ ${missing_pair:-no} != yes ]] || return 22
            printf '%s' '{"inheritsFrom":"26.3","mainClass":"net.fabricmc.loader.impl.launch.knot.KnotServer","libraries":[{"name":"net.fabricmc:fabric-loader:0.19.5"}]}' ;;
        https://meta.quiltmc.org/v3/versions/loader/1.21.8/0.100.10/server/json)
            [[ ${missing_pair:-no} != yes ]] || return 22
            printf '%s' '{"inheritsFrom":"1.21.8","mainClass":"org.quiltmc.loader.impl.launch.knot.KnotServer","libraries":[{"name":"org.quiltmc:quilt-loader:0.100.10"}]}' ;;
        https://hub.spigotmc.org/versions/1.21.8.json)
            [[ ${missing_pair:-no} != yes ]] || return 22
            printf '%s' '{"javaVersions":[65],"refs":{"BuildData":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Bukkit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","CraftBukkit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Spigot":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}' ;;
        https://maven.neoforged.net/releases/net/neoforged/neoforge/26.3.0.99/neoforge-26.3.0.99-installer.jar.sha1|https://maven.minecraftforge.net/net/minecraftforge/forge/1.21.8-58.0.1/forge-1.21.8-58.0.1-installer.jar.sha1)
            [[ ${missing_pair:-no} != yes ]] || return 22
            printf '%s' aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa ;;
        *) return 22 ;; # Never delegate unlisted URLs to the network.
    esac
}
curl() { setup_fixture_curl "$@"; }
for software in paper purpur vanilla; do
    resolved="$(resolve_setup_java_runtime "${software}" pinned 26.3)"
    jq -e '.game == "26.3" and .loader == "" and .image == "java25"' <<< "${resolved}" >/dev/null
    reject java_server_version_available "${software}" 26.3 0.19.5
    reject resolve_setup_java_runtime "${software}" pinned 26.4
    offline=yes
    reject resolve_setup_java_runtime "${software}" pinned 26.3
    offline=no
done
reject resolve_setup_java_runtime paper pinned 1.21.8
reject resolve_setup_java_runtime purpur pinned 1.21.8
missing_build=yes
reject resolve_setup_java_runtime paper pinned 26.3
missing_build=no

for software in spigot fabric quilt forge neoforge; do
    expected_game=1.21.8
    case "${software}" in
        spigot) expected_loader='' expected_image=java21-jdk ;;
        fabric) expected_game=26.3 expected_loader=0.19.5 expected_image=java25 ;;
        quilt) expected_loader=0.100.10 expected_image=java21 ;;
        forge) expected_loader=58.0.1 expected_image=java21 ;;
        neoforge) expected_game=26.3 expected_loader=26.3.0.99 expected_image=java25 ;;
    esac
    for policy in recommended pinned; do
        resolved="$(resolve_setup_java_runtime "${software}" "${policy}" "${expected_game}")"
        jq -e --arg game "${expected_game}" --arg loader "${expected_loader}" --arg image "${expected_image}" '.game == $game and .loader == $loader and .image == $image' <<< "${resolved}" >/dev/null
    done
    missing_pair=yes
    reject resolve_setup_java_runtime "${software}" recommended ''
    missing_pair=no
    reject resolve_setup_java_runtime "${software}" latest ''
    reject resolve_setup_java_runtime "${software}" pinned 26.4-rc-1
    offline=yes
    reject resolve_setup_java_runtime "${software}" recommended ''
    offline=no
done
reject java_server_version_available neoforge 26.3 26.3.1.999
reject java_server_version_available fabric 26.3 0.99.0

# Classifications come from the same pinned resolver and exact HTTP endpoints.
# A timeout can still emit curl's write-out code; only HTTP failure 22 with a
# confirmed 404 establishes the absence of the requested exact resource.
curl() {
    local exact=no response
    [[ ${1:-} != --write-out ]] || { exact=yes; shift 2; }
    case "${matrix_lookup:-}:${*: -1}" in
        missing_pair:*/server/json) [[ ${exact} != yes ]] || printf '\n404'; return 22 ;;
        missing_pair:*) ;;
    esac
    case "${matrix_lookup:-}" in
        timeout) [[ ${exact} != yes ]] || printf '\n000'; return 28 ;;
        rate_limit) [[ ${exact} != yes ]] || printf '\n429'; return 22 ;;
        absent) [[ ${exact} != yes ]] || printf '\n404'; return 22 ;;
        malformed)
            printf '%s' '[{"downloads":{"server:default":{"url":42}}}]'
            [[ ${exact} != yes ]] || printf '\n200'
            return 0
            ;;
    esac
    response="$(setup_fixture_curl "$@")" || return "$?"
    printf '%s' "${response}"
    [[ ${exact} != yes ]] || printf '\n200'
}
jq -e '.outcome == "AVAILABLE" and .runtime.game == "26.3" and .runtime.image == "java25"' \
    <<< "$(resolve_switch_matrix_java_release paper 26.3)" >/dev/null
jq -e '.outcome == "AVAILABLE" and .runtime.loader == "0.19.5"' \
    <<< "$(resolve_switch_matrix_java_release fabric 26.3)" >/dev/null
jq -e --argjson setup "$(resolve_setup_java_runtime quilt pinned 1.21.8)" \
    '.outcome == "AVAILABLE" and .runtime == $setup' <<< "$(resolve_switch_matrix_java_release quilt 1.21.8)" >/dev/null
jq -e '.outcome == "UNVERIFIED" and .verification == "publisher_selection_unverified"' \
    <<< "$(matrix_lookup=missing_pair resolve_switch_matrix_java_release quilt 1.21.8)" >/dev/null
jq -e '.outcome == "UNSUPPORTED" and (has("runtime") | not)' \
    <<< "$(resolve_switch_matrix_java_release purpur 1.21.8)" >/dev/null
jq -e '.outcome == "UNSUPPORTED" and (has("runtime") | not)' \
    <<< "$(matrix_lookup=absent resolve_switch_matrix_java_release paper 26.3)" >/dev/null
jq -e '.outcome == "UNVERIFIED" and .verification == "publisher_request_failed"' \
    <<< "$(matrix_lookup=absent resolve_switch_matrix_java_release vanilla 26.3)" >/dev/null
jq -e '.outcome == "UNVERIFIED" and .verification == "publisher_selection_unverified"' \
    <<< "$(matrix_lookup=missing_pair resolve_switch_matrix_java_release fabric 26.3)" >/dev/null
for failure in timeout rate_limit malformed; do
    case "${failure}" in
        timeout) reason=publisher_request_timeout ;;
        rate_limit) reason=publisher_request_failed ;;
        malformed) reason=publisher_response_invalid ;;
    esac
    jq -e --arg reason "${reason}" '.outcome == "UNVERIFIED" and .verification == $reason and (has("runtime") | not)' \
        <<< "$(matrix_lookup=${failure} resolve_switch_matrix_java_release paper 26.3)" >/dev/null
done

# Both entry points ignore experimental versions in the NeoForge catalog and
# require the exact stable installer to have a valid checksum.
curl() {
    local exact=no response
    [[ ${1:-} != --write-out ]] || { exact=yes; shift 2; }
    case "${*: -1}" in
        */neoforge/maven-metadata.xml)
            case "${neo_fixture:-valid}" in
                tls) printf '\n000'; return 35 ;;
                timeout) printf '\n000'; return 28 ;;
                malformed) printf '%s' '<metadata><versioning>'; ;;
                absent) printf '%s' '<metadata><versioning><versions><version>21.8.1</version></versions></versioning></metadata>' ;;
                beta_only) printf '%s' '<metadata><versioning><versions><version>26.3.0.100-beta</version></versions></versioning></metadata>' ;;
                *)
                    setup_fixture_curl "$@" || return "$?"
                    ;;
            esac ;;
        */neoforge/*-installer.jar.sha1)
            case "${neo_fixture:-valid}" in
                missing_artifact) [[ ${exact} != yes ]] || printf '\n404'; return 22 ;;
                invalid_artifact) printf '%s' invalid ;;
                *) setup_fixture_curl "$@" || return "$?" ;;
            esac ;;
        *)
            response="$(setup_fixture_curl "$@")" || return "$?"
            printf '%s' "${response}" ;;
    esac
    if [[ ${exact} == yes ]]; then printf '\n200'; fi
}
ordinary="$(resolve_setup_java_runtime neoforge pinned 26.3)"
matrix="$(resolve_switch_matrix_java_release neoforge 26.3)"
jq -e --argjson ordinary "${ordinary}" '.outcome == "AVAILABLE" and .runtime == $ordinary and .runtime.loader == "26.3.0.99"' <<< "${matrix}" >/dev/null
jq -e '.outcome == "UNSUPPORTED" and (has("runtime") | not)' \
    <<< "$(neo_fixture=absent resolve_switch_matrix_java_release neoforge 26.3)" >/dev/null
neo_fixture=beta_only reject resolve_setup_java_runtime neoforge pinned 26.3
jq -e '.outcome == "NO_ELIGIBLE_STABLE_ARTIFACT" and (has("runtime") | not)' \
    <<< "$(neo_fixture=beta_only resolve_switch_matrix_java_release neoforge 26.3)" >/dev/null
for failure in tls timeout malformed missing_artifact invalid_artifact; do
    case "${failure}" in
        tls) reason=publisher_request_failed ;;
        timeout) reason=publisher_request_timeout ;;
        malformed|invalid_artifact) reason=publisher_response_invalid ;;
        missing_artifact) reason=publisher_selection_unverified ;;
    esac
    neo_fixture=${failure} reject resolve_setup_java_runtime neoforge pinned 26.3
    jq -e --arg reason "${reason}" '.outcome == "UNVERIFIED" and .verification == $reason' \
        <<< "$(neo_fixture=${failure} resolve_switch_matrix_java_release neoforge 26.3)" >/dev/null
done

# Latest/Specific opt-in allows prerelease loaders for NeoForge and Fabric while
# still preferring stable loaders whenever available.
jq -e '.game == "26.3" and .loader == "26.3.0.99" and (has("channel") | not)' \
    <<< "$(JV_ALLOW_PRERELEASE_LOADER=1 resolve_setup_java_runtime neoforge pinned 26.3)" >/dev/null
curl() {
    local exact=no response
    [[ ${1:-} != --write-out ]] || { exact=yes; shift 2; }
    case "${*: -1}" in
        */neoforge/maven-metadata.xml)
            case "${neo_fixture:-}" in
                beta_only) printf '%s' '<metadata><versioning><versions><version>26.3.0.9-beta</version><version>26.3.0.100-beta</version></versions></versioning></metadata>' ;;
                alpha_only) printf '%s' '<metadata><versioning><versions><version>26.3.0.2-alpha.1</version><version>26.3.0.2-alpha.10</version></versions></versioning></metadata>' ;;
                *) setup_fixture_curl "$@" || return "$?" ;;
            esac ;;
        */neoforge/26.3.0.100-beta/*-installer.jar.sha1|*/neoforge/26.3.0.2-alpha.10/*-installer.jar.sha1)
            printf '%s' aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa ;;
        https://meta.fabricmc.net/v2/versions/loader/26.3)
            printf '%s' '[{"loader":{"version":"0.20.0-beta.1","stable":false}}]' ;;
        https://meta.fabricmc.net/v2/versions/loader/26.3/0.20.0-beta.1/server/json)
            printf '%s' '{"inheritsFrom":"26.3","mainClass":"net.fabricmc.loader.impl.launch.knot.KnotServer","libraries":[{"name":"net.fabricmc:fabric-loader:0.20.0-beta.1"}]}' ;;
        *)
            response="$(setup_fixture_curl "$@")" || return "$?"
            printf '%s' "${response}" ;;
    esac
    if [[ ${exact} == yes ]]; then printf '\n200'; fi
}
jq -e '.game == "26.3" and .loader == "26.3.0.100-beta" and .channel == "BETA"' \
    <<< "$(neo_fixture=beta_only JV_ALLOW_PRERELEASE_LOADER=1 resolve_setup_java_runtime neoforge pinned 26.3)" >/dev/null
jq -e '.game == "26.3" and .loader == "26.3.0.2-alpha.10" and .channel == "ALPHA"' \
    <<< "$(neo_fixture=alpha_only JV_ALLOW_PRERELEASE_LOADER=1 resolve_setup_java_runtime neoforge pinned 26.3)" >/dev/null
reject resolve_setup_java_runtime fabric pinned 26.3
jq -e '.game == "26.3" and .loader == "0.20.0-beta.1" and .channel == "BETA"' \
    <<< "$(JV_ALLOW_PRERELEASE_LOADER=1 resolve_setup_java_runtime fabric pinned 26.3)" >/dev/null

# A Switch lookup retries the same publisher request once for transient HTTP
# failures. An authoritative 404 returns immediately.
publisher_attempts="$(mktemp)"
trap 'rm -f -- "${publisher_attempts}"' EXIT
curl() {
    printf 'attempt\n' >> "${publisher_attempts}"
    if [[ ${response_kind} == missing ]]; then printf '\n404'; return 22; fi
    if [[ $(wc -l < "${publisher_attempts}") == 1 ]]; then printf '\n503'; return 22; fi
    printf '{"verified":true}\n200'
}
response_kind=transient
response="$(classify_exact_release=1 retry_exact_release_transport=1 java_exact_publisher_response -fsSL https://example.invalid/artifact)"
jq -e '.verified == true' <<< "${response}" >/dev/null
[[ $(wc -l < "${publisher_attempts}") == 2 ]]
: > "${publisher_attempts}"
response_kind=missing status=0
classify_exact_release=1 retry_exact_release_transport=1 java_exact_publisher_response -fsSL https://example.invalid/artifact || status=$?
[[ ${status} == 3 && $(wc -l < "${publisher_attempts}") == 1 ]]
