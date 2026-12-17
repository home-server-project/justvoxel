#!/usr/bin/bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
python3 -IB crossplay-translation/test_signaling.py
if (( EUID != 0 )); then
    podman unshare python3 -B test-managed-crossplay-mods.py
else
    python3 -B test-managed-crossplay-mods.py
fi
bash test-managed-crossplay.sh
bash test-version-policy-preview.sh
(cd ../management && JV_VERIFY_QUADLET=1 go test -v -count=1 -p 1 -parallel 1 ./cmd/justvoxel-management-agent -run '^TestTranslation')
