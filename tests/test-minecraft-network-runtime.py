#!/usr/bin/env python3
"""Bounded network configuration recovery tests; no host commands or containers.

This file is intentionally added without executing it during implementation.
"""
import base64
import hashlib
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock
from types import SimpleNamespace
import stat
import subprocess
import sys

SOURCE = Path(__file__).resolve().parents[1] / 'mjust/libexec/minecraft-network-runtime'
payload = SOURCE.read_text().split("<<'PYTHON'\n", 1)[1].rsplit('\nPYTHON', 1)[0]
runtime = {'__name__': 'network_runtime_source_test'}
exec(compile(payload, str(SOURCE), 'exec'), runtime)


class PortableStandaloneRecovery(unittest.TestCase):
    def evidence(self, original):
        configs = {name: None for name in runtime['backend_paths']('paper-family')['portable_configs']}
        configs['config/paper-global.yml'] = {
            'data': base64.b64encode(original).decode(),
            'sha256': hashlib.sha256(original).hexdigest(),
        }
        return {'schema': 1, 'configs': configs}

    def test_import_restores_standalone_without_replacing_whitelist(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root/'config').mkdir()
            (root/'config/paper-global.yml').write_bytes(b'network forwarding')
            (root/'whitelist.json').write_bytes(b'backend whitelist')
            (root/'.justvoxel-network-patches.json').write_bytes(b'network secret')
            original = b'original standalone Paper configuration\n'
            (root/runtime['PORTABLE_NAME']).write_text(json.dumps(self.evidence(original)))
            runtime['restore_portable'](str(root), os.getuid(), os.getgid(), 'paper-family')
            self.assertEqual((root/'config/paper-global.yml').read_bytes(), original)
            self.assertEqual((root/'whitelist.json').read_bytes(), b'backend whitelist')
            self.assertFalse((root/'.justvoxel-network-patches.json').exists())
            self.assertFalse((root/runtime['PORTABLE_NAME']).exists())

    def test_unknown_paths_and_bad_checksums_preserve_evidence(self):
        for malicious in ('path', 'checksum'):
            with self.subTest(malicious=malicious), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                (root/'config').mkdir()
                current = root/'config/paper-global.yml'
                current.write_bytes(b'current')
                evidence = self.evidence(b'original')
                if malicious == 'path':
                    evidence['configs']['../../outside'] = None
                else:
                    evidence['configs']['config/paper-global.yml']['sha256'] = '0'*64
                journal = root/runtime['PORTABLE_NAME']
                journal.write_text(json.dumps(evidence))
                with self.assertRaises(ValueError):
                    runtime['restore_portable'](str(root), os.getuid(), os.getgid(), 'paper-family')
                self.assertEqual(current.read_bytes(), b'current')
                self.assertTrue(journal.exists())

    def test_symlink_target_is_not_followed(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root/'config').mkdir()
            outside = root/'outside'
            outside.write_bytes(b'preserved')
            (root/'config/paper-global.yml').symlink_to(outside)
            (root/runtime['PORTABLE_NAME']).write_text(json.dumps(self.evidence(b'original')))
            with self.assertRaises(ValueError):
                runtime['restore_portable'](str(root), os.getuid(), os.getgid(), 'paper-family')
            self.assertEqual(outside.read_bytes(), b'preserved')


class BackendProfiles(unittest.TestCase):
    files = ('config/paper-global.yml', 'paper.yml', 'plugins/floodgate/key.pem',
             'plugins/floodgate/config.yml', 'plugins/floodgate-spigot.jar',
             'plugins/Geyser-Spigot.jar', '.justvoxel-network-patches.json')
    portable = ('config/paper-global.yml', 'paper.yml', 'plugins/floodgate/key.pem',
                'plugins/floodgate/config.yml')

    def test_supported_paper_family_software_resolves(self):
        for software in ('paper', 'purpur', 'pufferfish', 'leaf'):
            self.assertEqual(runtime['backend_profile'](software), 'paper-family')
        for software in ('spigot', 'vanilla', 'bedrock', '', 'unknown'):
            with self.subTest(software=software), self.assertRaises(ValueError):
                runtime['backend_profile'](software)

    def test_fabric_family_mapping(self):
        for software in ('fabric','quilt'):
            self.assertEqual(runtime['backend_profile'](software),'fabric-family')
        self.assertEqual(runtime['backend_paths']('fabric-family')['files'],
                         (runtime['FPL_FILE'],runtime['API_FILE'],runtime['FPL_CONFIG']))

    def test_forge_family_mapping_and_owned_paths(self):
        for software in ('forge','neoforge'):
            self.assertEqual(runtime['backend_profile'](software),'forge-family')
        self.assertEqual(runtime['backend_paths']('forge-family')['files'],
                         (runtime['PCF_FILE'],runtime['PCF_CONFIG']))
        self.assertEqual(runtime['backend_paths']('forge-family')['portable_configs'],
                         (runtime['PCF_CONFIG'],))

    def test_exact_ordered_ownership(self):
        self.assertEqual(set(runtime['BACKEND_PROFILES']), {'paper-family','fabric-family','forge-family'})
        paths = runtime['backend_paths']('paper-family')
        self.assertEqual(paths['files'], self.files)
        self.assertEqual(paths['portable_configs'], self.portable)

    def test_unknown_profiles_fail_before_accessing_data(self):
        with mock.patch.dict(runtime, {'safe': mock.Mock(side_effect=AssertionError('no data access'))}):
            for operation, args in (
                    ('backend_paths', ('unknown',)),
                    ('restore_portable', ('/unused', 1000, 1000, 'unknown')),
                    ('prepare_backend_profile', ('unknown', '/unused')),
                    ('publish_backend_profile', ('unknown', '/unused', 1000, 1000, {}, {}))):
                with self.subTest(operation=operation), self.assertRaises(ValueError):
                    runtime[operation](*args)


class SuspensionFileIdentity(unittest.TestCase):
    def test_single_file_ignores_atime_and_detects_replacement_or_mutation(self):
        with tempfile.TemporaryDirectory() as temporary:
            path = str(Path(temporary)/'source.bin')
            real_lstat = os.lstat
            for change in ('atime','replacement','mutation'):
                with self.subTest(change=change):
                    Path(path).write_bytes(b'original')

                    def changed(pathname):
                        if change=='atime':
                            info = real_lstat(pathname)
                            return SimpleNamespace(**{
                                field:getattr(info,field)+int(field.startswith('st_atime'))
                                for field in dir(info) if field.startswith('st_')
                            })
                        if change=='replacement':
                            replacement = Path(temporary)/'replacement.bin'
                            replacement.write_bytes(b'original')
                            replacement.replace(pathname)
                        else:
                            Path(pathname).write_bytes(b'mutation')
                        return real_lstat(pathname)

                    # Inject the change directly at the post-read path check.
                    with mock.patch.dict(runtime,{'safe':lambda name:name}), mock.patch.object(os,'lstat',changed):
                        if change=='atime':
                            self.assertEqual(runtime['single_file'](path),b'original')
                        else:
                            with self.assertRaisesRegex(ValueError,'artifact changed'):
                                runtime['single_file'](path)

    def test_move_ignores_atime_and_rejects_replacement_or_mutation(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root/'mods').mkdir()
            name = 'managed.jar'
            source = root/'mods'/name
            parked = Path(runtime['suspended_path'](str(root),name))
            original = b'original'
            plan = {'artifacts':{name:hashlib.sha256(original).hexdigest()}}
            real_stat = os.stat
            for change in ('atime','replacement','mutation'):
                with self.subTest(change=change):
                    source.write_bytes(original)

                    def changed(path,*args,**kwargs):
                        if kwargs.get('dir_fd') is None:
                            return real_stat(path,*args,**kwargs)
                        if change=='atime':
                            info = real_stat(path,*args,**kwargs)
                            return SimpleNamespace(**{
                                field:getattr(info,field)+int(field.startswith('st_atime'))
                                for field in dir(info) if field.startswith('st_')
                            })
                        if change=='replacement':
                            replacement = root/'replacement'
                            replacement.write_bytes(original)
                            replacement.replace(source)
                        else:
                            source.write_bytes(b'mutation')
                        return real_stat(path,*args,**kwargs)

                    with mock.patch.object(os,'stat',changed):
                        if change=='atime':
                            runtime['move_suspension'](str(root),plan,parking=True)
                            runtime['move_suspension'](str(root),plan,parking=True)
                            runtime['move_suspension'](str(root),plan,parking=False)
                        else:
                            with self.assertRaisesRegex(ValueError,'artifact changed while moving'):
                                runtime['move_suspension'](str(root),plan,parking=True)
                    self.assertFalse(parked.exists())
                    self.assertEqual(source.read_bytes(),b'mutation' if change=='mutation' else original)


