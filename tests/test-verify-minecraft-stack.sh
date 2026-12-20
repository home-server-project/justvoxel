#!/usr/bin/bash
set -euo pipefail
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fixture_dir="$(mktemp -d)"
trap 'rm -rf -- "${fixture_dir}"' EXIT
export DATA_PATH="${fixture_dir}/data" MINECRAFT_VERSION_MODE=recommended MINECRAFT_VERSION=26.2 BEDROCK_ENABLED=yes
mkdir -p "${DATA_PATH}/plugins/Geyser-Spigot"
printf 'auth-type: floodgate\n' > "${DATA_PATH}/plugins/Geyser-Spigot/config.yml"
cat > "${fixture_dir}/common.sh" <<'STUB'
require_root() { :; }
require_config() { :; }
JV_MAINTENANCE_LOCK="${DATA_PATH}/lock"
fixture_ownership() { [[ ${OWNERSHIP_FAIL:-no} != yes ]]; }
fixture_proxy() {
    [[ $# == 2 && $1 == ready && $2 == "${JV_INSTANCE_ID}" && ${PROXY_READY:-no} == yes ]]
}
systemctl() { [[ ${ACTIVE:-yes} == yes ]]; }
wait_for_rcon() {
    [[ ${ACTIVE:-yes} == yes ]] || return 2
    [[ ${READY:-yes} == yes ]]
}
sleep() { printf '%s\n' "$1" >> "${DATA_PATH}/sleeps"; }
session_id=06cfb682ddd8af5effcb62288b093e39d047cc8d10c885c66b2b261ca76453db
session_start="${SESSION_START:-2026-11-26T21:26:24.041767168-05:00}"
image_id=564597b966776244baa18d71a7bcc862663879eb93f24cc610b0bb6cb07702b0
timeout() {
    if [[ ${3:-} == podman && ${4:-} == logs ]]; then
        [[ $1 == --kill-after=2s && $2 == 15s ]] || return 1
        shift 2
        "$@" || return "$?"
        [[ ${SESSION_LOG_TIMEOUT:-no} != yes ]] || return 124
    else
        command timeout "$@"
    fi
}
podman() {
    if [[ $* == 'container inspect minecraft-jv-aaaaaa' || $* == 'container inspect minecraft' ]]; then
        [[ ${INSPECT_FAIL:-no} != yes ]] || return 125
        if [[ -v FINAL_INSPECT_JSON ]]; then
            if [[ -f ${DATA_PATH}/inspect-called ]]; then
                printf '%s\n' "${FINAL_INSPECT_JSON}"
                return
            fi
            touch "${DATA_PATH}/inspect-called"
        fi
        if [[ -v INSPECT_JSON ]]; then
            printf '%s\n' "${INSPECT_JSON}"
        else
            printf '[{"Id":"%s","State":{"Status":"running","Running":true,"StartedAt":"%s","FinishedAt":"0001-01-01T00:00:00Z"},"Image":"%s"}]\n' \
                "${session_id}" "${session_start}" "${image_id}"
        fi
        return
    fi
    if [[ $* == "inspect ${session_id} --format {{.Image}}" ]]; then
        printf '%s\n' "${image_id}"
        return
    fi
    if [[ $* == "image inspect ${image_id} --format {{.Digest}}" ]]; then
        printf '%s\n' "${IMAGE_DIGEST:-${JV_INSTANCE_IMAGE_DIGEST}}"
        return
    fi
    if [[ $1 == logs ]]; then
        case "$*" in
            "logs --since ${session_start} --tail 4096 ${session_id}")
                [[ ${NORMAL_LOADER_VERIFICATION:-no} != yes ]] || return 1
                ;;
            "logs --since ${session_start} ${session_id}")
                [[ ${NORMAL_LOADER_VERIFICATION:-no} == yes ]] || return 1
                ;;
            "logs ${session_id}")
                [[ -v PREVIOUS_SESSION_LOG ]] || return 1
                printf '%s\n' "${PREVIOUS_SESSION_LOG}"
                ;;
            *) return 1 ;;
        esac
        printf '%s\n' "${SESSION_LOG-Done (7.5s)! For help, type help}"
        if [[ ${LONG_SESSION_LOG:-no} == yes ]]; then
            awk 'BEGIN { for (i = 0; i < 5000; i++) print "[Server thread/INFO]: Later server activity" }'
        fi
        return
    fi
    [[ $1 == exec ]] || return 1
    if [[ ${REQUIRE_SESSION_ID:-no} == yes ]]; then [[ $2 == "${session_id}" ]] || return 1; fi
    if [[ $1 == exec && $3 == sh && $4 == -c ]]; then
        [[ ${NO_BEDROCK_LISTENER:-no} != yes ]]
        return
    fi
    case "${*: -1}" in
        --json)
            printf 'probe\n' >> "${DATA_PATH}/monitor-probes"
            if [[ ${MINECRAFT_SERVER_TYPE:-paper} =~ ^(forge|neoforge|fabric|quilt)$ ]]; then
                [[ $* == *'mc-monitor status --timeout 5s --json' ]] || { echo 'Missing bounded mod-loader probe timeout' >&2; return 1; }
            fi
            [[ ${MONITOR_FAIL:-no} != yes ]] || return 1
            (( $(wc -l < "${DATA_PATH}/monitor-probes") > ${MONITOR_FAILURES:-0} )) || return 1
            printf '%s' "${MONITOR_RESPONSE}"
            ;;
        list) [[ ${LIST_FAIL:-no} != yes ]] || return 1; printf 'There are 0 of a max of 10 players online' ;;
        version) [[ ${VERSION_FAIL:-no} != yes ]] || return 1; [[ ${MINECRAFT_SERVER_TYPE:-paper} != vanilla ]] || { echo 'Unexpected Vanilla version command' >&2; return 1; }; if [[ ${TRANSIENT:-no} == yes ]]; then
            count=$(cat "${DATA_PATH}/probes" 2>/dev/null || printf 0)
            printf '%s' "$((count + 1))" > "${DATA_PATH}/probes"
            if (( count < ${TRANSIENT_COUNT:-1} )); then printf '%s' "${TRANSIENT_RESPONSE:-Checking version, please wait...}"; return 0; fi
        fi; printf '%s' "${VERSION_RESPONSE:-This server is running Paper version 26.2-19-main (Implementing API version 26.2-R0.1-SNAPSHOT)}" ;;
        plugins) case "${MINECRAFT_SERVER_TYPE:-paper}" in paper|purpur|pufferfish|leaf) ;; *) echo 'Unexpected plugins command' >&2; return 1 ;; esac; printf '%s' "${PLUGIN_RESPONSE:-Plugins (3): Geyser-Spigot, floodgate, ViaVersion}" ;;
        'geyser version')
            printf 'geyser\n' >> "${DATA_PATH}/geyser-probes"
            printf '%s' "${GEYSER_RESPONSE-This server is running Geyser version fixture}"
            [[ ${GEYSER_FAIL:-no} != yes ]]
            ;;
        *) return 1 ;;
    esac
}
STUB
sed -e "s|^source /usr/libexec/justvoxel/mjust/common.sh$|source ${fixture_dir}/common.sh|" \
    -e "s|^    source /usr/libexec/justvoxel/mjust/instance-context.sh$|    source ${fixture_dir}/instance-context.sh|" \
    -e "s|/usr/libexec/justvoxel/mjust/managed-crossplay-mod-ownership|fixture_ownership|g" \
    -e "s|/usr/libexec/justvoxel/mjust/managed-crossplay-proxy.py|fixture_proxy|g" \
    -e "s|/etc/justvoxel/instances|${fixture_dir}/instances|g" \
    "${repo_root}/mjust/libexec/verify-minecraft-stack" > "${fixture_dir}/verify"
