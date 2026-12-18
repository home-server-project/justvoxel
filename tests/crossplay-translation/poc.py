"""Manual development VM experiment. Never import appliance state."""
import argparse
import fcntl
import hashlib
import io
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import socket
import struct
import subprocess
import tempfile
import signal
import time
import urllib.request
import zipfile
from xml.etree import ElementTree


def require(ok, reason):
    if not ok:
        raise SystemExit(reason)


parser = argparse.ArgumentParser()
parser.add_argument('action', choices='inspect discover prepare start status verify logs stop cleanup'.split())
parser.add_argument('platform', choices=['fabric', 'neoforge'])
parser.add_argument('game', type=str)
parser.add_argument('--accept-eula', action='store_true')
parser.add_argument('--java-port', type=int)
parser.add_argument('--bedrock-port', type=int)
parser.add_argument('--bind')
args = parser.parse_args()
action, platform, game = args.action, args.platform, args.game
require(re.fullmatch(r'[0-9]+(?:\.[0-9]+){1,2}', game), 'Expected a release number')
require(os.getuid() and not any(os.getenv(k) for k in ('CONTAINER_HOST', 'CONTAINER_CONNECTION')),
        'Use a local unprivileged development account')
root = Path.home() / ('.jv-translation-' + platform + '-' + game)
repo = Path(__file__).resolve().parents[2]
require(not root.is_symlink() and not root.resolve().is_relative_to(repo), 'Unsafe location')
backend, proxy = root/'backend', root/'proxy'
marker = root/'owner'
label = 'org.justvoxel.translation'
image_repo = 'docker.io/itzg/minecraft-server'


def pod(*cmd, timeout=25, optional=False):
    p = subprocess.run(['podman', '--remote=false', *cmd], capture_output=True,
                       text=True, errors='replace', timeout=timeout)
    if p.returncode and not optional:
        causes = ('permission denied', 'no space left on device', 'address already in use',
                  'manifest unknown', 'unauthorized', 'too many requests', 'connection refused',
                  'no such image', 'image not known', 'network is unreachable', 'no such host',
                  'operation not permitted', 'out of memory', 'timeout', 'certificate',
                  'name is already in use', 'cannot allocate memory', 'cgroup', 'invalid reference')
        reason = next((x for x in causes if x in p.stderr.lower()), 'exit ' + str(p.returncode))
        raise SystemExit('Podman ' + cmd[0] + ' failed: ' + reason)
    if cmd[0] == 'logs':
        return p.stdout + '\n' + p.stderr
    return p.stdout.strip()


require(pod('info', '--format', '{{.Host.Security.Rootless}}').lower() == 'true',
        'Rootless Podman required')


def get(url, digest=None):
    limit = (160 if digest else 12) << 20
    request = urllib.request.Request(url, headers={'User-Agent': 'JustVoxel-Cycle3A/1'})
    with urllib.request.urlopen(request, timeout=20) as response:
        require(response.url.startswith('https://'), 'Insecure redirect')
        data = response.read(limit + 1)
    require(len(data) <= limit, 'Publisher response too large')
    if digest:
        algorithm, expected = digest.split(':')
        require(algorithm in ('sha256', 'sha512') and
                hashlib.new(algorithm, data).hexdigest() == expected, 'Checksum mismatch')
        return data
    return data


def metadata(url):
    return json.loads(get(url))


def loader_version():
    if platform == 'fabric':
        rows = metadata('https://meta.fabricmc.net/v2/versions/loader/' + game)
        for row in rows:
            loader = row['loader']
            if loader.get('stable') is True and re.fullmatch(r'[0-9]+(?:\.[0-9]+){1,3}', loader['version']):
                return loader['version']
        raise SystemExit('No stable Fabric loader for ' + game)
    parts = (game.split('.') + ['0'])[:3]
    prefix = '.'.join(parts[1:] if parts[0] == '1' else parts) + '.'
    xml = get('https://maven.neoforged.net/releases/net/neoforged/neoforge/maven-metadata.xml')
    versions = [v.text for v in ElementTree.fromstring(xml).findall('./versioning/versions/version')
                if v.text.startswith(prefix) and re.fullmatch(r'[\d.]+(?:-[\w.-]+)?', v.text)]
    return max(versions, key=lambda v: ('-' not in v, int(v.split('-')[0].split('.')[-1])))