class BackendStandaloneRecovery(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        base = Path(temporary.name)
        self.instance = 'jv-a1b2c3'
        self.root = base/'minecraft-instances'/self.instance/'data'
        self.root.mkdir(parents=True)
        self.instances = base/'instances'
        self.private = self.instances/self.instance
        self.private.mkdir(parents=True)
        self.snapshot = self.private/'network-before.json'
        self.blobs = self.private/'network-before'
        self.network = base/'network'
        (self.network/'artifacts').mkdir(parents=True)
        self.record = {'runtime': {'software':'paper', 'version':'1.20.6',
                                  'uid':os.getuid(), 'gid':os.getgid()},
                       'storage': {'data_path':str(self.root)}, 'network_member':True}
        self.state = {'config':{'enabled':True, 'members':[self.instance]},
                      'forwarding_secret':'test-forwarding-secret',
                      'floodgate_key':base64.b64encode(b'0123456789abcdef').decode()}
        self.jar = b'verified floodgate backend jar'
        artifacts = {}
        for name in runtime['EXTERNAL_ARTIFACTS'] | runtime['BAKED_ARTIFACTS']:
            data = self.jar if name == 'floodgate-spigot.jar' else ('verified '+name).encode()
            (self.network/'artifacts'/name).write_bytes(data)
            artifacts[name] = hashlib.sha256(data).hexdigest()
        (self.network/'artifacts.json').write_text(json.dumps(artifacts))
        (self.network/'state.json').write_text(json.dumps(self.state))
        self.save_record()
        original_stat = os.stat
        real_run = subprocess.run
        archive_commands = {
            ('bash',str(SOURCE.parent/'restore-archive'),'extract-full'),
            *(('bash',str(SOURCE.parent/'migration-archive'),action)
              for action in ('create-native','verify-native','extract')),
        }

        def run_fixture(command, *args, **kwargs):
            if tuple(command[:3]) in archive_commands:
                for argument in command[3:]:
                    self.assertTrue(Path(argument).resolve().is_relative_to(base.resolve()))
                return real_run(command,*args,**kwargs)
            return subprocess.CompletedProcess(command,0)

        def snapshot_stat(path, *args, **kwargs):
            info = original_stat(path, *args, **kwargs)
            # Exercise private blob cleanup without requiring a root test runner.
            if str(path).startswith(str(self.blobs)+'/'):
                return SimpleNamespace(st_mode=info.st_mode, st_uid=0)
            return info

        patches = [
            mock.patch.dict(runtime, {
                'ROOT':str(self.network), 'INSTANCE_ROOT':str(self.instances),
                'PINNED_WHITELIST_SHA256':artifacts['global-whitelist.jar'],
                'private_json':lambda path:json.loads(runtime['read'](path)),
            }),
            mock.patch.object(os, 'chown'), mock.patch.object(os, 'fchown'),
            mock.patch.object(os, 'stat', side_effect=snapshot_stat),
            mock.patch('subprocess.run',side_effect=run_fixture),
        ]
        for patch in patches:
            patch.start()
            self.addCleanup(patch.stop)
        self.original = {}
        for name in BackendProfiles.files:
            # Exercise both saved contents and originally absent managed files.
            if name in ('paper.yml', '.justvoxel-network-patches.json'):
                self.original[name] = None
            else:
                self.original[name] = ('standalone '+name).encode()
                self.write(name, self.original[name])
        self.unowned = {'whitelist.json':b'backend whitelist',
                        'server.properties':b'original properties',
                        'world/level.dat':b'world data',
                        'plugins/user.jar':b'user plugin', 'mods/user.jar':b'user mod'}
        for name, data in self.unowned.items():
            self.write(name, data)

    def write(self, name, data):
        path = self.root/name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)

    def save_record(self):
        (self.private/'config.json').write_text(json.dumps(self.record))

    def enroll(self):
        runtime['backend'](self.instance, publishing=True)

    def leave(self):
        self.record['network_member'] = False
        self.save_record()
        runtime['backend'](self.instance, publishing=True)

    def assert_unowned(self):
        for name, data in self.unowned.items():
            self.assertEqual((self.root/name).read_bytes(), data)

    def test_snapshot_publication_and_standalone_roundtrip_for_paper_family(self):
        for software in ('paper', 'purpur', 'pufferfish', 'leaf'):
            with self.subTest(software=software):
                self.record['runtime']['software'] = software
                self.record['network_member'] = True
                self.save_record()
                self.enroll()
                evidence_bytes = self.snapshot.read_bytes()
                evidence = json.loads(evidence_bytes)
                self.assertEqual(set(evidence), {'id', 'profile', 'files'})
                self.assertEqual(evidence['profile'], 'paper-family')
                self.assertEqual(tuple(evidence['files']), BackendProfiles.files)
                portable = json.loads((self.root/runtime['PORTABLE_NAME']).read_bytes())
                self.assertEqual(set(portable), {'schema', 'configs'})
                self.assertEqual(portable['schema'], 1)
                self.assertEqual(tuple(portable['configs']), BackendProfiles.portable)
                for index, name in enumerate(BackendProfiles.files):
                    original = self.original[name]
                    self.assertEqual(evidence['files'][name], None if original is None else hashlib.sha256(original).hexdigest())
                    if original is not None:
                        self.assertEqual((self.blobs/str(index)).read_bytes(), original)
                self.assertFalse((self.root/'plugins/Geyser-Spigot.jar').exists())
                self.assertEqual((self.root/'plugins/floodgate-spigot.jar').read_bytes(), self.jar)
                self.assertEqual((self.root/'plugins/floodgate/key.pem').read_bytes(), b'0123456789abcdef')
                config = (self.root/'plugins/floodgate/config.yml').read_text()
                for setting in ('key-file-name: key.pem', 'username-prefix: "."', 'replace-spaces: true',
                                'disconnect:\n  invalid-key:', '  invalid-arguments-length:',
                                'player-link:\n  enabled: false', '  enable-global-linking: false',
                                'metrics:\n  enabled: false\n  uuid: "00000000-0000-0000-0000-000000000000"',
                                'config-version: 3'):
                    self.assertIn(setting, config)
                self.assertNotIn('send-floodgate-data:', config)
                # Upgrade an enrolled backend with the old four-line config in place.
                (self.root/'plugins/floodgate/config.yml').write_bytes(
                    b'key-file-name: key.pem\nusername-prefix: "."\nreplace-spaces: true\nconfig-version: 3\n')
                self.enroll()
                self.assertEqual((self.root/'plugins/floodgate/config.yml').read_text(), config)
                self.assertEqual(self.snapshot.read_bytes(), evidence_bytes)
                self.assert_unowned()
                self.leave()
                for name, original in self.original.items():
                    if original is None:
                        self.assertFalse((self.root/name).exists())
                    else:
                        self.assertEqual((self.root/name).read_bytes(), original)
                self.assert_unowned()
                self.assertFalse(self.snapshot.exists())
                self.assertFalse(self.blobs.exists())
                self.assertFalse((self.root/runtime['PORTABLE_NAME']).exists())

    def test_existing_legacy_snapshot_needs_no_profile_metadata(self):
        self.blobs.mkdir()
        files = {}
        for index, (name, data) in enumerate(self.original.items()):
            files[name] = None if data is None else hashlib.sha256(data).hexdigest()
            if data is not None:
                blob = self.blobs/str(index)
                blob.write_bytes(data)
                blob.chmod(0o600)
        legacy_bytes = json.dumps({'id':self.instance, 'files':files}).encode()
        self.snapshot.write_bytes(legacy_bytes)
        original_atomic = runtime['atomic']
        def no_evidence_rewrite(path, *args, **kwargs):
            self.assertNotEqual(path, str(self.snapshot))
            self.assertEqual(self.snapshot.read_bytes(), legacy_bytes)
            return original_atomic(path, *args, **kwargs)
        with mock.patch.dict(runtime, {'atomic': no_evidence_rewrite}):
            runtime['backend_preflight'](self.instance)
            self.enroll()
        self.assertEqual(self.snapshot.read_bytes(), legacy_bytes)
        # Restoration ownership comes from evidence even after a software change.
        self.record['runtime']['software'] = 'fabric'
        self.write('config/paper-global.yml', b'network configuration')
        with mock.patch.dict(runtime, {'atomic': no_evidence_rewrite}):
            self.leave()
        self.assertEqual((self.root/'config/paper-global.yml').read_bytes(), self.original['config/paper-global.yml'])
        self.assert_unowned()

    def backend_bytes(self):
        return {str(path.relative_to(self.root)): path.read_bytes()
                for path in self.root.rglob('*') if path.is_file()}

    def test_preflight_is_read_only_and_requires_verified_cache(self):
        artifact = self.network/'artifacts/floodgate-spigot.jar'
        for software in ('paper', 'purpur', 'pufferfish', 'leaf'):
            with self.subTest(software=software):
                self.record['runtime']['software'] = software
                self.save_record()
                artifact.write_bytes(self.jar)
                before = self.backend_bytes()
                private_before = {str(path):path.read_bytes() for path in self.private.rglob('*') if path.is_file()}
                verify = mock.Mock(wraps=runtime['validate_artifacts'])
                forbidden = mock.Mock(side_effect=AssertionError('preflight must not publish or resolve'))
                with mock.patch.dict(runtime, {'validate_artifacts': verify, 'atomic': forbidden,
                                              'prepare': forbidden, 'fetch': forbidden}):
                    runtime['backend_preflight'](self.instance)
                verify.assert_called_once_with()
                self.assertEqual(self.backend_bytes(), before)
                self.assertFalse(self.snapshot.exists())
                self.assertFalse(self.blobs.exists())
                self.assertEqual({str(path):path.read_bytes() for path in self.private.rglob('*') if path.is_file()}, private_before)
                artifact.write_bytes(b'corrupt prepared artifact')
                with self.assertRaisesRegex(ValueError, 'installed artifact checksum mismatch'):
                    runtime['backend_preflight'](self.instance)
                artifact.unlink()
                with self.assertRaises(FileNotFoundError):
                    runtime['backend_preflight'](self.instance)
                self.assertEqual(self.backend_bytes(), before)
                self.assertFalse(self.snapshot.exists())
                self.assertFalse(self.blobs.exists())

    def test_preflight_rejects_wrong_storage_and_unsupported_software(self):
        before = self.backend_bytes()
        for change in ('storage', 'software'):
            with self.subTest(change=change):
                original_path = self.record['storage']['data_path']
                if change == 'storage':
                    self.record['storage']['data_path'] = str(self.root.parent)
                else:
                    self.record['runtime']['software'] = 'forge'
                self.save_record()
                with self.assertRaises(ValueError):
                    runtime['backend_preflight'](self.instance)
                self.record['storage']['data_path'] = original_path
                self.record['runtime']['software'] = 'paper'
                self.assertEqual(self.backend_bytes(), before)
                self.assertFalse(self.snapshot.exists())
                self.assertFalse(self.blobs.exists())

    def test_preflight_rejects_duplicate_plugins_without_mutation(self):
        import subprocess
        before = self.backend_bytes()
        with mock.patch('subprocess.run', side_effect=subprocess.CalledProcessError(1, 'managed-plugin-files')):
            with self.assertRaises(subprocess.CalledProcessError):
                runtime['backend_preflight'](self.instance)
        self.assertEqual(self.backend_bytes(), before)
        self.assertFalse(self.snapshot.exists())
        self.assertFalse(self.blobs.exists())

    def test_evidence_profile_and_exact_file_set_fail_closed(self):
        self.enroll()
        original = self.snapshot.read_bytes()
        before = self.backend_bytes()
        for bad in ('unknown', 'null', 'missing-file', 'extra-file', 'legacy-extra', 'legacy-missing'):
            with self.subTest(bad=bad):
                evidence = json.loads(original)
                if bad == 'unknown':
                    evidence['profile'] = 'future-profile'
                elif bad == 'null':
                    evidence['profile'] = None
                elif bad in ('missing-file', 'legacy-missing'):
                    del evidence['files']['paper.yml']
                else:
                    evidence['files']['plugins/unowned.jar'] = None
                if bad.startswith('legacy-'):
                    del evidence['profile']
                self.snapshot.write_text(json.dumps(evidence))
                saved = self.snapshot.read_bytes()
                for operation in (lambda: runtime['backend_preflight'](self.instance), self.enroll, self.leave):
                    self.record['network_member'] = True
                    self.save_record()
                    with self.assertRaises(ValueError):
                        operation()
                    self.assertEqual(self.snapshot.read_bytes(), saved)
                    self.assertEqual(self.backend_bytes(), before)
        self.snapshot.write_bytes(original)

    def test_active_member_requires_runtime_profile_agreement(self):
        self.enroll()
        self.record['runtime']['software'] = 'fabric'
        self.save_record()
        with self.assertRaises(ValueError):
            runtime['backend_preflight'](self.instance)
        with self.assertRaises(ValueError):
            self.enroll()

    def test_profile_bound_restore_uses_snapshot_not_current_software(self):
        self.enroll()
        self.record['runtime']['software'] = 'fabric'
        self.leave()
        for name, original in self.original.items():
            if original is not None:
                self.assertEqual((self.root/name).read_bytes(), original)
        self.assert_unowned()

    def test_backend_publication_never_resolves_artifacts(self):
        forbidden = mock.Mock(side_effect=AssertionError('publication must consume prepared cache'))
        with mock.patch.dict(runtime, {'prepare': forbidden, 'prepare_backend_profile': forbidden, 'fetch': forbidden}):
            for software in ('paper', 'purpur', 'pufferfish', 'leaf'):
                with self.subTest(software=software):
                    self.record['runtime']['software'] = software
                    self.record['network_member'] = True
                    self.save_record()
                    self.enroll()
                    self.assertEqual((self.root/'plugins/floodgate-spigot.jar').read_bytes(), self.jar)
                    self.leave()
        forbidden.assert_not_called()

    def test_bad_snapshot_identity_paths_checksum_and_symlinks_preserve_evidence(self):
        self.enroll()
        original = self.snapshot.read_bytes()
        for bad in ('identity', 'path', 'checksum', 'symlink'):
            with self.subTest(bad=bad):
                evidence = json.loads(original)
                target = self.root/'config/paper-global.yml'
                if bad == 'identity':
                    evidence['id'] = 'jv-xxxxxx'
                elif bad == 'path':
                    evidence['files']['world/level.dat'] = None
                elif bad == 'checksum':
                    evidence['files']['config/paper-global.yml'] = '0'*64
                else:
                    target.unlink()
                    target.symlink_to(self.root/'world/level.dat')
                self.snapshot.write_text(json.dumps(evidence))
                with self.assertRaises(ValueError):
                    self.leave()
                self.assertTrue(self.snapshot.exists())
                self.assert_unowned()

    def test_unsupported_or_mismatched_software_cannot_publish_as_member(self):
        self.enroll()
        before = self.snapshot.read_bytes()
        for software in ('fabric', 'quilt', 'forge', 'neoforge', 'spigot',
                         'vanilla', 'bedrock', '', 'unknown'):
            with self.subTest(software=software):
                self.record['runtime']['software'] = software
                self.save_record()
                with self.assertRaises(ValueError):
                    runtime['backend_preflight'](self.instance)
                with self.assertRaises(ValueError):
                    self.enroll()
                self.assertEqual(self.snapshot.read_bytes(), before)
                self.assert_unowned()

    def test_managed_plugin_checks_precede_snapshot_and_publication(self):
        import subprocess
        with mock.patch('subprocess.run') as command:
            command.side_effect = [None, subprocess.CalledProcessError(1, 'managed-plugin-files')]
            with self.assertRaises(subprocess.CalledProcessError):
                self.enroll()
            self.assertEqual(command.call_args_list, [
                mock.call(['/usr/libexec/justvoxel/mjust/managed-plugin-files',
                           str(self.root/'plugins'), component, keep, '--check'],
                          check=True, stdout=subprocess.DEVNULL)
                for component, keep in [('geyser', 'Geyser-Spigot.jar'),
                                        ('floodgate', 'floodgate-spigot.jar')]])
        self.assertFalse(self.snapshot.exists())
        self.assertFalse((self.root/runtime['PORTABLE_NAME']).exists())
        for name, original in self.original.items():
            if original is not None:
                self.assertEqual((self.root/name).read_bytes(), original)
        self.assert_unowned()

    def test_paper_version_specific_forwarding_patches(self):
        for software in ('paper', 'purpur', 'pufferfish', 'leaf'):
            for version, filename, parent, field in (
                    ('1.18.2', '/data/paper.yml', '$.settings', 'velocity-support'),
                    ('1.19', '/data/config/paper-global.yml', '$.proxies', 'velocity'),
                    ('LATEST', '/data/config/paper-global.yml', '$.proxies', 'velocity')):
                with self.subTest(software=software, version=version):
                    self.record['runtime']['software'] = software
                    self.record['runtime']['version'] = version
                    self.save_record()
                    self.enroll()
                    patches = json.loads((self.root/'.justvoxel-network-patches.json').read_bytes())
                    self.assertEqual(patches, {'patches':[{'file':filename, 'ops':[{'$put':{
                        'path':parent, 'key':field, 'value':{'enabled':True, 'online-mode':True,
                                                           'secret':self.state['forwarding_secret']}}}]}]})


class NetworkArtifacts(unittest.TestCase):
    def setUp(self):
        self.root = '/network-test'
        self.files = {}
        self.baked = {'limboapi.jar': b'verified stable limbo release', 'justvoxel-lobby.jar': b'local lobby output'}
        self.manifest = {}
        for name in runtime['EXTERNAL_ARTIFACTS']:
            data = ('verified external '+name).encode()
            self.files[self.root+'/artifacts/'+name] = data
            self.manifest[name] = hashlib.sha256(data).hexdigest()
        self.whitelist_hash = self.manifest['global-whitelist.jar']
        self.save_manifest()
        self.writes = []
        def atomic(path, data, *args):
            self.writes.append(path)
            self.files[path] = data
        self.patch = mock.patch.dict(runtime, {
            'ROOT': self.root,
            'PINNED_WHITELIST_SHA256': self.whitelist_hash,
            'read': lambda path, limit=1024*1024: self.files[path],
            'private_json': lambda path: json.loads(self.files[path]),
            'directory': lambda *args: None,
            'atomic': atomic,
            'baked_artifacts': lambda: dict(self.baked),
            'fetch': mock.Mock(side_effect=AssertionError('must not redownload external artifacts')),
        })
        self.patch.start()
        self.addCleanup(self.patch.stop)
        self.exists = mock.patch.object(runtime['os'].path, 'exists', side_effect=lambda path: path in self.files)
        self.exists.start()
        self.addCleanup(self.exists.stop)

    def save_manifest(self):
        self.files[self.root+'/artifacts.json'] = json.dumps(self.manifest).encode()

    def migrate(self):
        runtime['prepare']()
        self.manifest = json.loads(self.files[self.root+'/artifacts.json'])

    def test_old_four_artifact_evidence_is_validated_and_extended_atomically(self):
        old = dict(self.manifest)
        original_bytes = {name:self.files[self.root+'/artifacts/'+name] for name in old}
        self.migrate()
        self.assertEqual(set(self.manifest), runtime['EXTERNAL_ARTIFACTS'] | runtime['BAKED_ARTIFACTS'])
        for name, digest in old.items():
            self.assertEqual(self.manifest[name], digest)
            self.assertEqual(self.files[self.root+'/artifacts/'+name], original_bytes[name])
        for name, data in self.baked.items():
            self.assertEqual(self.manifest[name], hashlib.sha256(data).hexdigest())
        self.assertEqual(self.writes[-1], self.root+'/artifacts.json')
        self.assertEqual(len(self.writes), 3)

    def test_six_artifacts_validate_without_rewriting_evidence(self):
        self.migrate()
        self.writes.clear()
        runtime['prepare']()
        runtime['validate_artifacts']()
        self.assertEqual(self.writes, [])

    def test_unknown_partial_or_malformed_manifests_fail_closed(self):
        original = dict(self.manifest)
        for bad in ({**original, 'unknown.jar':'a'*64},
                    {**original, 'limboapi.jar':'a'*64},
                    {name:digest for name,digest in original.items() if name != 'floodgate-spigot.jar'},
                    {**original, 'global-whitelist.jar':'a'*64},
                    {**original, 'floodgate-spigot.jar': []}, []):
            with self.subTest(bad=bad):
                self.files[self.root+'/artifacts.json'] = json.dumps(bad).encode()
                self.writes.clear()
                with self.assertRaises(ValueError):
                    runtime['prepare']()
                self.assertEqual(self.writes, [])

    def test_each_cached_jar_is_hash_verified(self):
        self.migrate()
        for name in sorted(self.manifest):
            with self.subTest(name=name):
                path = self.root+'/artifacts/'+name
                old = self.files[path]
                self.files[path] = b'changed jar'
                with self.assertRaises(ValueError):
                    runtime['validate_artifacts']()
                self.files[path] = old

    def test_both_baked_copies_are_hash_verified_at_startup(self):
        self.migrate()
        self.files[self.root+'/state.json'] = json.dumps({'schema':1,'config':{'enabled':True}}).encode()
        with mock.patch.object(runtime['os'].path, 'lexists', return_value=False):
            runtime['check']()
            for name in sorted(self.baked):
                path = self.root+'/artifacts/'+name
                old = self.files[path]
                self.files[path] = b'changed baked artifact copy'
                with self.assertRaises(ValueError):
                    runtime['check']()
                self.files[path] = old

    def test_image_rebuild_refreshes_baked_artifacts_and_preserves_external_evidence(self):
        self.migrate()
        manifest = dict(self.manifest)
        external_bytes = {name:self.files[self.root+'/artifacts/'+name] for name in runtime['EXTERNAL_ARTIFACTS']}
        self.writes.clear()
        self.baked['limboapi.jar'] = b'another verified stable image release'
        runtime['prepare']()
        refreshed = runtime['validate_artifacts']()
        for name, data in self.baked.items():
            self.assertEqual(self.files[self.root+'/artifacts/'+name], data)
            self.assertEqual(refreshed[name], hashlib.sha256(data).hexdigest())
        for name, data in external_bytes.items():
            self.assertEqual(self.files[self.root+'/artifacts/'+name], data)
            self.assertEqual(refreshed[name], manifest[name])
        self.assertEqual(set(self.writes), {self.root+'/artifacts/'+name for name in self.baked} | {self.root+'/artifacts.json'})
        runtime['fetch'].assert_not_called()

    def test_image_refresh_rejects_corrupt_cached_baked_artifact_before_writing(self):
        self.migrate()
        self.files[self.root+'/artifacts/limboapi.jar'] = b'corrupt cached jar'
        self.baked['limboapi.jar'] = b'another verified stable image release'
        original_files = dict(self.files)
        self.writes.clear()
        with mock.patch.dict(runtime, {'baked_artifacts': mock.Mock(side_effect=AssertionError('must validate existing evidence first'))}):
            with self.assertRaisesRegex(ValueError, 'installed artifact checksum mismatch'):
                runtime['prepare']()
        self.assertEqual(self.writes, [])
        self.assertEqual(self.files, original_files)
        runtime['fetch'].assert_not_called()

    def test_velocity_start_publishes_both_baked_jars_and_generated_config(self):
        self.migrate()
        self.files[self.root+'/state.json'] = json.dumps({'schema':1,'config':{'enabled':True}}).encode()
        generated = {name:base64.b64encode(b'generated config').decode() for name in [
            'velocity/velocity.toml','velocity/forwarding.secret',
            'velocity/plugins/global-whitelist/config.properties','velocity/plugins/global-whitelist/whitelist.json',
            'velocity/plugins/floodgate/key.pem','velocity/plugins/floodgate/config.yml',
            'velocity/plugins/Geyser-Velocity/config.yml','velocity/plugins/justvoxel-lobby/lobby.conf']}
        self.files[self.root+'/generated.json'] = json.dumps(generated).encode()
        with mock.patch.object(runtime['os'].path, 'lexists', return_value=False), \
             mock.patch.object(runtime['os'], 'geteuid', return_value=0), \
             mock.patch.object(runtime['sys'], 'argv', ['helper','start-velocity']):
            runtime['main']()
        runtime['fetch'].assert_not_called()
        for name,data in self.baked.items():
            self.assertEqual(self.files[self.root+'/velocity/plugins/'+name],data)
        self.assertIn(self.root+'/velocity/plugins/justvoxel-lobby/lobby.conf',self.writes)
        self.assertNotIn('start-picolobby', SOURCE.read_text())


