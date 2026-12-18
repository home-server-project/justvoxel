#!/usr/bin/bash
set -euo pipefail
repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
if (( EUID != 0 )); then
    exec podman unshare bash "${repo_root}/tests/test-minecraft-network-runtime.sh" "$@"
fi
python3 -B "${repo_root}/tests/test-minecraft-network-runtime.py"
python3 -B "${repo_root}/tests/test-managed-crossplay-mods.py" \
    ManagedModRetirement.test_network_reads_receipt_and_verified_moves_without_changing_evidence
