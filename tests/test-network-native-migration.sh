#!/usr/bin/bash
set -euo pipefail
repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
if (( EUID != 0 )); then
    exec podman unshare bash "${repo_root}/tests/test-network-native-migration.sh" "$@"
fi
exec python3 -B "${repo_root}/tests/network-native-migration.py"
