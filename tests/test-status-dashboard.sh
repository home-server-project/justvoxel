#!/usr/bin/bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
source "${repo_root}/mjust/libexec/status-lib.sh"
fail() { echo "FAIL: $*" >&2; exit 1; }
contains() { grep -Fq -- "$2" "$1" || fail "missing $2 in $1"; }
absent() { if grep -Fq -- "$2" "$1"; then fail "unexpected $2 in $1"; fi; }

[[ $(jv_status_format_duration 90) == '1m' ]] || fail 'minute duration'
[[ $(jv_status_format_duration 3660) == '1h 1m' ]] || fail 'hour duration'
[[ $(jv_status_format_duration 90061) == '1d 1h 1m' ]] || fail 'day duration'
[[ $(jv_status_overall 0 running healthy healthy) == Healthy ]] || fail 'host health'
[[ $(jv_status_overall 2 running healthy healthy) == 'Attention needed' ]] || fail 'failed services'
[[ $(jv_status_overall 0 degraded healthy healthy) == 'Attention needed' ]] || fail 'system state'
[[ $(jv_status_overall 0 running problem healthy) == 'Attention needed' ]] || fail 'network health'
[[ $(jv_status_overall 0 running healthy problem) == 'Attention needed' ]] || fail 'system storage health'
[[ $(jv_status_overall 0 unknown healthy healthy) == Unknown ]] || fail 'unknown host'

status="${repo_root}/mjust/libexec/status"
collector="${repo_root}/mjust/libexec/web-status-json"
for forbidden in minecraft.service minecraft-backup.timer podman JV_CONFIG minecraft.env require_config DATA_PATH BACKUP_PATH JAVA_PORT BEDROCK_PORT MINECRAFT_VERSION minecraft_systemd details_podman interrupt-safety web_players web_action emit_confirmation trim_player_names 'players)' 'start|stop|restart' 'minecraft:{' 'backup:{'; do
    absent "${collector}" "${forbidden}"
done
contains "${collector}" 'Usage: web-status-json [status [--details]]'
for preserved in jv_variant_name physical_ram_kib hostname uptime_seconds failed_services 'df -k --output=avail,pcent -- /var' 'findmnt --target /var' 'remote-access-status tailscale' 'remote-access-status netbird' 'ip route' 'resolvectl status' 'justvoxel:{version:' 'network:{interface:' 'storage:{system:'; do
    contains "${collector}" "${preserved}"
done
contains "${repo_root}/management/cmd/justvoxel-management-agent/main.go" 'mux.HandleFunc("GET /v1/status", s.status)'
contains "${repo_root}/management/cmd/justvoxel-management-agent/main.go" 'statusHelper  = "/usr/libexec/justvoxel/mjust/web-status-json"'
contains "${repo_root}/management/cmd/justvoxel-management-agent/main.go" 'args := []string{"status"}'
for section in System 'Minecraft servers' Network Storage 'Advanced details'; do
    contains "${status}" "section '${section}'"
done
for forbidden in 'systemctl ' podman rcon-cli findmnt 'df -' JV_CONFIG DATA_PATH BACKUP_PATH minecraft.service minecraft.env '.extended.minecraft' '.minecraft.configured' '.backup.enabled' '/v1/minecraft/status' '/v1/minecraft/players'; do
    absent "${status}" "${forbidden}"
done
contains "${status}" 'path=/v1/status'
contains "${status}" "path='/v1/status?details=1'"
contains "${status}" 'read_instance_data /v1/minecraft/instances)'
contains "${status}" 'read_instance_data /v1/minecraft/instances/runtime)'
contains "${status}" 'base="/v1/minecraft/instances/${instance_id}"'
for suffix in configuration players backups/settings backups/status; do
    contains "${status}" "\${base}/${suffix}"
done

# Isolated API fixtures: never invoke real host/runtime commands.
fixture="$(mktemp -d)"
trap 'rm -rf -- "${fixture}"' EXIT
export STATUS_FIXTURE="${fixture}"

