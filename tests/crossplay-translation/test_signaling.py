import runpy
import unittest
import tempfile
from pathlib import Path

checks = runpy.run_path(str(Path(__file__).with_name('signaling.py')))


proxy = runpy.run_path(str(Path(__file__).resolve().parents[2]/'mjust/libexec/managed-crossplay-proxy.py'))


class ProxyConfiguration(unittest.TestCase):
    def test_effective_boundary(self):
        from unittest.mock import patch
        runtime = dict(id='jv-abcdef', container_memory='2048m')
        path = '0::/jvcrossplayabcdef.slice/crossplay-jv-abcdef.service/libpod-payload-id'
        for location, ceiling in [(path, 'max'), (path, '1024'), (path.replace('abcdef', 'aaaaaa'), '2147483648')]:
            with patch.object(Path, 'read_text', side_effect=[location, ceiling]):
                with self.assertRaises(ValueError):
                    proxy['boundary'](runtime, 'crossplay', 1234)
        with patch.object(Path, 'read_text', side_effect=[path, '2147483648']):
            proxy['boundary'](runtime, 'crossplay', 1234)

    def test_candidate_stages_without_execution(self):
        import hashlib
        import json
        import zipfile
        from unittest.mock import patch
        for platform in ('fabric', 'neoforge'):
            with self.subTest(platform=platform), tempfile.TemporaryDirectory() as directory:
                base = Path(directory)
                instance = 'jv-abcdef'
                staging = base/instance/'crossplay-staging'
                staging.mkdir(parents=True)
                args = [platform, '26.2', 'fixture']
                def publisher(*cmd, **kwargs):
                    if cmd[0] == 'sync':
                        return ''
                    self.assertEqual(cmd[-1], 'candidate')
                    root = cmd[-2]
                    for name in proxy['artifacts'](platform):
                        jar = root/name
                        if name == 'viaproxy.jar':
                            with zipfile.ZipFile(jar, 'w') as archive:
                                name = 'com/viaversion/viaversion/api/protocol/version/ProtocolVersion'
                                descriptor = ('L' + name + ';').encode()
                                registry = (bytes.fromhex('cafebabe000000410003010005') + b'v26_2' +
                                            bytes([1, 0, len(descriptor)]) + descriptor +
                                            bytes.fromhex('000100000000000000010019000100020000'))
                                archive.writestr(name + '.class', registry)
                        elif name.endswith('.jar'):
                            jar.write_bytes(b'fixture')
                        else:
                            jar.write_text(json.dumps(dict(project=jar.stem, platform=platform,
                                version="fixture", build=1, current_bedrock_protocol=1, bedrock_protocols=[1],
                                game=args[1], loader=args[2], sha256=hashlib.sha256(jar.with_suffix('.jar').read_bytes()).hexdigest())))
                    return 'proxy-candidate'
                def redirect(value):
                    return base if value == '/etc/justvoxel/instances' else Path(value)
                with patch.dict(proxy['provision'].__globals__, CACHE=base, command=publisher,
                                Path=redirect, private=lambda path: self.assertIn(path, (base, base/"blobs"))):
                    identity = proxy['resolve'](*args, runtime=True)
                    with patch.dict(proxy['resolve'].__globals__, command=unittest.mock.Mock(side_effect=AssertionError)):
                        self.assertEqual(proxy['resolve'](*args), identity)
                    with self.assertRaises(ValueError):
                        proxy['verify_protocol'](base/identity, '26.20')
                    hashes = {f'floodgate-{platform}.jar':proxy['digest'](base/identity/'floodgate.jar')}
                    if platform=='fabric':
                        hashes['fabric-api.jar'] = proxy['digest'](base/identity/'fabric-api.jar')
                    # Empty destination cache. Publisher selection must independently
                    # reproduce the reviewed release before accepting backend bytes.
                    (base/identity).rename(base/'source')
                    with patch.dict(proxy['verify_release'].__globals__, command=unittest.mock.Mock(side_effect=OSError)):
                        with self.assertRaises(OSError):
                            proxy['verify_release'](identity,*args,hashes,True)
                    proxy['verify_release'](identity,*args,hashes,True)
                    with patch.dict(proxy['verify_release'].__globals__, command=unittest.mock.Mock(side_effect=AssertionError)):
                        proxy['verify_release'](identity,*args,hashes,True)
                        with self.assertRaises(ValueError):
                            proxy['verify_release'](identity,*args,dict.fromkeys(hashes,'0'*64),True)
                        with self.assertRaises(ValueError):
                            proxy['verify_release'](identity,platform,args[1],'wrong-loader',hashes)
                    runtime = dict(id=instance, software=platform, version=args[1], loader_version=args[2],
                                   translation_sha256=identity, bedrock_enabled=True)
                    (base/instance/'config.json').write_text(json.dumps(dict(runtime=runtime)))
                    proxy['provision']('stage', instance)
                    expected = {name for name in proxy['artifacts'](platform)
                                if name.startswith(('floodgate.', 'fabric-api.'))}
                    self.assertEqual({path.name for path in staging.iterdir()}, expected)
                    for name in expected:
                        self.assertEqual((staging/name).read_bytes(), (base/identity/name).read_bytes())
                    (base/identity/'viaproxy.jar').write_bytes(b'tampered')
                    with self.assertRaisesRegex(ValueError, 'Artifact mismatch'):
                        proxy['provision']('stage', instance)

    def test_verified_offline_reuse(self):
        import hashlib
        import json
        from unittest.mock import patch
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            args = ['neoforge', '26.2', '26.2.1']
            for name in proxy['artifacts'](args[0]):
                path = root/name
                if name.endswith('.json'):
                    path.write_text(json.dumps(dict(project=path.stem, platform=args[0], game=args[1],
                        loader=args[2], sha256=hashlib.sha256(b'jar').hexdigest())))
                else:
                    path.write_bytes(b'jar')
            identity = proxy['manifest'](root, *args)
            dest = root/identity
            dest.mkdir()
            for name in proxy['artifacts'](args[0]):
                (root/name).rename(dest/name)
            def native(*cmd, **kwargs):
                (cmd[-2]/'geyser.json').write_text(json.dumps(dict(current_bedrock_protocol=2,
                    bedrock_protocols=[2], sha256='a'*64, version='fixture', build=2)))
                return 'native'
            with patch.dict(proxy['resolve'].__globals__, CACHE=root, command=native,
                            private=lambda path: self.assertIn(path, (root, root/'blobs'))):
                self.assertEqual(proxy['resolve'](*args, runtime=True), 'native')
                with patch.dict(proxy['resolve'].__globals__, command=unittest.mock.Mock(side_effect=AssertionError)):
                    self.assertEqual(proxy['resolve'](*args), 'native')
                with patch.dict(proxy['resolve'].__globals__, command=lambda *a, **kw: 'proxy-candidate'):
                    with self.assertRaisesRegex(ValueError, 'Missing translation candidate'):
                        proxy['resolve'](*args, runtime=True)
                (dest/'viaproxy.jar').write_bytes(b'changed')
                with self.assertRaises(ValueError):
                    proxy['manifest'](dest, *args)
                self.assertEqual(proxy['resolve'](*args, runtime=True), 'native')

    def test_exact_release(self):
        output = 'Supported backend server versions\n  1.17.1\n  99.42\n=========='
        for game in ('1.17.1', '99.42'):
            self.assertTrue(proxy['supports_backend'](output, game))
        self.assertFalse(proxy['supports_backend'](output, '1.17'))

    def test_identity_and_configuration(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            plugin = root/'plugins/Geyser'
            plugin.mkdir(parents=True)
            key = plugin/'key.pem'
            for _ in range(2):
                proxy['provision_key'](key, b'original')
            with self.assertRaises(ValueError):
                proxy['provision_key'](key, b'mismatch')
            self.assertEqual(key.read_bytes(), b'original')
            via = root/'viaproxy.yml'
            via.write_text('frontend:\n  bind-address: auto\nbackend:\n  address: auto\n  version: auto\n')
            (plugin/'config.yml').write_text('bedrock:\n  address: auto\n  port: 1\n'
                '  clone-remote-port: true\nadvanced:\n  floodgate-key-file: auto\n')
            proxy['configure'](root, 'minecraft-jv-abcdef', '99.42', write=True)
            self.assertIn('127.0.0.1:25568', via.read_text())
            via.write_text(via.read_text().replace('127.0.0.1', '0.0.0.0'))
            with self.assertRaises(ValueError):
                proxy['configure'](root, 'minecraft-jv-abcdef', '99.42')

    def test_generate_short_lived_probe_exit_race(self):
        import json
        from unittest.mock import patch
        cid = 'a' * 64
        runtime = {'id': 'jv-abcdef', 'container_memory': '2G', 'bedrock_port': 19132}
        for still_running in (False, True):
            with self.subTest(still_running=still_running), tempfile.TemporaryDirectory() as directory:
                base = Path(directory).resolve()
                run_dir = base/'run'
                work = base/'work'
                run_dir.mkdir()
                (work/'plugins/Geyser').mkdir(parents=True)
                probe_step = {'cmd': None, 'inspected': 0}

                def fake_command(*args, **kwargs):
                    if args[:2] == ('podman', 'run'):
                        probe_step['cmd'] = args
                        probe_step['inspected'] = 0
                        (run_dir/(runtime['id'] + '.cid')).write_text(cid)
                        if args[-1] == 'viaproxy.yml':
                            via = work/'viaproxy.yml'
                            if not via.exists():
                                via.write_text('frontend:\n  bind-address: auto\nbackend:\n  address: auto\n  version: auto\n')
                            else:
                                (work/'plugins/Geyser/config.yml').write_text(
                                    'bedrock:\n  address: auto\n  port: 1\n'
                                    '  clone-remote-port: true\n  transport: nethernet\n'
                                    'advanced:\n  floodgate-key-file: auto\n')
                        return cid
                    if args[:2] == ('podman', 'inspect'):
                        probe_step['inspected'] += 1
                        if probe_step['cmd'][-1] == '--version':
                            if probe_step['inspected'] == 1:
                                return json.dumps([{'State': {'Running': True, 'Pid': 5385, 'ExitCode': 0}}])
                            return json.dumps([{'State': {'Running': still_running, 'Pid': 5385 if still_running else 0, 'ExitCode': 0}}])
                        if probe_step['cmd'][-1] == 'viaproxy.yml' and (work/'plugins/Geyser/config.yml').exists():
                            return json.dumps([{'State': {'Running': True, 'Pid': 5386, 'ExitCode': 0}}])
                        return json.dumps([{'State': {'Running': False, 'Pid': 0, 'ExitCode': 0}}])
                    if args[:2] == ('podman', 'logs'):
                        tail = probe_step['cmd'][-1]
                        if tail == '--version':
                            return 'openjdk 25.0.5\n'
                        if tail == '--help':
                            return '--backend-address --backend-version --bind-address\n'
                        if tail == '--list-versions':
                            return 'Supported backend server versions\n26.2\n==========\n'
                        if tail == 'viaproxy.yml' and (work/'plugins/Geyser/config.yml').exists():
                            return 'Binding proxy server to 127.0.0.1:25568\n'
                        return ''
                    if args[:2] == ('podman', 'rm'):
                        return ''
                    raise AssertionError(f'unexpected command: {args}')

                def fake_boundary(_runtime, _service, pid='self'):
                    if pid == 5385:
                        raise FileNotFoundError('/proc/5385/cgroup')

                with patch.dict(proxy['generate'].__globals__, RUN=run_dir, command=fake_command, boundary=fake_boundary):
                    if still_running:
                        with self.assertRaises(FileNotFoundError):
                            proxy['generate'](work, '26.2', runtime)
                    else:
                        proxy['generate'](work, '26.2', runtime)


class Signaling(unittest.TestCase):
    def test_transport(self):
        detect = checks['transport']
        for kind in ('nethernet', 'raknet'):
            self.assertEqual(detect(f'bedrock:\n  transport: "{kind}" # selected\njava:\n  transport: other'), kind)
        for config in ('', 'bedrock:\n  transport: other',
                       'bedrock:\n  transport: raknet\n  transport: nethernet'):
            with self.assertRaises(SystemExit):
                detect(config)

    def test_bound(self):
        row = '  12: 00000000:4ABC 00000000:0000 07'
        self.assertTrue(checks['udp_bound'](row, 0x4abc))
        self.assertFalse(checks['udp_bound'](row, 0x4abd))
        self.assertFalse(checks['udp_bound'](row.replace('07', '01'), 0x4abc))

    def test_join(self):
        body = b'{"version":"26.71","protocol":2259,"onlineAuth":true}'
        validate = checks['validate_join']
        self.assertIn('2259', validate(body))
        for invalid in (body[:-1], body.replace(b'true', b'false'), body.replace(b'2259', b'true'),
                        body.replace(b'2259', b'0'), body.replace(b'26.71', b'?'),
                        body[:-1] + b',"onlineAuth":true}'):
            with self.assertRaises(ValueError):
                validate(invalid)


if __name__ == '__main__':
    unittest.main()
