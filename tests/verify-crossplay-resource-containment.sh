#!/usr/bin/bash
# Usage: verify-crossplay-resource-containment.sh LOCAL_IMAGE ALLOCATION_MiB
# Requires sh, dd and sleep in the image. No Minecraft entrypoint is used.
set -euo pipefail
fail() { echo "FAIL $*" >&2; exit 1; }
[[ $# == 2 && $2 =~ ^[1-9][0-9]{2,4}$ ]] && (( $2 >= 256 )) ||
    fail "Supply a local image and a test ceiling in MiB (256..99999)"
limit=$(( $2 * 1048576 ))
scope=()
if (( EUID )); then scope=(--user); fi
ctl() { systemctl "${scope[@]}" "$@"; }
pod() { podman --remote=false "$@"; }
image=$(pod image inspect --format '{{.Id}}' -- "$1") || fail 'Local image required'
[[ $image =~ ^[a-f0-9]{64}$ ]] || fail 'Invalid local image ID'
[[ $(pod info --format '{{.Host.CgroupManager}}') == systemd && -e /sys/fs/cgroup/cgroup.controllers ]] ||
    fail 'Requires systemd and cgroup v2'
token=jvprobe$(tr -d - </proc/sys/kernel/random/uuid)
first=${token}a second=${token}b
backend=$first-backend gateway=$first-gateway other=$second-backend
slices=()
services=()
declare -A paths
cleanup() {
    local rc=$? name state
    trap - EXIT INT TERM
    set +e
    for name in "${services[@]}"; do
        ctl stop "$name.service" 2>/dev/null
        pod rm --ignore -fv "$name" >/dev/null || rc=1
        pod container exists "$name"
        [[ $? == 1 ]] || rc=1
    done
    for name in "${slices[@]}"; do
        ctl stop "$name.slice" || rc=1
        [[ -z ${paths[$name]:-} || ! -d /sys/fs/cgroup${paths[$name]} ]] || rc=1
    done
    # Query loaded units without asking systemd to instantiate implicit slices.
    for ((i=0; i<30; i++)); do
        state=$(ctl list-units --all --no-legend --plain "$token*") || rc=1
        [[ -z $state ]] && break
        sleep .1
    done
    [[ -z $state ]] || rc=1
    if (( rc )); then echo "FAIL containment or cleanup ($token)" >&2
    else echo 'PASS temporary containers, services and slices removed'; fi
    exit "$rc"
}
trap cleanup EXIT
trap 'exit 1' INT TERM
for name in "$first" "$second"; do
    busctl "${scope[@]}" call org.freedesktop.systemd1 /org/freedesktop/systemd1 \
        org.freedesktop.systemd1.Manager StartTransientUnit 'ssa(sv)a(sa(sv))' \
        "$name.slice" fail 2 MemoryMax t "$limit" MemoryAccounting b true 0 >/dev/null
    slices+=("$name")
    ctl start "$name.slice"
    paths[$name]=$(ctl show -p ControlGroup --value "$name.slice")
    [[ ${paths[$name]} == */"$name.slice" ]]
    [[ $(cat "/sys/fs/cgroup${paths[$name]}/memory.max") == "$limit" ]]
    echo "PASS ${paths[$name]} memory.max=$limit"
done
[[ ${paths[$first]} != "${paths[$second]}" ]]
payload() {
    local name=$1 pid path
    pid=$(pod inspect --format '{{.State.Pid}}' "$name")
    [[ $pid =~ ^[1-9][0-9]+$ ]]
    path=$(sed -n 's/^0:://p' "/proc/$pid/cgroup")
    [[ $path == "${paths[${name%-*}]}/$name.service/"* ]]
    echo "PASS $name PID $pid $path"
    last_pid=$pid
}
launch() {
    local name=$1
    systemd-run "${scope[@]}" --collect --unit="$name.service" --slice="${name%-*}.slice" \
        --property=Delegate=yes --property=KillMode=mixed --property=RuntimeMaxSec=180 --property=Type=exec \
        /usr/bin/podman --remote=false run --rm --init --image-volume=ignore --pull=never --network=none --cgroups=split \
        --name="$name" --entrypoint=/bin/sh "$image" -ec \
        'dd if=/dev/zero of=/dev/shm/probe bs=1048576 count=12 && echo ready && exec sleep 150'
    for ((i=0; i<100; i++)); do
        if [[ $(pod logs "$name" 2>/dev/null) == *ready* ]]; then
            payload "$name"
            return
        fi
        sleep .2
    done
    fail "$name workload did not start"
}
account() {
    local group=/sys/fs/cgroup${paths[$first]} a b total
    a=$(cat "$group/$backend.service/memory.current")
    b=$(cat "$group/$gateway.service/memory.current")
    total=$(cat "$group/memory.current")
    # The two tmpfs files must both be charged to this parent.
    awk '$1 == "shmem" && $2 >= 25165824 {ok=1} END {exit !ok}' "$group/memory.stat"
    echo "backend=$a gateway=$b aggregate=$total"
    (( a >= 12*1048576 && b >= 12*1048576 && total >= 24*1048576 && total <= limit ))
    [[ $(cat "$group/memory.max") == "$limit" ]]
    payload "$backend"
    [[ $last_pid == "$original" ]]
    payload "$other"
    [[ $last_pid == "$independent" ]]
    echo 'PASS combined workload and independent backend survival'
}
services+=("$backend")
launch "$backend"
original=$last_pid
services+=("$other")
launch "$other"
independent=$last_pid
services+=("$gateway")
launch "$gateway"
previous=$last_pid
account
ctl stop "$gateway.service"
if pod container exists "$gateway"; then fail 'Gateway remained after stop'; fi
payload "$backend"
[[ $last_pid == "$original" ]]
launch "$gateway"
[[ $last_pid != "$previous" ]]
account
echo 'PASS gateway stop and restart'
