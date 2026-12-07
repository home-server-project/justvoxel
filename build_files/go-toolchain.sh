#!/usr/bin/bash
# Execute to resolve the release, or source to select it for this shell.

stable_go_pattern='go[1-9][0-9]*[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)'

resolve_stable_go() {
    local release_url='https://go.dev/dl/?mode=json' releases
    if ! releases="$(curl -fsSL --max-time 30 "${release_url}")"; then
        printf 'ERROR: Could not fetch the official Go release feed from %s.\n' "${release_url}" >&2
        return 1
    fi
    if ! jq -ers --arg pattern "${stable_go_pattern}" '
        if length != 1 or (.[0] | type) != "array" then
            error("expected one Go release array")
        else
            .[0] | map(objects | select(.stable == true)
                | .version | strings | select(test("\\A" + $pattern + "\\z")))
            | max_by(ltrimstr("go") | split(".") | map(tonumber))
            // error("no stable Go major.minor.patch release found")
        end
    ' <<<"${releases}"; then
        printf 'ERROR: Could not resolve the latest stable Go toolchain from %s.\n' "${release_url}" >&2
        return 1
    fi
}

select_go_toolchain() {
    local effective
    if [[ ! -v JUSTVOXEL_GO_TOOLCHAIN ]]; then
        JUSTVOXEL_GO_TOOLCHAIN="$(resolve_stable_go)" || return 1
    fi
    if [[ ! ${JUSTVOXEL_GO_TOOLCHAIN} =~ ^${stable_go_pattern}$ ]]; then
        echo 'ERROR: Expected a stable Go toolchain in goMAJOR.MINOR.PATCH format.' >&2
        return 1
    fi

    export JUSTVOXEL_GO_TOOLCHAIN
    export GOTOOLCHAIN="${JUSTVOXEL_GO_TOOLCHAIN}"
    printf 'Selected Go toolchain: %s\n' "${GOTOOLCHAIN}" >&2
    if ! effective="$(go env GOVERSION)"; then
        printf 'ERROR: Cannot use %s. A Go command with native toolchain selection and access to its cache or download are required.\n' "${GOTOOLCHAIN}" >&2
        return 1
    fi
    printf 'Effective Go toolchain: %s\n' "${effective}" >&2
    if [[ ${effective} != "${GOTOOLCHAIN}" ]]; then
        printf 'ERROR: Go selected %s, expected %s.\n' "${effective}" "${GOTOOLCHAIN}" >&2
        return 1
    fi
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    resolve_stable_go
fi