class BakedArtifactBoundary(unittest.TestCase):
    def test_baked_files_are_nonempty_root_owned_and_mode_0644(self):
        original = runtime['baked_artifacts']
        for uid, mode, data, valid in [(0,0o644,b'jar',True),(1,0o644,b'jar',False),
                                       (0,0o666,b'jar',False),(0,0o644,b'',False)]:
            with self.subTest(uid=uid,mode=mode,data=data), \
                 mock.patch.dict(runtime, {'read':lambda *args:data}), \
                 mock.patch.object(runtime['os'],'stat',return_value=SimpleNamespace(st_uid=uid,st_mode=stat.S_IFREG | mode)):
                if valid:
                    self.assertEqual(set(original()), runtime['BAKED_ARTIFACTS'])
                else:
                    with self.assertRaises(ValueError): original()


class NetworkPackageContract(unittest.TestCase):
    def test_stable_package_consumption(self):
        root = SOURCE.parents[2]
        containerfile = (root/'Containerfile.dev').read_text()
        prod_containerfile = (root/'Containerfile').read_text()
        build = (root/'build_files/build-common.sh').read_text()
        self.assertIn(
            'ARG MINECRAFT_NETWORK_PACKAGE_IMAGE=ghcr.io/home-server-project/minecraft-network-plugins:stable',
            containerfile.splitlines())
        self.assertIn('FROM ${MINECRAFT_NETWORK_PACKAGE_IMAGE} AS minecraft-network-package',
                      containerfile.splitlines())
        for jar in ['limboapi.jar', 'justvoxel-lobby.jar']:
            self.assertIn(
                f'COPY --from=minecraft-network-package /artifacts/{jar} /minecraft-network-artifacts/{jar}',
                containerfile.splitlines())
        for cf in (containerfile, prod_containerfile):
            self.assertIn(
                'COPY --from=minecraft-network-package /metadata/velocity-release.json /minecraft-network-artifacts/velocity-release.json',
                cf.splitlines())
        self.assertIn('install -d -m0755 /usr/lib/justvoxel/minecraft-network', build)
        self.assertIn('for network_plugin in limboapi justvoxel-lobby; do', build)
        self.assertIn('[[ -s "/ctx/minecraft-network-artifacts/${network_plugin}.jar" ]]', build)
        self.assertIn(
            'install -o0 -g0 -m0644 "/ctx/minecraft-network-artifacts/${network_plugin}.jar" '
            '"/usr/lib/justvoxel/minecraft-network/${network_plugin}.jar"', build)
        self.assertIn(
            'install -o0 -g0 -m0644 /ctx/minecraft-network-artifacts/velocity-release.json '
            '/usr/lib/justvoxel/minecraft-network/velocity-release.json', build)
        for path in ['build_files/build-minecraft-network-plugins.sh',
                     'build_files/resolve-limboapi-release.py',
                     'build_files/resolve-velocity-release.py', 'velocity-lobby']:
            self.assertFalse((root/path).exists(), path)
        for name in ['build-testing.yml', 'build.yml', '../actions/build-dev/action.yml']:
            workflow = (root/'.github/workflows'/name).read_text()
            self.assertNotIn('actions/setup-java', workflow)
            self.assertNotIn('build-minecraft-network-plugins.sh', workflow)


class VelocityRuntimeReleaseSync(unittest.TestCase):
    def test_sync_velocity_runtime_writes_env_and_prunes_stale_jars(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)/'net'
            baked = Path(tmp)/'baked'
            velocity_dir = root/'velocity'
            velocity_dir.mkdir(parents=True)
            baked.mkdir(parents=True)
            stale = velocity_dir/'velocity-4.4.1-1.jar'
            current = velocity_dir/'velocity-4.3.1-45.jar'
            other = velocity_dir/'velocity.toml'
            stale.write_bytes(b'old')
            current.write_bytes(b'good')
            other.write_text('keep')
            release_path = baked/'velocity-release.json'
            release_path.write_text(json.dumps({
                'project': 'velocity',
                'channel': 'STABLE',
                'version': '4.3.1',
                'build': 45,
                'filename': 'velocity-4.3.1-45.jar',
            }))
            release_path.chmod(0o644)
            written = {}
            def fake_atomic(path, data, uid=0, gid=0, mode=0o600):
                written[path] = (data, uid, gid, mode)
            with mock.patch.dict(runtime, {'ROOT': str(root), 'BAKED_ROOT': str(baked), 'atomic': fake_atomic, 'safe': lambda p: p}), \
                 mock.patch.object(runtime['os'], 'lstat', side_effect=lambda p: SimpleNamespace(st_uid=0, st_mode=stat.S_IFREG | 0o644)):
                runtime['sync_velocity_runtime']()
            self.assertEqual(written[str(root/'velocity.env')],
                             (b'VELOCITY_VERSION=4.3.1\nVELOCITY_BUILD_ID=45\n', 0, 0, 0o600))
            self.assertFalse(stale.exists())
            self.assertTrue(current.exists())
            self.assertTrue(other.exists())

    def test_sync_velocity_runtime_placeholder_when_absent_and_rejects_bad_release(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)/'net'
            baked = Path(tmp)/'baked'
            root.mkdir()
            baked.mkdir()
            written = {}
            def fake_atomic(path, data, uid=0, gid=0, mode=0o600):
                written[path] = (data, uid, gid, mode)
            with mock.patch.dict(runtime, {'ROOT': str(root), 'BAKED_ROOT': str(baked), 'atomic': fake_atomic}):
                runtime['sync_velocity_runtime']()
            self.assertEqual(written[str(root/'velocity.env')], (b'# Managed by JustVoxel\n', 0, 0, 0o600))

            bad_path = baked/'velocity-release.json'
            bad_path.write_text(json.dumps({
                'project': 'velocity',
                'channel': 'ALPHA',
                'version': '4.4.1',
                'build': 1,
                'filename': 'velocity-4.4.1-1.jar',
            }))
            bad_path.chmod(0o644)
            with mock.patch.dict(runtime, {'ROOT': str(root), 'BAKED_ROOT': str(baked), 'atomic': fake_atomic}), \
                 mock.patch.object(runtime['os'], 'lstat', return_value=SimpleNamespace(st_uid=0, st_mode=stat.S_IFREG | 0o644)):
                with self.assertRaisesRegex(ValueError, 'invalid baked velocity release'):
                    runtime['sync_velocity_runtime']()


# Tiny synthetic jars carry only descriptors; no large fixtures or downloads.
def fabric_jar(identity='fabricproxy-lite', dependencies=None, nested=None, version='1.0.0'):
    import io
    import zipfile
    desc = {'schemaVersion':1,'id':identity,'version':version,
            'depends':dependencies if dependencies is not None else {
                'minecraft':'~1.20.6','fabricloader':'>=0.15.0'}}
    if nested:
        desc['jars'] = [{'file':'META-INF/jars/'+name} for name in nested]
    output = io.BytesIO()
    with zipfile.ZipFile(output,'w') as jar:
        jar.writestr('fabric.mod.json',json.dumps(desc))
        for name,data in (nested or {}).items():
            jar.writestr('META-INF/jars/'+name,data)
    return output.getvalue()


def fabric_release(project, data, identity='release1'):
    return {'project_id':project,'id':identity,'version_type':'release','status':'listed',
            'date_published':'2026-01-01T00:00:00Z','version_number':'1.0.0',
            'game_versions':['1.20.6'],'loaders':['fabric'],'dependencies':[],
            'files':[{'primary':True,'filename':'mod.jar','size':len(data),
                      'url':'https://cdn.modrinth.com/data/'+project+'/versions/'+identity+'/mod.jar',
                      'hashes':{'sha512':hashlib.sha512(data).hexdigest()}}]}


class FabricResolution(unittest.TestCase):
    def test_exact_release_and_artifact(self):
        data = fabric_jar()
        release = fabric_release(runtime['FPL_PROJECT'],data)
        with mock.patch.dict(runtime,{'modrinth_metadata':mock.Mock(return_value=[release]),
                                     'fetch_modrinth_artifact':mock.Mock(return_value=data)}):
            self.assertEqual(runtime['modrinth_release'](runtime['FPL_PROJECT'],'1.20.6'),[release])
            blob,mods,entry = runtime['release_artifact'](release,runtime['FPL_PROJECT'],'1.20.6','fabricproxy-lite')
        self.assertEqual(blob,data)
        self.assertEqual(entry['release_id'],'release1')
        runtime['verify_dependencies'](mods,'1.20.6','0.16.14','21.0')
        with self.assertRaises(ValueError):
            runtime['verify_dependencies'](mods,'1.20.6','0.14.0','21.0')

    def test_publisher_and_artifact_mismatches(self):
        for bad in ('project','game','primary','cdn','path','hash','id','dependency'):
            with self.subTest(bad=bad):
                data = fabric_jar('wrong-id' if bad=='id' else 'fabricproxy-lite',
                                  {'minecraft':'~1.20.6','fabricloader':'>=0.15.0','unknown':'*'} if bad=='dependency' else None)
                release = fabric_release(runtime['FPL_PROJECT'],data)
                if bad=='project': release['project_id']='wrong'
                if bad=='game': release['game_versions']=['1.21']
                if bad=='primary': release['files'][0]['primary']=False
                if bad=='cdn': release['files'][0]['url']=release['files'][0]['url'].replace('cdn.modrinth.com','example.com')
                if bad=='path': release['files'][0]['url']=release['files'][0]['url'].replace('release1','other')
                if bad=='hash': release['files'][0]['hashes']['sha512']='0'*128
                with mock.patch.dict(runtime,{'fetch_modrinth_artifact':mock.Mock(return_value=data)}), self.assertRaises(ValueError):
                    _,mods,_ = runtime['release_artifact'](release,runtime['FPL_PROJECT'],'1.20.6','fabricproxy-lite')
                    runtime['verify_dependencies'](mods,'1.20.6','0.16.14','21.0')

    def test_unknown_ranges_fail_closed(self):
        self.assertFalse(runtime['accepts']('^0.1 || arbitrary','0.16.14'))
        self.assertFalse(runtime['accepts']('>=0.17','0.16.14'))
        self.assertTrue(runtime['accepts']('>=0.15 <0.17','0.16.14'))

    def test_quilt_requires_authoritative_selected_loader_provides(self):
        import io
        import zipfile
        record = {'runtime':{'software':'quilt','version':'1.20.6','loader_version':'0.26.4',
                             'image_tag':'java21'},'storage':{'data_path':'/unused'}}
        for valid in (True,False):
            output = io.BytesIO()
            with zipfile.ZipFile(output,'w') as jar:
                jar.writestr('quilt.mod.json',json.dumps({'quilt_loader':{'id':'quilt_loader',
                    'version':'0.26.4','provides':[{'id':'fabricloader','version':'0.16.14'}] if valid else []}}))
            data = output.getvalue()
            def download(url,limit=runtime['MAX_JAR']):
                return hashlib.sha512(data).hexdigest().encode() if url.endswith('.sha512') else data
            with mock.patch('subprocess.run') as verifier, mock.patch.dict(runtime,{'fetch_modrinth_artifact':download}):
                if valid:
                    self.assertEqual(runtime['fabric_loader'](record),'0.16.14')
                else:
                    with self.assertRaises(ValueError): runtime['fabric_loader'](record)
                self.assertEqual(verifier.call_args.args[0][2:4],['quilt','1.20.6'])


