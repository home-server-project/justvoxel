#!/usr/bin/env python3
"""Offline publisher/artifact fixtures; no real downloads or appliance commands."""
import copy
import hashlib
import io
import json
import os
import pathlib
import sys
import subprocess
import tempfile
import unittest
import zipfile
import urllib.parse
from unittest.mock import patch

ROOT = pathlib.Path(__file__).resolve().parents[1]


def jar(descriptor, content):
    stream = io.BytesIO()
    with zipfile.ZipFile(stream, 'w') as archive:
        archive.writestr(descriptor, content)
    return stream.getvalue()


class ManagedModPreparation(unittest.TestCase):
    def setUp(self):
        source = (ROOT / 'mjust/libexec/managed-crossplay-mods').read_text().split("<<'PY'\n", 1)[1].rsplit('\nPY', 1)[0]
        definitions = source.split('try:\n    prepare()', 1)[0]
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.ns = {}
        with patch.object(sys, 'argv', ['helper', 'fabric', '26.3', '0.20.1', self.temp.name]):
            exec(compile(definitions, 'managed-crossplay-mods', 'exec'), self.ns)
        self.builds = {'geyser':123}
        self.floodgate_override = None
        self.artifacts = {}
        for project, identity in [('geyser', 'geyser-fabric'), ('floodgate', 'floodgate'), ('fabric-api', 'fabric-api')]:
            self.artifacts[project] = jar('fabric.mod.json', json.dumps({'id':identity, 'depends':{'minecraft':'~26.3', 'fabricloader':'>=0.19.5'}}))
        self.releases = [self.api_release('26.3', 'exact'), self.api_release('26.2', 'wrong-but-newer')]
        self.ns['metadata'] = self.metadata
        self.ns['fetch'] = self.fetch

    def api_release(self, game, identity):
        return {'project_id':'P7dR8mSH', 'id':identity, 'version_type':'release', 'game_versions':[game], 'loaders':['fabric'], 'date_published':'2026-10-22' if game == '26.3' else '2026-10-23', 'files':[{'primary':True, 'url':f'https://cdn.modrinth.com/data/P7dR8mSH/versions/{identity}/fabric-api.jar', 'hashes':{'sha512':hashlib.sha512(self.artifacts['fabric-api']).hexdigest()}}]}

    def floodgate_release(self, identity='AbCd1234', date='2026-10-22'):
        platform = self.ns['platform']
        name = 'Fabric' if platform == 'fabric' else 'Neoforge'
        filename = f'Floodgate-{name}-2.2.7-b70.jar'
        return {'project_id':'bWrNNfkb', 'id':identity, 'version_type':'release', 'status':'listed',
                'version_number':'2.2.7-b70', 'game_versions':['26.3'], 'loaders':[platform],
                'date_published':date, 'files':[{'primary':True, 'filename':filename,
                'url':f'https://cdn.modrinth.com/data/bWrNNfkb/versions/{identity}/{filename}',
                'hashes':{'sha512':hashlib.sha512(self.artifacts['floodgate']).hexdigest()}}]}

    def metadata(self, url):
        if url == self.ns['VERSION_URL']:
            return {'java':{'supported':'26.3'}}
        if '/bWrNNfkb/version?' in url:
            query = urllib.parse.parse_qs(urllib.parse.urlsplit(url).query)
            self.assertEqual(query, {'loaders':[json.dumps([self.ns['platform']])], 'game_versions':['["26.3"]'], 'include_changelog':['false']})
            return self.floodgate_override if self.floodgate_override is not None else [self.floodgate_release()]
        if '/P7dR8mSH/version?' in url:
            self.assertIn('26.3', url)
            return self.releases
        for project in ['geyser']:
            if f'/projects/{project}/' in url:
                return {'project_id':project, 'version':'2.12.0', 'build':self.builds[project], 'channel':'default', 'downloads':{self.ns['platform']:{'sha256':hashlib.sha256(self.artifacts[project]).hexdigest()}}}
        self.fail('Unexpected metadata endpoint: ' + url)

    def fetch(self, url, limit):
        for project in ['geyser']:
            if f'/projects/{project}/' in url:
                self.assertEqual(url, self.ns['BASE'] + project + '/versions/2.12.0/builds/' + str(self.builds[project]) + '/downloads/' + self.ns['platform'])
                return self.artifacts[project]
        if '/data/bWrNNfkb/' in url:
            releases = self.floodgate_override if self.floodgate_override is not None else [self.floodgate_release()]
            self.assertIn(url, [f['url'] for r in releases for f in r['files']])
            self.assertEqual(limit, self.ns['MAX_JAR'])
            return self.artifacts['floodgate']
        self.assertIn('/versions/exact/', url)
        return self.artifacts['fabric-api']

    def test_fabric_current_artifacts_and_exact_api(self):
        self.ns['prepare']()
        for project in ['geyser', 'floodgate', 'fabric-api']:
            self.assertEqual((pathlib.Path(self.temp.name) / (project + '.jar')).read_bytes(), self.artifacts[project])
        metadata = json.loads((pathlib.Path(self.temp.name) / 'fabric-api.json').read_text())
        self.assertEqual(metadata['version'], 'exact')

    def use_neoforge(self):
        self.ns['platform'], self.ns['loader'] = 'neoforge', '26.3.0.101'
        for project, identity in [('geyser', 'geyser_neoforge'), ('floodgate', 'floodgate')]:
            self.artifacts[project] = jar('META-INF/neoforge.mods.toml', f'[[mods]]\nmodId="{identity}"\n[[dependencies.{identity}]]\nmodId="minecraft"\nversionRange="[26.3,26.4)"\n[[dependencies.{identity}]]\nmodId="neoforge"\nversionRange="[26.3.0.0,26.4.0.0)"\n')

    def test_geyser_requires_positive_integer_build(self):
        for build in [0, -1, '1', 1.0, None, True, False]:
            with self.subTest(build=build):
                self.builds['geyser'] = build
                with self.assertRaisesRegex(ValueError, 'Invalid official build identity'):
                    self.ns['prepare']()

    def test_floodgate_verified_metadata_and_primary_fallback(self):
        for platform in ['fabric', 'neoforge']:
            if platform == 'neoforge':
                self.use_neoforge()
            for primary in [True, False, None]:
                with self.subTest(platform=platform, primary=primary), tempfile.TemporaryDirectory() as staging:
                    self.ns['staging'] = staging
                    release = self.floodgate_release()
                    if primary is None:
                        del release['files'][0]['primary']
                    else:
                        release['files'][0]['primary'] = primary
                    self.floodgate_override = [release]
                    self.ns['prepare']()
                    result = json.loads((pathlib.Path(staging) / 'floodgate.json').read_text())
                    self.assertEqual(result, {'project':'floodgate', 'publisher':'modrinth', 'project_id':'bWrNNfkb',
                        'version':release['version_number'], 'version_id':release['id'],
                        'sha256':hashlib.sha256(self.artifacts['floodgate']).hexdigest(),
                        'sha512':release['files'][0]['hashes']['sha512'], 'platform':platform,
                        'game':'26.3', 'loader':self.ns['loader']})
                    self.assertEqual((pathlib.Path(staging) / 'floodgate.jar').read_bytes(), self.artifacts['floodgate'])
                    self.assertEqual((pathlib.Path(staging) / 'fabric-api.jar').exists(), platform == 'fabric')

    def test_floodgate_metadata_and_file_rejections(self):
        for platform in ['fabric', 'neoforge']:
            if platform == 'neoforge':
                self.use_neoforge()
            valid = self.floodgate_release()
            cases = []
            for key, value in [('project_id','other'), ('version_type','beta'), ('version_type','alpha'),
                    ('game_versions',['26.2']), ('loaders',['forge']), ('game_versions','26.3'),
                    ('loaders',platform), ('date_published',None), ('id','../bad'), ('id','A'*65),
                    ('version_number',''), ('version_number',' '*3), ('version_number','a'*129)]:
                bad = copy.deepcopy(valid)
                bad[key] = value
                cases.append((key + repr(value), [bad]))
            for status in ['draft', 'scheduled', 'unknown', 'unlisted', 'archived', None]:
                bad = copy.deepcopy(valid)
                bad['status'] = status
                cases.append(('status ' + str(status), [bad]))
            address = valid['files'][0]['url']
            for url in [address.replace('cdn.modrinth.com', 'evil.example'),
                    address.replace('/bWrNNfkb/', '/Other123/'), address.replace('/AbCd1234/', '/Wrong123/'),
                    address + '?download=1', address + '#fragment', address + '?', address + '#',
                    address.replace('https:', 'http:'), address + '.jar']:
                bad = copy.deepcopy(valid)
                bad['files'][0]['url'] = url
                cases.append(('url ' + url, [bad]))
            for digest in [None, '', 'a'*127, 'A'*128, 'g'*128, '0'*128, 123]:
                bad = copy.deepcopy(valid)
                bad['files'][0]['hashes'] = {} if digest is None else {'sha512':digest}
                cases.append(('hash ' + str(digest), [bad]))
            for filename in ['../Floodgate-Fabric-b70.jar', 'Floodgate-Fabric-../b70.jar',
                    'Floodgate-Fabric-..b70.jar', 'Floodgate-Fabric-' + 'a'*256 + '.jar',
                    'Floodgate-' + ('Neoforge' if platform == 'fabric' else 'Fabric') + '-b70.jar']:
                bad = copy.deepcopy(valid)
                bad['files'][0]['filename'] = filename
                cases.append(('filename ' + filename, [bad]))
            for primary in [True, False]:
                bad = copy.deepcopy(valid)
                bad['files'][0]['primary'] = primary
                bad['files'].append(copy.deepcopy(bad['files'][0]))
                cases.append(('ambiguous primary ' + str(primary), [bad]))
            cases.extend([('not list', {}), ('too many', [valid]*1001), ('not object', [None])])
            for label, response in cases:
                with self.subTest(platform=platform, case=label), tempfile.TemporaryDirectory() as staging:
                    self.ns['staging'] = staging
                    self.floodgate_override = response
                    with self.assertRaises(ValueError):
                        self.ns['prepare']()
                    self.assertFalse((pathlib.Path(staging) / 'floodgate.json').exists())
                    self.assertFalse((pathlib.Path(staging) / 'floodgate.jar').exists())

    def test_floodgate_newest_exact_release_is_deterministic(self):
        older = self.floodgate_release('ZzYy1234', '2026-10-21')
        first = self.floodgate_release('AaBb1234')
        newest = self.floodgate_release('ZzYy1234')
        wrong = self.floodgate_release('Wrong123', '2026-10-23')
        wrong['game_versions'] = ['26.2']
        beta = self.floodgate_release('Beta1234', '2026-10-24')
        beta['version_type'] = 'beta'
        for releases in [[older, newest, first, wrong, beta], [beta, wrong, first, newest, older]]:
            with tempfile.TemporaryDirectory() as staging:
                self.ns['staging'] = staging
                self.floodgate_override = releases
                self.ns['prepare']()
                result = json.loads((pathlib.Path(staging) / 'floodgate.json').read_text())
                self.assertEqual(result['version_id'], newest['id'])

    def test_floodgate_fabric_descriptor_rejections(self):
        for identity, game, loader in [('other','26.3','>=0.19.5'), ('floodgate','26.2','>=0.19.5'), ('floodgate','26.3','>=0.21')]:
            with self.subTest(identity=identity, game=game, loader=loader), tempfile.TemporaryDirectory() as staging:
                self.ns['staging'] = staging
                self.artifacts['floodgate'] = jar('fabric.mod.json', json.dumps({'id':identity, 'depends':{'minecraft':game, 'fabricloader':loader}}))
                with self.assertRaises(ValueError):
                    self.ns['prepare']()
                self.assertFalse((pathlib.Path(staging) / 'floodgate.json').exists())

    def test_fabric_trailing_prerelease_bound_descriptors(self):
        for project, identity in [('geyser', 'geyser-fabric'), ('floodgate', 'floodgate'), ('fabric-api', 'fabric-api')]:
            self.artifacts[project] = jar('fabric.mod.json', json.dumps({'id':identity, 'depends':{'minecraft':'~26.3-', 'fabricloader':'>=0.19.5', 'fabric-api':'*', 'java':'>=25'}}))
        self.releases = [self.api_release('26.3', 'exact')]
        self.ns['prepare']()
        for project in self.artifacts:
            path = pathlib.Path(self.temp.name) / (project + '.jar')
            for game in ['26.2', '26.4']:
                with self.subTest(project=project, game=game):
                    self.ns['game'] = game
                    with self.assertRaises(ValueError):
                        self.ns['verify_mod'](path, project)

    def test_fabric_narrow_trailing_prerelease_bound(self):
        for value in ['26.3', '26.3-alpha', '26.3-alpha.1', '26.3-beta-2', '26.3-rc.1', '26.3.1']:
            with self.subTest(value=value):
                self.assertTrue(self.ns['accepts']('~26.3-', value))
        for value in ['26.2', '26.2-rc.1', '26.4', '26.4-alpha']:
            self.assertFalse(self.ns['accepts']('~26.3-', value))
        for rule in ['~26-', '~26.3--', '~26.3-*', '~26.3- || 26.4']:
            self.assertFalse(self.ns['accepts'](rule, '26.3'))
        for rule in ['26.3', '=26.3', '~26.3', '[26.3,26.4)', '>=26.3 <26.4']:
            self.assertTrue(self.ns['accepts'](rule, '26.3'))

    def test_fabric_api_never_guesses_other_game_release(self):
        self.releases = [self.api_release('26.2', 'wrong-but-newer')]
        with self.assertRaises(ValueError):
            self.ns['prepare']()
        self.assertFalse((pathlib.Path(self.temp.name) / 'fabric-api.jar').exists())

    def test_unproven_game_and_loader_fail_closed(self):
        self.ns['game'] = '26.2'
        with self.assertRaises(ValueError):
            self.ns['prepare']()
        self.ns['game'], self.ns['loader'] = '26.3', '0.16.14'
        with self.assertRaises(ValueError):
            self.ns['prepare']()

    def test_hash_failure_never_creates_replacement(self):
        original = self.metadata
        def wrong_hash(url):
            result = original(url)
            if '/projects/geyser/' in url:
                result['downloads']['fabric']['sha256'] = '0' * 64
            return result
        self.ns['metadata'] = wrong_hash
        with self.assertRaises(ValueError):
            self.ns['prepare']()
        self.assertFalse((pathlib.Path(self.temp.name) / 'geyser.jar').exists())

    def test_missing_exact_platform_never_guesses_an_artifact(self):
        original = self.metadata
        def wrong_platform(url):
            result = original(url)
            if '/projects/geyser/' in url:
                result['downloads'] = {'spigot': result['downloads']['fabric']}
            return result
        self.ns['metadata'] = wrong_platform
        with self.assertRaises(ValueError):
            self.ns['prepare']()
        self.assertFalse((pathlib.Path(self.temp.name) / 'geyser.jar').exists())

    def test_neoforge_game_loader_and_platform_fail_closed(self):
        self.ns['platform'], self.ns['loader'] = 'neoforge', '26.3.0.101'
        for project, identity in [('geyser', 'geyser_neoforge'), ('floodgate', 'floodgate')]:
            for game, loader, descriptor in [
                ('[26.2,26.3)', '[26.3.0.0,26.4.0.0)', 'META-INF/neoforge.mods.toml'),
                ('[26.3,26.4)', '[26.2.0.0,26.3.0.0)', 'META-INF/neoforge.mods.toml'),
                ('[26.3,26.4)', '[26.3.0.0,26.4.0.0)', 'fabric.mod.json'),
            ]:
                with self.subTest(project=project, game=game, loader=loader, descriptor=descriptor):
                    path = pathlib.Path(self.temp.name) / 'incompatible.jar'
                    path.write_bytes(jar(descriptor, f'[[mods]]\nmodId="{identity}"\n[[dependencies.{identity}]]\nmodId="minecraft"\nversionRange="{game}"\n[[dependencies.{identity}]]\nmodId="neoforge"\nversionRange="{loader}"\n'))
                    with self.assertRaises(ValueError):
                        self.ns['verify_mod'](path, project)

    def test_neoforge_platform_and_dependencies(self):
        self.ns['platform'], self.ns['loader'] = 'neoforge', '26.3.0.101'
        for project, identity in [('geyser', 'geyser_neoforge'), ('floodgate', 'floodgate')]:
            self.artifacts[project] = jar('META-INF/neoforge.mods.toml', f'[[mods]]\nmodId="{identity}"\n[[dependencies.{identity}]]\nmodId="minecraft"\nversionRange="[26.3,26.4)"\n[[dependencies.{identity}]]\nmodId="neoforge"\nversionRange="[26.3.0.0,26.4.0.0)"\n')
        self.ns['prepare']()
        self.assertFalse((pathlib.Path(self.temp.name) / 'fabric-api.jar').exists())
        for project in ['geyser', 'floodgate']:
            result = json.loads((pathlib.Path(self.temp.name) / (project + '.json')).read_text())
            self.assertEqual(result['platform'], 'neoforge')

    def test_official_neoforge_open_and_prerelease_ranges(self):
        self.assertTrue(self.ns['accepts']('[26.2.0.0-beta,)', '26.3.0.101'))
        self.assertFalse(self.ns['accepts']('[26.3.0.0,26.4.0.0)', '26.2.0.5'))
        self.assertTrue(self.ns['accepts']('>=25', '25.0'))

    def test_fabric_api_hash_failure_preserves_replacement_boundary(self):
        self.releases[0]['files'][0]['hashes']['sha512'] = '0' * 128
        with self.assertRaises(ValueError):
            self.ns['prepare']()
        self.assertFalse((pathlib.Path(self.temp.name) / 'fabric-api.jar').exists())

    def test_unknown_dependency_language_fails_closed(self):
        for rule in ['*', 'latest', '>=0.1 || anything', None, {'version':'26.3'}]:
            self.assertFalse(self.ns['accepts'](rule, '26.3'))