bash "${fixture_dir}/verify" 26.2
VERSION_RESPONSE='This server is running Paper (MC: 26.2)' bash "${fixture_dir}/verify" 26.2
for failure in 'ACTIVE=no' 'READY=no' 'VERSION_RESPONSE=Unknown command' 'VERSION_RESPONSE=This server is running Paper version 26.3-19-main' 'PLUGIN_RESPONSE=Plugins (1): OtherPlugin' 'GEYSER_RESPONSE=Unknown command'; do
    if env "${failure}" bash "${fixture_dir}/verify" 26.2; then echo "Invalid runtime accepted: ${failure}" >&2; exit 1; fi
done
printf 'auth-type: online\n' > "${DATA_PATH}/plugins/Geyser-Spigot/config.yml"
if bash "${fixture_dir}/verify" 26.2; then echo 'Unverified authentication accepted' >&2; exit 1; fi

MINECRAFT_SERVER_TYPE=purpur BEDROCK_ENABLED=no VERSION_RESPONSE='This server is running Purpur version 26.2-19-main' bash "${fixture_dir}/verify" 26.2
(
    export BEDROCK_ENABLED=no
    verify_banner() {
        MINECRAFT_SERVER_TYPE="$1" MINECRAFT_VERSION="$2" VERSION_RESPONSE="$3" bash "${fixture_dir}/verify"
    }
    verify_banner leaf 26.3 'This server is running Leaf version 26.3-39-ver/26.3@dde98e9 (2026-11-27T21:38:20Z) (Implementing API version 26.3.build.39-alpha)'
    verify_banner pufferfish 1.21.8 'This server is running Pufferfish version 1.21.8-42-main (Implementing API version 1.21.8-R0.1-SNAPSHOT)'
    verify_banner paper 30.7.2 'This server is running Paper version 30.7.2-81-main'
    verify_banner purpur 28.4 'This server is running Purpur version 28.4-2660-ver/28.4'
    verify_banner purpur 1.20.4 $'This server is running Purpur version git-Purpur-2176 (MC: 1.20.4) (Implementing API version 1.20.4-R0.1-SNAPSHOT)\nA newer build is available.'
    verify_banner pufferfish 27.5 'This server is running Pufferfish (MC: 27.5)'
    verify_banner paper 27.6 'This server is running Paper Minecraft version 27.6 (Implementing API version 27.6-R0.1-SNAPSHOT)'
    verify_banner leaf LATEST 'This server is running Leaf version 28.1-44-ver/28.1'

    expect_banner_failure() {
        local diagnostic="$1" response="$2" status=0
        verify_banner leaf 26.3 "${response}" 2>"${fixture_dir}/version-error" || status=$?
        if [[ ${status} != 1 ]] || ! grep -Fxq "ERROR: Minecraft ${diagnostic}." "${fixture_dir}/version-error"; then
            printf 'Unexpected verification result (%s) for %s\n' "${status}" "${response}" >&2
            cat "${fixture_dir}/version-error" >&2
            exit 1
        fi
    }
    expect_banner_failure 'is not running the selected game version' 'This server is running Leaf version 26.2-39-main'
    expect_banner_failure 'is not running the selected game version' 'This server is running Leaf version 26.30-39-main'
    expect_banner_failure 'is not running the selected game version' 'This server is running Leaf version 26.3-rc1-39-main'
    expect_banner_failure 'is not running the selected game version' 'This server is running Leaf (MC: 26.30)'
    expect_banner_failure 'is not running the selected server software' $'This server is running Paper version 26.3-39-main\nUpdate available: Leaf version 26.3-42-main'
    expect_banner_failure 'is not running the selected game version' $'This server is running Leaf (MC: 26.2)\nUpdate available: Leaf version 26.3-42-main (MC: 26.3)'
    expect_banner_failure 'is not running the selected game version' 'This server is running Leaf version 26.2-39-main. Update available: Minecraft version 26.3 (MC: 26.3)'
    expect_banner_failure 'is not running the selected game version' 'This server is running Leaf version 26.2-39-main (Implementing API version 26.3.build.39-alpha)'
    expect_banner_failure 'version response could not be verified' 'This server is running Leaf (MC: 26.3'
    expect_banner_failure 'version response could not be verified' 'This server is running Leaf version 26.3-39-main (MC: unknown)'
    expect_banner_failure 'version response could not be verified' $'Checking for updates...\nThis server is running Leaf version 26.3-39-main'
)
cat > "${fixture_dir}/instance-context.sh" <<'STUB'
jv_load_instance() {
    [[ $1 == jv-aaaaaa ]] || return 1
    JV_INSTANCE_ID=$1
    JV_INSTANCE_CONTAINER=minecraft-$1
    JV_INSTANCE_UNIT=minecraft-$1.service
    JV_NETWORK_MEMBER=no
}
STUB
printf 'auth-type: floodgate\n' > "${DATA_PATH}/plugins/Geyser-Spigot/config.yml"
(
    export MINECRAFT_VERSION=26.3 MINECRAFT_SERVER_TYPE=purpur
    export VERSION_RESPONSE='This server is running Purpur version 26.3-2660 (MC: 26.3)'
    clone_verify() { bash "${fixture_dir}/verify" --instance jv-aaaaaa --switch-clone "$@"; }
    BEDROCK_ENABLED=no PLUGIN_RESPONSE='Plugins (0):' clone_verify 26.3
    BEDROCK_ENABLED=no PLUGIN_RESPONSE='Plugins (0):' clone_verify LATEST
    if BEDROCK_ENABLED=no VERSION_RESPONSE='This server is running Purpur version 26.2-2660 (MC: 26.2)' \
        SESSION_LOG=$'Starting minecraft server version 26.2\nDone (7.5s)! For help, type help' clone_verify LATEST; then
        echo 'Switch accepted a session version that disagrees with the committed exact definition' >&2; exit 1
    fi
    BEDROCK_ENABLED=no PLUGIN_RESPONSE='Plugins (0):' \
        VERSION_RESPONSE='This server is running Purpur version 26.3-2660-ver/26.3' clone_verify 26.3
    BEDROCK_ENABLED=yes clone_verify 26.3
    for plugins in 'Plugins (0):' 'Plugins (2): Geyser-Spigot, floodgate' 'Plugins (3): §cGeyser-Spigot, floodgate, ViaVersion'; do
        if BEDROCK_ENABLED=yes PLUGIN_RESPONSE="${plugins}" clone_verify 26.3; then
            echo 'Cross-play clone accepted an incomplete or disabled plugin stack' >&2; exit 1
        fi
    done
    if BEDROCK_ENABLED=yes NO_BEDROCK_LISTENER=yes clone_verify 26.3; then
        echo 'Switch accepted a cross-play stack without its UDP listener' >&2; exit 1
    fi
    if BEDROCK_ENABLED=yes GEYSER_RESPONSE='Unknown command' clone_verify 26.3; then
        echo 'Cross-play clone accepted an invalid Geyser version response' >&2; exit 1
    fi
    for failure in 'ACTIVE=no' 'READY=no' 'LIST_FAIL=yes' \
        'VERSION_RESPONSE=This server is running Purpur (MC: 26.30)' \
        'VERSION_RESPONSE=This server is running Paper (MC: 26.3) compatible with Purpur'; do
        if env BEDROCK_ENABLED=no "${failure}" bash "${fixture_dir}/verify" --instance jv-aaaaaa --switch-clone 26.3; then
            echo "Invalid Java-only clone runtime accepted: ${failure}" >&2; exit 1
        fi
    done
)
# The Podman 6.1.4 inspect array uses an RFC3339Nano string under State.
(
    export MINECRAFT_SERVER_TYPE=vanilla MINECRAFT_VERSION=26.3 BEDROCK_ENABLED=no REQUIRE_SESSION_ID=yes
    export MONITOR_RESPONSE='{"host":"localhost","port":25565,"server_info":{"version":{"name":"26.3","protocol":776},"players":{"max":1,"online":0}}}'
    printf -v digest 'sha256:%064d' 1
    export JV_INSTANCE_IMAGE_DIGEST="${digest}"
    verify_switch() { bash "${fixture_dir}/verify" --instance jv-aaaaaa --switch 26.3; }
    expect_switch_failure() {
        local expected="$1" status=0
        shift
        rm -f "${DATA_PATH}/inspect-called"
        env "$@" bash "${fixture_dir}/verify" --instance jv-aaaaaa --switch 26.3 || status=$?
        if [[ ${status} != "${expected}" ]]; then
            echo "Expected Switch verification exit ${expected}, got ${status}" >&2
            exit 1
        fi
    }
    for started in '2026-11-26T21:26:24.041767168-05:00' '2026-11-27T02:26:24Z' \
        '2026-11-27T02:26:24.1Z' '2026-11-27T02:26:24.041+00:00'; do
        SESSION_START="${started}" verify_switch
    done

    id=06cfb682ddd8af5effcb62288b093e39d047cc8d10c885c66b2b261ca76453db
    replacement=af45ca8e00194d6e94b323c069a9f99c200ec93f8afd948c5b900dd88ce31dbe
    started='2026-11-26T21:26:24.041767168-05:00'
    inspect_record() {
        printf '{"Id":"%s","State":{"Running":%s,"StartedAt":"%s"}}' "$1" "$2" "$3"
    }
    record="$(inspect_record "${id}" true "${started}")"
    expect_switch_failure 43 "FINAL_INSPECT_JSON=[$(inspect_record "${replacement}" true "${started}")]"
    expect_switch_failure 43 "FINAL_INSPECT_JSON=[$(inspect_record "${id}" true '2026-11-26T21:26:25.041767168-05:00')]"
    expect_switch_failure 43 "FINAL_INSPECT_JSON=[$(inspect_record "${id}" false "${started}")]"
    MINECRAFT_SERVER_TYPE=spigot VERSION_RESPONSE='This server is running CraftBukkit version fixture-Spigot-build (MC: 26.3)' \
        verify_switch
    expect_switch_failure 43 MINECRAFT_SERVER_TYPE=spigot \
        'VERSION_RESPONSE=This server is running CraftBukkit version fixture-Spigot-build (MC: 26.3)' \
        "FINAL_INSPECT_JSON=[$(inspect_record "${replacement}" true "${started}")]"
    expect_switch_failure 41 INSPECT_FAIL=yes
    expect_switch_failure 51 ACTIVE=no
    expect_switch_failure 49 READY=no
    for invalid in 'not JSON' '[]' "[${record},${record}]" "[${record}] [${record}]" \
        "[$(inspect_record "${id}" false "${started}")]"; do
        expect_switch_failure 41 "INSPECT_JSON=${invalid}"
    done
    expect_switch_failure 41 'FINAL_INSPECT_JSON=not JSON'
    expect_switch_failure 42 "INSPECT_JSON=[{\"Id\":\"${id}\",\"State\":{\"Running\":true}}]"
    expect_switch_failure 42 "FINAL_INSPECT_JSON=[{\"Id\":\"${id}\",\"State\":{\"Running\":true}}]"
    expect_switch_failure 42 "INSPECT_JSON=[$(inspect_record "${id:0:12}" true "${started}")]"
    for invalid in '' '2026-11-26 21:26:24.041767168 -0500 EST' '2026-02-30T21:26:24Z' \
        '2026-11-26T21:26:24' '2026-11-26T21:26:24-0500' '0001-01-01T00:00:00Z'; do
        expect_switch_failure 42 "INSPECT_JSON=[$(inspect_record "${id}" true "${invalid}")]"
    done
    expect_switch_failure 44 SESSION_LOG=
    printf -v wrong_digest 'sha256:%064d' 2
    expect_switch_failure 45 "IMAGE_DIGEST=${wrong_digest}"
    expect_switch_failure 46 MONITOR_FAIL=yes
    expect_switch_failure 47 'MONITOR_RESPONSE={"server_info":{"version":{"name":"26.2"}}}'
    expect_switch_failure 49 LIST_FAIL=yes
)
# Copied latest.log may describe an earlier successful session. Only the
# selected active container's new session can prove this startup.
mkdir -p "${DATA_PATH}/logs"
printf '%s\n' 'Loading Minecraft 26.3 with Fabric Loader 0.18.4' 'Done (3.0s)! For help, type help' > "${DATA_PATH}/logs/latest.log"
(
    export MINECRAFT_SERVER_TYPE=fabric MINECRAFT_VERSION=26.3 MINECRAFT_LOADER_VERSION=0.18.4 BEDROCK_ENABLED=no
    export MONITOR_RESPONSE='{"server_info":{"version":{"name":"26.3"}}}'
    export SESSION_LOG=$'Loading Minecraft 26.3 with Fabric Loader 0.18.4\nDone (3.0s)! For help, type help'
    bash "${fixture_dir}/verify" --instance jv-aaaaaa --switch 26.3
    for stale in '' 'Done (3.0s)! For help, type help' $'Loading Minecraft 26.3 with Fabric Loader 0.18.40\nDone (3.0s)! For help, type help'; do
        rm -f "${DATA_PATH}/monitor-probes"
        if SESSION_LOG="${stale}" bash "${fixture_dir}/verify" --instance jv-aaaaaa --switch 26.3; then
            echo 'Switch used copied or nonmatching startup evidence' >&2; exit 1
        fi
    done
)
MINECRAFT_SERVER_TYPE=vanilla BEDROCK_ENABLED=no MONITOR_RESPONSE='{"server_info":{"version":{"name":"26.2"}}}' bash "${fixture_dir}/verify" 26.2
for response in '{"server_info":{"version":{"name":"26.3"}}}' '{}' 'not JSON'; do
    if MINECRAFT_SERVER_TYPE=vanilla BEDROCK_ENABLED=no MONITOR_RESPONSE="${response}" bash "${fixture_dir}/verify" 26.2; then
        echo 'Invalid Vanilla status accepted' >&2; exit 1
    fi