class FabricNetworkLifecycle(unittest.TestCase):
    write = BackendStandaloneRecovery.write
    save_record = BackendStandaloneRecovery.save_record
    leave = BackendStandaloneRecovery.leave
    assert_unowned = BackendStandaloneRecovery.assert_unowned

    def setUp(self):
        BackendStandaloneRecovery.setUp(self)
        # Reuse paths and private-file mocks; replace just the Paper-owned fixture.
        for name in BackendProfiles.files:
            target = self.root/name
            if target.exists(): target.unlink()
        self.original = {}
        self.record['runtime'].update(software='fabric',version='1.20.6',loader_version='0.16.14',image_tag='java21')
        self.save_record()
        self.unowned['mods/user.jar'] = fabric_jar('unrelated-mod')
        self.write('mods/user.jar',self.unowned['mods/user.jar'])
        self.state['schema']=1
        self.state['forwarding_secret']='a'*64
        (self.network/'state.json').write_text(json.dumps(self.state))
        real_stat = os.stat
        def stage_stat(path,*args,**kwargs):
            info = real_stat(path,*args,**kwargs)
            if str(path).startswith(str(self.private/'network-staging')):
                return SimpleNamespace(st_mode=info.st_mode,st_uid=0)
            return info
        patch = mock.patch.object(os,'stat',side_effect=stage_stat)
        patch.start()
        self.addCleanup(patch.stop)
        self.config = b'# preserve comments\nsecret = "standalone" # keep\nhackEarlySend = true\n'
        self.write(runtime['FPL_CONFIG'],self.config)
        self.api = fabric_jar('fabric-api',version='0.100.0+1.20.6')
        self.fpl = fabric_jar(dependencies={'minecraft':'~1.20.6','fabricloader':'>=0.15.0','fabric-api':'>=0.100.0'})
        self.releases = {runtime['FPL_PROJECT']:fabric_release(runtime['FPL_PROJECT'],self.fpl),
                         runtime['API_PROJECT']:fabric_release(runtime['API_PROJECT'],self.api,'api1')}
        def metadata(url,limit):
            import urllib.parse
            query = urllib.parse.parse_qs(urllib.parse.urlsplit(url).query)
            self.assertEqual(json.loads(query['loaders'][0]),['fabric'])
            self.assertEqual(json.loads(query['game_versions'][0]),['1.20.6'])
            for project,release in self.releases.items():
                if '/project/'+project+'/' in url: return json.dumps([release]).encode()
            raise AssertionError('unexpected publisher request')
        def download(url,limit=runtime['MAX_JAR']):
            return self.api if '/'+runtime['API_PROJECT']+'/' in url else self.fpl
        patch = mock.patch.dict(runtime,{'modrinth_metadata':lambda url:json.loads(metadata(url,2*1024*1024)),'fetch_modrinth_artifact':download,
                                        'fabric_loader':lambda record:'0.16.14'})
        patch.start()
        self.addCleanup(patch.stop)

    def data_bytes(self):
        return {str(path.relative_to(self.root)):path.read_bytes() for path in self.root.rglob('*') if path.is_file()}

    def prepare(self):
        before = self.data_bytes()
        runtime['backend_preflight'](self.instance)
        self.assertEqual(self.data_bytes(),before)

    def publish(self):
        forbidden = mock.Mock(side_effect=AssertionError('publication made a provider request'))
        with mock.patch.dict(runtime,{'fetch':forbidden,'fetch_modrinth_artifact':forbidden,'fabric_loader':forbidden}):
            runtime['backend'](self.instance,publishing=True)
        forbidden.assert_not_called()

    def test_reset_reads_and_retires_verified_staging_without_touching_server_data(self):
        self.prepare()
        self.record['runtime']['id'] = self.instance
        self.record['network_member'] = False
        self.save_record()
        stage = self.private/'network-staging'
        retiring = self.private/'network-retiring'
        before = self.data_bytes()
        real_lstat = os.lstat

        def private_lstat(path, *args, **kwargs):
            info = real_lstat(path, *args, **kwargs)
            if str(path).startswith((str(stage), str(retiring))):
                return SimpleNamespace(st_mode=info.st_mode, st_uid=0, st_gid=0, st_nlink=info.st_nlink)
            return info

        def retire(mode):
            with mock.patch.object(os, 'geteuid', return_value=0), mock.patch.object(
                    sys, 'argv', ['minecraft-network-runtime', 'backend-retire-stage', self.instance, mode]):
                runtime['main']()

        with mock.patch.object(os, 'lstat', side_effect=private_lstat):
            retire('check')
            self.assertTrue((stage/'manifest.json').exists())
            self.record['network_member'] = True
            self.save_record()
            with self.assertRaisesRegex(ValueError, 'invalid standalone instance'):
                retire('apply')
            self.record['network_member'] = False
            self.save_record()
            pending = self.network/'pending.json'
            pending.write_text('{}')
            with self.assertRaisesRegex(ValueError, 'invalid standalone instance'):
                retire('resume')
            self.assertTrue(pending.exists())
            pending.unlink()
            self.assertTrue((stage/'manifest.json').exists())
            unexpected = stage/'unexpected'
            unexpected.write_bytes(b'must keep')
            with self.assertRaises(ValueError):
                retire('apply')
            self.assertEqual(unexpected.read_bytes(), b'must keep')
            unexpected.unlink()
            manifest = stage/'manifest.json'
            saved_manifest = manifest.read_bytes()
            invalid = json.loads(saved_manifest)
            invalid['instance'] = 'jv-another'
            manifest.write_text(json.dumps(invalid))
            with self.assertRaises(ValueError):
                retire('check')
            manifest.write_bytes(saved_manifest)
            stage.rename(retiring)
            next(retiring.glob('*.jar')).unlink()
            with self.assertRaises(ValueError):
                retire('check')
            retire('resume')
            self.assertTrue((retiring/'manifest.json').exists())
            retire('apply')
        self.assertFalse(stage.exists())
        self.assertFalse(retiring.exists())
        self.assertEqual(self.data_bytes(), before)

    def test_fabric_and_quilt_roundtrip_uses_exact_staging(self):
        for software in ('fabric','quilt'):
            with self.subTest(software=software):
                self.record['runtime']['software']=software
                self.record['network_member']=True
                self.save_record()
                self.prepare()
                manifest = json.loads((self.private/'network-staging/manifest.json').read_text())
                self.assertEqual(manifest['context']['software'],software)
                self.assertEqual(manifest['context']['profile'],'fabric-family')
                self.assertEqual(manifest['context']['game'],'1.20.6')
                self.assertEqual(manifest['context']['loader'],'0.16.14')
                self.assertEqual(manifest['artifacts'][runtime['FPL_FILE']]['project_id'],runtime['FPL_PROJECT'])
                self.assertEqual(manifest['artifacts'][runtime['FPL_FILE']]['release_id'],'release1')
                self.publish()
                evidence = json.loads(self.snapshot.read_text())
                self.assertEqual(evidence['profile'],'fabric-family')
                self.assertEqual(set(evidence['files']),set(runtime['backend_paths']('fabric-family')['files']))
                self.assertEqual((self.root/runtime['FPL_FILE']).read_bytes(),self.fpl)
                self.assertEqual((self.root/runtime['API_FILE']).read_bytes(),self.api)
                self.assertIn(b'hackEarlySend = true', (self.root/runtime['FPL_CONFIG']).read_bytes())
                self.publish() # ordinary startup remains offline and idempotent
                self.leave()
                self.assertEqual((self.root/runtime['FPL_CONFIG']).read_bytes(),self.config)
                self.assertFalse((self.root/runtime['FPL_FILE']).exists())
                self.assertFalse((self.root/runtime['API_FILE']).exists())
                self.assert_unowned()

    def test_user_api_is_preserved_and_not_installed_again(self):
        self.write('mods/user-fabric-api.jar',self.api)
        self.prepare()
        self.publish()
        self.assertFalse((self.root/runtime['API_FILE']).exists())
        self.leave()
        self.assertEqual((self.root/'mods/user-fabric-api.jar').read_bytes(),self.api)

    def test_no_external_api_when_bundled(self):
        self.fpl = fabric_jar(nested={'api.jar':self.api}, dependencies={
            'minecraft':'~1.20.6','fabricloader':'>=0.15.0','fabric-api':'>=0.100.0'})
        self.releases[runtime['FPL_PROJECT']] = fabric_release(runtime['FPL_PROJECT'],self.fpl)
        self.prepare()
        self.publish()
        self.assertFalse((self.root/runtime['API_FILE']).exists())

    def test_conflicts_duplicates_and_symlinks_fail_before_data_changes(self):
        cases = ('fpl','duplicate-fpl','api','canonical','symlink','unknown-dependency','config')
        for bad in cases:
            with self.subTest(bad=bad):
                # Each case resets only the files created by the preceding case.
                for name in ('mods/user-fpl.jar','mods/other-fpl.jar','mods/api1.jar','mods/api2.jar',runtime['FPL_FILE']):
                    target = self.root/name
                    if target.is_symlink() or target.exists(): target.unlink()
                self.write(runtime['FPL_CONFIG'],self.config)
                if bad in ('fpl','duplicate-fpl'): self.write('mods/user-fpl.jar',self.fpl)
                if bad=='duplicate-fpl': self.write('mods/other-fpl.jar',self.fpl)
                if bad=='api':
                    self.write('mods/api1.jar',self.api)
                    self.write('mods/api2.jar',self.api)
                if bad=='canonical': self.write(runtime['FPL_FILE'],self.fpl)
                if bad=='symlink': (self.root/runtime['FPL_FILE']).symlink_to(self.root/'mods/user.jar')
                if bad=='config': self.write(runtime['FPL_CONFIG'],b'secret = """ambiguous\nvalue"""\n')
                if bad=='unknown-dependency':
                    self.releases[runtime['FPL_PROJECT']]['dependencies']=[{'dependency_type':'required','project_id':'unknown'}]
                else: self.releases[runtime['FPL_PROJECT']]['dependencies']=[]
                before = self.data_bytes()
                with self.assertRaises(ValueError): runtime['backend_preflight'](self.instance)
                self.assertEqual(self.data_bytes(),before)
                self.assertFalse(self.snapshot.exists())

    def test_modified_staging_and_context_are_rejected_without_publication(self):
        self.prepare()
        stage = self.private/'network-staging'
        manifest = stage/'manifest.json'
        saved = manifest.read_bytes()
        before = self.data_bytes()
        for field in ('profile','software','game','loader','data_path'):
            changed = json.loads(saved)
            changed['context'][field]='changed'
            manifest.write_text(json.dumps(changed))
            with self.assertRaises(ValueError): self.publish()
            self.assertEqual(self.data_bytes(),before)
            self.assertFalse(self.snapshot.exists())
        manifest.write_bytes(saved)
        artifact = stage/Path(runtime['FPL_FILE']).name
        artifact.write_bytes(b'tampered')
        with self.assertRaises(ValueError): self.publish()
        self.assertEqual(self.data_bytes(),before)

    def test_portable_standalone_removes_only_verified_network_artifacts(self):
        self.write('mods/user-fabric-api.jar',self.api)
        self.prepare()
        self.publish()
        evidence = json.loads((self.root/runtime['PORTABLE_NAME']).read_text())
        self.assertEqual(evidence['schema'],2)
        self.assertEqual(evidence['artifacts'][runtime['API_FILE']],None)
        runtime['restore_portable'](str(self.root),os.getuid(),os.getgid(),'fabric-family')
        self.assertEqual((self.root/runtime['FPL_CONFIG']).read_bytes(),self.config)
        self.assertFalse((self.root/runtime['FPL_FILE']).exists())
        self.assertEqual((self.root/'mods/user-fabric-api.jar').read_bytes(),self.api)
        self.assert_unowned()

    def test_failed_partial_publication_restores_original(self):
        self.prepare()
        original = runtime['atomic']
        def fail(path,*args,**kwargs):
            if path==str(self.root/runtime['API_FILE']): raise OSError('interrupted copy')
            return original(path,*args,**kwargs)
        with mock.patch.dict(runtime,{'atomic':fail}), self.assertRaises(OSError): self.publish()
        self.leave()
        self.assertEqual((self.root/runtime['FPL_CONFIG']).read_bytes(),self.config)
        self.assertFalse((self.root/runtime['FPL_FILE']).exists())
        self.assert_unowned()

    def test_changed_mod_inventory_fails_apply_but_normal_start_allows_new_unrelated_mod(self):
        self.prepare()
        self.write('mods/new-user.jar',fabric_jar('another-mod'))
        before = self.data_bytes()
        with self.assertRaises(ValueError): self.publish()
        self.assertEqual(self.data_bytes(),before)
        # New preflight binds this Apply to the new inventory.
        self.prepare()
        self.publish()
        self.write('mods/after-enrollment.jar',fabric_jar('later-mod'))
        forbidden = mock.Mock(side_effect=AssertionError('startup must stay offline'))
        with mock.patch.dict(runtime,{'fetch':forbidden,'fetch_modrinth_artifact':forbidden}):
            runtime['backend'](self.instance)
        self.assertIn(b'later-mod',(self.root/'mods/after-enrollment.jar').read_bytes())

    def test_changed_network_artifact_is_preserved_on_leave_and_portable_restore(self):
        self.prepare()
        self.publish()
        target = self.root/runtime['FPL_FILE']
        target.write_bytes(fabric_jar('unrelated-mod'))
        changed = target.read_bytes()
        with self.assertRaises(ValueError): self.leave()
        self.assertEqual(target.read_bytes(),changed)
        with self.assertRaises(ValueError):
            runtime['restore_portable'](str(self.root),os.getuid(),os.getgid(),'fabric-family')
        self.assertEqual(target.read_bytes(),changed)

    def test_api_is_not_installed_when_not_required(self):
        self.fpl = fabric_jar()
        self.releases[runtime['FPL_PROJECT']] = fabric_release(runtime['FPL_PROJECT'],self.fpl)
        self.prepare()
        self.publish()
        self.assertFalse((self.root/runtime['API_FILE']).exists())

    def test_network_startup_exits_before_standalone_crossplay(self):
        source = (SOURCE.parent/'instance-crossplay-start').read_text()
        network = source.index('minecraft-network-runtime backend')
        standalone = source.index('source /usr/libexec/justvoxel/mjust/managed-crossplay.sh')
        self.assertLess(network,standalone)
        self.assertIn('then exit 0; fi',source[network:standalone])

    def test_originally_absent_config_is_removed_on_standalone_restore(self):
        (self.root/runtime['FPL_CONFIG']).unlink()
        self.prepare()
        self.publish()
        self.assertTrue((self.root/runtime['FPL_CONFIG']).exists())
        runtime['restore_portable'](str(self.root),os.getuid(),os.getgid(),'fabric-family')
        self.assertFalse((self.root/runtime['FPL_CONFIG']).exists())
        self.assertFalse((self.root/runtime['FPL_FILE']).exists())
        self.assertFalse((self.root/runtime['API_FILE']).exists())
        self.assert_unowned()


    def test_real_26_3_user_api_and_fpl_are_verified_without_writes(self):
        self.record['runtime'].update(version='26.3',version_policy='pinned',loader_version='0.20.1',image_tag='java25')
        self.save_record()
        networking = fabric_jar('fabric-networking-api-v1',version='6.0.0',dependencies={
            'minecraft':'>=26.1-rc.2','fabricloader':'>=0.18.5','java':'>=25'})
        nested = {'networking.jar':networking}
        for i,rule in enumerate(('>=1.20.5-beta.1','>1.19-alpha.22.11.a','>=1.15-alpha.19.37.a')):
            nested[str(i)+'.jar'] = fabric_jar('api-module-'+str(i),dependencies={'minecraft':rule})
        api = fabric_jar('fabric-api',version='0.166.2+26.3',nested=nested,
                         dependencies={'minecraft':'~26.3-','fabricloader':'>=0.18.5','java':'>=25'})
        fpl = fabric_jar(version='2.12.0',dependencies={'minecraft':'>=26.1','fabricloader':'>=0.18.5',
                         'java':'>=25','fabric-api':'>=0.144.3+26.1','fabric-networking-api-v1':'*'})
        self.write('mods/user-fabric-api.jar',api)
        release = fabric_release(runtime['FPL_PROJECT'],fpl)
        release.update(game_versions=['26.3'],version_number='2.12.0')
        before = self.data_bytes()
        forbidden = mock.Mock(side_effect=AssertionError('status attempted a write'))
        with mock.patch.dict(runtime,{'fabric_loader':lambda record:'0.20.1',
                'modrinth_release':lambda *args,**kwargs:[release],
                'fetch_modrinth_artifact':lambda *args,**kwargs:fpl,
                'atomic':forbidden,'directory':forbidden}):
            self.assertEqual(runtime['backend_availability'](self.instance),{'status':'supported'})
        forbidden.assert_not_called()
        self.assertEqual(self.data_bytes(),before)
        self.assertEqual((self.root/'mods/user-fabric-api.jar').read_bytes(),api)
        self.assertFalse((self.private/'network-staging').exists())
        self.assertFalse((self.private/'network-before.json').exists())
        self.assertFalse((self.private/'network-before').exists())
        self.assertFalse((self.root/runtime['PORTABLE_NAME']).exists())
        # The same resolver feeds Apply's complete staging verification.
        with mock.patch.dict(runtime,{'fabric_loader':lambda record:'0.20.1',
                'modrinth_release':lambda *args,**kwargs:[release],
                'fetch_modrinth_artifact':lambda *args,**kwargs:fpl}):
            runtime['backend_preflight'](self.instance)
        manifest = json.loads((self.private/'network-staging/manifest.json').read_text())
        self.assertEqual(set(manifest['artifacts']),{runtime['FPL_FILE']})
        self.assertEqual((self.root/'mods/user-fabric-api.jar').read_bytes(),api)

    def test_local_conflict_is_safe_and_read_only(self):
        self.write('mods/user-fpl.jar',self.fpl)
        before = self.data_bytes()
        provider = mock.Mock(side_effect=AssertionError('provider called despite local conflict'))
        with mock.patch.dict(runtime,{'modrinth_release':provider}):
            self.assertEqual(runtime['backend_availability'](self.instance),{'status':'compatibility-conflict'})
        provider.assert_not_called()
        self.assertEqual(self.data_bytes(),before)

    def test_provider_outage_is_distinct(self):
        with mock.patch.dict(runtime,{'modrinth_release':mock.Mock(side_effect=runtime['CompatibilityCheckUnavailable']())}):
            self.assertEqual(runtime['backend_availability'](self.instance),{'status':'compatibility-check-unavailable'})