mkdir "${fixture}/bin"
sed -e "s|/usr/libexec/justvoxel/mjust/common.sh|${fixture}/common.sh|" \
    -e "s|/usr/libexec/justvoxel/mjust/status-lib.sh|${repo_root}/mjust/libexec/status-lib.sh|" \
    -e "s|/usr/libexec/justvoxel/remote-access-status|${fixture}/bin/remote-access-status|" \
    -e "s|/usr/lib/justvoxel/webui-release.json|${fixture}/release.json|" \
    -e "s|/proc/uptime|${fixture}/uptime|" \
    -e "s|/proc/meminfo|${fixture}/meminfo|" \
    -e "s|/etc/os-release|${fixture}/os-release|g" "${collector}" >"${fixture}/collector"
printf 'jv_variant_name() { echo "JustVoxel VM"; }\n' >"${fixture}/common.sh"
printf '{"version":"fixture-version","management_api":"v1"}\n' >"${fixture}/release.json"
printf 'VERSION_ID=10\n' >"${fixture}/os-release"
printf '90061.50 54321.00\n' >"${fixture}/uptime"
printf 'MemTotal:        8388608 kB\n' >"${fixture}/meminfo"
cat >"${fixture}/bin/host-command" <<'COMMAND'
#!/usr/bin/bash
set -euo pipefail
case "${0##*/} $*" in
    'hostname -s') echo fixture-host ;;
    'systemctl is-system-running') echo running ;;
    'systemctl --failed --type=service --no-legend --plain') ;;
    'systemctl --failed --type=service --no-pager --full') echo 'HOST SERVICES' ;;
    'ip -4 route get 1.1.1.1') echo '1.1.1.1 dev eth0 src 192.0.2.10' ;;
    'ip -4 route show default') echo 'default via 192.0.2.1 dev eth0' ;;
    'ip -brief address'|'ip route'|'resolvectl status') echo 'HOST NETWORK' ;;
    'resolvectl dns eth0') echo 'Link 1 (eth0): 192.0.2.1' ;;
    'remote-access-status tailscale') echo '100.64.0.1' ;;
    'remote-access-status netbird') echo '100.80.0.1' ;;
    *) exit 1 ;;
esac
COMMAND
cat >"${fixture}/bin/nsenter" <<'NSENTER'
#!/usr/bin/bash
set -euo pipefail
printf '%s\n' "$*" >>"${STATUS_FIXTURE}/namespace-calls"
case "$*" in
    '--mount=/proc/1/ns/mnt -- findmnt --json --list --first-only --output SOURCE,TARGET --target /var'|\
    '--mount=/proc/1/ns/mnt -- df -k --output=avail,pcent -- /var'|\
    '--mount=/proc/1/ns/mnt -- findmnt --target /var'|\
    '--mount=/proc/1/ns/mnt -- df -h /var') ;;
    *) exit 2 ;;
esac
if [[ ${STORAGE_SCENARIO} == namespace_failure ]]; then
    echo "nsenter: reassociate to namespace 'ns/mnt' failed: private diagnostic text" >&2
    exit 1
fi
shift 2
export STATUS_IN_HOST_FIXTURE=yes
exec "$@"
NSENTER
cat >"${fixture}/bin/storage-command" <<'STORAGE'
#!/usr/bin/bash
set -euo pipefail
[[ ${STATUS_IN_HOST_FIXTURE:-} == yes ]] || exit 2
case "${0##*/} $*" in
    'findmnt --json --list --first-only --output SOURCE,TARGET --target /var')
        operation=findmnt
        output='{"filesystems":[{"source":"/dev/system[/root/var]","target":"/var"}]}' ;;
    'df -k --output=avail,pcent -- /var')
        operation=df
        output=$'  Avail Use%\n1048576  25%' ;;
    'findmnt --target /var')
        operation=findmnt-details
        output=$'TARGET SOURCE                 FSTYPE OPTIONS\n/var   /dev/system[/root/var] xfs    rw' ;;
    'df -h /var')
        operation=df-details
        output=$'Filesystem  Size Used Avail Use% Mounted on\n/dev/system 1.4G 350M  1.0G  25% /var' ;;
    *) exit 2 ;;
esac
case "${STORAGE_SCENARIO}:${operation}" in
    hang_findmnt:findmnt|hang_df:df|hang_details:df-details)
        # A valid-looking partial result must be discarded. The direct
        # process ignores TERM so timeout must escalate to KILL.
        trap '' TERM
        printf '%s\n' "${output}"
        exec sleep 4 ;;
    invalid_findmnt:findmnt) output='{"filesystems":[{"source":"/dev/system"}]}' ;;
    incomplete_df:df) output=$'Avail Use%\n1048576' ;;
    empty_df:df) output='' ;;
    invalid_details:findmnt-details) output='TARGET SOURCE FSTYPE OPTIONS' ;;
    fail_details:findmnt-details)
        printf '%s\n' "${output}"
        echo 'private diagnostic text' >&2
        exit 5 ;;
    zero_capacity:df) output=$'Avail Use%\n0 100%' ;;
