#!/usr/bin/python3 -I
"""Resolve and provision a committed standalone cross-play gateway."""
import fcntl
import hashlib
import io
import json
import os
from pathlib import Path
import re
import runpy
import shutil
import stat
import subprocess
import sys
import tempfile
import time
import zipfile


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def supports_backend(output, game):
    listing = output.partition('Supported backend server versions')[2].split('==========')[0]
    return any(line.split()[-1:] == [game] for line in listing.splitlines())


def provision_key(destination, key):
    require(isinstance(key, bytes) and 0 < len(key) < 16384, 'Invalid backend key')
    require(destination.resolve() == destination, 'Unexpected key location')
    if destination.exists():
        require(destination.is_file() and destination.stat().st_nlink == 1
                and destination.stat().st_size == len(key) and destination.read_bytes() == key,
                'Existing key differs')
        return
    # Never replace a concurrent or pre-existing identity.
    with tempfile.NamedTemporaryFile(dir=destination.parent) as staged:
        staged.write(key)
        staged.flush()
        os.fsync(staged.fileno())
        os.link(staged.name, destination)


def configure(proxy, server, game, write=False, via_only=False):
    require(re.fullmatch(r'[a-z0-9-]+', server) and re.fullmatch(r'[0-9]+(?:[.][0-9]+){1,2}', game),
            'Invalid backend identity')
    via_config = proxy/'viaproxy.yml'
    geyser_config = proxy/'plugins/Geyser/config.yml'
    # Only edit direct scalar children in the publishers' generated block mappings.
    settings = {via_config: {
        'frontend.bind-address': '127.0.0.1:25568',
        'backend.address': server + ':25565',
        'backend.version': game,
    }}
    if not via_only:
        settings[geyser_config] = {
            'bedrock.address': '0.0.0.0', 'bedrock.port': 19132,
            'bedrock.clone-remote-port': False, 'advanced.floodgate-key-file': 'key.pem',
        }
    for path, expected in settings.items():
        require(path.resolve() == path and path.is_file() and path.stat().st_nlink == 1
                and path.stat().st_size <= 1048576, 'Missing generated ' + path.name)
        lines = path.read_text().splitlines()
        sections = set()
        found = set()
        section = None
        for i, line in enumerate(lines):
            if not line.strip() or line.lstrip().startswith('#'):
                continue
            if not line.startswith(' '):
                section = line.rstrip().removesuffix(':')
                if any(k.startswith(section + '.') for k in expected):
                    require(line.rstrip() == section + ':' and section not in sections,
                            'Unexpected configuration section')
                    sections.add(section)
                indent = None
                continue
            if section not in sections:
                continue
            depth = len(line) - len(line.lstrip())
            if indent is None:
                indent = depth
            require(depth >= indent, 'Unexpected configuration indentation')
            if depth != indent:
                continue
            field, sep, raw = line.strip().partition(':')
            key = section + '.' + field
            if key not in expected:
                continue
            require(sep and key not in found, 'Duplicate or malformed ' + key)
            found.add(key)
            value = expected[key]
            if write:
                lines[i] = ' ' * depth + field + ': ' + json.dumps(value)
            else:
                allowed = [json.dumps(value)]
                if isinstance(value, str):
                    allowed.append("'" + value + "'")
                    if key != 'backend.version' or value.count('.') > 1:
                        allowed.append(value)
                require(raw.strip() in allowed, 'Unexpected value for ' + key)
        require(found == expected.keys(), 'Missing generated fields ' + str(sorted(expected.keys() - found)))
        if write:
            path.write_text('\n'.join(lines) + '\n')
    if write:
        configure(proxy, server, game, via_only=via_only)



CACHE = Path('/var/lib/justvoxel-crossplay')
RUN = Path('/run/justvoxel-crossplay')
JAVA = ['-XX:+UseContainerSupport', '-Djava.awt.headless=true', '-DskipUpdateCheck=true', '-jar', 'via.jar']
CONFIG = ['config', 'viaproxy.yml']


def private(root):
    root.mkdir(mode=0o700, exist_ok=True)
    st = root.lstat()
    require(root.resolve() == root and root.is_dir() and st.st_uid == 0 and
            st.st_mode & 0o777 == 0o700, 'Unsafe private directory')


def command(*args, timeout=30):
    return subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                          timeout=timeout, check=True, text=True).stdout.strip()