def java_version():
    catalog = metadata('https://piston-meta.mojang.com/mc/game/version_manifest_v2.json')
    entry = next(x for x in catalog['versions'] if x['id'] == game and x['type'] == 'release')
    require(entry['url'].startswith('https://piston-meta.mojang.com/'), 'Unexpected manifest')
    data = get(entry['url'])
    require(hashlib.sha1(data).hexdigest() == entry['sha1'], 'Manifest mismatch')
    return json.loads(data)['javaVersion']['majorVersion']


def via():
    release = metadata('https://api.github.com/repos/ViaVersion/ViaProxy/releases/latest')
    print('ViaProxy release', release['tag_name'], release['html_url'])
    for asset in release['assets']:
        print(asset['name'], asset.get('digest'))
    asset, = [a for a in release['assets'] if re.fullmatch(
        r'ViaProxy-[\d.]+\.jar', a['name'], re.I)]
    require(asset['browser_download_url'] == 'https://github.com/ViaVersion/ViaProxy/releases/download/'
            + release['tag_name'] + '/' + asset['name'] and
            (asset.get('digest') or '').startswith('sha256:'), 'Missing official ViaProxy digest')
    return release['tag_name'], asset['browser_download_url'], asset['digest']


def geyser():
    base = 'https://download.geysermc.org/v2/projects/geyser/versions/'
    build = metadata(base + 'latest/builds/latest')
    jar = build['downloads']['viaproxy']
    require(build['project_id'] == 'geyser' and jar['name'] == 'Geyser-ViaProxy.jar',
            'Unexpected Geyser identity')
    version = str(build['version']) + '/builds/' + str(build['build'])
    return version, base + version + '/downloads/viaproxy', 'sha256:' + jar['sha256']


def floodgate():
    project = 'bWrNNfkb'
    rows = metadata('https://api.modrinth.com/v2/project/' + project + '/version')
    row = next(x for x in rows if x['project_id'] == project and game in x['game_versions']
               and platform in x['loaders'])
    jar, = [f for f in row['files'] if f['primary']]
    require(re.fullmatch('Floodgate-' + platform + r'-[\w.+-]+\.jar', jar['filename'], re.I)
            and jar['url'] == 'https://cdn.modrinth.com/data/' + project + '/versions/'
            + row['id'] + '/' + jar['filename'], 'Unexpected Floodgate identity')
    dependencies.extend(row['dependencies'])
    return row['version_number'], jar['url'], 'sha512:' + jar['hashes']['sha512']


dependencies = []
api_path = backend/'mods/fabric-api.jar'


def fabric_api(descriptor):
    project = 'P7dR8mSH'
    required = [d for d in dependencies if d['dependency_type'] == 'required']
    require(all(d.get('project_id') == project for d in required), 'Unknown Floodgate dependency')
    if not required and not any(k == 'fabric' or k.startswith('fabric-')
                                for k in descriptor.get('depends', {})):
        return
    url = 'https://api.modrinth.com/v2/project/' + project + '/version?game_versions=%5B%22'
    rows = metadata(url + game + '%22%5D&loaders=%5B%22fabric%22%5D')
    for row in rows:
        if (row['project_id'] != project or game not in row['game_versions']
                or 'fabric' not in row['loaders']
                or any(d.get('version_id') not in (None, row['id']) for d in required)):
            continue
        jar, = [f for f in row['files'] if f['primary']]
        require(jar['url'].startswith('https://cdn.modrinth.com/data/' + project +
                                      '/versions/' + row['id'] + '/'), 'Unexpected API source')
        digest = 'sha512:' + jar['hashes']['sha512']
        data = get(jar['url'], digest)
        with zipfile.ZipFile(io.BytesIO(data)) as archive:
            require(json.loads(archive.read('fabric.mod.json'))['id'] == 'fabric-api',
                    'Unexpected Fabric API descriptor')
        if action == 'prepare':
            api_path.write_bytes(data)
        print('Fabric API', row['version_number'], digest)
        return row['version_number'], jar['url'], digest
    raise SystemExit('No matching Fabric API')