done

# Probe state is stored in files because version runs in a command substitution.
for software in paper purpur; do
    rm -f "${DATA_PATH}/probes" "${DATA_PATH}/sleeps"
    TRANSIENT=yes MINECRAFT_SERVER_TYPE="${software}" BEDROCK_ENABLED=no \
        VERSION_RESPONSE="This server is running ${software^} version 26.2-19-main" bash "${fixture_dir}/verify" 26.2
    [[ $(cat "${DATA_PATH}/probes") == 2 && $(cat "${DATA_PATH}/sleeps") == 3 ]]
done
for software in paper purpur; do
    for response in "This server is running Spigot (MC: 26.2)" "This server is running ${software^} (MC: 26.3)"; do
        rm -f "${DATA_PATH}/probes"
        if TRANSIENT=yes MINECRAFT_SERVER_TYPE="${software}" BEDROCK_ENABLED=no \
            VERSION_RESPONSE="${response}" bash "${fixture_dir}/verify" 26.2; then
            echo 'Invalid response after transient accepted' >&2; exit 1
        fi
    done
    # Exhaust the same bounded wait, then verify the running version locally.
    printf 'auth-type: floodgate\n' > "${DATA_PATH}/plugins/Geyser-Spigot/config.yml"
    for expected in 26.2 26.3 LATEST; do
        reported_version="${expected}"
        [[ ${expected} != LATEST ]] || reported_version=26.3
        rm -f "${DATA_PATH}/probes" "${DATA_PATH}/sleeps"
        TRANSIENT=yes TRANSIENT_COUNT=100 MINECRAFT_SERVER_TYPE="${software}" \
            MONITOR_RESPONSE="{\"server_info\":{\"version\":{\"name\":\"${software^} ${reported_version}\",\"protocol\":776}}}" bash "${fixture_dir}/verify" "${expected}"
        [[ $(cat "${DATA_PATH}/probes") == 21 && $(wc -l < "${DATA_PATH}/sleeps") == 20 ]]
    done
    # Reproduce the real ANSI-styled transient response, including terminal whitespace.
    for response in $'\033[37m\033[3mChecking version, please wait...\033[0m' $' \r\n\033[37m\033[3mChecking version, please wait...\r\n\033[0m\t '; do
        rm -f "${DATA_PATH}/probes" "${DATA_PATH}/sleeps"
        TRANSIENT=yes TRANSIENT_COUNT=100 TRANSIENT_RESPONSE="${response}" MINECRAFT_SERVER_TYPE="${software}" \
            MONITOR_RESPONSE="{\"server_info\":{\"version\":{\"name\":\"${software^} 26.2\"}}}" bash "${fixture_dir}/verify" 26.2
        [[ $(cat "${DATA_PATH}/probes") == 21 && $(wc -l < "${DATA_PATH}/sleeps") == 20 ]]
    done
    # Formatting removal must not turn extra response content into the exact transient.
    for response in $'\033[37m\033[3mChecking version, please wait... unexpected\033[0m' $'\033[37m\033[3mWarning: Checking version, please wait...\033[0m'; do
        rm -f "${DATA_PATH}/probes" "${DATA_PATH}/sleeps" "${DATA_PATH}/monitor-probes"
        if TRANSIENT=yes TRANSIENT_COUNT=100 TRANSIENT_RESPONSE="${response}" MINECRAFT_SERVER_TYPE="${software}" \
            MONITOR_RESPONSE="{\"server_info\":{\"version\":{\"name\":\"${software^} 26.2\"}}}" bash "${fixture_dir}/verify" 26.2; then
            echo 'ANSI-formatted non-transient response accepted' >&2; exit 1
        fi
        [[ $(cat "${DATA_PATH}/probes") == 1 && ! -e ${DATA_PATH}/sleeps && ! -e ${DATA_PATH}/monitor-probes ]]
    done
    wrong_software=Paper
    [[ ${software} != paper ]] || wrong_software=Purpur
    for response in "{\"server_info\":{\"version\":{\"name\":\"${software^} 26.2\"}}}" \
        "{\"server_info\":{\"version\":{\"name\":\"${wrong_software} 26.3\"}}}" \
        '{"server_info":{"version":{"name":"Spigot 26.3"}}}' \
        '{"server_info":{"version":{"name":"26.3"}}}' \
        "{\"server_info\":{\"version\":{\"name\":\"${software^} 26.3 extra\"}}}" \
        "{\"server_info\":{\"version\":{\"name\":\"${software^}  26.3\"}}}" \
        "{\"server_info\":{\"version\":{\"name\":\"${software^} 26.3\\n\"}}}" \
        'not JSON' '{}' '{"server_info":{"version":{}}}' \
        '{"server_info":{"version":{"name":""}}}' '{"server_info":{"version":{"name":26.3}}}'; do
        rm -f "${DATA_PATH}/probes" "${DATA_PATH}/sleeps"
        if TRANSIENT=yes TRANSIENT_COUNT=100 MINECRAFT_SERVER_TYPE="${software}" \
            MONITOR_RESPONSE="${response}" bash "${fixture_dir}/verify" 26.3; then
            echo 'Invalid fallback status accepted' >&2; exit 1
        fi
        [[ $(cat "${DATA_PATH}/probes") == 21 && $(wc -l < "${DATA_PATH}/sleeps") == 20 ]]
    done
    for failure in 'MONITOR_FAIL=yes' 'PLUGIN_RESPONSE=Plugins (1): OtherPlugin' 'PLUGIN_RESPONSE=Plugins (1): ViaVersion' 'GEYSER_RESPONSE=Unknown command' 'VERSION_FAIL=yes' 'ACTIVE=no' 'READY=no'; do
        rm -f "${DATA_PATH}/probes"
        if env "${failure}" TRANSIENT=yes TRANSIENT_COUNT=100 MINECRAFT_SERVER_TYPE="${software}" \
            MONITOR_RESPONSE="{\"server_info\":{\"version\":{\"name\":\"${software^} 26.2\"}}}" bash "${fixture_dir}/verify" 26.2; then
            echo "Invalid fallback runtime accepted: ${failure}" >&2; exit 1
        fi
    done
    for response in 'Unknown command' 'This server is running Spigot (MC: 26.2)' "This server is running ${software^} (MC: 26.3)" 'Checking version, please wait... unexpected'; do
        if MINECRAFT_SERVER_TYPE="${software}" VERSION_RESPONSE="${response}" \
            MONITOR_RESPONSE="{\"server_info\":{\"version\":{\"name\":\"${software^} 26.2\"}}}" bash "${fixture_dir}/verify" 26.2; then
            echo 'Completed invalid response bypassed by fallback' >&2; exit 1
        fi
    done
    for response in '{}' 'not JSON' '{"server_info":{"version":{"name":""}}}' \
        '{"server_info":{"version":{"name":26.3}}}' '{"server_info":{"version":{"name":"Spigot 26.3"}}}' \
        "{\"server_info\":{\"version\":{\"name\":\"${wrong_software} 26.3\"}}}"; do
        rm -f "${DATA_PATH}/probes"
        if TRANSIENT=yes TRANSIENT_COUNT=100 MINECRAFT_SERVER_TYPE="${software}" \
            MONITOR_RESPONSE="${response}" bash "${fixture_dir}/verify" LATEST; then
            echo 'Invalid LATEST fallback accepted' >&2; exit 1
        fi
    done