def digest(path):
    require(path.resolve() == path and path.is_file() and path.stat().st_nlink == 1
            and path.stat().st_size <= 67108864, 'Unsafe artifact')
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def boundary(runtime, service, pid='self'):
    instance = runtime['id']
    match = re.fullmatch(r'([1-9][0-9]{0,8})([MG])', runtime['container_memory'].upper())
    require(match, 'Invalid allocation')
    limit = int(match[1]) * (1024 ** (2 if match[2] == 'M' else 3))
    unit = 'jvcrossplay' + instance[3:] + '.slice'
    path = (Path('/proc')/str(pid)/'cgroup').read_text()
    prefix = '0::/' + unit + '/' + service + '-' + instance + '.service'
    require(path.strip() == prefix or path.startswith(prefix + '/'), 'Unexpected service cgroup')
    require((Path('/sys/fs/cgroup')/unit/'memory.max').read_text().strip() == str(limit),
            'Incorrect aggregate allocation')


def payload(runtime, service):
    name = service + '-' + runtime['id']
    pid = int(command('podman', 'inspect', '--format', '{{.State.Pid}}', name))
    require(pid > 1, 'Missing payload')
    boundary(runtime, service, pid)
    return pid


def remove_probe(instance):
    cidfile = RUN/(instance + '.cid')
    if cidfile.exists():
        cid = cidfile.read_text().strip()
        require(re.fullmatch('[a-f0-9]{64}', cid), 'Invalid discovery identity')
        command('podman', 'rm', '--ignore', '-f', '-v', cid)
        cidfile.unlink(missing_ok=True)


def generate(work, game, runtime):
    cidfile = RUN/(runtime['id'] + '.cid')
    def launch(*args):
        boundary(runtime, 'minecraft')
        return command('podman', 'run', '-d', '--cidfile', cidfile, '--cgroups=disabled', '--network=none',
                       '--user=1000:1000', '--workdir=/proxy', '--entrypoint=java',
                       '-v', str(work)+':/proxy:Z', 'docker.io/itzg/minecraft-server:java25',
                       *args, timeout=240)

    def run(*args, generating=False):
        cid = launch(*args)
        require(re.fullmatch('[a-f0-9]{64}', cid), 'Missing discovery identity')
        try:
            end = time.monotonic() + 55
            while time.monotonic() < end:
                state = json.loads(command('podman', 'inspect', cid))[0]['State']
                if state['Running']:
                    try:
                        boundary(runtime, 'minecraft', state['Pid'])
                    except (FileNotFoundError, ProcessLookupError):
                        state = json.loads(command('podman', 'inspect', cid))[0]['State']
                        if state['Running']:
                            raise
                output = command('podman', 'logs', '--tail=2000', cid)
                output = re.sub(r'\x1b\[[0-9;]*m', '', output)
                if generating and (work/'plugins/Geyser/config.yml').exists() and 'Binding proxy server to' in output:
                    require(state['Running'] and 'Invalid backend version' not in output, 'Rejected target')
                    return output
                if not state['Running']:
                    require(not generating and (state['ExitCode'] == 0 or
                            (args[-1] == '--help' and state['ExitCode'] == 1)), 'Discovery failed')
                    return output
                time.sleep(1)
            raise TimeoutError()
        finally:
            require(cidfile.read_text().strip() == cid, 'Discovery identity changed')
            remove_probe(runtime['id'])

    require(re.search(r'(?m)^(?:openjdk|java) 25\b', run('--version')), 'Unexpected Java')
    run(*JAVA, *CONFIG)
    help_text = run(*JAVA, 'cli', '--help')
    require(all('--' + option in help_text for option in
                ('backend-address', 'backend-version', 'bind-address')), 'Unsupported CLI')
    require(supports_backend(run(*JAVA, 'cli', '--list-versions'), game), 'Unsupported game')
    configure(work, 'backend', game, True, True)
    run(*JAVA, *CONFIG, generating=True)
    configure(work, 'backend', game, via_only=True)
    configure(work, 'backend', game, True)
    checks = runpy.run_path(str(Path(__file__).with_name('managed-crossplay-signaling.py')))
    checks['transport']((work/'plugins/Geyser/config.yml').read_text())


