#!/usr/bin/env python3
"""Exercise native migration using temporary appliance and instance roots."""
import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest import mock

fixture_path = Path(__file__).with_name('test-minecraft-network-runtime.py')
spec = importlib.util.spec_from_file_location('network_fixture', fixture_path)
fixture = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fixture)
runtime = fixture.runtime
production_receipt = runtime['crossplay_receipt']
production_run = subprocess.run
production_stat = os.stat
production_chown = os.chown
production_fchown = os.fchown
production_private_json = runtime['private_json']
COMPATIBILITY = 'user.justvoxel.crossplay-compatibility'
METADATA = 'user.justvoxel.crossplay-metadata'


class FixtureCommandError(subprocess.CalledProcessError):
    def __str__(self):
        detail = (self.stderr or self.stdout)[-2048:].decode(errors='replace').strip()
        return f'{Path(self.cmd[0]).name} exited with status {self.returncode}: {detail}'


def checked_run(args, **kwargs):
    try:
        return production_run(args, capture_output=True, check=True, **kwargs).stdout
    except subprocess.CalledProcessError as error:
        raise FixtureCommandError(error.returncode, error.cmd, error.stdout, error.stderr) from None


class NativeMigration:
    def setUp(self):
        super().setUp()
        # The parent fixtures simulate appliance privileges and dispatch. This
        # suite runs as namespace root and needs actual file and process effects.
        patch = mock.patch.multiple(os, stat=production_stat, chown=production_chown, fchown=production_fchown)
        patch.start()
        self.addCleanup(patch.stop)

        def run_local(args, *positional, **kwargs):
            command = Path(args[0])
            if command.parent == Path('/usr/libexec/justvoxel/mjust'):
                args = [str(self.libexec/command.name), *args[1:]]
            return production_run(args, *positional, **kwargs)

        patch = mock.patch.object(subprocess, 'run', run_local)
        patch.start()
        self.addCleanup(patch.stop)
        patch = mock.patch.dict(runtime, {'private_json': production_private_json})
        patch.start()
        self.addCleanup(patch.stop)
        self.work = self.root.parents[2]
        self.destination_id = 'jv-d4e5f6'
        self.destination_parent = self.work/'destination/minecraft-instances'/self.destination_id
        self.destination_parent.mkdir(parents=True, mode=0o700)
        self.destination = self.destination_parent/'data'
        self.destination.mkdir()
        self.libexec = self.work/'libexec'
        self.libexec.mkdir()
        self.private.chmod(0o700)
        self.destination_private = self.instances/self.destination_id
        self.destination_private.mkdir(mode=0o700)
        self.receipt_target = self.destination_private/'crossplay-mods.json'
        self.source_config = self.private/'config.json'
        self.source_state = self.network/'state.json'
        self.source_state.chmod(0o600)
        self.source_config.chmod(0o600)
        (self.network/'artifacts.json').chmod(0o600)
        if self.software == 'neoforge':
            self.unowned['mods/user.jar'] = fixture.forge_jar(
                'neoforge', identity='unrelated', loader='[20.6,20.7)', contract=False)
            self.write('mods/user.jar', self.unowned['mods/user.jar'])

        for name in ('migration-archive','minecraft-network-runtime','managed-crossplay-mod-ownership',
                     'managed-crossplay-mods','instance-crossplay-start','managed-crossplay.sh','migration-common.sh',
                     'migration-import-plan-destination.sh','migration-import-activate.sh','migration-import-common.sh','common.sh'):
            source = (fixture.SOURCE.parent/name).read_text()
            source = (source.replace('/usr/libexec/justvoxel/mjust',str(self.libexec))
                            .replace('/etc/justvoxel/instances',str(self.instances))
                            .replace('/etc/justvoxel/minecraft-network',str(self.network))
                            .replace('/etc/containers/systemd',str(self.work/'quadlets'))
                            .replace('/var/lib/justvoxel/management/migration-recovery',str(self.work/'recovery'))
                            .replace('/run/justvoxel-migration',str(self.work/'migration-run'))
                            .replace('/usr/libexec/justvoxel/management-agent',str(self.libexec/'management-agent'))
                            .replace('/run/justvoxel-minecraft-maintenance.lock',str(self.work/'maintenance.lock')))
            if name == 'managed-crossplay-mods':
                source = source.replace("    request = urllib.request.Request(url, headers={'User-Agent': 'JustVoxel managed cross-play'})",
                                        "    raise OSError('fixture publisher unavailable')")
            helper = self.libexec/name
            helper.write_text(source)
            helper.chmod(0o700)
        for name in ('validate-instance-runtime-commit','validate-instance-start-memory','instance-runtime-prerequisites'):
            helper = self.libexec/name
            helper.write_text('#!/usr/bin/bash\nexit 0\n')
            helper.chmod(0o700)

    def command(self, name, *args, **kwargs):
        return checked_run([str(self.libexec/name),*map(str,args)], **kwargs)

    def archive(self, *args):
        return self.command('migration-archive',*args)

    def join(self, enabled=True, translated=False):
        nested = {identity:{'shared-library.jar':self.mod_jar('shared_library',version=version)}
                  for identity,version in zip(runtime['STANDALONE_MODS'][self.software].values(),('2.1.0','3.0.0'))} if enabled else None
        self.install_crossplay(enabled=enabled, schema=2, nested_by_identity=nested)
        if not enabled:
            for name in self.names:
                (self.root/'mods'/name).unlink()
                self.jars.pop(name)
            self.receipt.write_text(json.dumps({'schema':1,'platform':self.software,'artifacts':{
                name:hashlib.sha256(data).hexdigest() for name,data in self.jars.items()}}))
        else:
            # Use an original snapshot build whose publisher is unavailable at Import.
            document = json.loads(self.receipt.read_bytes())
            document['schema'] = 1
            document.pop('game')
            document.pop('loader')
            geyser_name,identity = next((name,identity) for name,identity in self.names.items() if name.startswith('Geyser-'))
            data = self.mod_jar(identity,version='2.0.0-SNAPSHOT',nested=nested[identity])
            self.jars[geyser_name] = data
            self.write('mods/'+geyser_name,data)
            document['artifacts'][geyser_name] = hashlib.sha256(data).hexdigest()
            self.receipt.write_text(json.dumps(document))
            raw = self.receipt.read_bytes()
            binding = {'game':self.record['runtime']['version'],'loader':self.record['runtime']['loader_version'],
                       'instance':self.instance,'receipt_sha256':hashlib.sha256(raw).hexdigest()}
            os.setxattr(self.receipt,COMPATIBILITY,json.dumps(binding,sort_keys=True).encode())
            os.setxattr(self.receipt,METADATA,json.dumps({
                'binding':binding, 'releases':{'geyser':{'publisher':'geyser','version':'2.0.0-SNAPSHOT','build':17}},
            }).encode())
        self.record['runtime'].update(id=self.instance,uid=1,gid=1,version_policy='pinned')
        self.save_record()
        self.write('server.properties',b'online-mode=true\nlevel-name=world\n')
        self.write('world/playerdata/11111111-1111-1111-1111-111111111111.dat',b'player inventory')
        self.write('config/floodgate/key.pem',b'identity key')
        self.write('config/floodgate/config.yml',b'username-prefix: "-"\n')
        self.geyser_config = ('bedrock:\n  address: 0.0.0.0\n  port: 19132\n  clone-remote-port: false\n'
                              '  transport: nethernet\njava:\n  address: 127.0.0.1\n  port: 25565\n'
                              '  auth-type: floodgate\ncustom: original\n').encode()
        self.geyser_path = 'config/'+next(name[:-4] for name in self.names if name.startswith('Geyser-'))+'/config.yml'
        self.write(self.geyser_path,self.geyser_config)

        if translated:
            import runpy
            helper = self.libexec/'managed-crossplay-proxy.py'
            source = (fixture.SOURCE.parent/helper.name).read_text()
            self.cache = self.work/'gateway-cache'
            self.cache.mkdir(mode=0o700)
            helper.write_text(source.replace('/var/lib/justvoxel-crossplay',str(self.cache)))
            helper.chmod(0o700)
            tools = runpy.run_path(str(helper))
            game,loader = (self.record['runtime'][k] for k in ('version','loader_version'))
            (self.root/'mods'/geyser_name).unlink()
            (self.root/self.geyser_path).unlink()
            self.names = {k:v for k,v in self.names.items() if k!=geyser_name}
            del self.jars[geyser_name],document['artifacts'][geyser_name]
            self.receipt.write_text(json.dumps(document))
            binding['receipt_sha256'] = hashlib.sha256(self.receipt.read_bytes()).hexdigest()
            os.setxattr(self.receipt,COMPATIBILITY,json.dumps(binding,sort_keys=True).encode())
            os.setxattr(self.receipt,METADATA,json.dumps({'binding':binding}).encode())
            release = self.cache/'release'
            release.mkdir(mode=0o700)
            for name in tools['artifacts'](self.software):
                project = name.split('.')[0]
                if name.endswith('.jar'):
                    jar = self.jars.get('floodgate-'+self.software+'.jar' if project=='floodgate' else name,project.encode())
                    (release/name).write_bytes(jar)
                else:
                    (release/name).write_text(json.dumps(dict(platform=self.software,game=game,loader=loader,
                        project=project,sha256=tools['digest'](release/(project+'.jar')))))
            self.identity = tools['manifest'](release,self.software,game,loader)
            release.rename(self.cache/self.identity)
            self.record['runtime']['translation_sha256'] = self.identity
            self.save_record()

        # Keep actual publisher resolution fixtures for Velocity components,
        # and route local ownership checks to real helpers on isolated paths.
        def ownership(instance,record,root):
            with mock.patch('subprocess.check_output',side_effect=local_output):
                return production_receipt(instance,record,root)

        def local_output(args, **kwargs):
            return production_run([str(self.libexec/Path(args[0]).name),*args[1:]],
                                  stdout=subprocess.PIPE,check=True,**kwargs).stdout

        def local_call(args, **kwargs):
            return production_run([str(self.libexec/Path(args[0]).name),*args[1:]],check=True,**kwargs).returncode

        self.context = mock.patch.dict(runtime,{'crossplay_receipt':ownership})
        self.context.start()
        self.addCleanup(self.context.stop)
        self.source_state.chmod(0o600)
        self.source_config.chmod(0o600)
        with mock.patch('subprocess.check_call',side_effect=local_call):
            runtime['backend_preflight'](self.instance)
            if translated:
                self.record['suspended_translation_sha256'] = self.record['runtime'].pop('translation_sha256')
            self.membership(True)
            runtime['backend'](self.instance,publishing=True)
            # Simulate the container writing the member environment to properties.
            self.write('server.properties',b'online-mode=false\nlevel-name=world\n')
            if enabled:
                self.assert_suspended()

    def export(self, enabled=True, legacy=False, directory=None):
        directory = directory or self.work
        manifest = directory/'manifest.json'
        version,loader = (self.record['runtime'][field] for field in ('version','loader_version'))
        manifest.write_text(json.dumps({
            'schema':'org.justvoxel.migration','schemaVersion':1,
            'minecraft':{'implementation':self.software,'version':version,'loaderVersion':loader,'onlineMode':False},
            'bedrock':{'enabled':enabled}, 'data':{},
        }))
        bundle = directory/'native.tar.gz'
        args = ['create-native',self.root,manifest,bundle]
        if not legacy:
            args.append(self.instance)
        live = self.data_bytes()
        config, receipt = self.source_config.read_bytes(), self.receipt.read_bytes()
        attributes = {name:os.getxattr(self.receipt,name) for name in os.listxattr(self.receipt)}
        self.archive(*args)
        self.assertEqual(live,self.data_bytes())
        self.assertEqual(self.source_config.read_bytes(),config)
        self.assertEqual(self.receipt.read_bytes(),receipt)
        self.assertEqual({name:os.getxattr(self.receipt,name) for name in os.listxattr(self.receipt)},attributes)
        reviewed = json.loads(self.archive('verify-native',bundle,'--review'))
        self.assertIs(reviewed['minecraft']['onlineMode'], not legacy)
        return bundle, reviewed['indexSHA256']

    def stage(self, bundle, digest):
        tx = Path(tempfile.mkdtemp(prefix='.justvoxel-import-', dir=self.destination_parent))
        self.addCleanup(shutil.rmtree, tx, ignore_errors=True)
        self.archive('extract',bundle,tx/'staging-source')
        root = tx/'staging-source/justvoxel-migration/server'
        self.candidate(root,digest)
        bundle.unlink()  # authoritative staging remains usable after removal
        return tx,root

    def candidate(self, root, digest):
        return json.loads(self.archive('native-candidate',root,self.software,self.record['runtime']['version'],digest))

    def prepare(self, tx, root, digest):
        result = json.loads(self.archive('native-prepare',root,self.software,self.record['runtime']['version'],digest,tx))
        staged = tx/'staged-server'
        root.rename(staged)
        self.command('managed-crossplay-mod-ownership','native-record',self.software,staged,self.receipt_target,tx,
                     self.record['runtime']['version'],self.record['runtime']['loader_version'])
        self.assertEqual(result['onlineMode'],True)
        return staged

    def shell(self, body, tx, *args):
        return checked_run(['bash','-eu','-o','pipefail','-c',body,'fixture',str(self.libexec),str(tx),
                            str(self.destination),str(self.destination_private),self.destination_id,*args])

    def activate(self, tx, root, digest, enabled=True):
        record = copy.deepcopy(self.record)
        record['storage']['data_path'] = str(self.destination)
        record['runtime'].update(id=self.destination_id, java_port=25566, bedrock_enabled=False, bedrock_port=0)
        record['network_member'] = False
        config = self.destination_private/'config.json'
        environment = self.destination_private/'minecraft.env'
        environment.write_text('ONLINE_MODE=TRUE\n')
        quadlet = self.work/'quadlets'/f'minecraft-{self.destination_id}.container'
        quadlet.parent.mkdir(exist_ok=True)
        quadlet.write_text('[Container]\n')
        record.update(environment_sha256=hashlib.sha256(environment.read_bytes()).hexdigest(),
                      quadlet_sha256=hashlib.sha256(quadlet.read_bytes()).hexdigest())
        config.write_text(json.dumps(record))
        for path in (config, environment, quadlet):
            path.chmod(0o600)

        # Represent the Agent command boundary here. The Go activation fixture
        # exercises publication of the selected record and system definitions.
        agent = self.libexec/'management-agent'
        agent.write_text(r"""#!/usr/bin/bash
set -euo pipefail
config="$FIXTURE_CONFIG"
tx="$9"
settings="$tx/portable.json"
software="$(jq -er '.runtime.software' "$config")"
data="$(jq -er '.storage.data_path' "$config")"
enabled="$(jq -r '.bedrock_enabled' "$settings")"
case "$1" in
    instance-version-migration-preflight)
        mode=native-verify
        data="$tx/staged-server"
        ;;
    instance-version-publish) mode=native-live-verify ;;
    *) exit 1 ;;
esac
"$FIXTURE_HELPERS/managed-crossplay-mod-ownership" "$mode" "$software" "$data" \
    "${config%/*}/crossplay-mods.json" "$tx" "$5" "$(jq -er '.loader_version' "$settings")" "$enabled"
if [[ $mode == native-live-verify ]]; then
    jq --slurpfile portable "$settings" '
        .runtime |= (. + ($portable[0] | {version, loader_version, bedrock_enabled, bedrock_port,
            game_mode, difficulty, whitelist, enforce_whitelist, max_players, motd})
            + {preserve_content:false, version_policy:"pinned"})' "$config" > "$tx/published.json"
    cat "$tx/published.json" > "$config"
fi
""")
        agent.chmod(0o700)
        output = self.shell(r"""
            source "$1/common.sh"
            source "$1/migration-common.sh"
            JV_MIGRATION_INSTANCE_CONFIG="$4/config.json"
            export FIXTURE_CONFIG="$JV_MIGRATION_INSTANCE_CONFIG" FIXTURE_HELPERS="$1"
            JV_INSTANCE_ID="$5" DATA_PATH="$3" JV_INSTANCE_UNIT="minecraft-$5.service"
            JV_NETWORK_MEMBER=no JV_INSTANCE_IMAGE_DIGEST='' MINECRAFT_IMAGE_TAG=java21
            jv_migration_load_instance() {
                [[ $1 == "$JV_INSTANCE_ID" ]]
                MINECRAFT_SERVER_TYPE="$(jq -er '.runtime.software' "$JV_MIGRATION_INSTANCE_CONFIG")"
                MINECRAFT_UID="$(jq -er '.runtime.uid' "$JV_MIGRATION_INSTANCE_CONFIG")"
                MINECRAFT_GID="$(jq -er '.runtime.gid' "$JV_MIGRATION_INSTANCE_CONFIG")"
                JAVA_PORT="$(jq -er '.runtime.java_port' "$JV_MIGRATION_INSTANCE_CONFIG")"
                BEDROCK_PORT="$(jq -er '.runtime.bedrock_port' "$JV_MIGRATION_INSTANCE_CONFIG")"
                BEDROCK_ENABLED="$(jv_migration_bool_to_yesno "$(jq -r '.runtime.bedrock_enabled' "$JV_MIGRATION_INSTANCE_CONFIG")")"
            }
            jv_migration_load_instance "$JV_INSTANCE_ID"
            old_java="$JAVA_PORT" old_bedrock_enabled="$BEDROCK_ENABLED" old_bedrock="$BEDROCK_PORT"
            JV_MIGRATION_API_MODE=1 JV_MIGRATION_API_IMPORT_CONFIRMED=yes JV_MIGRATION_API_BEDROCK_PORT=19333
            JV_MIGRATION_API_CONFIG_IDENTITY="$(sha256sum "$JV_MIGRATION_INSTANCE_CONFIG" | cut -d' ' -f1)"
            source_class=justvoxel candidate_type="$MINECRAFT_SERVER_TYPE" is_native=true plugin_count=0
            transaction="$2" selected_root="$7"
            JV_MIGRATION_SOURCE=native-fixture native_manifest="$(cat "${selected_root%/*}/manifest.json")"
            native_manifest="$(jq --arg index "$6" '. + {indexSHA256:$index}' <<< "$native_manifest")"
            jv_migration_native_fields
            source_version="$native_version"
            configured=yes minecraft_was_active=no minecraft_stopped_by_import=no
            had_existing_data=yes transport_started=no rollback_attempted=no live_modified=no validated=no
            JV_MIGRATION_API_RESULT_FILE="$JV_MIGRATION_RUN_ROOT/fixture-result.json"
            source "$1/migration-import-common.sh"
            systemctl() {
                case "$1" in
                    is-active) return 1 ;;
                    start) "$FIXTURE_HELPERS/instance-crossplay-start" "$JV_INSTANCE_ID" ;;
                    stop) return 0 ;;
                    *) return 1 ;;
                esac
            }
            jv_migration_check_candidate_port() { printf 'checked %s %s\n' "$1" "$2"; }
            jv_migration_running_minecraft_owns_port() { return 1; }
            jv_migration_instance_terminally_stopped() { return 0; }
            jv_migration_validate_data() { [[ -d $DATA_PATH && ! -L $DATA_PATH ]]; }
            jv_migration_validate_runtime() { grep -qx online-mode=true "$DATA_PATH/server.properties"; }
            source "$1/migration-import-plan-destination.sh"
            source "$1/migration-import-activate.sh"
        """,tx,digest,str(root))
        self.assertFalse(tx.exists())
        self.assertEqual(list((self.work/'recovery').iterdir()),[])
        result = json.loads((self.work/'migration-run/fixture-result.json').read_bytes())
        self.assertEqual((result['outcome'], result['phase'], result['transaction']),
                         ('succeeded', 'validated', ''))
        if enabled:
            self.assertIn(b'checked tcp 19333',output)
            self.assertIn(b'checked udp 19333',output)
        record = json.loads(config.read_bytes())
        self.assertIs(record['runtime']['bedrock_enabled'], enabled)
        self.assertEqual(record['runtime']['bedrock_port'], 19333 if enabled else 0)
        self.assertEqual(record['runtime']['java_port'], 25566)
        self.assertEqual(record['runtime']['id'], self.destination_id)
        self.command('instance-crossplay-start',self.destination_id)
        if enabled or self.software == 'fabric':
            self.assertEqual(json.loads(os.getxattr(self.receipt_target,METADATA))['import_index'],digest)
        return record

    def assert_data(self, enabled=True):
        props = (self.destination/'server.properties').read_text().splitlines()
        self.assertIn('online-mode=true', props)
        self.assertIn('level-name=world', props)
        self.assertIn('server-port=25565', props)
        self.assertEqual((self.destination/self.geyser_path).read_bytes(),self.geyser_config)
        for name,data in self.jars.items():
            self.assertEqual((self.destination/'mods'/name).read_bytes(),data)
        for name in ('world/level.dat','world/playerdata/11111111-1111-1111-1111-111111111111.dat',
                     'whitelist.json','config/floodgate/key.pem','config/floodgate/config.yml','mods/user.jar'):
            self.assertEqual((self.destination/name).read_bytes(),(self.root/name).read_bytes())
        self.assertFalse(list(self.destination.glob('.justvoxel-network-*')))
        forwarding = runtime['FPL_CONFIG'] if self.software=='fabric' else runtime['PCF_CONFIG']
        self.assertEqual((self.destination/forwarding).read_bytes(),self.config)
        if enabled or self.software == 'fabric':
            receipt = json.loads(self.receipt_target.read_bytes())
            self.assertEqual(json.loads(os.getxattr(self.receipt_target,METADATA))['releases'],{})
            self.assertEqual(receipt, {'schema':1, 'platform':self.software,
                'artifacts':{name:hashlib.sha256(data).hexdigest() for name,data in self.jars.items()}})
            compatibility = json.loads(os.getxattr(self.receipt_target,'user.justvoxel.crossplay-compatibility'))
            self.assertEqual(compatibility['instance'],self.destination_id)
            self.assertEqual(compatibility['game'],self.record['runtime']['version'])
            self.assertEqual(compatibility['loader'],self.record['runtime']['loader_version'])
        if not enabled:
            self.assertFalse(any((self.destination/'mods'/name).exists() for name in self.names))
            if self.software == 'neoforge':
                self.assertFalse(self.receipt_target.exists())

    def test_migration_and_later_network_round_trip(self):
        self.join()
        tx,root = self.stage(*self.export())
        digest = hashlib.sha256((root.parent/'integrity/files.json').read_bytes()).hexdigest()
        self.assertFalse(self.receipt_target.exists())
        self.assertFalse(list(self.destination_private.iterdir()))
        self.private.rename(self.work/'offline-source-private')
        record = self.activate(tx,root,digest)
        self.assert_data()
        metadata = os.getxattr(self.receipt_target,METADATA)
        os.removexattr(self.receipt_target,METADATA)
        try:
            with self.assertRaisesRegex(FixtureCommandError, 'Invalid ownership evidence'):
                self.command('instance-crossplay-start',self.destination_id)
            changed = json.loads(metadata)
            changed['import_index'] = '0'*64
            os.setxattr(self.receipt_target,METADATA,json.dumps(changed).encode())
            with self.assertRaisesRegex(FixtureCommandError, 'Invalid ownership evidence'):
                self.command('instance-crossplay-start',self.destination_id)
        finally:
            os.setxattr(self.receipt_target,METADATA,metadata)
        old = self.state['config']['members']
        self.state['config']['members'] = [self.destination_id]
        self.source_state.write_text(json.dumps(self.state))
        try:
            with mock.patch('subprocess.check_call',side_effect=lambda args,**kwargs:
                 production_run([str(self.libexec/Path(args[0]).name),*args[1:]],check=True,**kwargs).returncode):
                runtime['backend_preflight'](self.destination_id)
                config = self.destination_private/'config.json'
                record['network_member'] = True
                config.write_text(json.dumps(record))
                runtime['backend'](self.destination_id,publishing=True)
                self.assertEqual(runtime['check_suspended_archive'](self.destination_id),sorted(self.names))
                runtime['backend_preflight'](self.destination_id,joining=False)
                record['network_member'] = False
                config.write_text(json.dumps(record))
                runtime['backend'](self.destination_id,publishing=True)
            self.command('instance-crossplay-start',self.destination_id)
            self.assert_data()
        finally:
            self.state['config']['members'] = old

    def test_translated_portable_import(self):
        self.join(translated=True)
        bundle,digest = self.export()
        tx,root = self.stage(bundle,digest)
        self.assertFalse(self.receipt_target.exists())
        release = self.cache/self.identity
        jar = release/'viaproxy.jar'
        original = jar.read_bytes()
        jar.write_bytes(b'changed')
        with self.assertRaises(FixtureCommandError):
            self.prepare(tx,root,digest)
        self.assertFalse((tx/'crossplay-import.json').exists())
        self.assertFalse(self.receipt_target.exists())
        jar.write_bytes(original)
        staged = self.prepare(tx,root,digest)
        self.assertEqual(json.loads((tx/'crossplay-import.json').read_bytes())['translation'],self.identity)
        receipt = tx/'mod-ownership.json'
        self.assertEqual(json.loads(os.getxattr(receipt,COMPATIBILITY))['instance'],self.destination_id)
        self.assertEqual(json.loads(os.getxattr(receipt,METADATA))['import_index'],digest)
        self.assertEqual((staged/'config/floodgate/key.pem').read_bytes(),b'identity key')
        for name,data in self.jars.items():
            self.assertEqual((staged/'mods'/name).read_bytes(),data)
        self.assertEqual((staged/'mods/user.jar').read_bytes(),self.unowned['mods/user.jar'])
        self.assertFalse(list(staged.glob('.justvoxel-network-*')))

    def test_disabled_migration(self):
        self.join(enabled=False)
        bundle,digest = self.export(enabled=False)
        tx,root = self.stage(bundle,digest)
        self.activate(tx,root,digest,enabled=False)
        self.assert_data(enabled=False)

    def test_legacy_suspension_requires_review(self):
        self.join()
        bundle,digest = self.export(legacy=True)
        tx,root = self.stage(bundle,digest)
        with self.assertRaises(ValueError):
            runtime['restore_portable'](str(root),0,0,runtime['backend_profile'](self.software))
        self.assertEqual(json.loads((root/runtime['PORTABLE_NAME']).read_bytes())['schema'],4)
        self.assertFalse(self.candidate(root,digest)['onlineMode'])
        with self.assertRaisesRegex(FixtureCommandError, 'reviewed online identity'):
            self.archive('native-prepare',root,self.software,self.record['runtime']['version'],digest,tx)
        self.assertFalse(self.receipt_target.exists())

    def test_reject_changed_index_bytes_identity_loader_and_conflicts(self):
        self.join()
        bundle,digest = self.export()
        before = hashlib.sha256(bundle.read_bytes()).digest()
        with self.assertRaisesRegex(FixtureCommandError, 'output already exists'):
            self.archive('create-native',self.root,self.work/'manifest.json',bundle,self.instance)
        self.assertEqual(hashlib.sha256(bundle.read_bytes()).digest(),before)
        tx,root = self.stage(bundle,digest)
        jar = root/'mods'/next(iter(self.names))
        original = jar.read_bytes()
        with self.assertRaisesRegex(FixtureCommandError, 'integrity index differs'):
            self.candidate(root,'0'*64)
        jar.write_bytes(original+b'changed')
        with self.assertRaisesRegex(FixtureCommandError, 'staged data differs'):
            self.candidate(root,digest)
        jar.write_bytes(original)
        raw_manifest = (root.parent/'manifest.json').read_bytes()

        def check_wrapper(data, error=None, **kwargs):
            args = ('minecraft-network-runtime','native-mod-import',root)
            if error is None:
                return json.loads(self.command(*args,input=data,**kwargs))
            with self.assertRaisesRegex(FixtureCommandError,error):
                self.command(*args,input=data,**kwargs)

        verified = check_wrapper(raw_manifest)
        self.assertEqual(verified['artifacts'],{name:hashlib.sha256(data).hexdigest() for name,data in self.jars.items()})
        for malformed in (b'', raw_manifest[:-1], b'{"minecraft":{},"minecraft":{}}'):
            check_wrapper(malformed,'Invalid native migration manifest input')
        check_wrapper(raw_manifest,'manifest exceeds its size limit',
                      env={**os.environ,'JV_MIGRATION_MAX_MANIFEST_BYTES':str(len(raw_manifest)-1)})
        wrong = json.loads(raw_manifest)
        wrong['minecraft']['loaderVersion'] = '0.1.0'
        check_wrapper(json.dumps(wrong).encode(),'loader compatibility not proven')
        duplicate = root/'mods/duplicate.jar'
        duplicate.write_bytes(original)
        check_wrapper(raw_manifest,'standalone cross-play suspension conflict')
        duplicate.unlink()
        jar.write_bytes((root/'mods/user.jar').read_bytes())
        wrong = json.loads(raw_manifest)
        wrong['bedrock'].pop('managedArtifacts')
        check_wrapper(json.dumps(wrong).encode(),'standalone cross-play mod identity')
        self.assertFalse(self.receipt_target.exists())

    def test_receipt_and_data_rollback_at_activation_boundaries(self):
        self.join()
        for previously_owned in (True, False):
            for publish in (False, True):
                with self.subTest(previously_owned=previously_owned,publish=publish), tempfile.TemporaryDirectory(dir=self.work) as workspace:
                    self.destination_parent = Path(workspace)/'minecraft-instances'/self.destination_id
                    self.destination_parent.mkdir(parents=True, mode=0o700)
                    self.destination = self.destination_parent/'data'
                    self.destination.mkdir()
                    self.receipt_target.unlink(missing_ok=True)
                    bundle,digest = self.export(directory=Path(workspace))
                    tx,root = self.stage(bundle,digest)
                    staged = self.prepare(tx,root,digest)
                    old_runtime = b'previous destination data'
                    (self.destination/'world.dat').write_bytes(old_runtime)
                    if previously_owned:
                        prior = Path(workspace)/'prior-import'
                        prior.mkdir(mode=0o700)
                        prior_staged = prior/'staged-server'
                        shutil.copytree(staged, prior_staged)
                        shutil.copytree(prior_staged, self.destination, dirs_exist_ok=True)
                        prior_evidence = json.loads((tx/'crossplay-import.json').read_bytes())
                        prior_evidence['index'] = 'a'*64
                        evidence = prior/'crossplay-import.json'
                        evidence.write_text(json.dumps(prior_evidence))
                        evidence.chmod(0o600)
                        self.command('managed-crossplay-mod-ownership','native-record',self.software,prior_staged,
                                     self.receipt_target,prior,self.record['runtime']['version'],
                                     self.record['runtime']['loader_version'])
                        shutil.copy2(prior/'mod-ownership.json',self.receipt_target)
                        previous_receipt = self.receipt_target.read_bytes()
                        previous_binding = os.getxattr(self.receipt_target,COMPATIBILITY)
                        previous_metadata = os.getxattr(self.receipt_target,METADATA)
                    environment = self.destination_private/'minecraft.env'
                    environment.write_bytes(b'ONLINE_MODE=TRUE\n')
                    quadlets = self.work/'quadlets'
                    quadlets.mkdir(exist_ok=True)
                    quadlet = quadlets/f'minecraft-{self.destination_id}.container'
                    quadlet.write_bytes(b'[Container]\n')
                    config = self.destination_private/'config.json'
                    record = copy.deepcopy(self.record)
                    record['network_member'] = False
                    record['runtime'].update(id=self.destination_id,bedrock_enabled=previously_owned)
                    record['storage']['data_path'] = str(self.destination)
                    record.update(environment_sha256=hashlib.sha256(environment.read_bytes()).hexdigest(),
                                  quadlet_sha256=hashlib.sha256(quadlet.read_bytes()).hexdigest())
                    config.write_text(json.dumps(record))
                    for path in (environment,quadlet,config):
                        path.chmod(0o600)
                    self.shell("""
                        source "$1/migration-common.sh"
                        JV_MIGRATION_INSTANCE_CONFIG="$4/config.json"
                        JV_INSTANCE_ID="$5" DATA_PATH="$3" minecraft_was_active=no native_mod_crossplay=true
                        jv_migration_snapshot_runtime "$2"
                        jv_migration_snapshot_crossplay "$2"
                        jv_migration_write_state "$2" switching fixture justvoxel
                        jv_migration_activate_data "$2" "$3" "$2/staged-server" yes
                    """+('jv_migration_publish_crossplay "$2/mod-ownership.json"\n'
                         'jv_migration_write_state "$2" validating fixture justvoxel\n' if publish else ''),tx)
                    if publish:
                        self.assertNotEqual(self.receipt_target.read_bytes(), previous_receipt if previously_owned else b'')
                        (self.destination/'mods'/next(iter(self.names))).write_bytes(b'bad activation')
                        with self.assertRaisesRegex(FixtureCommandError, 'Unowned or modified canonical mod'):
                            self.command('instance-crossplay-start',self.destination_id)
                    # Resume in a new process using only the durable transaction.
                    self.shell("""
                        source "$1/migration-common.sh"
                        JV_MIGRATION_INSTANCE_CONFIG="$4/config.json"
                        JV_INSTANCE_ID="$5" DATA_PATH="$3" JV_INSTANCE_UNIT="minecraft-$5.service"
                        jv_migration_load_instance() { test "$1" = "$JV_INSTANCE_ID"; }
                        jv_migration_validate_runtime() { test -f "$DATA_PATH/world.dat"; }
                        fixture_helpers="$1"
                        systemctl() {
                            case "$1" in
                                start) "$fixture_helpers/instance-crossplay-start" "$JV_INSTANCE_ID" ;;
                                stop|daemon-reload) return 0 ;;
                                *) return 1 ;;
                            esac
                        }
                        exec 9>"$2/recovery.lock"
                        flock 9
                        jv_migration_recover_selected "$2"
                        test "$(sed -n 's/^phase=//p' "$2/state")" = rolled-back
                    """,tx)
                    self.assertEqual(json.loads(config.read_bytes()),record)
                    self.assertEqual((self.destination/'world.dat').read_bytes(),old_runtime)
                    if previously_owned:
                        self.assertEqual(self.receipt_target.read_bytes(),previous_receipt)
                        self.assertEqual(os.getxattr(self.receipt_target,COMPATIBILITY),previous_binding)
                        self.assertEqual(os.getxattr(self.receipt_target,METADATA),previous_metadata)
                        self.receipt_target.unlink()
                    else:
                        self.assertFalse(self.receipt_target.exists())


class FabricMigration(NativeMigration, fixture.FabricSuspendedCrossplay):
    pass


class NeoForgeMigration(NativeMigration, fixture.NeoForgeSuspendedCrossplay):
    pass


if __name__ == '__main__':
    methods = (
        'test_migration_and_later_network_round_trip',
        'test_disabled_migration',
        'test_translated_portable_import',
        'test_legacy_suspension_requires_review',
        'test_reject_changed_index_bytes_identity_loader_and_conflicts',
        'test_receipt_and_data_rollback_at_activation_boundaries',
        'test_backup_restore_and_native_import_have_distinct_ownership_boundaries',
    )
    suite = unittest.TestSuite(cls(name) for cls in (FabricMigration, NeoForgeMigration) for name in methods)
    result = unittest.TextTestRunner(verbosity=2).run(suite)
    if not result.wasSuccessful() or result.skipped or result.testsRun != 14:
        raise SystemExit(1)