done
# New types verify native software and loader evidence without managed plugins.
MINECRAFT_SERVER_TYPE=spigot BEDROCK_ENABLED=no \
    VERSION_RESPONSE='This server is running CraftBukkit version fixture-Spigot-build (MC: 1.21.1)' \
    bash "${fixture_dir}/verify" 1.21.1
if MINECRAFT_SERVER_TYPE=spigot BEDROCK_ENABLED=no \
    VERSION_RESPONSE='This server is running Paper (MC: 1.21.1)' bash "${fixture_dir}/verify" 1.21.1; then
    echo 'Spigot accepted another implementation' >&2; exit 1
fi
mkdir -p "${DATA_PATH}/logs"
export NORMAL_LOADER_VERIFICATION=yes REQUIRE_SESSION_ID=yes
: > "${DATA_PATH}/logs/latest.log"
for software in forge neoforge fabric quilt; do
    loader=0.16.10
    case "${software}" in
        fabric) marker="Loading Minecraft 1.21.1 with Fabric Loader ${loader}" ;;
        quilt) marker="Loading Minecraft 1.21.1 with Quilt Loader ${loader}" ;;
        forge) marker="Forge mod loading, version ${loader}, for MC 1.21.1" ;;
        neoforge) marker="NeoForge mod loading, version ${loader}, for MC 1.21.1" ;;
    esac
    export SESSION_LOG="[main/INFO]: ${marker}"
    printf '%s\n' "${SESSION_LOG}" > "${DATA_PATH}/logs/archived.log"
    MINECRAFT_SERVER_TYPE="${software}" MINECRAFT_LOADER_VERSION="${loader}" BEDROCK_ENABLED=no \
        MONITOR_RESPONSE='{"server_info":{"version":{"name":"1.21.1"}}}' bash "${fixture_dir}/verify" --instance jv-aaaaaa 1.21.1
    # RCON is already ready, but status can lag behind mod-loader startup.
    rm -f "${DATA_PATH}/monitor-probes" "${DATA_PATH}/sleeps"
    READY=yes MONITOR_FAILURES=2 MINECRAFT_SERVER_TYPE="${software}" MINECRAFT_LOADER_VERSION="${loader}" BEDROCK_ENABLED=no \
        MONITOR_RESPONSE='{"server_info":{"version":{"name":"1.21.1"}}}' bash "${fixture_dir}/verify" 1.21.1
    [[ $(wc -l < "${DATA_PATH}/monitor-probes") == 3 && $(wc -l < "${DATA_PATH}/sleeps") == 2 ]]
    [[ $(sort -u "${DATA_PATH}/sleeps") == 2 ]]
    rm -f "${DATA_PATH}/monitor-probes" "${DATA_PATH}/sleeps"
    if READY=yes MONITOR_FAIL=yes MINECRAFT_SERVER_TYPE="${software}" MINECRAFT_LOADER_VERSION="${loader}" BEDROCK_ENABLED=no \
        bash "${fixture_dir}/verify" 1.21.1 2>"${fixture_dir}/status-error"; then
        echo 'Unavailable mod-loader status accepted' >&2; exit 1
    fi
    [[ $(wc -l < "${DATA_PATH}/monitor-probes") == 8 && $(wc -l < "${DATA_PATH}/sleeps") == 7 ]]
    [[ $(sort -u "${DATA_PATH}/sleeps") == 2 ]]
    grep -Fxq 'ERROR: Minecraft status probe did not become ready after RCON.' "${fixture_dir}/status-error"
    # A successful probe still requires a valid version; it is not retried.
    for response in '{}' 'not JSON' '{"server_info":{"version":{"name":""}}}'; do
        rm -f "${DATA_PATH}/monitor-probes" "${DATA_PATH}/sleeps"
        if MINECRAFT_SERVER_TYPE="${software}" MINECRAFT_LOADER_VERSION="${loader}" BEDROCK_ENABLED=no \
            MONITOR_RESPONSE="${response}" bash "${fixture_dir}/verify" 1.21.1 2>"${fixture_dir}/status-error"; then
            echo 'Invalid mod-loader status accepted' >&2; exit 1
        fi
        [[ $(wc -l < "${DATA_PATH}/monitor-probes") == 1 && ! -e ${DATA_PATH}/sleeps ]]
        grep -Fxq 'ERROR: Minecraft status version is invalid or missing.' "${fixture_dir}/status-error"
    done
    for bad_loader in '' 0.16.1 0.16.11; do
        if MINECRAFT_SERVER_TYPE="${software}" MINECRAFT_LOADER_VERSION="${bad_loader}" BEDROCK_ENABLED=no \
            MONITOR_RESPONSE='{"server_info":{"version":{"name":"1.21.1"}}}' bash "${fixture_dir}/verify" 1.21.1; then
            echo 'Unverified loader accepted' >&2; exit 1
        fi
    done
    if MINECRAFT_SERVER_TYPE="${software}" MINECRAFT_LOADER_VERSION="${loader}" BEDROCK_ENABLED=no \
        MONITOR_RESPONSE='{"server_info":{"version":{"name":"1.21.10"}}}' bash "${fixture_dir}/verify" 1.21.1; then
        echo 'Wrong game version accepted' >&2; exit 1
    fi
    for evidence in '' "${marker/1.21.1/1.21.10}" "Loading Minecraft 1.21.1 with Another Loader ${loader}"; do
        if SESSION_LOG="${evidence}" MINECRAFT_SERVER_TYPE="${software}" MINECRAFT_LOADER_VERSION="${loader}" BEDROCK_ENABLED=no \
            MONITOR_RESPONSE='{"server_info":{"version":{"name":"1.21.1"}}}' bash "${fixture_dir}/verify" 1.21.1; then
            echo "Invalid ${software} startup evidence accepted: ${evidence}" >&2; exit 1
        fi
    done