files = {via: proxy/'via.jar', geyser: proxy/'plugins/Geyser-ViaProxy.jar',
         floodgate: backend/'mods/floodgate.jar'}


def resolve():
    result = {}
    for source in (java_version, loader_version, *files):
        name = source.__name__
        try:
            value = source()
            print(name, value, flush=True)
            if source in files:
                data = get(value[1], value[2])
                with zipfile.ZipFile(io.BytesIO(data)) as jar:
                    if source == floodgate and platform == 'fabric':
                        api = fabric_api(json.loads(jar.read('fabric.mod.json')))
                        if api:
                            result['fabric_api'] = api
                    evidence = [n for n in jar.namelist() if re.search(
                        r'/(Protocol\d[^/]*To[^/]*|Bedrock_v\d+|GameProtocol|ProtocolVersion)\.class$', n)]
                    if action == 'inspect':
                        print(name, 'bundled protocol classes (inventory only)', sorted(evidence))
                    if source == via and action == 'inspect':
                        print('Config/CLI classes', [n for n in jar.namelist()
                              if '/viaproxy/' in n and re.search('Config|CLI|CommandLine', n)])
                if action in ('prepare', 'discover'):
                    files[source].parent.mkdir(parents=True, exist_ok=True)
                    files[source].write_bytes(data)
            result[name] = value
        except Exception as error:
            print(name, 'unresolved', type(error).__name__, flush=True)
    require(all(f.__name__ in result for f in (java_version, loader_version, *files)), 'Incomplete publisher evidence')
    return result


if action == 'inspect':
    print(pod('version'), pod('info', '--format', '{{.Host.NetworkBackend}}'))
    print(pod('images', '--format', '{{.Repository}}:{{.Tag}} {{.ID}}'))
    print(pod('ps', '-a', '--format', '{{.Names}} {{.Ports}}'))
    print(subprocess.check_output(['ss', '-lntu'], text=True))
    print('Free bytes', shutil.disk_usage(root.parent).free)
    print(next(x for x in Path('/proc/meminfo').read_text().splitlines() if 'MemAvailable:' in x))
    print('Use discover for isolated configuration evidence.')
    resolve()
    raise SystemExit

def interrupted(*_):
    raise SystemExit('Interrupted')


signal.signal(signal.SIGTERM, interrupted)
if action == 'discover':
    temporary = tempfile.TemporaryDirectory(dir=root.parent, prefix='.jv-discover-')
    root = Path(temporary.name)
    marker = root/'owner'
    proxy = root/'proxy'
    files = {via: proxy/'via.jar', geyser: proxy/'plugins/Geyser-ViaProxy.jar'}
    marker.write_text('jv3a-' + secrets.token_hex(12))

if action == 'prepare':
    require(args.accept_eula, 'Read https://aka.ms/MinecraftEULA and explicitly pass --accept-eula')
    if not root.exists():
        root.mkdir(mode=0o700)
        marker.write_text('jv3a-' + secrets.token_hex(12))
require(root.is_dir() and root.stat().st_uid == os.getuid() and not root.stat().st_mode & 0o077
        and marker.is_file() and not marker.is_symlink(), 'Missing private experiment')
lock = marker.open()
try:
    access = fcntl.LOCK_SH if action in ('status', 'logs', 'verify') else fcntl.LOCK_EX
    fcntl.flock(lock, access | fcntl.LOCK_NB)
except BlockingIOError:
    raise SystemExit('Experiment busy. Retry after the active operation finishes.') from None
owner = lock.read()
require(re.fullmatch('jv3a-[a-f0-9]{24}', owner), 'Bad marker')
net, server, gateway, helper = [owner + '-' + x for x in ('net', 'server', 'proxy', 'config')]
receipt = root/'receipt.json'


def owned(name):
    kind = 'network' if name == net else 'container'
    names = pod(kind, 'ls', *([] if name == net else ['-a']), '--format',
                '{{.Name}}' if name == net else '{{.Names}}').splitlines()
    if name not in names:
        return None
    item, = json.loads(pod(kind, 'inspect', name))
    labels = item.get('labels') if name == net else item['Config']['Labels']
    require((labels or {}).get(label) == owner and
            (item.get('Name') or item.get('name')).strip('/') == name, 'Foreign resource')
    return item.get('Id') or item['id']