esac
printf '%s\n' "${output}"
STORAGE
chmod +x "${fixture}/bin/"{host-command,nsenter,storage-command}
for command in hostname systemctl ip resolvectl remote-access-status; do
    ln -s host-command "${fixture}/bin/${command}"
done
for command in findmnt df; do
    ln -s storage-command "${fixture}/bin/${command}"
done
run_collector() {
    : >"${fixture}/namespace-calls"
    STORAGE_SCENARIO="$1" PATH="${fixture}/bin:${PATH}" \
        timeout 3s bash "${fixture}/collector" status "${@:2}" >"${fixture}/json" 2>"${fixture}/diagnostics"
    absent "${fixture}/diagnostics" 'private diagnostic text'
    jq -e '.system.variant == "JustVoxel VM" and .system.ipv4 == "192.0.2.10" and
        .system.tailscale == "100.64.0.1" and .extended.system.hostname == "fixture-host" and
        .extended.system.uptime_seconds == 90061 and .extended.system.physical_ram_kib == 8388608 and
        .extended.network.dns == "192.0.2.1" and .justvoxel.webui == "fixture-version"' "${fixture}/json" >/dev/null ||
        fail 'independent host status fields'
}

run_collector normal
jq -e '.system.health == "Healthy" and (.extended.storage.system ==
    {source:"/dev/system[/root/var]",mount:"/var",available_kib:1048576,used:"25%"}) and
    .extended.details.storage == ""' "${fixture}/json" >/dev/null || fail 'normal host storage fields'
[[ ! -s ${fixture}/diagnostics ]] || fail 'normal storage diagnostics'
cat >"${fixture}/expected-calls" <<'CALLS'
--mount=/proc/1/ns/mnt -- findmnt --json --list --first-only --output SOURCE,TARGET --target /var
--mount=/proc/1/ns/mnt -- df -k --output=avail,pcent -- /var
CALLS
cmp "${fixture}/expected-calls" "${fixture}/namespace-calls" || fail 'normal storage command boundary'
run_collector normal --details
cat >>"${fixture}/expected-calls" <<'CALLS'
--mount=/proc/1/ns/mnt -- findmnt --target /var
--mount=/proc/1/ns/mnt -- df -h /var
CALLS
cmp "${fixture}/expected-calls" "${fixture}/namespace-calls" || fail 'detailed storage command boundary'
jq -e '.system.health == "Healthy" and .extended.storage.system.available_kib == 1048576 and
    (.extended.details.storage | contains("xfs") and contains("1.0G")) and
    (.extended.details.network | contains("HOST NETWORK"))' "${fixture}/json" >/dev/null || fail 'detailed host storage fields'

for scenario in hang_findmnt invalid_findmnt; do
    run_collector "${scenario}"
    jq -e '.system.health == "Attention needed" and (.extended.storage.system ==
        {source:null,mount:null,available_kib:1048576,used:"25%"})' "${fixture}/json" >/dev/null || fail "${scenario} degradation"
    if [[ ${scenario} == hang_findmnt ]]; then
        contains "${fixture}/diagnostics" 'findmnt: query timed out'
    else
        contains "${fixture}/diagnostics" 'findmnt: invalid output'
    fi
done
for scenario in hang_df incomplete_df empty_df; do
    run_collector "${scenario}"
    jq -e '.system.health == "Attention needed" and (.extended.storage.system ==
        {source:"/dev/system[/root/var]",mount:"/var",available_kib:null,used:null})' "${fixture}/json" >/dev/null || fail "${scenario} degradation"
    case "${scenario}" in
        hang_df) contains "${fixture}/diagnostics" 'df: query timed out' ;;
        incomplete_df) contains "${fixture}/diagnostics" 'df: invalid output' ;;
        empty_df) contains "${fixture}/diagnostics" 'df: invalid output (empty)' ;;
    esac