class ManagedModRetirement(unittest.TestCase):
    @unittest.skipUnless(os.geteuid() == 0, 'publication fixtures require root')
    def test_startup_and_reviewed_clone_publish_root_private_mod_ownership(self):
        helpers = ROOT / 'mjust/libexec'
        identity = 'jv-aaaaaa'
        with tempfile.TemporaryDirectory() as temp:
            root = pathlib.Path(temp)
            worker = root / 'libexec'
            worker.mkdir()
            config = root / 'instances' / identity
            config.mkdir(parents=True, mode=0o700)
            data = root / 'minecraft-instances' / identity / 'data'
            data.mkdir(parents=True, mode=0o750)
            os.chown(data, 1000, 1000)
            owner = config / 'crossplay-mods.json'
            staging = config / 'crossplay-staging'
            inputs = root / 'artifacts'
            inputs.mkdir()
            environment = dict(os.environ, JV_FIXTURE_ARTIFACTS=str(inputs))
            paths = {'geyser': 'Geyser-NeoForge.jar', 'floodgate': 'floodgate-neoforge.jar'}

            def script(name, contents):
                path = worker / name
                path.write_text(contents)
                path.chmod(0o755)
                return path

            def assert_private(path):
                info = path.stat()
                self.assertEqual((info.st_uid, info.st_gid, info.st_mode & 0o777), (0, 0, 0o600))

            for name in ('validate-instance-runtime-commit', 'validate-instance-start-memory', 'common.sh'):
                script(name, '#!/usr/bin/bash\nexit 0\n' if name != 'common.sh' else '#!/usr/bin/bash\n')
            script('managed-crossplay.sh', (helpers/'managed-crossplay.sh').read_text().replace(
                '/usr/libexec/justvoxel/mjust/', str(worker) + '/'))
            script('managed-crossplay-mods', '''#!/usr/bin/bash
set -euo pipefail
[[ $(stat -c '%u:%g:%a' -- "$4") == 0:0:700 ]]
cp -- "${JV_FIXTURE_ARTIFACTS}/"*.{jar,json} "$4/"
''')
            real_owner = script('mod-ownership-real', (helpers/'managed-crossplay-mod-ownership').read_text())
            script('managed-crossplay-mod-ownership', f'''#!/usr/bin/bash
set -euo pipefail
if [[ $1 == record && ${{JV_FIXTURE_FAIL_RECORD:-0}} == 1 ]]; then
    [[ $(stat -c '%u:%g:%a' -- "$5/ownership-before.json") == 0:0:600 ]]
    exit 1
fi
exec "{real_owner}" "$@"
''')
            startup = script('startup', (helpers/'instance-crossplay-start').read_text()
                .replace('/usr/libexec/justvoxel/mjust/', str(worker) + '/')
                .replace('/etc/justvoxel/instances', str(root / 'instances'))
                .replace('/run/justvoxel-minecraft-maintenance.lock', str(root / 'maintenance.lock')))

            def artifacts(version):
                review = {}
                for project in paths:
                    payload = f'{project} {version}'.encode()
                    digest = hashlib.sha256(payload).hexdigest()
                    (inputs / f'{project}.jar').write_bytes(payload)
                    (inputs / f'{project}.json').write_text(json.dumps(dict(project=project, sha256=digest)))
                    review[project] = dict(sha256=digest)
                return review

            def launch(group, reviewed=None, fail=False):
                record = dict(storage=dict(data_path=str(data)), runtime=dict(
                    uid=1000, gid=1000, bedrock_enabled=True, software='neoforge', version='26.3',
                    loader_version='26.3.0.101', preserve_content=reviewed is not None,
                    version_policy='pinned', start_on_boot=False))
                (config/'config.json').write_text(json.dumps(record))
                args, env = [str(startup), identity], environment.copy()
                if reviewed is not None:
                    args.extend(['--switch-reviewed', json.dumps(reviewed)])
                    env['JUSTVOXEL_MAINTENANCE_LOCK_HELD'] = '1'
                if fail:
                    env['JV_FIXTURE_FAIL_RECORD'] = '1'
                result = subprocess.run(args, env=env, user=0, group=group, umask=0o007 if group else 0o022,
                                        capture_output=True, text=True, timeout=20)
                self.assertEqual(result.returncode == 0, not fail, result.stderr)
                self.assertFalse(staging.exists())
                assert_private(owner)

            first = artifacts('systemd')
            launch(0)
            self.assertEqual(json.loads(owner.read_text())['artifacts'], {paths[k]:v['sha256'] for k,v in first.items()})
            second = artifacts('reviewed')
            launch(24027, second)
            original = owner.read_bytes()
            self.assertEqual(json.loads(original)['artifacts'], {paths[k]:v['sha256'] for k,v in second.items()})
            third = artifacts('rollback')
            launch(24027, third, fail=True)
            self.assertEqual(owner.read_bytes(), original)
            for project, name in paths.items():
                self.assertEqual((data/'mods'/name).read_bytes(), f'{project} reviewed'.encode())

    @unittest.skipUnless(os.geteuid() == 0, 'private ownership evidence requires root')
    def test_legacy_group_recovery_requires_exact_receipt_and_mod_hashes(self):
        helper = ROOT / 'mjust/libexec/managed-crossplay-mod-ownership'
        with tempfile.TemporaryDirectory() as temp:
            root = pathlib.Path(temp)
            config, mods = root/'instance', root/'data/mods'
            config.mkdir(mode=0o700)
            mods.mkdir(parents=True)
            os.chown(config, 0, 0)
            evidence = config/'crossplay-mods.json'
            installed = {'Geyser-NeoForge.jar': b'geyser', 'floodgate-neoforge.jar': b'floodgate'}
            for name, data in installed.items():
                (mods/name).write_bytes(data)
            raw = json.dumps(dict(schema=1, platform='neoforge',
                                  artifacts={name: hashlib.sha256(data).hexdigest() for name, data in installed.items()})).encode()
            expected = hashlib.sha256(raw).hexdigest()
            evidence.write_bytes(raw)
            evidence.chmod(0o600)
            mode = root/'ownership'
            mode.write_text(helper.read_text().replace("grp.getgrnam('justvoxel-web').gr_gid", '24027'))

            def recover(receipt):
                return subprocess.run(['bash',str(mode),'retire-recover','neoforge',str(mods.parent),
                                       str(evidence),'true',receipt],capture_output=True,text=True,timeout=10)

            os.chown(evidence, 0, 24028)
            self.assertNotEqual(recover(expected).returncode, 0)
            self.assertEqual(evidence.stat().st_gid, 24028)
            os.chown(evidence, 0, 24027)
            self.assertNotEqual(recover('0'*64).returncode, 0)
            (mods/'Geyser-NeoForge.jar').write_bytes(b'altered')
            self.assertNotEqual(recover(expected).returncode, 0)
            self.assertEqual(evidence.stat().st_gid, 24027)
            (mods/'Geyser-NeoForge.jar').write_bytes(installed['Geyser-NeoForge.jar'])
            result = recover(expected)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(result.stdout.strip(), expected)
            self.assertEqual(evidence.stat().st_gid, 0)
            self.assertEqual(evidence.read_bytes(), raw)

    @unittest.skipUnless(os.geteuid() == 0, 'private ownership evidence requires root')
    def test_managed_fabric_and_neoforge_require_exact_artifact_evidence(self):
        helper = ROOT / 'mjust/libexec/managed-crossplay-mod-ownership'
        for platform, names in [
            ('fabric', ['Geyser-Fabric.jar', 'floodgate-fabric.jar', 'fabric-api.jar']),
            ('neoforge', ['Geyser-NeoForge.jar', 'floodgate-neoforge.jar']),
        ]:
            with self.subTest(platform=platform), tempfile.TemporaryDirectory() as temp:
                data = pathlib.Path(temp)
                mods = data / 'mods'
                mods.mkdir()
                evidence = data / 'crossplay-mods.json'
                hashes = {}
                for name in names:
                    artifact = name.encode()
                    (mods / name).write_bytes(artifact)
                    hashes[name] = hashlib.sha256(artifact).hexdigest()
                evidence.write_text(json.dumps({'schema':1, 'platform':platform, 'artifacts':hashes}))
                evidence.chmod(0o600)

                def verify():
                    return subprocess.run(['bash', str(helper), 'retire-verify', platform, str(data), str(evidence), 'true'],
                                          capture_output=True, timeout=5).returncode
                self.assertEqual(verify(), 0)
                (mods / names[0]).unlink()
                self.assertNotEqual(verify(), 0)
                (mods / names[0]).write_bytes(names[0].encode())
                (mods / names[-1]).write_bytes(b'different artifact')
                self.assertNotEqual(verify(), 0)
                (mods / names[-1]).write_bytes(names[-1].encode())
                evidence.chmod(0o644)
                self.assertNotEqual(verify(), 0)
                self.assertTrue(evidence.exists())

    @unittest.skipUnless(os.geteuid() == 0, 'private ownership evidence requires root')
    def test_reset_retirement_verifies_legacy_receipt_and_removes_only_evidence(self):
        helper = ROOT / 'mjust/libexec/managed-crossplay-mod-ownership'
        with tempfile.TemporaryDirectory() as temp:
            root = pathlib.Path(temp)
            config, mods = root/'instance', root/'data/mods'
            config.mkdir(mode=0o700)
            config.chmod(0o700)
            os.chown(config, 0, 0)
            mods.mkdir(parents=True)
            installed = {'Geyser-NeoForge.jar': b'geyser', 'floodgate-neoforge.jar': b'floodgate'}
            for name, artifact in installed.items():
                (mods/name).write_bytes(artifact)
            evidence = config/'crossplay-mods.json'
            raw = json.dumps({'schema': 1, 'platform': 'neoforge',
                              'artifacts': {name: hashlib.sha256(artifact).hexdigest()
                                            for name, artifact in installed.items()}}).encode()
            evidence.write_bytes(raw)
            evidence.chmod(0o600)
            os.chown(evidence, 0, 24027)
            # Keep the host's justvoxel-web group database out of the fixture.
            fixture_helper = root/'ownership'
            fixture_helper.write_text(helper.read_text().replace("grp.getgrnam('justvoxel-web').gr_gid", '24027'))

            def retire(mode):
                return subprocess.run(['bash', str(fixture_helper), mode, 'neoforge', str(mods.parent),
                                       str(evidence), 'true'], capture_output=True, text=True, timeout=10)

            checked = retire('retire-check')
            self.assertEqual(checked.returncode, 0, checked.stderr)
            self.assertEqual(evidence.read_bytes(), raw)
            self.assertEqual(evidence.stat().st_gid, 24027)

            changed = mods/'Geyser-NeoForge.jar'
            changed.write_bytes(b'unverified')
            for mode in ('retire-check', 'retire-remove'):
                with self.subTest(mode=mode):
                    self.assertNotEqual(retire(mode).returncode, 0)
                    self.assertEqual(evidence.read_bytes(), raw)
                    self.assertEqual(changed.read_bytes(), b'unverified')
            changed.write_bytes(installed[changed.name])

            config.chmod(0o755)
            self.assertNotEqual(retire('retire-remove').returncode, 0)
            self.assertEqual(evidence.read_bytes(), raw)
            config.chmod(0o700)
            removed = retire('retire-remove')
            self.assertEqual(removed.returncode, 0, removed.stderr)
            self.assertFalse(evidence.exists())
            self.assertEqual({file.name: file.read_bytes() for file in mods.iterdir()}, installed)

if __name__ == '__main__':
    unittest.main()