def stop():
    for name in (helper, gateway, server):
        identity = owned(name)
        if identity:
            pod('stop', '-t', '30', identity, timeout=45)
            pod('rm', '-v', identity)
    identity = owned(net)
    if identity:
        pod('network', 'rm', identity)


if action in ('stop', 'cleanup'):
    stop()
    if action == 'cleanup':
        require(shutil.rmtree.avoids_symlink_attacks, 'Unsafe recursive removal')
        shutil.rmtree(root)
    raise SystemExit


def image(ref):
    if action == 'prepare':
        pod('pull', '--policy=missing', ref, timeout=240)
    info, = json.loads(pod('image', 'inspect', ref))
    require(ref in info['RepoTags'] and re.fullmatch('sha256:[0-9a-f]{64}', info['Digest']),
            'Missing image identity')
    print(ref, info['Id'], info['Digest'])
    state['images'][ref] = [info['Id'], info['Digest']]
    return info['Id']


def run(name, directory, options, command):
    return pod('run', '--pull=never', '--name', name, '--label', label + '=' + owner,
               '--user', '0:0', '-v', str(directory) + ':/data:Z', '-w', '/data',
               *options, *command, timeout=90)


java = ['-Xmx384M', '-Djava.awt.headless=true', '-DskipUpdateCheck=true', '-jar', 'via.jar']
mode = ['config', 'viaproxy.yml']
via_config = proxy/'viaproxy.yml'
geyser_config = proxy/'plugins/Geyser/config.yml'


import runpy
proxy_tools = runpy.run_path(str(repo/'mjust/libexec/managed-crossplay-proxy.py'))


def configure(write=False, via_only=False):
    try:
        proxy_tools['configure'](proxy, server, game, write, via_only)
    except ValueError as error:
        raise SystemExit(str(error)) from None


def isolated(runtime, arguments, generating=False):
    try:
        run(helper, proxy, ['-d', '--network', 'none', '--memory=768m', '--entrypoint', 'java'],
            [runtime, *arguments])
        identity = owned(helper)
        require(identity, 'Missing discovery container')
        deadline = time.monotonic() + 55
        while time.monotonic() < deadline:
            status = json.loads(pod('inspect', identity))[0]['State']
            output = pod('logs', identity)
            if generating and geyser_config.is_file() and 'Binding proxy server to' in output:
                break
            if not status['Running']:
                require(status['ExitCode'] == 0 or
                        (arguments[-1] == '--help' and status['ExitCode'] == 1),
                        'Discovery process exited ' + str(status['ExitCode']) + ' during ' + arguments[-1])
                break
            time.sleep(1)
        else:
            raise SystemExit('Discovery timeout during ' + arguments[-1])
        return re.sub(r'\x1b\[[0-9;]*m', '', output)
    finally:
        identity = owned(helper)
        if identity:
            pod('rm', '-f', '-v', identity)


def provision(runtime):
    version = isolated(runtime, ['--version'])
    require(re.search(r'(?m)^(?:openjdk|java) 25\b', version), 'Expected Java 25')
    isolated(runtime, [*java, *mode])
    help_text = isolated(runtime, [*java, 'cli', '--help'])
    for option in ('backend-address', 'backend-version', 'bind-address'):
        require('--' + option in help_text, 'Unsupported CLI schema: ' + option)
    print('CLI confirmed backend-address, backend-version, bind-address')
    versions = isolated(runtime, [*java, 'cli', '--list-versions'])
    require(proxy_tools['supports_backend'](versions, game),
            'ViaProxy does not list exact release ' + game)
    configure(write=True, via_only=True)
    output = isolated(runtime, [*java, *mode], generating=True)
    require('Invalid backend version' not in output and 'Binding proxy server to' in output,
            'ViaProxy rejected configuration')
    configure(via_only=True)
    configure(write=True)


