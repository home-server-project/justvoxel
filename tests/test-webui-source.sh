#!/usr/bin/bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
source_commit="${1:-${GITHUB_SHA:-}}"

if [[ ! ${source_commit} =~ ^[0-9a-f]{40}$ ]]; then
    source_commit="$(git -C "${repo_root}" rev-parse HEAD 2>/dev/null || true)"
fi
[[ ${source_commit} =~ ^[0-9a-f]{40}$ ]] || {
    echo 'ERROR: could not determine a valid JustVoxel source commit for WebUI validation.' >&2
    exit 1
}

version="$(tr -d '[:space:]' < "${repo_root}/webui/VERSION")"
[[ ${version} =~ ^[0-9]+\.[0-9]+\.[0-9]+(-(beta\.[0-9]+|rc\.[0-9]+))?$ ]] || {
    echo "ERROR: invalid WebUI VERSION: ${version}" >&2
    exit 1
}

echo "Checking JustVoxel WebUI ${version}"

cd "${repo_root}/webui"
source "${repo_root}/build_files/go-toolchain.sh"
select_go_toolchain
go_root="$(go env GOROOT)"
unformatted="$("${go_root}/bin/gofmt" -l .)"
if [[ -n ${unformatted} ]]; then
    echo 'ERROR: WebUI Go source is not gofmt-clean:' >&2
    printf '%s\n' "${unformatted}" >&2
    exit 1
fi

go vet ./...
go test ./...

artifact_root="$(mktemp -d)"
trap 'rm -rf -- "${artifact_root}"' EXIT
"${repo_root}/build_files/build-webui.sh" "${source_commit}" "${artifact_root}/webui"

jq -e \
    --arg version "${version}" \
    --arg commit "${source_commit}" \
    --arg go_version "${GOTOOLCHAIN}" \
    '.version == $version and .source_commit == $commit and .management_api == "v1" and (.build_date | type == "string" and length > 0) and .go_version == $go_version and (has("artifact_sha256") | not) and (has("release_tag") | not)' \
    "${artifact_root}/webui/webui-release.json" >/dev/null

for workflow in \
    "${repo_root}/.github/workflows/build-testing.yml" \
    "${repo_root}/.github/workflows/build.yml" \
    "${repo_root}/.github/actions/build-dev/action.yml"; do
    ! grep -Fq 'resolve-webui-release.sh' "${workflow}"
    ! grep -Fq 'home-server-project/justvoxel-webui' "${workflow}"
    ! grep -Fq 'Fetch and verify exact WebUI release' "${workflow}"
done

node --test "${repo_root}/tests/version-workspace.test.cjs" "${repo_root}/tests/webui-rc-batch.test.cjs" "${repo_root}/tests/how-to-connect.test.cjs" "${repo_root}/tests/server-migration-switch.test.cjs" \
    "${repo_root}/tests/server-migration-import.test.cjs"

echo 'JustVoxel WebUI source and local artifact checks passed.'