done
(
    export MINECRAFT_SERVER_TYPE=fabric MINECRAFT_VERSION=26.3 MINECRAFT_LOADER_VERSION=0.20.1 BEDROCK_ENABLED=no
    export MONITOR_RESPONSE='{"server_info":{"version":{"name":"26.3"}}}'
    export SESSION_LOG='[23:54:55] [main/INFO]: Loading Minecraft 26.3 with Fabric Loader 0.20.1'
    export SESSION_START='2026-11-26T18:54:15.041767168-05:00'
    verify_fabric() { bash "${fixture_dir}/verify" --instance jv-aaaaaa; }
    LONG_SESSION_LOG=yes verify_fabric
    # A matching line retained by Podman from a prior start cannot prove this session.
    printf '%s\n' "${SESSION_LOG}" > "${DATA_PATH}/logs/latest.log"
    if PREVIOUS_SESSION_LOG="${SESSION_LOG}" SESSION_LOG= verify_fabric; then
        echo 'Previous-session Fabric startup evidence accepted' >&2; exit 1
    fi
    : > "${DATA_PATH}/logs/latest.log"
    for failure in SESSION_LOG_TIMEOUT=yes LIST_FAIL=yes SESSION_START='invalid'; do
        if env "${failure}" bash "${fixture_dir}/verify" --instance jv-aaaaaa; then
            echo "Fabric verification accepted ${failure}" >&2; exit 1
        fi
    done
    id=06cfb682ddd8af5effcb62288b093e39d047cc8d10c885c66b2b261ca76453db
    replacement=af45ca8e00194d6e94b323c069a9f99c200ec93f8afd948c5b900dd88ce31dbe
    for final in "${id}|2026-11-26T18:54:16.041767168-05:00" "${replacement}|${SESSION_START}"; do
        IFS='|' read -r final_id final_start <<< "${final}"
        rm -f "${DATA_PATH}/inspect-called"
        if FINAL_INSPECT_JSON="[{\"Id\":\"${final_id}\",\"State\":{\"Running\":true,\"StartedAt\":\"${final_start}\"}}]" verify_fabric; then
            echo 'Fabric verification accepted a container restart or replacement' >&2; exit 1
        fi
    done
)
# Geyser mod commands can succeed with empty or nonstandard RCON responses.
for software in fabric neoforge; do
    platform=Geyser-Fabric
    marker='Loading Minecraft 1.21.1 with Fabric Loader 0.16.10'
    if [[ ${software} == neoforge ]]; then
        platform=Geyser-NeoForge
        marker='NeoForge mod loading, version 0.16.10, for MC 1.21.1'
    fi
    mkdir -p "${DATA_PATH}/config/${platform}"
    verify_crossplay_mod() {
        env JV_INSTANCE_ID=jv-aaaaaa MINECRAFT_SERVER_TYPE="${software}" MINECRAFT_LOADER_VERSION=0.16.10 BEDROCK_ENABLED=yes \
            MONITOR_RESPONSE='{"server_info":{"version":{"name":"1.21.1"}}}' GEYSER_RESPONSE= SESSION_LOG="${marker}" \
            "$@" bash "${fixture_dir}/verify" "${verify_args[@]}" 1.21.1
    }
    for mode in normal content-install; do
        verify_args=()
        if [[ ${mode} == content-install ]]; then verify_args=(--content-install); fi
        printf 'auth-type: floodgate\n' > "${DATA_PATH}/config/${platform}/config.yml"
        for response in '' 'Información del puente: edición actual'; do
            rm -f "${DATA_PATH}/geyser-probes"
            verify_crossplay_mod "GEYSER_RESPONSE=${response}"
            grep -Fxq 'geyser' "${DATA_PATH}/geyser-probes"
        done
        if verify_crossplay_mod GEYSER_FAIL=yes 2>"${fixture_dir}/geyser-error"; then
            echo "${software} ${mode} accepted a failed Geyser command" >&2; exit 1
        fi
        grep -Fxq 'ERROR: Geyser version query failed.' "${fixture_dir}/geyser-error"
        for failure in 'OWNERSHIP_FAIL=yes' 'ACTIVE=no' 'READY=no' 'LIST_FAIL=yes' 'MINECRAFT_LOADER_VERSION=wrong' 'MONITOR_RESPONSE={"server_info":{"version":{"name":"1.21.2"}}}'; do
            if verify_crossplay_mod "${failure}"; then echo "Invalid ${software} ${mode} runtime accepted: ${failure}" >&2; exit 1; fi
        done
        if verify_crossplay_mod 'SESSION_LOG=Another Loader 0.16.10'; then
            echo "Wrong ${software} ${mode} loader marker accepted" >&2; exit 1
        fi
        printf 'auth-type: online\n' > "${DATA_PATH}/config/${platform}/config.yml"
        if verify_crossplay_mod; then echo "Wrong ${software} ${mode} auth config accepted" >&2; exit 1; fi
    done