# Synthetic publisher JARs: metadata only; never execute downloaded code.

def forge_jar(platform='forge', identity='pcf', game='[1.20.5,1.21)', loader='[50,51)',
              version='1.3.0', extra='', contract=True, nested=None, nested_prefix='META-INF/jarjar/'):
    import io
    import zipfile
    descriptor = ('META-INF/mods.toml' if platform=='forge' else 'META-INF/neoforge.mods.toml')
    text = 'modLoader="javafml"\nloaderVersion="[1,)"\n[[mods]]\nmodId="'+identity+'"\nversion="'+version+'"\n'
    for name,rule in [('minecraft',game),(platform,loader)]:
        if rule is not None:
            text += '[[dependencies.'+identity+']]\nmodId="'+name+'"\nmandatory=true\ntype="required"\nversionRange="'+rule+'"\n'
    text += extra
    output = io.BytesIO()
    with zipfile.ZipFile(output,'w') as jar:
        jar.writestr(descriptor,text)
        if contract:
            for name,markers in [('Constants',b'proxy-compatible-forge.toml '+version.encode()),
                                 ('EarlyConfig',b'forwarding.enabled forwarding.mode forwarding.secret'),
                                 ('forwarding/Mode',b'MODERN')]:
                jar.writestr('org/adde0109/pcf/'+name+'.class',b'\xca\xfe\xba\xbe'+markers)
        if nested:
            jar.writestr('META-INF/jarjar/metadata.json',json.dumps({'jars':[{'path':nested_prefix+name} for name in nested]}))
            for name,data in nested.items():
                jar.writestr(nested_prefix+name,data)
    return output.getvalue()


def pcf_release(data,platform='forge',identity='release1'):
    release = fabric_release('resolvedPCF',data,identity)
    release.update(version_number='1.3.0',loaders=[platform])
    return release


class ForgeResolution(unittest.TestCase):
    def test_exact_platform_and_descriptor_evidence(self):
        for platform,loader,rule in [('forge','50.1.0','[50,51)'),('neoforge','20.6.119','[20.6,20.7)')]:
            context = {'software':platform,'game':'1.20.6','loader':loader}
            for bad in ('','id','missing-game','missing-loader','game','loader','range','external','contract','old-config'):
                with self.subTest(platform=platform,bad=bad):
                    data = forge_jar(platform,identity='wrong' if bad=='id' else 'pcf',
                        game=None if bad=='missing-game' else '[1.21,)' if bad=='game' else '[1.20.5,1.21)',
                        loader=None if bad=='missing-loader' else '[99,)' if bad=='loader' else 'unknown' if bad=='range' else rule,
                        extra='[[dependencies.pcf]]\nmodId="external"\ntype="required"\nversionRange="[1,)"\n' if bad=='external' else '',
                        contract=bad!='contract',version='1.2.0' if bad=='old-config' else '1.3.0')
                    if bad:
                        with self.assertRaises(ValueError): runtime['verify_pcf'](data,context,'1.3.0')
                    else:
                        self.assertIn('pcf',runtime['verify_pcf'](data,context,'1.3.0'))

    def test_selected_platform_descriptor_and_duplicate_identity(self):
        import io
        import zipfile
        for platform,other in [('forge','neoforge'),('neoforge','forge')]:
            context={'software':platform,'game':'1.20.6','loader':'50.1.0'}
            with self.subTest(platform=platform),self.assertRaises(ValueError):
                runtime['verify_pcf'](forge_jar(other),context,'1.3.0')
        data=forge_jar(nested={'duplicate.jar':forge_jar()})
        with self.assertRaises(ValueError): runtime['forge_descriptors'](data)
        output=io.BytesIO()
        with zipfile.ZipFile(output,'w') as jar:
            jar.writestr('META-INF/mods.toml','[[mods]]\nmodId="pcf"\nversion="1.3.0"\n[[mods]]\nmodId="pcf"\nversion="1.3.0"\n')
        with self.assertRaises(ValueError): runtime['forge_descriptors'](output.getvalue())

    def test_nested_dependency_is_allowed_only_when_bundled(self):
        context = {'software':'forge','game':'1.20.6','loader':'50.1.0'}
        dependency = '[[dependencies.pcf]]\nmodId="bundled"\ntype="required"\nversionRange="[1,)"\n'
        nested = forge_jar(identity='bundled',version='1.0.0')
        for prefix in ('META-INF/jarjar/','META-INF/jars/'):
            with self.subTest(prefix=prefix):
                data = forge_jar(extra=dependency,nested={'bundled-1.0+test.jar':nested},nested_prefix=prefix)
                self.assertEqual(runtime['verify_pcf'](data,context,'1.3.0')['bundled'],'1.0.0')
                duplicate = forge_jar(nested={'duplicate.jar':forge_jar()},nested_prefix=prefix)
                with self.assertRaisesRegex(ValueError,'duplicate nested mod identity'):
                    runtime['forge_descriptors'](duplicate)
        with self.assertRaises(ValueError):
            runtime['verify_pcf'](forge_jar(extra=dependency),context,'1.3.0')

    def test_unsafe_nested_paths_are_rejected_even_when_present_in_archive(self):
        nested = forge_jar(identity='bundled')
        for path in ('META-INF/jars/../bundled.jar','META-INF/jarjar/./bundled.jar',
                     '/META-INF/jars/bundled.jar','META-INF/jars//bundled.jar',
                     r'META-INF/jars/..\bundled.jar',r'META-INF\jarjar\bundled.jar',
                     'META-INF/lib/bundled.jar','META-INF/jars/nested/bundled.jar',
                     'META-INF/jars/bundled jar.jar','META-INF/jars/bundled.jar.bak',
                     'META-INF/jarjar/.jar'):
            with self.subTest(path=path), self.assertRaisesRegex(ValueError,'unsafe nested mod'):
                runtime['forge_descriptors'](forge_jar(nested={path:nested},nested_prefix=''))

    def test_slug_project_and_release_failures(self):
        import copy
        context = {'software':'forge','game':'1.20.6','loader':'50.1.0'}
        project = {'id':'resolvedPCF','slug':'proxy-compatible-forge','title':'Proxy Compatible Forge',
                   'project_type':'mod','source_url':'https://github.com/adde0109/Proxy-Compatible-Forge'}
        data = forge_jar()
        for bad in ('','slug','title','source','project','platform','game','beta','unlisted','primary','cdn','path','hash','required','version','version-id'):
            p,r = copy.deepcopy(project),pcf_release(data)
            if bad in ('slug','title'): p[bad]='wrong'
            if bad=='source': p['source_url']='https://example.com/pcf'
            if bad=='project': r['project_id']='wrong'
            if bad=='platform': r['loaders']=['neoforge']
            if bad=='game': r['game_versions']=['1.20.1']
            if bad=='beta': r['version_type']='beta'
            if bad=='unlisted': r['status']='unlisted'
            if bad=='primary': r['files'].append(copy.deepcopy(r['files'][0]))
            if bad=='cdn': r['files'][0]['url']=r['files'][0]['url'].replace('cdn.modrinth.com','example.com')
            if bad=='path': r['files'][0]['url']=r['files'][0]['url'].replace('release1','wrong')
            if bad=='hash': r['files'][0]['hashes']['sha512']='0'*128
            if bad=='required': r['dependencies']=[{'dependency_type':'required','project_id':'unknown'}]
            if bad=='version': r['version_number']='1.2.0'
            if bad=='version-id': r['id']='../wrong'
            def metadata(url):
                if url=='https://api.modrinth.com/v2/project/proxy-compatible-forge': return p
                self.assertIn('/project/resolvedPCF/version?',url)
                self.assertIn('forge',url)
                self.assertIn('1.20.6',url)
                return [r]
            with self.subTest(bad=bad), mock.patch.dict(runtime,{'modrinth_metadata':metadata,'fetch_modrinth_artifact':mock.Mock(return_value=data)}):
                if bad:
                    with self.assertRaises(ValueError): runtime['resolve_pcf'](context)
                else:
                    actual,entry = runtime['resolve_pcf'](context)
                    self.assertEqual(actual,data)
                    self.assertEqual(entry['project_id'],'resolvedPCF')
                    self.assertEqual(entry['release_id'],'release1')
                    self.assertEqual(entry['destination'],runtime['PCF_FILE'])

    def test_newest_compatible_candidate_after_descriptor_checks(self):
        good,bad = forge_jar(),forge_jar(identity='wrong')
        newer = pcf_release(bad,identity='newer')
        newer['date_published']='2026-11-01T00:00:00Z'
        project = {'id':'resolvedPCF','slug':'proxy-compatible-forge','title':'Proxy Compatible Forge',
                   'project_type':'mod','source_url':'https://github.com/adde0109/Proxy-Compatible-Forge'}
        with mock.patch.dict(runtime,{'modrinth_metadata':lambda url:project if url.endswith('/proxy-compatible-forge') else [pcf_release(good),newer],
                'fetch_modrinth_artifact':lambda url:bad if '/newer/' in url else good}):
            _,entry = runtime['resolve_pcf']({'software':'forge','game':'1.20.6','loader':'50.1.0'})
            self.assertEqual(entry['release_id'],'release1')


class DynamicPCFContract(unittest.TestCase):
    def test_future_version_uses_verified_contract_not_version_allowlist(self):
        context = {'software':'forge','game':'26.3','loader':'66.1.0'}
        project = {'id':'resolvedPCF','slug':'proxy-compatible-forge','title':'Proxy Compatible Forge',
                   'project_type':'mod','source_url':'https://github.com/adde0109/Proxy-Compatible-Forge'}
        for contract in (True,False):
            data = forge_jar(game='[26.3,26.4)',loader='[66.1,67)',version='9.4.2',contract=contract)
            release = pcf_release(data)
            release.update(version_number='9.4.2',game_versions=['26.3'])
            with self.subTest(contract=contract), mock.patch.dict(runtime,{
                    'modrinth_metadata':lambda url:project if url.endswith('/proxy-compatible-forge') else [release],
                    'fetch_modrinth_artifact':lambda url:data}):
                if contract:
                    actual,entry = runtime['resolve_pcf'](context)
                    self.assertEqual(actual,data)
                    self.assertEqual(entry['version'],'9.4.2')
                else:
                    with self.assertRaises(ValueError): runtime['resolve_pcf'](context)
        self.assertNotIn('PCF_CONFIG_VERSIONS',payload)

    def test_future_contract_markers_must_each_be_present(self):
        import io
        import zipfile
        context = {'software':'forge','game':'26.3','loader':'66.1.0'}
        original = forge_jar(game='[26.3,26.4)',loader='[66.1,67)',version='9.4.2')
        for marker in (b'proxy-compatible-forge.toml',b'forwarding.enabled',b'forwarding.mode',b'forwarding.secret',b'MODERN'):
            output = io.BytesIO()
            with zipfile.ZipFile(io.BytesIO(original)) as source, zipfile.ZipFile(output,'w') as target:
                for entry in source.infolist():
                    target.writestr(entry.filename,source.read(entry).replace(marker,b'changed-contract'))
            with self.subTest(marker=marker), self.assertRaises(ValueError):
                runtime['verify_pcf'](output.getvalue(),context,'9.4.2')

    def test_future_release_still_requires_exact_runtime(self):
        data = forge_jar(game='[26.3,26.4)',loader='[66.1,67)',version='9.4.2')
        for context in ({'software':'forge','game':'26.2','loader':'66.1.0'},
                        {'software':'forge','game':'26.3','loader':'65.0.0'},
                        {'software':'neoforge','game':'26.3','loader':'26.3.0.102'}):
            with self.subTest(context=context), self.assertRaises(ValueError):
                runtime['verify_pcf'](data,context,'9.4.2')


    def test_transport_errors_are_not_incompatible_candidates(self):
        import urllib.error
        opener = mock.Mock()
        opener.open.side_effect = urllib.error.URLError('private provider failure')
        with mock.patch('urllib.request.build_opener',return_value=opener), self.assertRaises(runtime['CompatibilityCheckUnavailable']):
            runtime['fetch_modrinth_artifact']('https://api.modrinth.com/v2/project/proxy-compatible-forge')


class FabricObservedPrereleases(unittest.TestCase):
    def test_real_metadata_rules_and_ordering(self):
        for rule in ('~26.3-','>=26.1-rc.2','>=1.20.5-beta.1',
                     '>1.19-alpha.22.11.a','>=1.15-alpha.19.37.a'):
            with self.subTest(rule=rule): self.assertTrue(runtime['accepts'](rule,'26.3'))
        for lower,upper in (('26.1-rc.2','26.1'),('1.20.5-beta.1','1.20.5'),
                            ('1.19-alpha.22.11.a','1.19-alpha.22.11.b'),
                            ('1.19-alpha.22.9.a','1.19-alpha.22.11.a'),
                            ('26.3-beta.2','26.3-rc.1'),('26.3-rc.2','26.3-rc.10')):
            self.assertLess(runtime['numeric'](lower),runtime['numeric'](upper))
            self.assertFalse(runtime['accepts']('>='+upper,lower))
        for rule in ('>=26.3-preview.1','>=26.3-rc..2','>=1.19-alpha.a',
                     '>1.19-alpha.22.11.aa','>=26.3-rc.2 || *','>=26.3-rc.2 trailing',
                     '>=26.3-rc.2-', '>=26.3-alpha.1.2.3.4'):
            with self.subTest(rule=rule): self.assertFalse(runtime['accepts'](rule,'26.3'))
        self.assertFalse(runtime['accepts']('26.3-preview.1','26.3-preview.1'))
        for rule in ('26.3','=26.3','26.*','~26.3','[26.1,27)', ['26.2','26.3']):
            self.assertTrue(runtime['accepts'](rule,'26.3'))