def artifacts(platform):
    projects = ['floodgate', 'viaproxy', 'geyser-viaproxy']
    if platform == 'fabric':
        projects.append('fabric-api')
    return [p + ext for p in projects for ext in ('.jar', '.json')]


def manifest(root, platform, game, loader):
    hashes = {name: digest(root/name) for name in artifacts(platform)}
    for name in hashes:
        if name.endswith('.json'):
            meta = json.loads((root/name).read_bytes())
            require(meta['sha256'] == hashes[name[:-5]+'.jar'] and meta['project'] == name[:-5]
                    and meta['game'] == game and meta['loader'] == loader
                    and meta.get('platform', 'fabric') == platform, 'Artifact mismatch')
    return hashlib.sha256(json.dumps([platform, game, loader, hashes], sort_keys=True).encode()).hexdigest()


def populate(work, root, configs=None):
    (work/'plugins/Geyser').mkdir(parents=True)
    copies = {'viaproxy.jar':'via.jar', 'geyser-viaproxy.jar':'plugins/Geyser-ViaProxy.jar'}
    if configs:
        shutil.copyfile(configs/'via.yml', work/'viaproxy.yml')
        shutil.copyfile(configs/'geyser.yml', work/'plugins/Geyser/config.yml')
    for source, target in copies.items():
        shutil.copyfile(root/source, work/target)
    for path in [work, *work.rglob('*')]:
        os.chown(path, 1000, 1000)


def resolve(platform, game, loader, *, runtime=False):
    private(CACHE)
    private(CACHE/'blobs')
    key = hashlib.sha256(json.dumps([platform, game, loader]).encode()).hexdigest()
    with (CACHE/('discovery-' + key[:2])).open('a') as lock:
        deadline = time.monotonic() + 165
        while True:
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                break
            except BlockingIOError:
                if time.monotonic() >= deadline:
                    raise TimeoutError()
                time.sleep(0.1)
        return select_release(platform, game, loader, runtime=runtime)


def verify_protocol(root, game):
    # Require an exact release field in the bundled ViaVersion protocol registry.
    # The CLI must independently accept the target at managed startup.
    require(re.fullmatch(r'[0-9]+(?:[.][0-9]+){1,2}', game), 'Invalid game')
    name = 'com/viaversion/viaversion/api/protocol/version/ProtocolVersion.class'
    with zipfile.ZipFile(root/'viaproxy.jar') as jar:
        entry, = [item for item in jar.infolist() if item.filename == name]
        require(entry.file_size <= 262144, 'Oversized registry')
        registry = jar.read(entry)
    field = ('v' + game.replace('.', '_')).encode()
    stream = io.BytesIO(registry)

    def read(n):
        data = stream.read(n)
        require(len(data) == n, 'Truncated registry')
        return data

    def number(n=2):
        return int.from_bytes(read(n), 'big')

    require(number(4) == 0xcafebabe, 'Invalid registry')
    read(4)
    count = number()
    pool = [None]
    widths = {3:4, 4:4, 5:8, 6:8, 7:2, 8:2, 9:4, 10:4, 11:4, 12:4,
              15:3, 16:2, 17:4, 18:4, 19:2, 20:2}
    while len(pool) < count:
        tag = number(1)
        if tag == 1:
            pool.append(read(number()))
        else:
            read(widths[tag])
            pool.append(None)
            if tag in (5, 6):
                pool.append(None)
    read(6)
    read(2 * number())
    descriptor = b'L' + name.removesuffix('.class').encode() + b';'
    for _ in range(number()):
        access, key, kind = number(), number(), number()
        if access & 0x19 == 0x19 and pool[key] == field and pool[kind] == descriptor:
            return
        for _ in range(number()):
            read(2)
            read(number(4))
    raise ValueError('Unverified backend protocol')