done
run_collector namespace_failure --details
jq -e '.system.health == "Attention needed" and (.extended.storage.system ==
    {source:null,mount:null,available_kib:null,used:null}) and
    .extended.details.storage == "Unavailable\nUnavailable"' "${fixture}/json" >/dev/null || fail 'namespace failure degradation'
contains "${fixture}/diagnostics" 'findmnt: could not enter PID 1 mount namespace'
contains "${fixture}/diagnostics" 'df: could not enter PID 1 mount namespace'
[[ $(wc -l <"${fixture}/namespace-calls") == 2 ]] || fail 'failed basic queries were repeated'
cp "${fixture}/json" "${fixture}/unavailable-json"
for scenario in hang_details fail_details invalid_details; do
    run_collector "${scenario}" --details
    jq -e '.system.health == "Attention needed" and (.extended.storage.system ==
        {source:"/dev/system[/root/var]",mount:"/var",available_kib:1048576,used:"25%"}) and
        (.extended.details.storage | contains("Unavailable"))' "${fixture}/json" >/dev/null || fail "${scenario} degradation"
    case "${scenario}" in
        hang_details) contains "${fixture}/diagnostics" 'df-details: query timed out' ;;
        fail_details) contains "${fixture}/diagnostics" 'findmnt-details: query failed (exit 5)' ;;
        invalid_details) contains "${fixture}/diagnostics" 'findmnt-details: invalid output' ;;
    esac
done
run_collector zero_capacity
cp "${fixture}/json" "${fixture}/zero-capacity-json"

sed -e "s|source /usr/libexec/justvoxel/mjust/status-lib.sh|source ${repo_root}/mjust/libexec/status-lib.sh|" \
    -e "s|readonly api_client=.*|readonly api_client=${fixture}/api-client|" \
    -e 's/if (( EUID != 0 )); then/if false; then/' "${status}" >"${fixture}/status"
cat >"${fixture}/api-client" <<'API'
#!/usr/bin/bash
set -euo pipefail
printf '%s\n' "$2" >>"${STATUS_FIXTURE}/calls"
[[ $1 == GET ]] || exit 1
case "$2" in
    /v1/status*)
        case "${SCENARIO}" in
            storage_unavailable) cat "${STATUS_FIXTURE}/unavailable-json"; exit ;;
            zero_capacity) cat "${STATUS_FIXTURE}/zero-capacity-json"; exit ;;
        esac
        echo '{"system":{"health":"Healthy","variant":"JustVoxel VM","ipv4":"192.0.2.10","tailscale":"100.64.0.1","netbird":"100.80.0.1"},"extended":{"system":{"hostname":"appliance","uptime_seconds":90061,"physical_ram_kib":8388608,"failed_count":0},"network":{"interface":"eth0","gateway":"192.0.2.1","dns":"192.0.2.1"},"storage":{"system":{"source":"system-disk","mount":"/var","available_kib":1048576,"used":"25%"}},"details":{"failed_services":"HOST SERVICES","storage":"HOST STORAGE","network":"HOST NETWORK"}}}' ;;
    /v1/minecraft/instances)
        [[ ${SCENARIO} != registry_error ]] || exit 1
        if [[ ${SCENARIO} == zero ]]; then echo '{"instances":[]}';
        elif [[ ${SCENARIO} == sole ]]; then echo '{"instances":[{"id":"jv-kids001","display_name":"Only configured name"}]}'; else
            echo '{"instances":[{"id":"jv-family1","display_name":"Family Survival"},{"id":"jv-kids001","display_name":"Family Survival"}]}'
        fi ;;
    /v1/minecraft/instances/runtime)
        [[ ${SCENARIO} != runtime_error ]] || exit 1
        if [[ ${SCENARIO} == zero ]]; then echo '{"instances":[]}'; else
            jq -n --arg scenario "${SCENARIO}" --arg state "${INSTANCE_STATE:-running}" '
                {instances:([{id:"jv-family1",state:$state},{id:"jv-kids001",state:"stopped"}]
                    | if $scenario == "orphan" then . + [{id:"jv-orphan1",state:"running"}]
                      elif $scenario == "missing" or $scenario == "sole" then map(select(.id != "jv-family1"))
                      elif $scenario == "duplicate" then . + [.[0]] else . end)}'
        fi ;;
    /v1/minecraft/instances/*/configuration)
        id="${2%/configuration}"; id="${id##*/}"
        [[ ${SCENARIO}:${id} != config_error:jv-family1 ]] || exit 1
        [[ ${SCENARIO} != foreign_config ]] || id=jv-foreign1
        jq -n --arg id "${id}" '{id:$id,runtime:{software:"paper",version:"1.21.8",version_policy:"pinned",java_port:25567,bedrock_enabled:false,java_memory:"1G",container_memory:"2G",image_tag:"java21",start_on_boot:true,timezone:"UTC"}}' ;;
    /v1/minecraft/instances/*/players)
        id="${2%/players}"; id="${id##*/}"
        [[ ${SCENARIO}:${id} != players_error:jv-family1 ]] || exit 1
        [[ ${SCENARIO} != foreign_players ]] || id=jv-foreign1
        jq -n --arg id "${id}" '{id:$id,state:"running",online:3,maximum:14}' ;;
    /v1/minecraft/instances/*/backups/settings)
        [[ ${SCENARIO} != settings_error ]] || exit 1
        echo '{"enabled":false,"time":"04:00","retention":7}' ;;
    /v1/minecraft/instances/*/backups/status)
        [[ ${SCENARIO} != backup_error ]] || exit 1
        jq -n --arg state "${BACKUP_STATE:-idle}" '{state:$state,last_success:"2026-10-17T04:00:00Z",last_attempt:"2026-10-17T04:00:00Z"}' ;;
    *) exit 1 ;;