if action in ('prepare', 'discover'):
    require(root.is_dir() and os.path.samestat(marker.stat(), os.fstat(lock.fileno())), 'Experiment changed')
    require(not receipt.exists() and not receipt.is_symlink(), 'Already prepared. Existing data preserved.')
    require(not any(owned(n) for n in (net, server, gateway)), 'Existing runtime preserved')
    stale = owned(helper)
    if stale:
        pod('rm', '-f', '-v', stale)
    staging = (proxy,) if action == 'discover' else (backend, proxy)
    for directory in staging:
        require(not directory.is_symlink(), 'Unexpected staging link')
        if directory.exists():
            require(not (directory/'server.properties').exists() and not (root/'ports').exists()
                    and shutil.rmtree.avoids_symlink_attacks, 'Existing runtime data preserved')
    for directory in staging:
        if directory.exists():
            shutil.rmtree(directory)
    state = resolve()
    state.update(schema=2, images={})
    if action == 'discover':
        try:
            provision(image('docker.io/library/gradle:jdk25'))
        finally:
            temporary.cleanup()
    else:
        state['backend'] = image(image_repo + ':java' + str(state['java_version']))
        state['proxy'] = image(image_repo + ':java25')
        provision(state['proxy'])
        pending = root/'receipt.tmp'
        require(not pending.is_symlink(), 'Unsafe receipt')
        pending.write_text(json.dumps(state))
        pending.replace(receipt)
    raise SystemExit

require(receipt.is_file(), 'Incomplete prepare. Use cleanup.')
state = json.loads(receipt.read_text())
require(state.get('schema') == 2, 'Old experiment. Use cleanup and prepare again.')
print('Images', state['images'], 'loader', state['loader_version'])
if 'fabric_api' in state:
    files[fabric_api] = api_path
for source, path in files.items():
    algo, expected = state[source.__name__][2].split(':')
    require(not path.is_symlink() and hashlib.new(algo, path.read_bytes()).hexdigest() == expected,
            'Changed artifact ' + path.name)


def logs(name):
    return pod('logs', '--tail', '1500', name)


def key():
    keys = list((backend/'config').glob('*/key.pem'))
    if len(keys) == 1 and 'floodgate' in keys[0].parent.name.lower():
        path = keys[0]
        require(path.resolve() == path and path.is_file() and 0 < path.stat().st_size < 16384,
                'Invalid generated key')
        return path.read_bytes()


destination = proxy/'plugins/Geyser/key.pem'
if action == 'start':
    import ipaddress
    address = str(ipaddress.IPv4Address(args.bind or '127.0.0.1'))
    j, b = args.java_port or 25575, args.bedrock_port or 19142
    require(j and b and j != b and min(j,b) >= 1024 and max(j,b) <= 65535, 'Select two test ports')
    configure()
    available = next(int(line.split()[1]) for line in Path('/proc/meminfo').read_text().splitlines()
                     if line.startswith('MemAvailable:'))
    require(available >= 2816 * 1024, 'Need at least 2816 MiB available before startup')
    require(not any(owned(n) for n in (net, server, gateway, helper)), 'Stop before restarting')
    try:
        pod('network', 'create', '--label', label + '=' + owner, net)
        loader = 'NEOFORGE_VERSION' if platform == 'neoforge' else 'FABRIC_LOADER_VERSION'
        env = ['EULA=TRUE', 'TYPE='+platform.upper(), 'VERSION='+game, 'ONLINE_MODE=TRUE',
               'ENABLE_RCON=false', 'INIT_MEMORY=256M', 'MAX_MEMORY=1024M', 'VIEW_DISTANCE=4', 'SIMULATION_DISTANCE=4', loader+'='+state['loader_version'],
               'UID=0', 'GID=0']
        run(server, backend, ['-d', '--memory=1536m', '--network', net, '-p', f'{address}:{j}:25565/tcp',
                              *[part for e in env for part in ('-e', e)]], [state['backend']])
        deadline = time.monotonic() + 330
        while time.monotonic() < deadline:
            if 'Done (' in logs(server) and key():
                break
            require(pod('inspect', '--format', '{{.State.Running}}', server) == 'true', 'Backend exited')
            time.sleep(3)
        else:
            raise SystemExit('Backend/key timeout')
        require('online-mode=true' in (backend/'server.properties').read_text().splitlines(),
                'Online authentication missing')
        require(destination.resolve() == destination, 'Unexpected plugin path')
        destination.parent.mkdir(exist_ok=True)
        try:
            proxy_tools['provision_key'](destination, key())
        except ValueError as error:
            raise SystemExit(str(error)) from None
        require(key() and destination.read_bytes() == key(), 'Floodgate provisioning failed')
        destination.chmod(0o600)
        run(gateway, proxy, ['-d', '--memory=768m', '--network', net, '--entrypoint', 'java',
                             '-p', f'{address}:{b}:19132/tcp', '-p', f'{address}:{b}:19132/udp'],
            [state['proxy'], *java, *mode])
        (root/'ports').write_text(json.dumps([address,j,b]))
    except BaseException:
        print('Partial start. Collect logs then stop before retrying.')
        raise