done
unset SESSION_LOG NORMAL_LOADER_VERIFICATION REQUIRE_SESSION_ID
# Real Paper /plugins formatting from a Network rollback. GeyserUpdater is
# distinct from Geyser, but a running updater must block *new* installations.
network_fixture() {
    JV_NETWORK_MEMBER=yes BEDROCK_ENABLED=yes MINECRAFT_SERVER_TYPE=paper \
        PLUGIN_RESPONSE="$1" bash "${fixture_dir}/verify" "${@:2}" 26.2
}
healthy=$'§x\e[36m\e[31mℹ \e[37mServer Plugins (4):\n\e[0mBukkit Plugins:\n\e[30m- \e[32mfloodgate\e[0m, \e[32mGeyserUpdater\e[0m, \e[32mViaBackwards\e[0m, \e[32mViaVersion\e[0m'
for updater in GeyserUpdater GeyserAutoUpdater AutoUpdateGeyser; do
    response="${healthy/GeyserUpdater/$updater}"
    network_fixture "$response"
    network_fixture "$response" --content-install
    if network_fixture "$response" --plugin-preflight 2>"${fixture_dir}/preflight-error"; then
        echo "Active $updater accepted before Network installation" >&2; exit 1
    fi
    grep -Fq "Disable $updater before installing" "${fixture_dir}/preflight-error"
    network_fixture "Plugins: floodgate, ViaVersion, §c${updater}§r" --plugin-preflight
