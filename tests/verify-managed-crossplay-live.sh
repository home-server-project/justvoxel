#!/usr/bin/bash
# Opt-in publisher verification. The script stages downloads in temporary storage.
set -euo pipefail
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
scratch="$(mktemp -d)"
trap 'rm -rf -- "${scratch}"' EXIT
source "${repo_root}/mjust/libexec/common.sh"

inspect_set() {
    python3 - "${repo_root}" "$@" <<'PY'
import hashlib, json, sys
from pathlib import Path

repo, platform, staging = sys.argv[1:]
source = Path(repo)/'mjust/libexec/minecraft-network-runtime'
payload = source.read_text().split("<<'PYTHON'\n", 1)[1].rsplit('\nPYTHON', 1)[0]
runtime = {'__name__': 'crossplay_live'}
exec(compile(payload, str(source), 'exec'), runtime)
root = Path(staging).resolve()
mods = root/'mods'
mods.mkdir()
artifacts = {}
names = dict(runtime['STANDALONE_MODS'][platform])
if platform == 'fabric':
    names['fabric-api.jar'] = 'fabric-api'
for name, identity in names.items():
    project = 'geyser' if identity.startswith('geyser') else identity
    proof = json.loads((root/(project+'.json')).read_text())
    data = (root/(project+'.jar')).read_bytes()
    if proof['project'] != project or hashlib.sha256(data).hexdigest() != proof['sha256']:
        raise ValueError('staged artifact differs from reviewed evidence: '+project)
    if project == 'geyser' and proof['current_bedrock_protocol'] not in proof['bedrock_protocols']:
        raise ValueError('staged Geyser lacks current Bedrock registration')
    artifacts[name] = proof['sha256']
    (mods/name).write_bytes(data)
runtime['inspect_suspension'](None, {'runtime':{'software':platform}}, str(root),
                              enrolling=True, reviewed_artifacts=artifacts)
print('Verified suspension of both managed mods')
PY
}

if (( $# % 3 )); then
    printf 'Usage: %s [fabric|neoforge MINECRAFT LOADER]...\n' "$0" >&2
    exit 1
fi
set -- fabric 26.2 auto fabric 26.3 auto neoforge 26.2 auto neoforge 26.3 auto "$@"
result=0
declare -A supported=()
while (( $# )); do
    platform=$1 game=$2 loader=$3
    shift 3
    printf '\nChecking %s Minecraft %s\n' "$platform" "$game"
    if [[ $loader == auto ]]; then
        loader="$(resolve_setup_loader "$platform" "$game")" || {
            printf 'FAILED loader resolution (exit %s)\n' "$?"
            result=1
            continue
        }
    fi
    printf 'Loader %s\n' "$loader"
    staging="$(mktemp -d "${scratch}/case.XXXXXX")"
    status=0
    "${repo_root}/mjust/libexec/managed-crossplay-mods" "$platform" "$game" "$loader" "$staging" audit || status=$?
    for proof in "$staging"/*.json; do
        [[ ! -f $proof ]] || jq . "$proof" || status=1
    done
    case $status in
        0)
            if inspect_set "$platform" "$staging"; then
                printf 'SUPPORTED\n'
                supported[$platform]=1
            else
                printf 'FAILED suspension inspection\n'
                result=1
            fi ;;
        8) printf 'UNSUPPORTED after checking eligible releases\n' ;;
        9) printf 'INCOMPLETE search budget exhausted, compatibility unknown\n' ;;
        10) printf 'FAILED publisher temporarily unavailable, compatibility unknown\n'; result=1 ;;
        124) printf 'FAILED verification deadline exceeded\n'; result=1 ;;
        *) printf 'FAILED verification (resolver exit %s)\n' "$status"; result=1 ;;
    esac
done
for platform in fabric neoforge; do
    if [[ -z ${supported[$platform]:-} ]]; then
        printf 'FAILED no verified positive control for %s\n' "$platform"
        result=1
    fi
done
exit "$result"