class ForgeForwardingConfig(unittest.TestCase):
    original = (b'# preamble\n[forwarding] # keep\nenabled = false # toggle\nmode = "LEGACY"\nsecret = "old" # private\n'
                b'approvedProxyHosts = ["127.0.0.1"]\n[crossStitch]\nenabled = false\n'
                b'[advanced]\nmodernForwardingVersion = "NO_OVERRIDE"\n[debug]\nenabled = true\n')

    def test_only_forwarding_targets_change(self):
        expected = self.original.replace(b'enabled = false # toggle',b'enabled = true # toggle').replace(b'"LEGACY"',b'"MODERN"').replace(b'"old"',('"'+'a'*64+'"').encode())
        self.assertEqual(runtime['pcf_config'](self.original,'a'*64),expected)
        self.assertEqual(runtime['pcf_config'](expected,'a'*64),expected)

    def test_ambiguous_or_wrong_type_preserves_input(self):
        for data in (b'',b'forwarding.enabled=false\n',b'["forwarding"]\nenabled=false\n',
                     b'[forwarding]\nenabled=false\nenabled=true\n',b'[forwarding]\nenabled="false"\n',
                     b'[forwarding]\nmode=1\n',b'[forwarding]\nsecret="""multi\nline"""\n',
                     b'[forwarding]\n"secret"="old"\n',b'[forwarding]\nsecret.child="old"\n'):
            with self.subTest(data=data), self.assertRaises(ValueError): runtime['pcf_config'](data,'a'*64)


class ForgeNetworkLifecycle(unittest.TestCase):
    write = BackendStandaloneRecovery.write
    save_record = BackendStandaloneRecovery.save_record
    leave = BackendStandaloneRecovery.leave
    assert_unowned = BackendStandaloneRecovery.assert_unowned
    data_bytes = FabricNetworkLifecycle.data_bytes
    project = {'id':'resolvedPCF','slug':'proxy-compatible-forge',
               'title':'Proxy Compatible Forge','project_type':'mod',
               'source_url':'https://github.com/adde0109/Proxy-Compatible-Forge'}

    def setUp(self):
        BackendStandaloneRecovery.setUp(self)
        for name in BackendProfiles.files:
            target = self.root/name
            if target.exists(): target.unlink()
        self.record['runtime'].update(software='forge',version='1.20.6',loader_version='50.1.0',
                                      version_policy='pinned',image_tag='java21')
        self.save_record()
        self.unowned['mods/user.jar']=forge_jar(identity='unrelated',version='1.0.0')
        self.write('mods/user.jar',self.unowned['mods/user.jar'])
        self.config = ForgeForwardingConfig.original
        self.write(runtime['PCF_CONFIG'],self.config)
        self.state.update(schema=1,forwarding_secret='a'*64)
        (self.network/'state.json').write_text(json.dumps(self.state))
        real_stat = os.stat
        def stage_stat(path,*args,**kwargs):
            info = real_stat(path,*args,**kwargs)
            if str(path).startswith(str(self.private/'network-staging')):
                return SimpleNamespace(st_mode=info.st_mode,st_uid=0)
            return info
        patch=mock.patch.object(os,'stat',side_effect=stage_stat)
        patch.start()
        self.addCleanup(patch.stop)
        def metadata(url):
            if url.endswith('/proxy-compatible-forge'): return self.project
            return [pcf_release(self.pcf,self.record['runtime']['software'])]
        patch=mock.patch.dict(runtime,{'modrinth_metadata':metadata,'fetch_modrinth_artifact':lambda url,limit=runtime['MAX_JAR']:self.pcf})
        patch.start()
        self.addCleanup(patch.stop)
        self.pcf = forge_jar()

    def prepare(self):
        before = self.data_bytes()
        runtime['backend_preflight'](self.instance)
        self.assertEqual(self.data_bytes(),before)

    def publish(self):
        forbidden=mock.Mock(side_effect=AssertionError('provider request after downtime'))
        with mock.patch.dict(runtime,{'fetch':forbidden,'fetch_modrinth_artifact':forbidden,'modrinth_metadata':forbidden}), mock.patch('subprocess.run',forbidden):
            runtime['backend'](self.instance,publishing=True)
        forbidden.assert_not_called()

    def test_join_publish_leave_and_portable_restore(self):
        for software in ('forge','neoforge'):
            for existing in (True,False):
                with self.subTest(software=software,existing=existing):
                    self.record['runtime'].update(software=software,loader_version='50.1.0' if software=='forge' else '20.6.119')
                    self.record['network_member']=True
                    self.save_record()
                    self.pcf=forge_jar(software,loader='[50,51)' if software=='forge' else '[20.6,20.7)')
                    config=self.root/runtime['PCF_CONFIG']
                    if existing: self.write(runtime['PCF_CONFIG'],self.config)
                    elif config.exists(): config.unlink()
                    self.prepare()
                    manifest=json.loads((self.private/'network-staging/manifest.json').read_text())
                    self.assertEqual(manifest['context']['profile'],'forge-family')
                    self.assertEqual(manifest['context']['software'],software)
                    self.assertEqual(manifest['context']['loader'],self.record['runtime']['loader_version'])
                    self.assertEqual(manifest['project_id'],'resolvedPCF')
                    self.publish()
                    evidence=json.loads(self.snapshot.read_text())
                    self.assertEqual(evidence['profile'],'forge-family')
                    self.assertEqual(set(evidence['files']),{runtime['PCF_FILE'],runtime['PCF_CONFIG']})
                    self.assertEqual((self.root/runtime['PCF_FILE']).read_bytes(),self.pcf)
                    if not existing:
                        self.assertEqual(config.read_bytes(),('[forwarding]\nenabled = true\nmode = "MODERN"\nsecret = "'+'a'*64+'"\n').encode())
                    self.publish()
                    portable=json.loads((self.root/runtime['PORTABLE_NAME']).read_text())
                    self.assertEqual(portable['schema'],3)
                    self.assertEqual(set(portable['artifacts']),{runtime['PCF_FILE']})
                    self.assertNotIn('data',portable['artifacts'])
                    runtime['restore_portable'](str(self.root),os.getuid(),os.getgid(),'forge-family')
                    self.assertFalse((self.root/runtime['PCF_FILE']).exists())
                    self.assertEqual(config.read_bytes() if config.exists() else None,self.config if existing else None)
                    # Private recovery uses the same snapshot after portable restore.
                    self.publish()
                    self.leave()
                    self.assertEqual(config.read_bytes() if config.exists() else None,self.config if existing else None)
                    self.assert_unowned()

    def test_staged_and_runtime_context_changes_fail_before_data_writes(self):
        self.prepare()
        staged=self.private/'network-staging'/runtime['PCF_FILE'].split('/')[-1]
        data=staged.read_bytes()
        staged.write_bytes(data+b'changed')
        before=self.data_bytes()
        with self.assertRaises(ValueError): self.publish()
        self.assertEqual(self.data_bytes(),before)
        staged.write_bytes(data)
        for key,value in [('software','neoforge'),('version','1.21'),('loader_version','50.2.0'),('image_tag','java25')]:
            old=self.record['runtime'][key]
            self.record['runtime'][key]=value
            self.save_record()
            with self.subTest(key=key),self.assertRaises(ValueError): self.publish()
            self.assertEqual(self.data_bytes(),before)
            self.record['runtime'][key]=old
            self.save_record()

    def test_ownership_conflicts_preserve_user_files(self):
        import zipfile
        for kind in ('user','duplicate','canonical','symlink','malformed'):
            paths=[]
            with self.subTest(kind=kind):
                if kind=='canonical': paths=[self.root/runtime['PCF_FILE']]
                else: paths=[self.root/'mods/pcf-user.jar']
                if kind=='duplicate': paths.append(self.root/'mods/another.jar')
                for path in paths:
                    if kind=='symlink': path.symlink_to(self.root/'mods/user.jar')
                    else: path.write_bytes(b'invalid' if kind=='malformed' else forge_jar())
                before=self.data_bytes()
                with self.assertRaises((ValueError,zipfile.BadZipFile)): self.prepare()
                provider = mock.Mock(side_effect=AssertionError('provider called despite local conflict'))
                with mock.patch.dict(runtime,{'modrinth_metadata':provider}):
                    self.assertEqual(runtime['backend_availability'](self.instance),{'status':'compatibility-conflict'})
                provider.assert_not_called()
                self.assertEqual(self.data_bytes(),before)
                for path in paths: path.unlink()

    def test_local_mod_scan_inspects_both_nested_layouts(self):
        for prefix in ('META-INF/jarjar/','META-INF/jars/'):
            with self.subTest(prefix=prefix):
                def installed_jar(nested):
                    return forge_jar(identity='standalone',nested={'dependency.jar':nested},
                                     nested_prefix=prefix)

                self.write('mods/user.jar',installed_jar(forge_jar(identity='bundled')))
                self.assertEqual(runtime['backend_availability'](self.instance),{'status':'supported'})
                self.write('mods/user.jar',installed_jar(forge_jar()))
                before = self.data_bytes()
                provider = mock.Mock(side_effect=AssertionError('embedded conflict reached the provider'))
                with mock.patch.dict(runtime,{'modrinth_metadata':provider}):
                    self.assertEqual(runtime['backend_availability'](self.instance),{'status':'compatibility-conflict'})
                provider.assert_not_called()
                self.assertEqual(self.data_bytes(),before)

    def test_private_manifest_and_stage_identity_are_required(self):
        self.prepare()
        path=self.private/'network-staging/manifest.json'
        original=json.loads(path.read_text())
        before=self.data_bytes()
        import copy
        for field in ('schema','instance','profile','project','release','destination','sha256','sha512'):
            manifest=copy.deepcopy(original)
            entry=manifest['artifacts'][runtime['PCF_FILE']]
            if field=='schema': manifest['schema']=99
            if field=='instance': manifest['instance']='jv-other1'
            if field=='profile': manifest['context']['profile']='fabric-family'
            if field=='project': entry['project_id']='other'
            if field=='release': entry['release_id']='../other'
            if field=='destination': entry['destination']='mods/user.jar'
            if field in ('sha256','sha512'): entry[field]='0'*len(entry[field])
            path.write_text(json.dumps(manifest))
            with self.subTest(field=field),self.assertRaises(ValueError): self.publish()
            self.assertEqual(self.data_bytes(),before)
        path.write_text(json.dumps(original))
        staged=self.private/'network-staging'/runtime['PCF_FILE'].split('/')[-1]
        data=staged.read_bytes()
        staged.unlink()
        target=self.private/'outside.jar'
        target.write_bytes(data)
        staged.symlink_to(target)
        with self.assertRaises(ValueError): self.publish()
        self.assertEqual(self.data_bytes(),before)
        staged.unlink()
        staged.write_bytes(data)
        os.chmod(staged,0o644)
        with self.assertRaises(ValueError): self.publish()
        self.assertEqual(self.data_bytes(),before)

    def test_storage_identity_and_original_config_are_bound_before_publication(self):
        self.prepare()
        self.record['storage']['uuid']='changed'
        self.save_record()
        before=self.data_bytes()
        with self.assertRaises(ValueError): self.publish()
        self.assertEqual(self.data_bytes(),before)
        del self.record['storage']['uuid']
        self.save_record()
        self.write(runtime['PCF_CONFIG'],self.config+b'# changed after preflight\n')
        before=self.data_bytes()
        with self.assertRaises(ValueError): self.publish()
        self.assertEqual(self.data_bytes(),before)

    def test_modified_network_artifact_preserved_on_leave_and_portable_restore(self):
        self.prepare()
        self.publish()
        jar=self.root/runtime['PCF_FILE']
        jar.write_bytes(forge_jar(version='1.3.1'))
        before=self.data_bytes()
        self.assertEqual(runtime['backend_availability'](self.instance),{'status':'compatibility-conflict'})
        with self.assertRaises(ValueError): self.leave()
        self.assertEqual(self.data_bytes(),before)
        with self.assertRaises(ValueError): runtime['restore_portable'](str(self.root),os.getuid(),os.getgid(),'forge-family')
        self.assertEqual(self.data_bytes(),before)

    def test_read_only_availability_absence_outage_and_verified_candidate(self):
        before = self.data_bytes()
        for result in ('supported','compatibility-unavailable','compatibility-check-unavailable'):
            forbidden = mock.Mock(side_effect=AssertionError('read-only check attempted a write'))
            patch = {'atomic':forbidden,'directory':forbidden}
            if result=='compatibility-unavailable':
                patch['modrinth_metadata'] = lambda url: self.project if url.endswith('/proxy-compatible-forge') else []
            elif result=='compatibility-check-unavailable':
                patch['modrinth_metadata'] = mock.Mock(side_effect=runtime['CompatibilityCheckUnavailable']())
            with mock.patch.dict(runtime,patch), mock.patch('subprocess.run') as commands:
                self.assertEqual(runtime['backend_availability'](self.instance),{'status':result})
            for call in commands.call_args_list:
                self.assertEqual(call.args[0][:2],['/usr/libexec/justvoxel/mjust/instance-runtime-prerequisites','version'])
            forbidden.assert_not_called()
            self.assertEqual(self.data_bytes(),before)
            for path in (self.private/'network-staging',self.private/'network-before',
                         self.private/'network-before.json',self.root/runtime['PORTABLE_NAME']):
                self.assertFalse(path.exists())

    def test_advertised_versions_are_loader_specific_and_informational(self):
        import urllib.parse

        installed = '111.12.13'
        self.record['runtime'].update(version=installed,image_tag='java25')
        # A sequence of newer publications must not hide an older record that
        # advertises a higher Minecraft version.
        lower = [dict(pcf_release(self.pcf,identity=f'forge{i}'),
                      game_versions=['99.99.99','110.9.99','110.12.9','999.0-rc.1'])
                 for i in range(17)]
        catalog = lower + [
            dict(pcf_release(self.pcf,identity='forgeHigher'),game_versions=['110.12.10'],
                 date_published='2025-01-01T00:00:00Z'),
            dict(pcf_release(self.pcf,'neoforge',identity='neo'),game_versions=['25.10.12','25.9.2']),
            dict(pcf_release(self.pcf,identity='beta'),game_versions=['999.0'],version_type='beta'),
            dict(pcf_release(self.pcf,identity='unlisted'),game_versions=['999.1'],status='unlisted'),
        ]
        for platform,loader,latest in (('forge','150.12.3','110.12.10'),('neoforge','111.12.13.4','25.10.12')):
            with self.subTest(platform=platform):
                self.record['runtime'].update(software=platform,loader_version=loader)
                self.save_record()
                queries = []

                def metadata(url):
                    if url.endswith('/proxy-compatible-forge'):
                        return dict(self.project,game_versions=['999.0',installed])
                    query = urllib.parse.parse_qs(urllib.parse.urlsplit(url).query)
                    queries.append(query)
                    self.assertEqual(json.loads(query['loaders'][0]),[platform])
                    if 'game_versions' in query:
                        self.assertEqual(json.loads(query['game_versions'][0]),[installed])
                        return []
                    return catalog

                fetch = mock.Mock(side_effect=AssertionError('advertisement downloaded an artifact'))
                with mock.patch.dict(runtime,{'modrinth_metadata':metadata,'fetch_modrinth_artifact':fetch}):
                    self.assertEqual(runtime['backend_availability'](self.instance),{
                        'status':'compatibility-unavailable','installed_minecraft_version':installed,
                        'latest_advertised_minecraft_version':latest})
                    with self.assertRaisesRegex(ValueError,'no compatible release'):
                        runtime['backend_preflight'](self.instance)
                fetch.assert_not_called()
                self.assertEqual(['game_versions' in q for q in queries],[True,False,True])
                self.assertFalse((self.private/'network-staging').exists())

    def test_advertised_installed_version_keeps_exact_compatibility_result(self):
        for reason in ('verified','wrong-loader','missing-java-evidence','wrong-artifact','new-release'):
            with self.subTest(reason=reason):
                data = forge_jar(loader='[51,52)' if reason=='wrong-loader' else '[50,51)',
                                 contract=reason!='wrong-artifact',
                                 extra='[[dependencies.pcf]]\nmodId="java"\ntype="required"\nversionRange="[25,)"\n'
                                 if reason=='missing-java-evidence' else '')
                release = pcf_release(data)
                release_list = mock.Mock(side_effect=[[],[release]] if reason=='new-release' else [[release]])
                metadata = lambda url: self.project if url.endswith('/proxy-compatible-forge') else release_list(url)
                fetch = mock.Mock(return_value=data)
                with mock.patch.dict(runtime,{'modrinth_metadata':metadata,'fetch_modrinth_artifact':fetch}):
                    self.assertEqual(runtime['backend_availability'](self.instance),{
                        'status':'supported' if reason=='verified' else 'compatibility-unavailable'})
                self.assertEqual(fetch.call_count,0 if reason=='new-release' else 1)
                self.assertEqual(release_list.call_count,2 if reason=='new-release' else 1)

    def test_untrusted_metadata_cannot_supply_advertised_version(self):
        release = pcf_release(self.pcf)
        catalog_failures = [
            {'versions':[release]}, [None], [dict(release,project_id='unexpected')],
            [dict(release,loaders='forge')], [dict(release,game_versions=[123])],
            [dict(release,game_versions=['1.'+'2'*32])], [dict(release,game_versions=['1.20<script>'])],
            [dict(release,id='../other')], [release]*1001,
            runtime['CompatibilityCheckUnavailable'](),
        ]
        for bad in catalog_failures:
            metadata = mock.Mock(side_effect=[self.project,[],bad])
            fetch = mock.Mock(side_effect=AssertionError('malformed catalog downloaded an artifact'))
            with self.subTest(bad=repr(bad)[:120]), mock.patch.dict(runtime,{
                    'modrinth_metadata':metadata,'fetch_modrinth_artifact':fetch}):
                self.assertEqual(runtime['backend_availability'](self.instance),{'status':'compatibility-check-unavailable'})
            fetch.assert_not_called()
        for responses in ([dict(self.project,source_url='https://example.invalid/pcf')],
                          [self.project,[dict(release,game_versions=None)]]):
            with mock.patch.dict(runtime,{'modrinth_metadata':mock.Mock(side_effect=responses)}):
                self.assertEqual(runtime['backend_availability'](self.instance),{'status':'compatibility-check-unavailable'})

    def test_availability_key_binds_runtime_and_mod_bytes(self):
        first = runtime['availability_key'](self.instance)
        self.write('mods/user.jar',forge_jar(identity='unrelated',version='1.0.1'))
        second = runtime['availability_key'](self.instance)
        self.assertNotEqual(first,second)
        self.record['runtime']['loader_version']='50.2.0'
        self.save_record()
        self.assertNotEqual(second,runtime['availability_key'](self.instance))