done
network_fixture 'Plugins: §afloodgate§r, ViaVersion, ExampleGeyser, GeyserAutoUpdaterTools, AutoUpdateGeyserAPI' --plugin-preflight
if network_fixture 'Plugins: floodgate, ViaVersion, AutoUpdateGeyser, §cGeyserUpdater§r' --plugin-preflight; then
    echo 'Disabled updater masked an active updater' >&2; exit 1
fi
JV_NETWORK_MEMBER=no BEDROCK_ENABLED=yes PLUGIN_RESPONSE='Plugins: Geyser-Spigot, floodgate, ViaVersion, GeyserAutoUpdater' \
    bash "${fixture_dir}/verify" --plugin-preflight 26.2
for invalid in \
    "${healthy/GeyserUpdater/Geyser}" "${healthy/GeyserUpdater/Geyser-Spigot}" \
    "${healthy/floodgate/floodgateTools}" "${healthy/ViaVersion/ViaVersionPlus}" \
    "${healthy/$'\e[32mfloodgate'/$'\e[31mfloodgate'}" \
    $'Plugins: \e[1;91mfloodgate\e[0m, ViaVersion' \
    $'Plugins: floodgate, \e[31mViaVersion\e[0m' \
    'Plugins: flood§cgate§r, ViaVersion' \
    'Plugins: §c§lfloodgate§r, ViaVersion' 'Plugins: floodgate, §cViaVersion'; do
    if network_fixture "$invalid"; then
        echo 'Network accepted a missing, disabled or conflicting plugin' >&2; exit 1
    fi
done
for invalid in 'GeyserUpdater, floodgate, ViaVersion' $'\e[31mGeyser-Spigot\e[0m, floodgate, ViaVersion'; do
    if JV_NETWORK_MEMBER=no BEDROCK_ENABLED=yes PLUGIN_RESPONSE="Plugins: $invalid" bash "${fixture_dir}/verify" 26.2; then
        echo 'Standalone server accepted a missing or disabled Geyser' >&2; exit 1
    fi
done

# Enrollment overrides saved standalone cross-play settings for Paper-family servers.
for software in paper purpur pufferfish leaf; do
    case "${software}" in
        pufferfish)
            game_version=1.21.10
            version_response='This server is running Pufferfish version 1.21.10-39-HEAD@b98b265'
            network_plugins=$'Server Plugins (4):\nChunky, floodgate, ViaBackwards, ViaVersion'
            ;;
        leaf)
            game_version=1.21.11
            version_response='This server is running Leaf version 1.21.11-185-ver/1.21.11@be0714f'
            network_plugins=$'Server Plugins (3):\nfloodgate, ViaBackwards, ViaVersion'
            ;;
        *)
            game_version=26.2
            version_response="This server is running ${software^} version 26.2-19-main"
            network_plugins='Plugins (3): floodgate, ViaBackwards, ViaVersion'
            ;;
    esac
    for bedrock in yes no; do
        rm -f "${DATA_PATH}/geyser-probes"
        # No standalone Geyser config exists, and a Geyser command would fail.
        rm -f "${DATA_PATH}/plugins/Geyser-Spigot/config.yml"
        JV_NETWORK_MEMBER=yes BEDROCK_ENABLED="${bedrock}" MINECRAFT_SERVER_TYPE="${software}" \
            VERSION_RESPONSE="${version_response}" PLUGIN_RESPONSE="${network_plugins}" GEYSER_FAIL=yes \
            bash "${fixture_dir}/verify" "${game_version}"
        for invalid in \
            'Plugins: Geyser-Spigot, floodgate, ViaVersion|Backend Geyser must be absent while enrolled in Minecraft Network.' \
            'Plugins: ViaVersion|Network Floodgate could not be verified.' \
            'Plugins: §cfloodgate, ViaVersion|Network Floodgate could not be verified.' \
            'Plugins: floodgate|ViaVersion could not be verified.'; do
            IFS='|' read -r plugins diagnostic <<< "${invalid}"
            if JV_NETWORK_MEMBER=yes BEDROCK_ENABLED="${bedrock}" MINECRAFT_SERVER_TYPE="${software}" \
                VERSION_RESPONSE="${version_response}" PLUGIN_RESPONSE="${plugins}" GEYSER_FAIL=yes \
                bash "${fixture_dir}/verify" "${game_version}" 2>"${fixture_dir}/network-error"; then
                echo "${software} accepted invalid Network plugins: ${plugins}" >&2; exit 1
            fi
            grep -Fxq "ERROR: ${diagnostic}" "${fixture_dir}/network-error"
        done
        [[ ! -e ${DATA_PATH}/geyser-probes ]]
    done
    # Standalone retains the plugin requirements and Geyser/config verification.
    printf 'auth-type: floodgate\n' > "${DATA_PATH}/plugins/Geyser-Spigot/config.yml"
    JV_NETWORK_MEMBER=no BEDROCK_ENABLED=yes MINECRAFT_SERVER_TYPE="${software}" \
        VERSION_RESPONSE="${version_response}" bash "${fixture_dir}/verify" "${game_version}"
    grep -Fxq 'geyser' "${DATA_PATH}/geyser-probes"
    for response in '' 'Información del puente: edición actual' 'Geyser version: Unknown command'; do
        if JV_NETWORK_MEMBER=no BEDROCK_ENABLED=yes MINECRAFT_SERVER_TYPE="${software}" \
            VERSION_RESPONSE="${version_response}" GEYSER_RESPONSE="${response}" \
            bash "${fixture_dir}/verify" "${game_version}" 2>"${fixture_dir}/geyser-error"; then
            echo "${software} accepted an invalid Geyser response" >&2; exit 1
        fi
        grep -Fxq 'ERROR: Geyser version response could not be verified.' "${fixture_dir}/geyser-error"
    done
    for plugins in 'Plugins: floodgate, ViaVersion' 'Plugins: Geyser-Spigot, ViaVersion' 'Plugins: Geyser-Spigot, floodgate'; do
        if JV_NETWORK_MEMBER=no BEDROCK_ENABLED=yes MINECRAFT_SERVER_TYPE="${software}" \
            VERSION_RESPONSE="${version_response}" PLUGIN_RESPONSE="${plugins}" \
            bash "${fixture_dir}/verify" "${game_version}"; then
            echo 'Standalone cross-play requirements weakened' >&2; exit 1
        fi
    done
    printf 'auth-type: online\n' > "${DATA_PATH}/plugins/Geyser-Spigot/config.yml"
    if JV_NETWORK_MEMBER=no BEDROCK_ENABLED=yes MINECRAFT_SERVER_TYPE="${software}" VERSION_RESPONSE="${version_response}" \
        bash "${fixture_dir}/verify" "${game_version}" 2>"${fixture_dir}/geyser-error"; then
        echo "${software} accepted invalid standalone Geyser authentication" >&2; exit 1
    fi
    grep -Fxq 'ERROR: Geyser Floodgate authentication could not be verified.' "${fixture_dir}/geyser-error"
    rm -f "${DATA_PATH}/geyser-probes" "${DATA_PATH}/plugins/Geyser-Spigot/config.yml"
    JV_NETWORK_MEMBER=no BEDROCK_ENABLED=no MINECRAFT_SERVER_TYPE="${software}" \
        VERSION_RESPONSE="${version_response}" PLUGIN_RESPONSE='Plugins: ViaVersion' \
        bash "${fixture_dir}/verify" "${game_version}"
    [[ ! -e ${DATA_PATH}/geyser-probes ]]