for name in (server, gateway):
    identity = owned(name)
    if not identity:
        print(name, 'absent')
        continue
    print(name, pod('inspect', '--format', '{{.State.Status}}', identity), pod('port', identity))
    print(pod('stats', '--no-stream', '--format', '{{.MemUsage}}', identity, optional=True))
    lines = logs(identity).splitlines()
    for event in ('Done \\(', 'ViaProxy', 'ViaVersion', 'Geyser', 'Floodgate', 'protocol',
                  'failed', 'exception', 'disconnect', 'authentication', 'joined the game'):
        matches = [i for i,line in enumerate(lines) if re.search(event,line,re.I)]
        print(event, len(matches), matches[-10:] if action == 'logs' else '')
print('Target requested', server, game, 'network', owned(net))
print('Matching key', bool(key() and destination.is_file() and destination.read_bytes() == key()))
print('Translation and authenticated join require correlated client and server evidence.')


def probe(address, port, udp=False):
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM if udp else socket.SOCK_STREAM) as sock:
        sock.settimeout(3)
        sock.connect((address, port))
        if not udp:
            return 'TCP connected'
        magic = bytes.fromhex('00ffff00fefefefefdfdfdfd12345678')
        stamp = struct.pack('>Q', int(time.time()*1000))
        sock.send(b'\x01' + stamp + magic + secrets.token_bytes(8))
        reply = sock.recv(4096)
        if reply[:9] != b'\x1c' + stamp or reply[17:33] != magic:
            raise ValueError('Unexpected pong')
        fields = reply[35:].split(b';')
        if len(fields) < 4 or fields[0] != b'MCPE' or not fields[2].isdigit():
            raise ValueError('Missing Bedrock protocol')
        return 'RakNet pong, advertised protocol ' + fields[2].decode()


if action in ('verify', 'start'):
    require(key() and destination.resolve() == destination and destination.read_bytes() == key(),
            'Floodgate key mismatch')
    require(owned(server) and owned(gateway), 'Both containers required')
    address, j, b = json.loads((root/'ports').read_text())
    checks = runpy.run_path(str(Path(__file__).with_name('signaling.py')))
    configure()
    transport = checks['transport'](geyser_config.read_text())
    print('Configured transport', transport)
    print('Translation: unverified. Authenticated gameplay: unverified.')
    pending = {'Java': lambda: probe(address, j)}
    if transport == 'nethernet':
        for proto in ('tcp', 'udp'):
            require(pod('port', gateway, '19132/' + proto) == f'{address}:{b}',
                    'Unexpected Bedrock publication ' + proto)
        def socket_check():
            table = pod('exec', gateway, 'cat', '/proc/net/udp', '/proc/net/udp6',
                        optional=True, timeout=5)
            if not checks['udp_bound'](table, 19132):
                raise ValueError('UDP listener absent')
            return 'bound inside gateway'
        pending.update({'Bedrock TCP': lambda: probe(address, b),
                        'Bedrock UDP': socket_check,
                        'NetherNet signaling': lambda: checks['join'](address, b)})
    else:
        pending['RakNet UDP'] = lambda: probe(address, b, True)
    deadline = time.monotonic() + (90 if action == 'start' else 5)
    while pending and time.monotonic() < deadline:
        for service, check in list(pending.items()):
            try:
                print(service, check())
                del pending[service]
            except (OSError, ValueError, subprocess.TimeoutExpired):
                pass
        if pending:
            time.sleep(2)
    require(not pending, 'Unconfirmed checks: ' + ', '.join(pending))
    configure()
    require('Invalid backend version' not in logs(gateway), 'Gateway rejected target version')
    require('online-mode=true' in (backend/'server.properties').read_text().splitlines(),
            'Java online mode missing')