class SuspendedCrossplayCases:
    write = BackendStandaloneRecovery.write
    save_record = BackendStandaloneRecovery.save_record
    data_bytes = FabricNetworkLifecycle.data_bytes
    project = ForgeNetworkLifecycle.project

    def mod_jar(self,identity,*,nested=None,version='1.0.0',dependency=None):
        if self.software=='fabric':
            dependencies = dict([dependency]) if dependency else None
            return fabric_jar(identity,dependencies=dependencies,nested=nested,version=version)
        extra = ''
        if dependency:
            name,rule = dependency
            extra = (f'[[dependencies.{identity}]]\nmodId="{name}"\n'
                     f'type="required"\nversionRange="{rule}"\n')
        return forge_jar('neoforge',identity,loader='[20.6,20.7)',contract=False,
                         nested=nested,version=version,extra=extra)

    def install_crossplay(self, enabled=True, schema=1, nested_by_identity=None):
        self.record['network_member'] = False
        self.record['runtime']['bedrock_enabled'] = enabled
        self.save_record()
        self.names = runtime['STANDALONE_MODS'][self.software]
        self.jars = {name:self.mod_jar(identity,nested=(nested_by_identity or {}).get(identity))
                     for name,identity in self.names.items()}
        if self.software == 'fabric':
            self.jars['fabric-api.jar'] = self.api
        for name,data in self.jars.items():
            self.write('mods/'+name,data)
        self.write('config/standalone/floodgate-key.pem',b'original key')
        self.write('config/standalone/settings.yml',b'original cross-play settings')
        self.receipt = self.private/'crossplay-mods.json'
        document = {'schema':schema,'platform':self.software,
                    'artifacts':{name:hashlib.sha256(data).hexdigest() for name,data in self.jars.items()}}
        if schema==2:
            document.update(game=self.record['runtime']['version'],loader=self.record['runtime']['loader_version'])
        self.receipt.write_text(json.dumps(document))
        self.receipt.chmod(0o600)
        self.raw_receipt = self.receipt.read_bytes()
        self.attribute = hashlib.sha256(b'fixture compatibility xattr').hexdigest() if schema==1 else None

        def read_ownership(instance,record,root):
            path = self.instances/instance/'crossplay-mods.json'
            if not path.exists():
                return None
            raw = path.read_bytes()
            return {'receipt':hashlib.sha256(raw).hexdigest(),'compatibility':self.attribute,
                    'artifacts':json.loads(raw)['artifacts']}

        patch = mock.patch.dict(runtime,{'crossplay_receipt':read_ownership})
        patch.start()
        self.addCleanup(patch.stop)
        patch = mock.patch('subprocess.check_call')
        self.offline_verifier = patch.start()
        self.addCleanup(patch.stop)

    def parked(self,name,root=None):
        return Path(runtime['suspended_path'](str(root or self.root),name))

    def membership(self,member):
        self.record['network_member'] = member
        self.save_record()

    def apply_join(self):
        before = self.data_bytes()
        self.assertEqual(runtime['backend_availability'](self.instance),{'status':'supported'})
        runtime['backend_preflight'](self.instance)
        self.assertEqual(before,self.data_bytes())
        self.membership(True)
        runtime['backend'](self.instance,publishing=True)
        self.assert_suspended()

    def assert_suspended(self):
        for name in self.names:
            self.assertFalse((self.root/'mods'/name).exists())
            self.assertEqual(self.parked(name).read_bytes(),self.jars[name])
        self.assertEqual(runtime['check_suspended_archive'](self.instance),sorted(self.names))

    def assert_restored(self):
        for name,data in self.jars.items():
            self.assertEqual((self.root/'mods'/name).read_bytes(),data)
            self.assertFalse(self.parked(name).exists())
        self.assertEqual(self.receipt.read_bytes(),self.raw_receipt)
        self.assertEqual((self.root/'config/standalone/floodgate-key.pem').read_bytes(),b'original key')
        self.assertEqual((self.root/'config/standalone/settings.yml').read_bytes(),b'original cross-play settings')
        self.assertEqual((self.root/'mods/user.jar').read_bytes(),self.unowned['mods/user.jar'])

    def test_cycle3c_translated_network_backup_and_repeated_leave(self):
        import shutil
        self.install_crossplay()
        geyser = next(name for name in self.names if name.startswith('Geyser-'))
        self.names = {name:value for name,value in self.names.items() if name!=geyser}
        del self.jars[geyser]
        (self.root/'mods'/geyser).unlink()
        receipt = json.loads(self.raw_receipt)
        del receipt['artifacts'][geyser]
        self.receipt.write_text(json.dumps(receipt))
        self.raw_receipt = self.receipt.read_bytes()
        key = os.urandom(48)
        self.write('config/floodgate/key.pem',key)
        identity = hashlib.sha256(b'gateway release').hexdigest()
        self.record['runtime']['translation_sha256'] = identity
        self.save_record()

        def check_backup():
            tx = os.urandom(16).hex()
            target = self.root.parent/('.restore-'+tx)/'replacement/data'
            shutil.copytree(self.root,target)
            config = (self.private/'config.json').read_bytes()
            journal = dict(id=self.instance,transaction=tx,config_sha256=hashlib.sha256(config).hexdigest())
            (self.private/'restore-journal.json').write_text(json.dumps(journal))
            runtime['restore_gateway'](self.instance,'check')
            self.assertEqual((target/'config/floodgate/key.pem').read_bytes(),key)
            if self.record['network_member'] and self.software=='neoforge':
                def inode(path):
                    st = path.stat()
                    return [st.st_dev,st.st_ino]
                journal.update(original=inode(self.root),replacement=inode(target))
                (self.private/'restore-journal.json').write_text(json.dumps(journal))
                saved = target.parents[1]/'original'
                self.root.rename(saved)
                target.rename(self.root)
                runtime['restore_gateway'](self.instance,'activate')
                self.assert_suspended()
                self.root.rename(target)
                saved.rename(self.root)
                runtime['restore_gateway'](self.instance,'rollback')
                runtime['restore_gateway'](self.instance,'rollback')
                self.assert_suspended()
            artifact = self.parked(next(iter(self.names)),target) if self.record['network_member'] else target/'mods'/next(iter(self.names))
            artifact.write_bytes(b'altered')
            with self.assertRaises(ValueError):
                runtime['restore_gateway'](self.instance,'check')

        check_backup()
        for cycle in range(2):
            self.assertEqual(runtime['backend_availability'](self.instance),{'status':'supported'})
            runtime['backend_preflight'](self.instance)
            self.record['suspended_translation_sha256'] = self.record['runtime'].pop('translation_sha256')
            self.membership(True)
            runtime['backend'](self.instance,publishing=True)
            self.assert_suspended()
            runtime['backend'](self.instance)
            check_backup()
            view = runtime['native_export_view'](self.instance,str(self.root))
            self.assertEqual(view['translation'],identity)
            self.assertEqual(set(view['moves']),{'mods/'+name for name in self.names})
            runtime['backend_preflight'](self.instance,joining=False)
            self.record['runtime']['translation_sha256'] = self.record.pop('suspended_translation_sha256')
            self.membership(False)
            if cycle:
                self.state['config']['enabled'] = False
                (self.network/'state.json').write_text(json.dumps(self.state))
            runtime['backend'](self.instance,publishing=True)
            self.assert_restored()
            self.assertEqual((self.root/'config/floodgate/key.pem').read_bytes(),key)
        self.assertTrue(any(call.args[0][1:3]==['verify-release',identity]
                            for call in self.offline_verifier.call_args_list))

    def test_join_restart_leave_and_disabled_network_restore_offline(self):
        self.install_crossplay()
        self.apply_join()
        forbidden = mock.Mock(side_effect=AssertionError('unexpected provider request'))
        with mock.patch.dict(runtime,{'modrinth_metadata':forbidden,'fetch_modrinth_artifact':forbidden}):
            for _ in range(2):
                runtime['backend'](self.instance)
                self.assert_suspended()
            runtime['backend_preflight'](self.instance,joining=False)
            self.membership(False)
            self.state['config']['enabled'] = False
            (self.network/'state.json').write_text(json.dumps(self.state))
            runtime['backend'](self.instance,publishing=True)
        self.assert_restored()
        self.assertTrue(self.record['runtime']['bedrock_enabled'])
        self.assertFalse(self.snapshot.exists())

    def test_disabled_bedrock_preference_and_historical_receipt_schema(self):
        self.install_crossplay(enabled=False,schema=2)
        self.apply_join()
        self.offline_verifier.assert_not_called()
        runtime['backend_preflight'](self.instance,joining=False)
        self.membership(False)
        runtime['backend'](self.instance,publishing=True)
        self.assert_restored()
        self.assertFalse(self.record['runtime']['bedrock_enabled'])

    def test_missing_or_malformed_ownership_and_alternate_identity_refuse_preflight(self):
        self.install_crossplay()
        self.receipt.unlink()
        self.assertEqual(runtime['backend_availability'](self.instance),{'status':'compatibility-conflict'})
        with self.assertRaises(ValueError):
            runtime['backend_preflight'](self.instance)
        self.receipt.write_text('{')
        with self.assertRaises(ValueError):
            runtime['backend_preflight'](self.instance)
        self.receipt.write_bytes(self.raw_receipt)
        self.write('mods/alternate.jar',self.jars[next(iter(self.names))])
        before = self.data_bytes()
        self.assertEqual(runtime['backend_availability'](self.instance),{'status':'compatibility-conflict'})
        with self.assertRaises(ValueError):
            runtime['backend_preflight'](self.instance)
        self.assertEqual(before,self.data_bytes())

    def test_nested_required_dependency_blocks_enrollment(self):
        self.install_crossplay()
        if self.software=='fabric':
            dependency = fabric_jar('retained-child',dependencies={'floodgate':'*'})
            jar = fabric_jar('retained-parent',nested={'child.jar':dependency})
        else:
            dependency = forge_jar('neoforge','retained_child',contract=False,
                                   extra='[[dependencies.retained_child]]\nmodId="floodgate"\ntype="required"\nversionRange="*"\n')
            jar = forge_jar('neoforge','retained_parent',contract=False,nested={'child.jar':dependency})
        self.write('mods/dependent.jar',jar)
        before = self.data_bytes()
        with self.assertRaisesRegex(ValueError,'conflicts with standalone'):
            runtime['backend_preflight'](self.instance)
        self.assertEqual(runtime['backend_availability'](self.instance),{'status':'compatibility-conflict'})
        self.assertEqual(before,self.data_bytes())

    def test_shared_nested_library_can_be_suspended_or_retained(self):
        library = self.mod_jar('shared_library',version='2.1.0')
        nested = {identity:{'library.jar':library} for identity in runtime['STANDALONE_MODS'][self.software].values()}
        self.install_crossplay(nested_by_identity=nested)
        runtime['backend_preflight'](self.instance)
        rule = '>=2.0.0 <3.0.0' if self.software=='fabric' else '[2.0.0,3.0.0)'
        consumer = self.mod_jar('retained_consumer',dependency=('shared_library',rule))
        self.write('mods/consumer.jar',consumer)
        with self.assertRaisesRegex(ValueError,'conflicts with standalone'):
            runtime['backend_preflight'](self.instance)
        retained_jar = self.mod_jar('retained_provider',nested={'library.jar':library})
        self.write('mods/provider.jar',retained_jar)
        runtime['backend_preflight'](self.instance)
        self.write('mods/library.jar',library)
        self.apply_join()
        self.assertEqual((self.root/'mods/library.jar').read_bytes(),library)
        self.assertEqual((self.root/'mods/provider.jar').read_bytes(),retained_jar)
        self.assertEqual((self.root/'mods/consumer.jar').read_bytes(),consumer)
        self.membership(False)
        runtime['backend'](self.instance,publishing=True)
        self.assert_restored()

    def test_shared_nested_library_rejects_ambiguous_providers_and_requirements(self):
        library = self.mod_jar('shared_library',version='2.1.0')
        nested = {identity:{'library.jar':library} for identity in runtime['STANDALONE_MODS'][self.software].values()}
        self.install_crossplay(nested_by_identity=nested)
        rule = '>=3.0.0' if self.software=='fabric' else '[3.0.0,)'
        cases = (
            {'duplicate.jar':self.jars[next(iter(self.names))]},
            {'library.jar':self.mod_jar('shared_library',version='3.0.0')},
            {'library.jar':self.mod_jar('shared_library',version='2.1.0',dependency=('unproven_library',rule))},
            {'library.jar':library,'other-library.jar':library},
            {'library.jar':library,'consumer.jar':self.mod_jar('retained_consumer',dependency=('shared_library',rule))},
        )
        for files in cases:
            with self.subTest(files=tuple(files)):
                for name,data in files.items():
                    self.write('mods/'+name,data)
                before = self.data_bytes()
                with self.assertRaisesRegex(ValueError,'conflicts with standalone'):
                    runtime['backend_preflight'](self.instance)
                self.assertEqual(self.data_bytes(),before)
                self.assertEqual(self.receipt.read_bytes(),self.raw_receipt)
                for name in files:
                    (self.root/'mods'/name).unlink()

    def test_different_managed_nested_versions_suspend_and_restore_together(self):
        nested = {identity:{'library.jar':self.mod_jar('shared_library',version=version)}
                  for identity,version in zip(runtime['STANDALONE_MODS'][self.software].values(),('2.1.0','3.0.0'))}
        self.install_crossplay(nested_by_identity=nested)
        rule = '>=3.0.0' if self.software=='fabric' else '[3.0.0,)'
        self.write('mods/consumer.jar',self.mod_jar('retained_consumer',dependency=('shared_library',rule)))
        with self.assertRaisesRegex(ValueError,'conflicts with standalone'):
            runtime['backend_preflight'](self.instance)
        self.write('mods/library.jar',self.mod_jar('shared_library',version='2.1.0'))
        with self.assertRaisesRegex(ValueError,'conflicts with standalone'):
            runtime['backend_preflight'](self.instance)
        library = self.mod_jar('shared_library',version='3.0.0')
        self.write('mods/library.jar',library)
        self.apply_join()
        self.assertEqual((self.root/'mods/library.jar').read_bytes(),library)
        self.membership(False)
        runtime['backend'](self.instance,publishing=True)
        self.assert_restored()

    def test_changed_receipt_and_reappearing_or_modified_artifact_preserve_evidence(self):
        self.install_crossplay()
        self.apply_join()
        with mock.patch.object(os,'stat',side_effect=os.lstat):
            key = runtime['availability_key'](self.instance)
            self.receipt.write_bytes(self.raw_receipt+b'\n')
            self.assertNotEqual(runtime['availability_key'](self.instance),key)
        with self.assertRaises(ValueError):
            runtime['backend'](self.instance)
        self.receipt.write_bytes(self.raw_receipt)
        name = next(iter(self.names))
        self.write('mods/'+name,b'user replacement')
        with self.assertRaises(ValueError):
            runtime['backend_preflight'](self.instance,joining=False)
        with self.assertRaises(ValueError):
            runtime['backend'](self.instance)
        self.assertEqual((self.root/'mods'/name).read_bytes(),b'user replacement')
        (self.root/'mods'/name).unlink()
        self.parked(name).write_bytes(b'changed parked')
        evidence = self.snapshot.read_bytes()
        portable = (self.root/runtime['PORTABLE_NAME']).read_bytes()
        with self.assertRaisesRegex(ValueError,'checksum changed'):
            runtime['backend'](self.instance)
        with self.assertRaisesRegex(ValueError,'checksum changed'):
            runtime['check_suspended_archive'](self.instance)
        self.assertEqual(self.parked(name).read_bytes(),b'changed parked')
        self.assertEqual(self.receipt.read_bytes(),self.raw_receipt)
        self.assertEqual(self.snapshot.read_bytes(),evidence)
        self.assertEqual((self.root/runtime['PORTABLE_NAME']).read_bytes(),portable)

    def test_malformed_owned_archive_and_metadata_raise_validation_errors(self):
        import io
        import zipfile
        self.install_crossplay()
        archive = io.BytesIO()
        descriptor,body = ('fabric.mod.json','[]') if self.software=='fabric' else (
            'META-INF/neoforge.mods.toml','mods = [1]')
        with zipfile.ZipFile(archive,'w') as jar:
            jar.writestr(descriptor,body)
        identity = next(iter(self.names.values()))
        library = self.mod_jar('shared_library')
        duplicate = self.mod_jar(identity,nested={'first.jar':library,'second.jar':library})
        for data in (b'not a zip',archive.getvalue(),duplicate):
            with self.assertRaises(ValueError):
                runtime['standalone_mod_metadata'](data,self.software,owned=True)

    def test_partial_suspension_rolls_back_and_partial_leave_can_republish(self):
        self.install_crossplay()
        runtime['backend_preflight'](self.instance)
        self.membership(True)
        pending = self.network/'pending.json'
        pending.touch()

        def interrupt(root,plan,parking):
            name = next(iter(plan['artifacts']))
            active = self.root/'mods'/name
            parked = self.parked(name)
            if parking:
                active.rename(parked)
            else:
                parked.rename(active)
            raise OSError('fixture interruption')

        with mock.patch.dict(runtime,{'move_suspension':interrupt}), self.assertRaises(OSError):
            runtime['backend'](self.instance,publishing=True)
        self.membership(False)
        runtime['backend'](self.instance,publishing=True)
        self.assert_restored()
        self.assertTrue(self.snapshot.exists())
        pending.unlink()
        runtime['backend'](self.instance,publishing=True)
        self.assertFalse(self.snapshot.exists())
        self.apply_join()

        runtime['backend_preflight'](self.instance,joining=False)
        pending.touch()
        self.membership(False)
        with mock.patch.dict(runtime,{'move_suspension':interrupt}), self.assertRaises(OSError):
            runtime['backend'](self.instance,publishing=True)
        self.membership(True)
        runtime['backend'](self.instance,publishing=True)
        pending.unlink()
        self.assert_suspended()

    def make_historical_member(self):
        self.install_crossplay()
        self.membership(True)
        # The previous implementation staged forwarding with the full set
        # of standalone mods active and the original runtime preference.
        with mock.patch.dict(runtime,{'inspect_suspension':lambda *args,**kwargs:None}):
            runtime['backend_preflight'](self.instance)
            runtime['backend'](self.instance,publishing=True)
        self.assertNotIn('crossplay',json.loads(self.snapshot.read_text()))

    def test_historical_member_can_apply_suspension_using_existing_staging(self):
        self.make_historical_member()
        with self.assertRaises(ValueError):
            runtime['backend'](self.instance)
        forbidden = mock.Mock(side_effect=AssertionError('existing member fetched an artifact'))
        with mock.patch.dict(runtime,{'modrinth_metadata':forbidden,'fetch_modrinth_artifact':forbidden}):
            self.assertTrue(runtime['backend_preflight'](self.instance))
            runtime['backend'](self.instance,publishing=True)
        self.assert_suspended()

    def test_historical_apply_rollback_preserves_active_artifacts_and_forwarding(self):
        self.make_historical_member()
        before = self.data_bytes()
        original_snapshot = self.snapshot.read_bytes()
        stage = self.private/'network-staging/manifest.json'
        staged_before = json.loads(stage.read_bytes())
        pending = self.network/'pending.json'
        pending.touch()

        def interrupted_move(root,plan,parking):
            self.assertTrue(parking)
            name = next(iter(plan['artifacts']))
            (self.root/'mods'/name).rename(self.parked(name))
            raise OSError('fixture interruption during parking')

        # Recovery must work before publication, with a partially parked
        # set, and after publication if Apply fails at a subsequent step.
        for phase in ('before-publication','during-parking','after-publication'):
            with self.subTest(phase=phase):
                self.assertTrue(runtime['backend_preflight'](self.instance))
                if phase=='during-parking':
                    with mock.patch.dict(runtime,{'move_suspension':interrupted_move}), self.assertRaises(OSError):
                        runtime['backend'](self.instance,publishing=True)
                elif phase=='after-publication':
                    runtime['backend'](self.instance,publishing=True)
                    self.assert_suspended()
                for _ in range(2):
                    runtime['rollback_historical_suspension'](self.instance)
                    self.assertEqual(self.data_bytes(),before)
                    self.assertEqual(self.snapshot.read_bytes(),original_snapshot)
                    self.assertEqual(json.loads(stage.read_bytes()),staged_before)
                    self.assert_restored()

    def test_forwarding_publication_failure_restores_original_artifacts(self):
        self.install_crossplay()
        runtime['backend_preflight'](self.instance)
        self.membership(True)
        pending = self.network/'pending.json'
        pending.touch()
        original = runtime['publish_managed']

        def failed_publication(*args):
            original(*args)
            raise OSError('fixture interruption after forwarding publication')

        with mock.patch.dict(runtime,{'publish_managed':failed_publication}), self.assertRaises(OSError):
            runtime['backend'](self.instance,publishing=True)
        self.assert_suspended()
        self.membership(False)
        runtime['backend'](self.instance,publishing=True)
        pending.unlink()
        runtime['backend'](self.instance,publishing=True)
        self.assert_restored()
        forwarding = runtime['FPL_FILE'] if self.software=='fabric' else runtime['PCF_FILE']
        self.assertFalse((self.root/forwarding).exists())

    def test_backup_restore_and_native_import_have_distinct_ownership_boundaries(self):
        import tarfile
        # Exercise the historical raw schema 4 archive and bare restore boundary.
        # The reviewed cross-appliance import runs in test-network-native-migration.sh.
        self.install_crossplay()
        self.apply_join()
        expected_files = self.data_bytes()
        work = self.network.parent
        backup = work/'backup.tar.gz'
        with tarfile.open(backup,'w:gz',dereference=False) as archive:
            archive.add(self.root,arcname='data')
        restored = work/'restore'
        subprocess.check_output(['bash',str(SOURCE.parent/'restore-archive'),'extract-full',str(backup),str(restored)])
        manifest = work/'manifest.json'
        manifest.write_text(json.dumps({'schema':'org.justvoxel.migration','schemaVersion':1}))
        export,imported = work/'export.tar.gz',work/'import'
        migration = ['bash',str(SOURCE.parent/'migration-archive')]
        subprocess.check_output(migration+['create-native',str(self.root),str(manifest),str(export)])
        verified = subprocess.check_output(migration+['verify-native',str(export)])
        self.assertEqual(json.loads(verified),json.loads(manifest.read_bytes()))
        subprocess.check_output(migration+['extract',str(export),str(imported)])
        destination = imported/'justvoxel-migration/server'
        index = json.loads((destination.parent/'integrity/files.json').read_bytes())
        self.assertEqual({entry['path']:entry['sha256'] for entry in index['files'] if entry['path'].startswith('server/')},
                         {'server/'+name:hashlib.sha256(data).hexdigest() for name,data in expected_files.items()})
        expected_hashes = {name:hashlib.sha256(self.jars[name]).hexdigest() for name in self.names}
        for data in (restored/'data',destination):
            self.assertEqual({str(path.relative_to(data)):path.read_bytes() for path in data.rglob('*') if path.is_file()},
                             expected_files)
            self.assertFalse((data/'crossplay-mods.json').exists())
            portable = (data/runtime['PORTABLE_NAME']).read_text()
            self.assertEqual(json.loads(portable)['crossplay'],expected_hashes)
            self.assertNotIn(self.instance,portable)
            self.assertNotIn(str(self.root),portable)
            self.assertNotIn(self.attribute,portable)
            for name in self.names:
                self.assertEqual(self.parked(name,data).read_bytes(),self.jars[name])
        profile = runtime['backend_profile'](self.software)
        with self.assertRaises(ValueError):
            runtime['restore_portable'](str(destination),os.getuid(),os.getgid(),profile,'jv-d4e5f6',self.record)
        self.assertEqual({str(path.relative_to(destination)):path.read_bytes() for path in destination.rglob('*') if path.is_file()},
                         expected_files)
        for name in self.names:
            self.assertEqual(self.parked(name,destination).read_bytes(),self.jars[name])
            self.assertFalse((destination/'mods'/name).exists())
        runtime['backend_preflight'](self.instance,joining=False)
        self.membership(False)
        runtime['backend'](self.instance,publishing=True)
        self.root.rename(work/'pre-restore')
        (restored/'data').rename(self.root)
        self.assertTrue(runtime['backend'](self.instance))
        self.assert_restored()

    def test_archiving_parked_content_without_private_snapshot_fails_closed(self):
        self.install_crossplay()
        self.apply_join()
        before = self.data_bytes()
        self.snapshot.rename(self.private/'held-snapshot.json')
        with self.assertRaisesRegex(ValueError,'suspension evidence is missing'):
            runtime['check_suspended_archive'](self.instance)
        self.assertEqual(self.data_bytes(),before)