def select_release(platform, game, loader, *, runtime=False):
    # Include release filtering, Java selection and protocol parser revisions.
    source = Path(__file__)
    inputs = [platform, game, loader, os.getenv('JV_CROSSPLAY_JAVA'), os.getenv('JV_PREVIEW_POLICY'),
              *[digest(source.with_name(name)) for name in
                ('managed-crossplay-mods', 'common.sh', source.name)]]
    key = hashlib.sha256(json.dumps(inputs).encode()).hexdigest()
    slot = hashlib.sha256(json.dumps([platform, game, loader]).encode()).hexdigest()[:2]
    index = CACHE/('preview-' + slot)
    started = time.time()
    if not runtime and index.is_file():
        try:
            record = json.loads(index.read_bytes())
            checksum = record.pop('checksum')
            require(checksum == hashlib.sha256(json.dumps(record, sort_keys=True).encode()).hexdigest(),
                    'Incomplete preview')
            selected = record['selection']
            protocol = record['current']
            if (record['key'] == key and 0 <= started - record['time'] < 180
                    and type(protocol) is int and protocol > 0 and protocol in record['supported']
                    and type(record['build']) is int and record['build'] > 0 and record['version']
                    and re.fullmatch('[a-f0-9]{64}', record['proof'])):
                if selected == 'native':
                    return selected
                if (re.fullmatch('[a-f0-9]{64}', selected)
                        and manifest(CACHE/selected, platform, game, loader) == selected):
                    return selected
        except (OSError, ValueError, KeyError, TypeError, AttributeError):
            pass
    # A cancelled preview can leave only its own private staging behind.
    prefix = 'preparing-' + slot + '-'
    for abandoned in CACHE.glob(prefix + '*'):
        if abandoned.is_dir() and not abandoned.is_symlink():
            shutil.rmtree(abandoned)
    with tempfile.TemporaryDirectory(dir=CACHE, prefix=prefix) as tmp:
        root = Path(tmp)/'release'
        root.mkdir(mode=0o700)
        result = command(Path(__file__).with_name('managed-crossplay-mods'), platform,
                         game, loader, root, 'candidate', timeout=160)
        require(result in ('native', 'proxy-candidate'), 'Unexpected resolution')
        native = result == 'native'
        if not native:
            require((root/'viaproxy.jar').is_file(), 'Missing translation candidate')
        evidence = json.loads((root/('geyser.json' if native else 'geyser-viaproxy.json')).read_bytes())
        current = evidence['current_bedrock_protocol']
        supported = evidence['bedrock_protocols']
        require(type(current) is int and current > 0 and current in supported, 'Missing protocol')
        identity = 'native'
        if not native:
            identity = manifest(root, platform, game, loader)
            verify_protocol(root, game)
            dest = CACHE/identity
            if not dest.exists():
                root.rename(dest)
            require(manifest(dest, platform, game, loader) == identity, 'Cache mismatch')
            command('sync', '-f', dest)
        pointer = Path(tmp)/'selected'
        record = dict(key=key, time=started, selection=identity, current=current,
                      supported=supported, proof=evidence['sha256'], version=evidence['version'],
                      build=evidence['build'])
        record['checksum'] = hashlib.sha256(json.dumps(record, sort_keys=True).encode()).hexdigest()
        pointer.write_text(json.dumps(record))
        pointer.replace(index)
        return identity


