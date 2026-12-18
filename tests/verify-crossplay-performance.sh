#!/usr/bin/bash
set -euo pipefail
[[ $# == 0 || ( $# == 1 && $1 == --live ) ]] || exit 2
export GOPROXY=off GOTOOLCHAIN=local PYTHONDONTWRITEBYTECODE=1
for file in build_files/build-common.sh build_files/validate/common.sh; do
    loop=$(sed -n '/case "${script}" in/,/esac/p' "$file")
    [[ $loop == *'*.py)'*'python3 -I -B'*'compile('*';;'*'*)'*'bash -n'* ]] || {
        echo "Missing Python helper validation in $file" >&2
        exit 1
    }
    echo "Source check passed for $file"
done
if [[ $# == 0 ]]; then
    node --test --test-name-pattern='Advanced Memory|installed memory|Cross-play preview' tests/webui-rc-batch.test.cjs
    (cd webui && go test ./internal/server -count=1 -run '^TestSetup(Memory|VersionPreview|WizardSpecificVersion)')
    (cd management && go test ./cmd/justvoxel-management-agent -count=1 -run '^Test(SetupVersionPreview|VersionCommandOutput|VersionHandlers)')
    python3 -B tests/crossplay-translation/test_signaling.py -v \
        ProxyConfiguration.test_candidate_stages_without_execution ProxyConfiguration.test_verified_offline_reuse
    python3 -B tests/test-managed-crossplay-mods.py -v ManagedModPreparation \
        ManagedModStartup.test_translated_start_reuses_verified_backend_offline \
        ManagedModStartup.test_verified_sets_start_offline_without_publisher_requests_or_jar_replacement
    echo 'SKIP live publishers (use --live on the development VM)'
    exit 0
fi

echo 'LIVE resolver only. Run without --live for offline frontend, Go and fixture coverage.'
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
export TMPDIR="$scratch"
timeout -k 5 420 python3 -B - "$scratch" <<'PY'
import json, os, pathlib, runpy, shutil, subprocess, sys, time
root = pathlib.Path(sys.argv[1]).resolve()
lib = pathlib.Path('mjust/libexec')
for name in ('managed-crossplay-proxy.py', 'common.sh', 'managed-crossplay-mods'):
    shutil.copy(lib/name, root/name)
helper = root/'managed-crossplay-mods'
source = helper.read_text().replace("blob_root = Path(os.environ['JV_BLOB_DIRECTORY']) if os.getenv('JV_BLOB_DIRECTORY') else None",
                                    "blob_root = Path(os.environ['TMPDIR'])/'cache/blobs'")
source = source.replace("    trace(f'{kind} start')", """    with open(os.path.join(os.environ['TMPDIR'], 'requests'), 'a') as log:
        print(kind, file=log)""")
assert "blob_root = Path(os.environ['TMPDIR'])" in source and 'print(kind, file=log)' in source
helper.write_text(source)
helper.chmod(0o700)
proxy = runpy.run_path(str(root/'managed-crossplay-proxy.py'))
resolve = proxy['resolve']
# Non-root VM operator owns this private fixture only.
resolve.__globals__.update(private=lambda p: p.mkdir(mode=0o700, exist_ok=True))
def shell(command, *args):
    return subprocess.check_output(['bash','-c','source "$1"; shift; '+command, 'live',
                                    str(root/'common.sh'), *args], text=True, timeout=45).strip()

try:
    start = time.monotonic()
    catalog = json.loads(shell('vanilla_metadata'))
    games = [v['id'] for v in catalog['versions'] if v['type']=='release'][:10]
    targets = []
    for game in games:
        try:
            runtime = json.loads(shell('resolve_setup_java_runtime neoforge pinned "$1"', game))
        except subprocess.CalledProcessError:
            continue
        if runtime.get('loader') and runtime['game'] == game:
            targets.append(('neoforge', game, runtime['loader']))
            print(f'LIVE discovery {targets[-1]} elapsed={time.monotonic()-start:.3f}s', flush=True)
            start = time.monotonic()
        if len(targets) == 2:
            break
    if len(targets) < 2:
        sys.exit('LIVE unavailable: publisher catalogs did not yield two eligible NeoForge releases')
    for args in targets:
        cache = root/'cache'
        resolve.__globals__['CACHE'] = cache
        for label in ('cold', 'repeat', 'install metadata refresh'):
            log = root/'requests'
            log.write_text('')
            start = time.monotonic()
            try:
                result = resolve(*args, runtime=label.startswith('install'))
            finally:
                events = log.read_text().splitlines()
                print(f'LIVE {args} {label} elapsed={time.monotonic()-start:.3f}s '
                      f'metadata={events.count("metadata")} downloads={events.count("download")}', flush=True)
            if label == 'repeat' and (events or result != previous):
                sys.exit('Repeated preview missed fresh selection')
            previous = result
            pointer, = cache.glob('preview-*')
            record = json.loads(pointer.read_text())
            print('Selected', result, 'Geyser', record['version'], 'build', record['build'], flush=True)
        shutil.rmtree(cache)
except subprocess.CalledProcessError as error:
    if error.returncode in (10, 124) or error.cmd[0] == 'bash':
        sys.exit('LIVE unavailable: upstream request failed or timed out')
    sys.exit(f'LIVE compatibility not verified (helper status {error.returncode})')
except subprocess.TimeoutExpired:
    sys.exit('LIVE unavailable: request time limit reached')
PY