done

# The real instance loader reads membership only after the commitment gate.
mkdir -p "${fixture_dir}/instances/jv-aaaaaa"
sed -e "s|/etc/justvoxel/instances|${fixture_dir}/instances|g" \
    -e 's|/usr/libexec/justvoxel/mjust/validate-instance-runtime-commit|fixture_commit_guard|g' \
    "${repo_root}/mjust/libexec/instance-context.sh" > "${fixture_dir}/instance-context.sh"
for member in true false; do
    jq -n --arg root "${fixture_dir}" --argjson member "${member}" \
        '{network_member:$member, storage:{root:$root,data_path:($root+"/minecraft-instances/jv-aaaaaa/data")}, runtime:{software:"paper",image_tag:"stable",version:"26.2",uid:1000,gid:1000,bedrock_enabled:true}}' \
        > "${fixture_dir}/instances/jv-aaaaaa/config.json"
    before="$(sha256sum "${fixture_dir}/instances/jv-aaaaaa/config.json")"
    (
        fixture_commit_guard() { [[ ${1} == jv-aaaaaa && ${GUARD_FAIL:-no} == no ]]; }
        validate_server_capabilities() { :; }
        source "${fixture_dir}/instance-context.sh"
        jv_load_instance jv-aaaaaa
        expected=no
        [[ ${member} != true ]] || expected=yes
        [[ ${JV_NETWORK_MEMBER} == "${expected}" && ${BEDROCK_ENABLED} == yes ]]
        unset JV_NETWORK_MEMBER
        if GUARD_FAIL=yes jv_load_instance jv-aaaaaa; then echo 'Invalid commitment accepted' >&2; exit 1; fi
        [[ ! -v JV_NETWORK_MEMBER ]]
    )
    [[ $(sha256sum "${fixture_dir}/instances/jv-aaaaaa/config.json") == "${before}" ]]
done
jq '.runtime.omit_viaversion = true | .runtime.bedrock_enabled = false' \
    "${fixture_dir}/instances/jv-aaaaaa/config.json" > "${fixture_dir}/instances/jv-aaaaaa/config.json.tmp"
mv "${fixture_dir}/instances/jv-aaaaaa/config.json.tmp" "${fixture_dir}/instances/jv-aaaaaa/config.json"
(
    export JV_INSTANCE_ID=jv-aaaaaa JV_INSTANCE_CONTAINER=minecraft-jv-aaaaaa JV_INSTANCE_UNIT=minecraft-jv-aaaaaa.service JV_NETWORK_MEMBER=no
    export BEDROCK_ENABLED=no MINECRAFT_SERVER_TYPE=paper PLUGIN_RESPONSE='Plugins (0):'
    bash "${fixture_dir}/verify" 26.2
    if BEDROCK_ENABLED=yes bash "${fixture_dir}/verify" 26.2; then
        echo 'Cross-play enabled accepted missing ViaVersion' >&2; exit 1
    fi
)
jq 'del(.runtime.omit_viaversion)' \
    "${fixture_dir}/instances/jv-aaaaaa/config.json" > "${fixture_dir}/instances/jv-aaaaaa/config.json.tmp"
mv "${fixture_dir}/instances/jv-aaaaaa/config.json.tmp" "${fixture_dir}/instances/jv-aaaaaa/config.json"
(
    export JV_INSTANCE_ID=jv-aaaaaa JV_INSTANCE_CONTAINER=minecraft-jv-aaaaaa JV_INSTANCE_UNIT=minecraft-jv-aaaaaa.service JV_NETWORK_MEMBER=no
    export BEDROCK_ENABLED=no MINECRAFT_SERVER_TYPE=paper PLUGIN_RESPONSE='Plugins (0):'
    if bash "${fixture_dir}/verify" 26.2; then
        echo 'Missing omit_viaversion flag accepted missing ViaVersion' >&2; exit 1
    fi
)
echo 'Minecraft stack readiness regression checks passed.'
