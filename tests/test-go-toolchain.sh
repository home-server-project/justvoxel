#!/usr/bin/bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
source "${repo_root}/build_files/go-toolchain.sh"

curl() {
    [[ ${*: -1} == 'https://go.dev/dl/?mode=json' ]] || return 1
    printf '%s\n' "${release_feed}"
    return "${curl_status:-0}"
}

go() {
    [[ $* == 'env GOVERSION' && ${GOTOOLCHAIN} == go7.12.10 ]] || return 1
    printf '%s\n' "${effective_go:-${GOTOOLCHAIN}}"
    return "${go_status:-0}"
}

expect_failure() {
    local message=$1 output
    shift
    if output="$("$@" 2>&1)"; then
        printf 'Expected %s to fail.\n' "$*" >&2
        exit 1
    fi
    [[ ${output} == *"${message}"* ]] || {
        printf 'Expected %s in output, got %s\n' "${message}" "${output}" >&2
        exit 1
    }
}

stable_releases='[
    {"version":"go7.12.9","stable":true},
    {"version":"go7.9.99","stable":true},
    {"version":"go7.12.10","stable":true}
]'
release_feed="${stable_releases}"
[[ $(resolve_stable_go) == go7.12.10 ]]

invalid_releases='[
    {"version":"go8.0.0alpha1","stable":true},
    {"version":"go8.0beta1","stable":true},
    {"version":"go8.0rc1","stable":true},
    {"version":"go8.0.0","stable":false},
    {"version":"go8.0.0","stable":"true"},
    {"version":"go8.0","stable":true},
    {"version":"go8.00.0","stable":true},
    {"version":"go8.0.0\n","stable":true},
    {"version":"8.0.0","stable":true}
]'
release_feed="$(jq -cn --argjson stable "${stable_releases}" --argjson invalid "${invalid_releases}" '$stable + $invalid')"
[[ $(resolve_stable_go) == go7.12.10 ]]

release_feed="${invalid_releases}" expect_failure 'no stable Go major.minor.patch release found' resolve_stable_go
release_feed='{"version":"go7.12.10","stable":true}' expect_failure 'expected one Go release array' resolve_stable_go
release_feed="${stable_releases} [" expect_failure 'Could not resolve the latest stable Go toolchain' resolve_stable_go
curl_status=22 expect_failure 'Could not fetch the official Go release feed' resolve_stable_go

unset JUSTVOXEL_GO_TOOLCHAIN
GOTOOLCHAIN=auto
select_go_toolchain
[[ ${JUSTVOXEL_GO_TOOLCHAIN} == go7.12.10 && ${GOTOOLCHAIN} == go7.12.10 ]]
# The selected release remains fixed even when the feed is unavailable.
curl_status=22 select_go_toolchain
JUSTVOXEL_GO_TOOLCHAIN=go8.0rc1 expect_failure 'Expected a stable Go toolchain' select_go_toolchain
JUSTVOXEL_GO_TOOLCHAIN= expect_failure 'Expected a stable Go toolchain' select_go_toolchain
go_status=1 expect_failure 'Cannot use go7.12.10' select_go_toolchain
effective_go=go7.12.9 expect_failure 'Go selected go7.12.9, expected go7.12.10' select_go_toolchain

echo 'Go toolchain resolution and selection checks passed.'