def checked_file(path, limit):
    # Pin every directory below the filesystem root while reading server-owned data.
    fd = os.open('/', os.O_DIRECTORY)
    try:
        for part in path.parts[1:-1]:
            require(part not in ('.', '..'), 'Invalid directory')
            child = os.open(part, os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
            os.close(fd)
            fd = child
        with os.fdopen(os.open(path.name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK,
                               dir_fd=fd), 'rb') as stream:
            st = os.fstat(stream.fileno())
            require(stat.S_ISREG(st.st_mode) and st.st_nlink == 1 and 0 < st.st_size < limit,
                    'Unsafe file')
            return stream.read(limit)
    finally:
        os.close(fd)


def verify_release(identity, platform, game, loader, hashes, retrieve=False):
    require(platform in ('fabric','neoforge') and re.fullmatch('[a-f0-9]{64}', identity), 'Invalid release')
    private(CACHE)
    root = CACHE/identity
    if retrieve and not root.exists():
        require(resolve(platform, game, loader, runtime=True) == identity, 'Publisher release differs')
    require(manifest(root, platform, game, loader) == identity, 'Cache mismatch')
    expected = {f'floodgate-{platform}.jar': digest(root/'floodgate.jar')}
    if platform == 'fabric':
        expected['fabric-api.jar'] = digest(root/'fabric-api.jar')
    require(expected == hashes, 'Managed backend differs from verified gateway release')


def provision(action, instance, *selection):
    require(re.fullmatch('jv-[a-z0-9]{6,12}', instance), 'Invalid ID')
    if action == 'retire':
        private(RUN)
        remove_probe(instance)
        configs = RUN/(instance + '.configs')
        if configs.exists():
            shutil.rmtree(configs)
        return
    if action == 'cleanup':
        private(RUN)
        if (RUN/instance).exists():
            shutil.rmtree(RUN/instance)
        return
    directory = Path('/etc/justvoxel/instances')/instance
    if action == 'commit':
        trial = Path('/var/lib/justvoxel-instance-runtime')/('translation-' + instance + '.json')
        staging = directory/'crossplay-staging'
        if (staging/'translation-trial').is_file():
            require(staging.resolve() == staging and staging.stat().st_uid == 0 and
                    staging.stat().st_mode & 0o777 == 0o700, 'Unsafe trial staging')
            require((staging/'mod-ownership.json').read_bytes() ==
                    (directory/'crossplay-mods.json').read_bytes(), 'Receipt changed')
            trial.unlink(missing_ok=True)
            shutil.rmtree(staging)
        else:
            trial.unlink(missing_ok=True)
        return
    record = json.loads((directory/'config.json').read_bytes())
    runtime = record['runtime']
    identity = runtime['translation_sha256']
    require(runtime['id'] == instance and runtime['bedrock_enabled'] and not record.get('network_member')
            and re.fullmatch('[0-9a-f]{64}', identity), 'Missing commitment')
    private(CACHE)
    root = CACHE/identity
    platform, game, loader = (runtime[k] for k in ('software', 'version', 'loader_version'))
    require(manifest(root, platform, game, loader) == identity, 'Cache mismatch')
    if action == 'status':
        require(selection == (platform, game, loader), 'Installed runtime mismatch')
        data = Path(record['storage']['data_path'])
        command(Path(__file__).with_name('managed-crossplay-mod-ownership'), 'retire-check',
                platform, data, directory/'crossplay-mods.json', 'true')
        receipt = directory/'crossplay-mods.json'
        raw = receipt.read_bytes()
        binding = json.loads(os.getxattr(receipt, 'user.justvoxel.crossplay-compatibility'))
        require(binding == dict(instance=instance, game=game, loader=loader,
                                receipt_sha256=hashlib.sha256(raw).hexdigest()), 'Receipt mismatch')
        installed = json.loads(raw)['artifacts']
        expected = {f'floodgate-{platform}.jar': digest(root/'floodgate.jar')}
        if platform == 'fabric':
            expected['fabric-api.jar'] = digest(root/'fabric-api.jar')
        require(installed == expected, 'Installed translation mismatch')
        result = {'complete': True}
        for name in artifacts(platform):
            if name.endswith('.json'):
                meta = json.loads((root/name).read_bytes())
                result[meta['project']] = {'sha256': meta['sha256']}
        print(json.dumps(result))
        return
    if action == 'stage':
        staging = directory/'crossplay-staging'
        for name in artifacts(platform):
            if name.startswith(('floodgate.', 'fabric-api.')):
                with (staging/name).open('xb') as out:
                    out.write((root/name).read_bytes())
        return
    private(RUN)
    configs = RUN/(instance + '.configs')
    if action == 'discover':
        boundary(runtime, 'minecraft')
        remove_probe(instance)
        if configs.exists():
            shutil.rmtree(configs)
        with tempfile.TemporaryDirectory(dir=RUN) as tmp:
            probe = Path(tmp)/'probe'
            populate(probe, root)
            generate(probe, game, runtime)
            private(configs)
            for source, target in [('viaproxy.yml','via.yml'), ('plugins/Geyser/config.yml','geyser.yml')]:
                (configs/target).write_bytes(checked_file(probe/source, 1048576))
            (configs/'identity').write_text(identity)
        return
    require(action in ('gateway', 'ready'), 'Invalid operation')
    end = time.monotonic() + (420 if action == 'gateway' else 90)
    if action == 'gateway':
        boundary(runtime, 'crossplay')
        # PartOf can schedule both starts concurrently on a backend restart.
        # Do not order the gateway After the backend waiting in ExecStartPost.
        backend = 'minecraft-' + instance
        while time.monotonic() < end:
            if ((configs/'identity').is_file() and
                    command('podman', 'ps', '--filter', 'name=^'+backend+'$', '--format', '{{.Names}}') == backend):
                break
            time.sleep(2)
        else:
            raise TimeoutError()
    else:
        payload(runtime, 'crossplay')
    payload(runtime, 'minecraft')
    private(configs)
    require((configs/'identity').read_text() == identity, 'Unverified configuration')
    work = RUN/instance
    data = Path(record['storage']['data_path'])
    while time.monotonic() < end:
        if action == 'ready':
            name = 'crossplay-' + instance
            logs = command('podman', 'logs', '--tail=2000', name)
            if 'Binding proxy server to' in logs and 'Geyser' in logs:
                pid = payload(runtime, 'crossplay')
                net = Path('/proc')/str(pid)/'net'
                def listening(proto, port, state):
                    for suffix in ('', '6'):
                        for line in (net/(proto+suffix)).read_text().splitlines()[1:]:
                            fields = line.split()
                            if fields[1].endswith(':%04X' % port) and fields[3] == state:
                                return True
                    return False
                if not (listening('tcp', 25568, '0A') and listening('udp', 19132, '07')):
                    time.sleep(1)
                    continue
                checks = runpy.run_path(str(Path(__file__).with_name('managed-crossplay-signaling.py')))
                transport = checks['transport']((configs/'geyser.yml').read_text())
                if transport == 'nethernet':
                    try:
                        checks['join']('127.0.0.1', runtime['bedrock_port'])
                    except (OSError, ValueError):
                        time.sleep(2)
                        continue
                require(command('podman', 'inspect', '--format', '{{.State.Running}}', name) == 'true',
                        'Gateway stopped')
                return
        elif action == 'gateway':
            logs = command('podman', 'logs', '--tail=2000', backend)
            if ('Done (' in logs and 'floodgate' in logs.lower()
                    and command('podman', 'inspect', '--format', '{{.State.Running}}', backend) == 'true'):
                command('podman', 'exec', backend, 'rcon-cli', 'list', timeout=10)
                properties = checked_file(data/'server.properties', 1048576)
                require(re.findall(rb'(?m)^online-mode=(.*)$', properties) == [b'true'], 'Online mode required')
                keys = list((data/'config').glob('*loodgate*/key.pem'))
                if len(keys) == 1:
                    key = checked_file(keys[0], 16384)
                    if work.exists():
                        shutil.rmtree(work)
                    populate(work, root, configs)
                    configure(work, 'backend', game)
                    helper = Path(__file__).with_name('playit-nethernet-geyser.py')
                    if helper.is_file():
                        runpy.run_path(str(helper))['sync_geyser_playit_nethernet'](
                            work/'plugins/Geyser',
                            int(runtime['bedrock_port']),
                            1000,
                            1000,
                            '/proxy/plugins/Geyser/playit-nxs.token',
                        )
                    target = work/'plugins/Geyser/key.pem'
                    provision_key(target, key)
                    os.chown(target, 1000, 1000)
                    payload(runtime, 'minecraft')
                    boundary(runtime, 'crossplay')
                    return
        else:
            raise ValueError()
        time.sleep(2)
    raise TimeoutError()


def candidate_status(identity, platform, game, loader):
    require(platform in ('fabric', 'neoforge') and re.fullmatch('[a-f0-9]{64}', identity), 'Invalid release')
    private(CACHE)
    root = CACHE/identity
    require(manifest(root, platform, game, loader) == identity, 'Cache mismatch')
    result = {'complete': True}
    for name in artifacts(platform):
        if name.endswith('.json'):
            meta = json.loads((root/name).read_bytes())
            result[meta['project']] = {'sha256': meta['sha256']}
    print(json.dumps(result))


if __name__ == '__main__':
    try:
        if sys.argv[1] == 'candidate-status':
            candidate_status(*sys.argv[2:])
        elif sys.argv[1] in ('verify-release', 'import-release'):
            verify_release(*sys.argv[2:6], json.loads(sys.argv[6]), sys.argv[1] == 'import-release')
        elif sys.argv[1] in ('resolve', 'preview'):
            print(resolve(*sys.argv[2:], runtime=sys.argv[1] == 'resolve'))
        else:
            provision(*sys.argv[1:])
    except subprocess.CalledProcessError as error:
        if sys.argv[1] in ('resolve', 'preview') and error.cmd[-1] == 'candidate' and error.returncode == 8:
            sys.exit(8)
        sys.exit('Managed translation verification failed.')
    except Exception:
        sys.exit('Managed translation verification failed.')