esac
API
chmod +x "${fixture}/api-client"
run_status() {
    : >"${fixture}/calls"
    SCENARIO="$1" bash "${fixture}/status" "${@:2}" >"${fixture}/output"
}
healthy() { contains "${fixture}/output" Healthy; absent "${fixture}/output" 'Attention needed'; }
attention() { contains "${fixture}/output" 'Attention needed'; }
run_status storage_unavailable --details
attention
rg -q '^  Available: +Unavailable$' "${fixture}/output" || fail 'unavailable capacity must not look measured'
contains "${fixture}/output" 'Family Survival (jv-kids001)'
run_status zero_capacity
healthy
contains "${fixture}/output" '0 KiB (100% used)'
run_status zero
healthy
contains "${fixture}/output" 'No Minecraft servers configured.'
[[ $(wc -l <"${fixture}/calls") == 3 ]] || fail 'zero instances must not select a fallback'
run_status sole
healthy
contains "${fixture}/output" 'Only configured name (jv-kids001)'
absent "${fixture}/calls" /v1/minecraft/instances/jv-family1/
[[ $(wc -l <"${fixture}/calls") == 7 ]] || fail 'sole server must use only its immutable ID'
run_status normal
healthy
for id in jv-family1 jv-kids001; do
    contains "${fixture}/output" "Family Survival (${id})"
    for suffix in configuration players backups/settings backups/status; do
        contains "${fixture}/calls" "/v1/minecraft/instances/${id}/${suffix}"
    done
done
for preserved in appliance 'JustVoxel VM' '8.0 GiB' eth0 system-disk '100.64.0.1' '100.80.0.1' '3 / 14' '192.0.2.10:25567' 'java21' '04:00' '2026-10-17T04:00:00Z'; do
    contains "${fixture}/output" "${preserved}"
done
INSTANCE_STATE=stopped run_status normal
healthy
for state in failed unavailable invalid_configuration recovery_required; do
    INSTANCE_STATE="${state}" run_status normal
    attention
done
for state in failed interrupted; do
    BACKUP_STATE="${state}" run_status normal
    attention
done
for scenario in orphan missing duplicate config_error foreign_config registry_error runtime_error; do
    run_status "${scenario}"
    attention
done
run_status orphan
contains "${fixture}/output" jv-orphan1
absent "${fixture}/calls" /v1/minecraft/instances/jv-orphan1/
for scenario in config_error players_error foreign_players settings_error backup_error; do
    run_status "${scenario}"
    contains "${fixture}/output" Unavailable
    contains "${fixture}/output" 'Family Survival (jv-kids001)'
done
run_status normal --details
healthy
contains "${fixture}/calls" '/v1/status?details=1'
for detail in 'HOST SERVICES' 'HOST STORAGE' 'HOST NETWORK' 'Server details' 'Last backup attempt'; do
    contains "${fixture}/output" "${detail}"
done
absent "${fixture}/output" minecraft.service
absent "${fixture}/output" Podman

echo 'focused host and all-instance status regression tests passed.'