class FabricSuspendedCrossplay(SuspendedCrossplayCases,unittest.TestCase):
    software = 'fabric'
    setUp = FabricNetworkLifecycle.setUp

    def test_advertised_versions_on_fabric_and_quilt(self):
        import urllib.parse
        for platform in ('fabric','quilt'):
            with self.subTest(platform=platform):
                self.record['runtime'].update(software=platform,version='26.4.1',loader_version='0.18.4',image_tag='java25')
                self.save_record()
                catalog = [
                    dict(self.releases[runtime['FPL_PROJECT']],id='old1',game_versions=['1.21.11'],date_published='2025-12-01T00:00:00Z'),
                    dict(self.releases[runtime['FPL_PROJECT']],id='cur1',game_versions=['26.3'],date_published='2026-06-01T00:00:00Z'),
                    dict(self.releases[runtime['FPL_PROJECT']],id='beta1',game_versions=['26.4'],version_type='beta'),
                ]
                def catalog_metadata(url):
                    query = urllib.parse.parse_qs(urllib.parse.urlsplit(url).query)
                    self.assertEqual(json.loads(query['loaders'][0]),['fabric'])
                    if 'game_versions' in query:
                        self.assertEqual(json.loads(query['game_versions'][0]),['26.4.1'])
                        return []
                    return catalog
                fetch = mock.Mock(side_effect=AssertionError('advertisement downloaded an artifact'))
                with mock.patch.dict(runtime,{'modrinth_metadata':catalog_metadata,'fetch_modrinth_artifact':fetch}):
                    self.assertEqual(runtime['backend_availability'](self.instance),{
                        'status':'compatibility-unavailable','installed_minecraft_version':'26.4.1',
                        'latest_advertised_minecraft_version':'26.3'})
                fetch.assert_not_called()


class NeoForgeSuspendedCrossplay(SuspendedCrossplayCases,unittest.TestCase):
    software = 'neoforge'

    def setUp(self):
        ForgeNetworkLifecycle.setUp(self)
        self.record['runtime'].update(software='neoforge',loader_version='20.6.119')
        self.pcf = forge_jar('neoforge',loader='[20.6,20.7)')
        self.save_record()

    def test_availability_key_tracks_translation_floodgate_key_and_cache(self):
        self.record['runtime']['translation_sha256'] = 'a'*64
        self.save_record()
        with tempfile.TemporaryDirectory() as cache_dir, mock.patch.dict(runtime,{'CROSSPLAY_CACHE':cache_dir}):
            absent = runtime['availability_key'](self.instance)
            self.write('config/floodgate/key.pem',b'initial-key')
            with_key = runtime['availability_key'](self.instance)
            self.assertNotEqual(absent,with_key)
            self.write('config/floodgate/key.pem',b'rotated-key')
            self.assertNotEqual(with_key,runtime['availability_key'](self.instance))
            with_rotated = runtime['availability_key'](self.instance)
            (Path(cache_dir)/('a'*64)).mkdir()
            self.assertNotEqual(with_rotated,runtime['availability_key'](self.instance))

    def test_fabric_trailing_dash_bounds(self):
        accepts = runtime['accepts']
        self.assertTrue(accepts('>=1.21.11- <1.21.12-','1.21.11'))
        self.assertTrue(accepts('>=1.21.11- <1.21.12-','1.21.11-alpha.1'))
        self.assertFalse(accepts('>=1.21.11- <1.21.12-','1.21.12'))
        self.assertFalse(accepts('>=1.21.11- <1.21.12-','1.21.12-alpha.1'))
        self.assertFalse(accepts('=1.21.11-','1.21.11'))

if __name__ == '__main__':
    unittest.main()
