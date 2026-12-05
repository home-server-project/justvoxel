#!/usr/bin/bash
# Offline official Minecraft Services response fixtures. Do not invoke upstream.
set -euo pipefail
repo_root="$(cd -- "$(dirname -- "$0")/.." && pwd)"
source "${repo_root}/mjust/libexec/common.sh"
fixture='{"result":{"links":[{"downloadType":"serverBedrockPreviewLinux","downloadUrl":"https://www.minecraft.net/bedrockdedicatedserver/bin-linux-preview/bedrock-server-1.27.0.1.zip"},{"downloadType":"serverBedrockWindows","downloadUrl":"https://www.minecraft.net/bedrockdedicatedserver/bin-win/bedrock-server-1.26.50.1.zip"},{"downloadType":"serverBedrockLinux","downloadUrl":"https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-1.26.50.1.zip"}]}}'
curl() {
    [[ ${*: -1} == https://net.web.minecraft-services.net/api/v1.0/download/links ]] || return 1
    [[ ${offline:-no} != yes ]] || return 22
    printf '%s' "${fixture}"
}
[[ $(resolve_bedrock_release) == 1.26.50.1 ]]
reject() { if resolve_bedrock_release; then echo 'Unverified Bedrock release accepted' >&2; exit 1; fi; }
fixture='{"result":{"links":[{"downloadType":"serverBedrockPreviewLinux","downloadUrl":"https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-1.27.0.1.zip"}]}}'
reject
for url in \
    https://www.minecraft.net/bedrockdedicatedserver/bin-linux-preview/bedrock-server-1.27.0.1.zip \
    https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-LATEST.zip \
    https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-1.27.0-preview.zip \
    https://example.org/bedrock-server-1.26.50.1.zip; do
    fixture="$(jq -cn --arg url "${url}" '{result:{links:[{downloadType:"serverBedrockLinux",downloadUrl:$url}]}}')"
    reject
done
fixture='{"result":{"links":[]}}'
reject
offline=yes
reject

# Exact release verification accepts a stable publisher ZIP range only.
curl() {
    local user_agent=''
    [[ ${*: -1} == https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-1.26.50.1.zip ]] || return 22
    while (( $# > 1 )); do
        case $1 in
            -A) user_agent="$2"; shift ;;
            -D)
                printf 'Content-Range: bytes 0-3/1000\r\n' > "$2"
                if [[ ${missing_etag:-no} == no ]]; then printf 'ETag: "artifact-etag"\r\n' >> "$2"; fi
                shift ;;
            -o) printf '%b' "${magic:-PK\\003\\004}" > "$2"; shift ;;
        esac
        shift
    done
    [[ ${user_agent} == itzg/minecraft-bedrock-server ]] || return 22
    printf '%s' "${http_status:-206}"
}
artifact="$(verify_bedrock_release_artifact 1.26.50.1)"
jq -e '.url | endswith("/bin-linux/bedrock-server-1.26.50.1.zip")' <<< "${artifact}" >/dev/null
jq -e '.identity == "\"artifact-etag\" 0-3/1000"' <<< "${artifact}" >/dev/null
reject_artifact() {
    if verify_bedrock_release_artifact "$@"; then
        echo 'Unverified Bedrock artifact accepted' >&2
        exit 1
    fi
}
reject_artifact 1.26.50.2
reject_artifact 1.26.50.1-preview
reject_artifact 1.26.50.1.1
http_status=301 reject_artifact 1.26.50.1
magic=html reject_artifact 1.26.50.1
missing_etag=yes reject_artifact 1.26.50.1
