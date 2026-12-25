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
import urllib.error
import zipfile
import urllib.parse
from contextlib import redirect_stderr
from unittest.mock import patch

from managed_crossplay_protocol_fixture import PROTOCOL_CLASS, protocol_class

ROOT = pathlib.Path(__file__).resolve().parents[1]


def jar(descriptor, content, protocols=(2259,)):
    stream = io.BytesIO()
    with zipfile.ZipFile(stream, 'w') as archive:
        archive.writestr(zipfile.ZipInfo(descriptor), content)
        if protocols and 'geyser' in content:
            platform = 'fabric' if descriptor == 'fabric.mod.json' else 'neoforge'
            archive.writestr(zipfile.ZipInfo(PROTOCOL_CLASS), protocol_class(*protocols, platform=platform))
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
        self.ns['java_version'] = '25'
        self.real_fetch = self.ns['fetch']
        self.real_metadata = self.ns['metadata']
        self.builds = {'geyser':123}
        self.floodgate_override = None
        self.artifacts = {}
        for project, identity in [('geyser', 'geyser-fabric'), ('floodgate', 'floodgate'), ('fabric-api', 'fabric-api')]:
            self.artifacts[project] = jar('fabric.mod.json', json.dumps({'id':identity, 'depends':{'minecraft':'~26.3', 'fabricloader':'>=0.19.5'}}))
        self.releases = [self.api_release('26.3', 'exact'), self.api_release('26.2', 'wrong-but-newer')]
        self.ns['metadata'] = self.metadata
        self.ns['fetch'] = self.fetch

    def api_release(self, game, identity):
        return {'project_id':'P7dR8mSH', 'id':identity, 'version_number':'1.2.3', 'version_type':'release', 'game_versions':[game], 'loaders':['fabric'], 'date_published':'2026-10-22' if game == '26.3' else '2026-10-23', 'files':[{'primary':True, 'url':f'https://cdn.modrinth.com/data/P7dR8mSH/versions/{identity}/fabric-api.jar', 'hashes':{'sha512':hashlib.sha512(self.artifacts['fabric-api']).hexdigest()}}]}

    def floodgate_release(self, identity='AbCd1234', date='2026-10-22'):
        platform = self.ns['platform']
        name = 'Fabric' if platform == 'fabric' else 'Neoforge'
        filename = f'Floodgate-{name}-2.2.7-b70.jar'
        return {'project_id':'bWrNNfkb', 'id':identity, 'version_type':'release', 'status':'listed',
                'version_number':'2.2.7-b70', 'game_versions':[self.ns['game']], 'loaders':[platform],
                'date_published':date, 'files':[{'primary':True, 'filename':filename,
                'url':f'https://cdn.modrinth.com/data/bWrNNfkb/versions/{identity}/{filename}',
                'hashes':{'sha512':hashlib.sha512(self.artifacts['floodgate']).hexdigest()}}]}

    def metadata(self, url):
        if url == self.ns['VERSION_URL']:
            return {'java':{'supported':'26.4'}, 'bedrock':{'latest':{'id':2259,'name':'26.70'}}}
        if '/wKkoqHrH/version?' in url:
            return [{'project_id':'wKkoqHrH', 'id':'geyserFixture', 'version_type':'beta',
                     "version_number":f"Geyser-{self.ns['platform'].title()}-2.12.0-b123", 'game_versions':[self.ns['game']],
                     'loaders':[self.ns['platform']], 'date_published':'2026-10-22'}]
        if '/bWrNNfkb/version?' in url:
            query = urllib.parse.parse_qs(urllib.parse.urlsplit(url).query)
            self.assertEqual(query, {'loaders':[json.dumps([self.ns['platform']])], 'game_versions':[json.dumps([self.ns['game']])], 'include_changelog':['false']})
            return self.floodgate_override if self.floodgate_override is not None else [self.floodgate_release()]
        if '/P7dR8mSH/version?' in url:
            self.assertIn(self.ns['game'], url)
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

    def test_older_catalog_game_can_support_current_bedrock(self):
        self.ns['prepare']()
        for project in ['geyser', 'floodgate', 'fabric-api']:
            self.assertEqual((pathlib.Path(self.temp.name) / (project + '.jar')).read_bytes(), self.artifacts[project])
        metadata = json.loads((pathlib.Path(self.temp.name) / 'fabric-api.json').read_text())
        self.assertEqual(metadata['version'], 'exact')

    def test_preview_performance(self):
        import runpy
        import time
        from concurrent.futures import ThreadPoolExecutor
        proxy = runpy.run_path(str(ROOT/'mjust/libexec/managed-crossplay-proxy.py'))
        resolve = proxy['resolve']
        root = pathlib.Path(self.temp.name)
        counts = [0, 0]
        def publisher(url):
            counts[0] += 1
            return self.metadata(url)

        def download(url, limit):
            counts[1] += 1
            return self.fetch(url, limit)

        def candidate(helper, platform, game, loader, staging, action, timeout):
            self.ns.update(staging=staging, blob_root=root/'blobs', metadata=publisher,
                           fetch=download, jars_left=8, requests_left=24)
            return self.ns['prepare_candidate']()

        resolve.__globals__.update(CACHE=root, command=candidate,
                                  private=lambda d: d.mkdir(mode=0o700, exist_ok=True))
        args = ('fabric', self.ns['game'], self.ns['loader'])
        def measure(label, **kwargs):
            before = counts.copy()
            start = time.monotonic()
            self.assertEqual(resolve(*args, **kwargs), 'native')
            print(f'SYNTHETIC {label} elapsed={time.monotonic()-start:.4f}s '
                  f'metadata={counts[0]-before[0]} downloads={counts[1]-before[1]}')

        start = time.monotonic()
        with ThreadPoolExecutor(2) as pool:
            futures = [pool.submit(resolve, *args) for _ in range(2)]
            self.assertEqual([job.result() for job in futures], ['native', 'native'])
        print(f'SYNTHETIC concurrent cold pair elapsed={time.monotonic()-start:.4f}s '
              f'metadata={counts[0]} downloads={counts[1]}')
        self.assertEqual(counts[1], 3)
        first = counts.copy()
        measure('Back/Next')
        self.assertEqual(counts, first)
        for path in (root/'blobs').glob('[a-f0-9]*'):
            os.utime(path, (time.time()-90*86400,)*2)
        index, = root.glob('preview-*')
        record = json.loads(index.read_text())
        record.pop('checksum')
        record['time'] -= 301
        record['checksum'] = hashlib.sha256(json.dumps(record, sort_keys=True).encode()).hexdigest()
        index.write_text(json.dumps(record))
        measure('expired')
        self.assertEqual(counts, [2*first[0], 3])
        blob = root/'blobs'/record['proof']
        blob.write_bytes(b'tampered')
        measure('install', runtime=True)
        self.assertEqual(counts, [3*first[0], 4])
        # A different tuple must reach the publisher, even on a warm cache.
        def outage(*a, **kw):
            raise TimeoutError
        resolve.__globals__['command'] = outage
        for selection in [(args[0], args[1], '0.21.0'), (args[0], '26.2', args[2])]:
            with self.assertRaises(TimeoutError):
                resolve(*selection)
        with self.assertRaises(TimeoutError):
            resolve(*args, runtime=True)

    def test_new_publisher_build_replaces_cached_bytes(self):
        root = pathlib.Path(self.temp.name)
        blobs = root/'blobs'
        blobs.mkdir(mode=0o700)
        self.ns['blob_root'] = blobs
        self.ns['prepare']()
        newest = jar('fabric.mod.json', json.dumps({'id':'geyser-fabric',
                     'depends':{'minecraft':'26.3', 'fabricloader':'>=0.20'}}))
        stage = root/'install'
        stage.mkdir()
        self.ns.update(staging=stage, jars_left=8)
        with self.two_builds(newest):
            self.ns['prepare']()
        self.assertEqual(json.loads((stage/'geyser.json').read_text())['build'], 124)
        self.assertEqual((stage/'geyser.jar').read_bytes(), newest)

    def test_protocol_change_rechecks_cached_jar(self):
        root = pathlib.Path(self.temp.name)
        blobs = root/'blobs'
        blobs.mkdir(mode=0o700)
        self.ns['blob_root'] = blobs
        self.ns['prepare']()
        stage = root/'refresh'
        stage.mkdir()
        def changed(url):
            result = self.metadata(url)
            if url == self.ns['VERSION_URL']:
                result['bedrock']['latest']['id'] += 1
            return result
        self.ns.update(metadata=changed, staging=stage, jars_left=8)
        with self.assertRaises(self.ns['Unsupported']):
            self.ns['prepare']()
        self.assertFalse((stage/'geyser.jar').exists())

    def test_candidate_native_first(self):
        self.assertEqual(self.ns['prepare_candidate'](), 'native')

    def test_candidate_integrity_failure_is_final(self):
        def corrupt():
            raise self.ns['VerificationError']('checksum mismatch')
        self.ns['prepare_geyser'] = corrupt
        self.ns['prepare_proxy_candidate'] = lambda: self.fail('integrity bypass')
        with self.assertRaises(self.ns['VerificationError']):
            self.ns['prepare_candidate']()

    def test_candidate_separate_search(self):
        self.use_neoforge()
        for reason in ('IncompleteSearch', 'Unsupported', 'TransientPublisherError'):
            with self.subTest(reason=reason), tempfile.TemporaryDirectory() as directory:
                def missing():
                    raise self.ns[reason]('no result')
                self.ns.update(staging=directory, prepare_geyser=missing)
                via = jar('META-INF/MANIFEST.MF', 'Main-Class: net.raphimc.viaproxy.ViaProxy\n')
                plugin = self.artifacts['geyser']
                url = 'https://github.com/ViaVersion/ViaProxy/releases/download/v4.1/ViaProxy-4.1.jar'

                def metadata(address):
                    if address == 'https://api.github.com/repos/ViaVersion/ViaProxy/releases/latest':
                        return {'tag_name':'v4.1', 'draft':False, 'prerelease':False, 'assets':[
                            {'name':'ViaProxy-4.1.jar', 'browser_download_url':url,
                             'digest':'sha256:' + hashlib.sha256(via).hexdigest()}]}
                    result = self.metadata(address)
                    if address.endswith('/latest/builds/latest'):
                        result['downloads']['viaproxy'] = dict(result['downloads']['neoforge'],
                                                                name='Geyser-ViaProxy.jar')
                    return result

                def fetch(address, limit):
                    if address == url:
                        return via
                    if address.endswith('/downloads/viaproxy'):
                        return plugin
                    return self.fetch(address, limit)

                self.ns.update(metadata=metadata, fetch=fetch)
                self.assertEqual(self.ns['prepare_candidate'](), 'proxy-candidate')
                self.assertEqual({p.stem for p in pathlib.Path(directory).glob('*.jar')},
                                 {'viaproxy', 'geyser-viaproxy', 'floodgate'})

    def use_neoforge(self):
        self.ns['platform'], self.ns['loader'] = 'neoforge', '26.3.0.101'
        for project, identity in [('geyser', 'geyser_neoforge'), ('floodgate', 'floodgate')]:
            self.artifacts[project] = jar('META-INF/neoforge.mods.toml', f'[[mods]]\nmodId="{identity}"\n[[dependencies.{identity}]]\nmodId="minecraft"\nversionRange="[26.3,26.4)"\n[[dependencies.{identity}]]\nmodId="neoforge"\nversionRange="[26.3.0.0,26.4.0.0)"\n')

    def test_future_game_and_loader_fallback(self):
        self.ns['game'] = '87.42.1'
        for project, identity in [('geyser', 'geyser-fabric'), ('floodgate', 'floodgate'), ('fabric-api', 'fabric-api')]:
            self.artifacts[project] = jar('fabric.mod.json', json.dumps({
                'id':identity, 'depends':{'minecraft':self.ns['game'], 'fabricloader':'>=0.20'}}))
        self.releases = [self.api_release(self.ns['game'], 'exact')]
        good_release = self.floodgate_release()
        bad_release = self.floodgate_release('NewRelease', '2026-11-01')
        incompatible = jar('fabric.mod.json', json.dumps({
            'id':'floodgate', 'depends':{'minecraft':self.ns['game'], 'fabricloader':'>=0.21'}}))
        bad_release['files'][0]['hashes']['sha512'] = hashlib.sha512(incompatible).hexdigest()
        self.floodgate_override = [bad_release, good_release]
        self.ns['fetch'] = lambda url, limit: incompatible if '/NewRelease/' in url else self.fetch(url, limit)
        self.ns['prepare']()
        result = json.loads((pathlib.Path(self.temp.name) / 'floodgate.json').read_text())
        self.assertEqual(result['version_id'], good_release['id'])

    def test_publisher_registrations(self):
        for platform in ('fabric', 'neoforge'):
            for protocols in ((1001, 2168, 2169, 2193), (2168, 2169, 2193, 2225, 2259)):
                with self.subTest(platform=platform, protocols=protocols):
                    data = io.BytesIO()
                    with zipfile.ZipFile(data, 'w') as archive:
                        archive.writestr(PROTOCOL_CLASS, protocol_class(*protocols, platform=platform))
                        archive.writestr('org/cloudburstmc/protocol/bedrock/codec/v9999/Bedrock_v9999.class', b'')
                    self.assertEqual(self.ns['bedrock_protocols'](data.getvalue()), list(protocols))

    def test_legacy_protocol_class_and_duplicate_rejection(self):
        legacy_name = 'org/geysermc/geyser/network/GameProtocol'
        legacy_file = legacy_name + '.class'
        legacy_bytes = protocol_class(924, 944, 975, 1001, platform='fabric')
        # Rewrite the class internal name in the constant pool (UTF-8 length + bytes).
        modern_internal = PROTOCOL_CLASS.removesuffix('.class').encode('ascii')
        legacy_internal = legacy_name.encode('ascii')
        import struct as _struct
        legacy_bytes = legacy_bytes.replace(
            _struct.pack('>H', len(modern_internal)) + modern_internal,
            _struct.pack('>H', len(legacy_internal)) + legacy_internal,
        )
        data = io.BytesIO()
        with zipfile.ZipFile(data, 'w') as archive:
            archive.writestr(legacy_file, legacy_bytes)
        self.assertEqual(self.ns['bedrock_protocols'](data.getvalue()), [924, 944, 975, 1001])

        both = io.BytesIO()
        with zipfile.ZipFile(both, 'w') as archive:
            archive.writestr(PROTOCOL_CLASS, protocol_class(2259, platform='fabric'))
            archive.writestr(legacy_file, legacy_bytes)
        with self.assertRaisesRegex(self.ns['VerificationError'], 'duplicate'):
            self.ns['bedrock_protocols'](both.getvalue())

    def test_fabric_trailing_dash_bounds_and_one_arg_register(self):
        accepts = self.ns['accepts']
        self.assertTrue(accepts('>=1.21.11- <1.21.12-', '1.21.11', strict=True))
        self.assertTrue(accepts('>=1.21.11- <1.21.12-', '1.21.11-alpha.1', strict=True))
        self.assertFalse(accepts('>=1.21.11- <1.21.12-', '1.21.12', strict=True))
        self.assertFalse(accepts('>=1.21.11- <1.21.12-', '1.21.12-alpha.1', strict=True))
        with self.assertRaises(self.ns['VerificationError']):
            accepts('=1.21.11-', '1.21.11', strict=True)

        # Build a GameProtocol class mixing 2-arg register(codec, String[]) and 1-arg register(codec).
        import struct as _struct
        entries = []
        def constant(tag, *refs):
            entries.append(_struct.pack('>B' + 'H' * len(refs), tag, *refs))
            return len(entries)
        def utf(val):
            constant(1, len(val))
            entries[-1] += val.encode('ascii')
            return len(entries)
        def member(tag, owner_s, name_s, desc_s):
            return constant(tag, constant(7, utf(owner_s)), constant(12, utf(name_s), utf(desc_s)))
        owner = PROTOCOL_CLASS.removesuffix('.class')
        this_class = constant(7, utf(owner))
        superclass = constant(7, utf('java/lang/Object'))
        string_cls = constant(7, utf('java/lang/String'))
        pkg = 'org/geysermc/geyser/shaded/org/cloudburstmc/protocol/bedrock/codec'
        codec_type = f'L{pkg}/BedrockCodec;'
        reg2 = member(10, owner, 'register', f'({codec_type}[Ljava/lang/String;)V')
        reg1 = member(10, owner, 'register', f'({codec_type})V')
        c1 = member(9, f'{pkg}/v844/Bedrock_v844', 'CODEC', codec_type)
        c2 = member(9, f'{pkg}/v898/Bedrock_v898', 'CODEC', codec_type)
        lbl = constant(8, utf('1.21.10'))
        bytecode = (
            _struct.pack('>BH', 0xb2, c1) + bytes([0x04]) + _struct.pack('>BH', 0xbd, string_cls)
            + bytes([0x59, 0x03, 0x12, lbl, 0x53]) + _struct.pack('>BH', 0xb8, reg2)
            + _struct.pack('>BH', 0xb2, c2) + _struct.pack('>BH', 0xb8, reg1) + b'\xb1'
        )
        method_n, desc_n, code_n = utf('<clinit>'), utf('()V'), utf('Code')
        body = _struct.pack('>HHI', 5, 0, len(bytecode)) + bytecode + bytes(4)
        cls_bytes = (
            _struct.pack('>IHHH', 0xcafebabe, 0, 69, len(entries) + 1) + b''.join(entries)
            + _struct.pack('>11HI', 0x21, this_class, superclass, 0, 0, 1, 8, method_n, desc_n, 1, code_n, len(body))
            + body + bytes(2)
        )
        data = io.BytesIO()
        with zipfile.ZipFile(data, 'w') as archive:
            archive.writestr(PROTOCOL_CLASS, cls_bytes)
        self.assertEqual(self.ns['bedrock_protocols'](data.getvalue()), [844, 898])

    def test_protocol_class_errors(self):
        valid = protocol_class(2259)
        for reason, entries in [('absent', []), ('duplicate', [valid, valid]),
                                ('oversized', [bytes(65537)]), ('unparseable', [valid[:20]]),
                                ('unparseable', [valid.replace(b'register', b'ignored_')])]:
            with self.subTest(reason=reason):
                data = io.BytesIO()
                with zipfile.ZipFile(data, 'w') as archive:
                    for entry in entries:
                        archive.writestr(PROTOCOL_CLASS, entry)
                with self.assertRaisesRegex(self.ns['VerificationError'], reason):
                    self.ns['bedrock_protocols'](data.getvalue())

    def test_historical_java_match_does_not_prove_current_bedrock(self):
        self.artifacts['geyser'] = jar('fabric.mod.json', json.dumps({
            'id':'geyser-fabric', 'depends':{'minecraft':'26.3', 'fabricloader':'>=0.20'}}), protocols=(1001, 2193))
        with self.assertRaises(self.ns['Unsupported']):
            self.ns['prepare']()
        self.assertFalse((pathlib.Path(self.temp.name) / 'geyser.jar').exists())

    def two_builds(self, newest):
        self.ns.update(fetch=self.real_fetch, metadata=self.real_metadata)
        self.visited = []

        def publisher(request, timeout):
            url = request.full_url
            self.visited.append(url)
            if '/builds/124' in url and isinstance(newest, Exception):
                raise newest
            if '/downloads/' in url or url.startswith('https://cdn.modrinth.com/data/'):
                data = newest if '/builds/124/' in url else self.fetch(url, self.ns['MAX_JAR'])
            else:
                result = self.metadata(url)
                if '/wKkoqHrH/version?' in url:
                    result.append(dict(result[0], id='newest', date_published='2026-10-23',
                                       version_number='2.12.0-b124'))
                if url.endswith('/builds/124'):
                    result['build'] = 124
                    if newest != b'corrupt':
                        result['downloads']['fabric']['sha256'] = hashlib.sha256(newest).hexdigest()
                data = json.dumps(result).encode()
            response = io.BytesIO(data)
            response.url, response.length = url, None
            return response
        return patch('urllib.request.urlopen', publisher)

    def test_protocol_fallback_agrees_across_modes(self):
        historical = jar('fabric.mod.json', json.dumps({
            'id':'geyser-fabric', 'depends':{'minecraft':'26.3', 'fabricloader':'>=0.20'}}),
            protocols=(1001, 2168, 2169, 2193))
        for mode in ('preview', 'audit', 'install'):
            with self.subTest(mode=mode), tempfile.TemporaryDirectory() as staging, self.two_builds(historical):
                self.ns.update(staging=staging, audit=mode=='audit', status_only=mode=='audit',
                               short_request=mode=='preview', requests_left=24, jars_left=8)
                self.ns['prepare']()
                proof = json.loads((pathlib.Path(staging)/'geyser.json').read_text())
                self.assertEqual((proof['build'], proof['catalog_version_id']), (123, 'geyserFixture'))
                self.assertEqual(proof['sha256'], hashlib.sha256(self.artifacts['geyser']).hexdigest())
                self.assertIn(2259, proof['bedrock_protocols'])

    def test_unavailable_newest_build(self):
        with self.two_builds(urllib.error.HTTPError('https://example.org', 404, 'missing', {}, None)):
            self.ns['prepare']()
        self.assertTrue(any('/builds/123/downloads/' in url for url in self.visited))

    def test_timed_out_download_does_not_authorize_older_build(self):
        with self.two_builds(self.artifacts['geyser']) as publisher:
            def stalled(request, timeout):
                if '/builds/124/downloads/' in request.full_url:
                    raise TimeoutError
                return publisher(request, timeout)
            with patch('urllib.request.urlopen', stalled), self.assertRaises(self.ns['TransientPublisherError']):
                self.ns['prepare']()
        self.assertFalse(any('/builds/123/downloads/' in url for url in self.visited))

    def test_bad_official_identity_stops_search(self):
        with self.two_builds(self.artifacts['geyser']) as publisher:
            def invalid(request, timeout):
                response = publisher(request, timeout)
                if request.full_url.endswith('/builds/124'):
                    response.write(b'{}')
                    response.truncate()
                    response.seek(0)
                return response
            with patch('urllib.request.urlopen', invalid), self.assertRaisesRegex(ValueError, 'official build identity'):
                self.ns['prepare']()
        self.assertFalse(any('/builds/123' in url for url in self.visited))

    def test_transient_is_not_incompatibility(self):
        self.artifacts['geyser'] = jar('fabric.mod.json', json.dumps({
            'id':'geyser-fabric', 'depends':{'minecraft':'26.3', 'fabricloader':'>=0.20'}}), protocols=(1001,))
        with self.two_builds(TimeoutError()), self.assertRaises(self.ns['TransientPublisherError']):
            self.ns['prepare']()

    def test_reserves_remaining_components(self):
        self.ns['jars_left'] = 2
        with self.two_builds(b'corrupt'), self.assertRaises(self.ns['IncompleteSearch']):
            self.ns['prepare']()
        self.assertEqual(self.ns['jars_left'], 2)

    def test_newest_checksum_failure_stops_search(self):
        with self.two_builds(b'corrupt'), self.assertRaisesRegex(self.ns['VerificationError'], 'checksum'):
            self.ns['prepare']()
        self.assertFalse(any('/builds/123' in url for url in self.visited))

    def test_progress_does_not_extend_deadline(self):
        class Stream(io.BytesIO):
            url = 'https://example.org'
            length = None
            def read1(self, size):
                return super().read1(1)
        stream = Stream(b'abcdefgh')
        with patch('urllib.request.urlopen', return_value=stream), \
                patch('time.monotonic', side_effect=[0, 1, 2, 3, 4]), \
                patch('signal.setitimer') as timer, self.assertRaises(TimeoutError):
            self.ns['download'](None, 100, 3)
        self.assertEqual([call.args[1] for call in timer.call_args_list], [3, 0])
        self.assertTrue(stream.closed)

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
                    self.assertEqual(result['project_id'], 'bWrNNfkb')
                    self.assertEqual(result['version_id'], release['id'])
                    self.assertEqual(result['sha256'], hashlib.sha256(self.artifacts['floodgate']).hexdigest())
                    self.assertEqual(result['loader'], self.ns['loader'])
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
        diagnostic = io.StringIO()
        with redirect_stderr(diagnostic), self.assertRaises(ValueError):
            self.ns['prepare']()
        self.assertEqual(diagnostic.getvalue(),
                         'ERROR: Managed cross-play Geyser: artifact checksum verification failed.\n')
        self.assertFalse((pathlib.Path(self.temp.name) / 'geyser.jar').exists())

    def test_malformed_publisher_metadata_fails_with_a_fixed_diagnostic(self):
        self.ns['metadata'] = self.real_metadata
        for broken in (
            b'{"bedrock":{"supported":"private fixture value" "other":1},"java":{"supported":"26.3"}}',
            b'{"java":{"supported":"26.2","supported":"26.3"}}',
            b'{"java":{"supported":"26.3"},"bedrock":NaN}',
        ):
            with self.subTest(broken=broken):
                self.ns['fetch'] = lambda url, limit: broken
                diagnostic = io.StringIO()
                with redirect_stderr(diagnostic), self.assertRaises(ValueError):
                    self.ns['prepare']()
                self.assertEqual(diagnostic.getvalue(),
                                 'ERROR: Managed cross-play Geyser: publisher metadata malformed.\n')
                self.assertEqual(list(pathlib.Path(self.temp.name).iterdir()), [])

    def test_publisher_transport_error_does_not_leak_exception_data(self):
        self.ns['metadata'] = self.real_metadata
        def unavailable(url, limit):
            raise urllib.error.URLError('private fixture value')
        self.ns['fetch'] = unavailable
        diagnostic = io.StringIO()
        with redirect_stderr(diagnostic), self.assertRaises(urllib.error.URLError):
            self.ns['prepare']()
        self.assertEqual(diagnostic.getvalue(),
                         'ERROR: Managed cross-play Geyser: publisher temporarily unavailable.\n')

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
        for rule in ['latest', '>=0.1 || anything', None, {'version':'26.3'}]:
            self.assertFalse(self.ns['accepts'](rule, '26.3'))



class StartupFixture:
    def catalog_url(self, game='26.3'):
        return 'https://api.modrinth.com/v2/project/wKkoqHrH/version?' + urllib.parse.urlencode({
            'loaders': json.dumps([self.platform]), 'game_versions': json.dumps([game]), 'include_changelog': 'false'
        })


    versions_url = ('https://raw.githubusercontent.com/GeyserMC/GeyserWebsite/'
                    'refs/heads/master/src/data/versions.json')

    def __init__(self, root, platform):
        self.platform = platform
        self.loader = '0.20.1' if platform == 'fabric' else '26.3.0.119'
        self.id = 'jv-aaaaaa'
        self.config = root / 'instances' / self.id
        self.config.mkdir(parents=True, mode=0o700)
        self.data = root / 'minecraft-instances' / self.id / 'data'
        self.data.mkdir(parents=True)
        self.mods = self.data / 'mods'
        self.owner = self.config / 'crossplay-mods.json'
        self.staging = self.config / 'crossplay-staging'
        self.inputs = root / 'verified'
        self.inputs.mkdir()
        self.calls = root / 'publisher-calls'
        self.calls.touch()
        self.projects = ({'geyser': ('Geyser-Fabric.jar', 'geyser-fabric'),
                          'floodgate': ('floodgate-fabric.jar', 'floodgate'),
                          'fabric-api': ('fabric-api.jar', 'fabric-api')} if platform == 'fabric' else
                         {'geyser': ('Geyser-NeoForge.jar', 'geyser_neoforge'),
                          'floodgate': ('floodgate-neoforge.jar', 'floodgate')})
        source = ROOT / 'mjust/libexec'
        worker = root / 'libexec'
        worker.mkdir()

        def script(name, content):
            path = worker / name
            path.write_text(content.replace('/usr/libexec/justvoxel/mjust/', str(worker) + '/'))
            path.chmod(0o755)
            return path

        for name in ('validate-instance-runtime-commit', 'validate-instance-start-memory', 'common.sh'):
            script(name, '#!/usr/bin/bash\nexit 0\n' if name != 'common.sh' else '#!/usr/bin/bash\n')
        self.proxy = script('managed-crossplay-proxy.py', (source / 'managed-crossplay-proxy.py').read_text()
                            .replace('/etc/justvoxel/instances', str(root / 'instances'))
                            .replace('/var/lib/justvoxel-crossplay', str(root / 'cache'))
                            .replace('/var/lib/justvoxel-instance-runtime', str(root / 'transactions')))
        self.common = script('managed-crossplay.sh', (source / 'managed-crossplay.sh').read_text())
        real_owner = script('ownership-real', (source / 'managed-crossplay-mod-ownership').read_text())
        script('managed-crossplay-mod-ownership', f'''#!/usr/bin/bash
set -euo pipefail
if [[ $1 == record ]]; then
    [[ $(stat -c '%u:%g:%a' -- "$5") == 0:0:700 ]]
    if [[ ${{JV_FIXTURE_FAIL_RECORD}} == yes ]]; then
        [[ $(stat -c '%u:%g:%a' -- "$5/ownership-before.json") == 0:0:600 ]]
        echo 'fixture: interrupted before recording ownership' >&2
        exit 1
    fi
fi
exec "{real_owner}" "$@"
''')
        verifier = (source / 'managed-crossplay-mods').read_text()
        fetch_start = verifier.index('def fetch(')
        fetch_end = verifier.index('def invalid_json(', fetch_start)
        fixture_publisher = '''def fetch(url, limit):
    with open(os.environ['JV_FIXTURE_CALLS'], 'a') as log:
        log.write(url + '\\n')
    mode = os.environ['JV_FIXTURE_PUBLISHER']
    if mode == 'offline':
        raise urllib.error.URLError('private fixture value')
    if mode == 'malformed':
        return b'{"bedrock":{"supported":"private fixture value" "other":1},"java":{"supported":"26.3"}}'
    filename = hashlib.sha256(url.encode()).hexdigest()
    with open(os.path.join(os.environ['JV_FIXTURE_ARTIFACTS'], filename), 'rb') as response:
        return response.read()

'''
        self.verifier = script('managed-crossplay-mods', verifier[:fetch_start] + fixture_publisher + verifier[fetch_end:])
        self.startup = script('startup', (source / 'instance-crossplay-start').read_text()
                              .replace('/etc/justvoxel/instances', str(root / 'instances'))
                              .replace('/var/lib/justvoxel-instance-runtime', str(root / 'transactions'))
                              .replace('/run/justvoxel-minecraft-maintenance.lock', str(root / 'maintenance.lock')))

    def prepare(self, exact=False, *, revision='', invalid_descriptor=None):
        artifacts = {}
        for project, (_, identity) in self.projects.items():
            if project == invalid_descriptor:
                identity = 'unexpected-mod'
            if self.platform == 'fabric':
                content = jar('fabric.mod.json', json.dumps({
                    'id': identity, 'depends': {'minecraft': '26.3' if exact else '~26.3-',
                                                'fabricloader': self.loader if exact else '>=0.19.5',
                                                'java': '>=25'}}) + ' ' * len(revision))
            else:
                game = '[26.3]' if exact else '[26.3,26.4)'
                loader = f'[{self.loader}]' if exact else '[26.3.0.0,26.4.0.0)'
                content = jar('META-INF/neoforge.mods.toml', f'''[[mods]]
modId = "{identity}"
[[dependencies.{identity}]]
modId = "minecraft"
versionRange = "{game}"
[[dependencies.{identity}]]
modId = "neoforge"
versionRange = "{loader}"
''' + f'# {revision}\n')
            artifacts[project] = content
            (self.inputs / f'{project}.jar').write_bytes(content)

        geyser = 'https://download.geysermc.org/v2/projects/geyser/versions/'
        self.responses = {
            self.catalog_url(): [{'project_id': 'wKkoqHrH', 'id': 'geyserFixture', 'version_type': 'release',
                  'version_number': '2.12.0-b123', 'game_versions': ['26.3'],
                  'loaders': [self.platform], 'date_published': '2026-10-22'}],
            self.versions_url: {'java': {'supported': '26.4'}, 'bedrock': {'latest': {'id': 2259, 'name': '26.70'}}},
            geyser + '2.12.0/builds/123': {
                'project_id': 'geyser', 'channel': 'default', 'version': '2.12.0', 'build': 123,
                'downloads': {self.platform: {'sha256': hashlib.sha256(artifacts['geyser']).hexdigest()}},
            },
            geyser + '2.12.0/builds/123/downloads/' + self.platform: artifacts['geyser'],
        }
        for project, project_id in (('floodgate', 'bWrNNfkb'), ('fabric-api', 'P7dR8mSH')):
            if project not in artifacts:
                continue
            loader = 'Fabric' if self.platform == 'fabric' else 'Neoforge'
            filename = f'Floodgate-{loader}-2.2.7-b70.jar' if project == 'floodgate' else 'fabric-api.jar'
            address = f'https://cdn.modrinth.com/data/{project_id}/versions/AbCd1234/{filename}'
            query = {'loaders': json.dumps([self.platform]), 'game_versions': '["26.3"]'}
            if project == 'floodgate':
                query['include_changelog'] = 'false'
            endpoint = f'https://api.modrinth.com/v2/project/{project_id}/version?' + urllib.parse.urlencode(query)
            self.responses[endpoint] = [{
                'project_id': project_id, 'id': 'AbCd1234', 'version_type': 'release', 'version_number': '2.2.7-b70',
                'game_versions': ['26.3'], 'loaders': [self.platform], 'date_published': '2026-10-22',
                'files': [{'primary': True, 'filename': filename, 'url': address,
                           'hashes': {'sha512': hashlib.sha512(artifacts[project]).hexdigest()}}],
            }]
            self.responses[address] = artifacts[project]
        for url, response in self.responses.items():
            payload = response if isinstance(response, bytes) else json.dumps(response).encode()
            (self.inputs / hashlib.sha256(url.encode()).hexdigest()).write_bytes(payload)
        return {project: {'sha256': hashlib.sha256(content).hexdigest()} for project, content in artifacts.items()}

    def environment(self, publisher, fail_record=False):
        return dict(os.environ, JV_CROSSPLAY_JAVA='25', JV_FIXTURE_CALLS=str(self.calls), JV_FIXTURE_ARTIFACTS=str(self.inputs),
                    JV_FIXTURE_PUBLISHER=publisher, JV_FIXTURE_FAIL_RECORD='yes' if fail_record else 'no',
                    JUSTVOXEL_MAINTENANCE_LOCK_HELD='0')

    def review(self):
        return subprocess.run(
            ['bash', '-c', 'source "$1"; jv_crossplay_switch_review 26.3', 'fixture', str(self.common)],
            env=dict(self.environment('available'), MINECRAFT_SERVER_TYPE=self.platform,
                     MINECRAFT_VERSION='26.3', MINECRAFT_LOADER_VERSION=self.loader),
            capture_output=True, text=True, timeout=20)

    def launch(self, *, publisher='malformed', reviewed=None, game='26.3', loader=None, enabled=True,
               group=0, fail_record=False, translation=None):
        runtime = dict(id=self.id, uid=1000, gid=1000, bedrock_enabled=enabled, software=self.platform, version=game,
                       loader_version=loader or self.loader, preserve_content=reviewed is not None,
                       version_policy='pinned', start_on_boot=False)
        if translation:
            runtime['translation_sha256'] = translation
        (self.config / 'config.json').write_text(json.dumps(dict(storage=dict(data_path=str(self.data)), runtime=runtime)))
        env = self.environment(publisher, fail_record)
        args = [str(self.startup), self.id]
        if reviewed is not None:
            args.extend(['--switch-reviewed', json.dumps(reviewed)])
            env['JUSTVOXEL_MAINTENANCE_LOCK_HELD'] = '1'
        return subprocess.run(args, env=env, user=0, group=group, umask=0o007 if group else 0o022,
                              capture_output=True, text=True, timeout=20)

    def seed_legacy_receipt(self, installed):
        self.mods.mkdir()
        hashes = {}
        for name, (_, _, payload) in installed.items():
            (self.mods / name).write_bytes(payload)
            hashes[name] = hashlib.sha256(payload).hexdigest()
        self.owner.write_text(json.dumps(dict(schema=1, platform=self.platform, artifacts=hashes)))
        self.owner.chmod(0o600)

    def installed(self):
        return {p.name: (p.stat().st_ino, p.stat().st_mtime_ns, p.read_bytes())
                for p in self.mods.glob('*.jar') if p.is_file()}


class ManagedModStartup(unittest.TestCase):
    compatibility_attribute = 'user.justvoxel.crossplay-compatibility'
    metadata_attribute = 'user.justvoxel.crossplay-metadata'

    def fixture(self, root, platform, exact=False):
        fixture = StartupFixture(pathlib.Path(root), platform)
        fixture.prepare(exact)
        result = fixture.launch(publisher='available')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(fixture.calls.read_text().splitlines(), list(fixture.responses))
        fixture.calls.write_text('')
        return fixture

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_translated_start_reuses_verified_backend_offline(self):
        import runpy
        for platform in ('fabric', 'neoforge'):
            with self.subTest(platform=platform), tempfile.TemporaryDirectory() as temp:
                fixture = self.fixture(temp, platform)
                tools = runpy.run_path(str(fixture.proxy))
                cache = tools['CACHE']
                cache.mkdir(mode=0o700)
                root = cache/'release'
                root.mkdir(mode=0o700)
                for name in tools['artifacts'](platform):
                    project = name.partition('.')[0]
                    target = root/name
                    if name.endswith('.json'):
                        digest = hashlib.sha256((root/(project+'.jar')).read_bytes()).hexdigest()
                        target.write_text(json.dumps(dict(project=project, game='26.3', loader=fixture.loader,
                            platform=platform, sha256=digest, version_id='fixture', version='fixture')))
                    elif name.endswith('.jar') and project in fixture.projects:
                        target.write_bytes((fixture.inputs/name).read_bytes())
                    else:
                        target.write_bytes(b'fixture')
                identity = tools['manifest'](root, platform, '26.3', fixture.loader)
                root.rename(cache/identity)
                geyser = fixture.mods / fixture.projects['geyser'][0]
                original = geyser.read_bytes()
                receipt = fixture.owner.read_bytes()
                attributes = {key: os.getxattr(fixture.owner, key) for key in os.listxattr(fixture.owner)}
                before = fixture.installed()
                fixture.owner.rename(fixture.config/'saved')
                self.assertNotEqual(fixture.launch(publisher='offline', translation=identity).returncode, 0)
                self.assertEqual(fixture.installed(), before)
                (fixture.config/'saved').rename(fixture.owner)
                geyser.write_bytes(b'user replacement')
                self.assertNotEqual(fixture.launch(publisher='offline', translation=identity).returncode, 0)
                self.assertEqual(geyser.read_bytes(), b'user replacement')
                geyser.write_bytes(original)
                failure = fixture.launch(publisher='offline', translation=identity, fail_record=True)
                self.assertNotEqual(failure.returncode, 0)
                self.assertIn('interrupted before recording ownership', failure.stderr)
                self.assertEqual(fixture.owner.read_bytes(), receipt)
                self.assertEqual({key: os.getxattr(fixture.owner, key) for key in os.listxattr(fixture.owner)}, attributes)
                self.assertEqual({k:v[2] for k,v in fixture.installed().items()}, {k:v[2] for k,v in before.items()})
                # Simulate a gateway failure after publication, before readiness.
                transactions = pathlib.Path(temp)/'transactions'
                transactions.mkdir()
                trial = transactions/('translation-' + fixture.id + '.json')
                trial.touch()
                result = fixture.launch(publisher='offline', translation=identity)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertTrue((fixture.staging/'translation-trial').is_file())
                self.assertFalse(geyser.exists())
                status = [str(fixture.proxy), 'status', fixture.id, platform, '26.3', fixture.loader]
                result = subprocess.run(status, capture_output=True, timeout=20)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertTrue(json.loads(result.stdout)['complete'])
                self.assertNotEqual(subprocess.run(status[:-1] + [fixture.loader+'.1'],
                                                   capture_output=True, timeout=20).returncode, 0)
                recovered = subprocess.run([str(fixture.startup), fixture.id, '--switch-retire'],
                    env=dict(fixture.environment('offline'), JUSTVOXEL_MAINTENANCE_LOCK_HELD='1'),
                    capture_output=True, timeout=20)
                self.assertEqual(recovered.returncode, 0, recovered.stderr)
                self.assertEqual(fixture.owner.read_bytes(), receipt)
                self.assertEqual({key: os.getxattr(fixture.owner, key) for key in os.listxattr(fixture.owner)}, attributes)
                self.assertEqual({k:v[2] for k,v in fixture.installed().items()}, {k:v[2] for k,v in before.items()})
                trial.unlink()
                for _ in range(2):
                    result = fixture.launch(publisher='offline', translation=identity)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertNotIn(fixture.projects['geyser'][0], fixture.installed())
                    self.assertIn(fixture.projects['floodgate'][0], fixture.installed())
                    self.assert_private_legacy_receipt(fixture)
                self.assertEqual(fixture.calls.read_text(), '')
                before = fixture.installed()
                (cache/identity/'viaproxy.jar').write_bytes(b'changed')
                self.assertNotEqual(fixture.launch(publisher='offline', translation=identity).returncode, 0)
                self.assertEqual(fixture.installed(), before)
                result = fixture.launch(publisher='available')
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn(fixture.projects['geyser'][0], fixture.installed())

    def test_preview_and_preparation_use_same_artifacts_and_failure_codes(self):
        for platform in ('fabric', 'neoforge'):
            for publisher, expected in (('available', 0), ('offline', 1), ('malformed', 1)):
                with self.subTest(platform=platform, publisher=publisher), tempfile.TemporaryDirectory() as temp:
                    fixture = StartupFixture(pathlib.Path(temp), platform)
                    fixture.prepare()
                    evidence = []
                    for mode in (['preview'], []):
                        with tempfile.TemporaryDirectory() as staging:
                            result = subprocess.run([str(fixture.verifier), platform, '26.3', fixture.loader,
                                                     staging, *mode], env=fixture.environment(publisher),
                                                    capture_output=True, text=True, timeout=20)
                            self.assertEqual(result.returncode, expected, result.stderr)
                            if mode and expected == 0:
                                self.assertEqual(result.stdout.strip(), '26.3')
                            evidence.append({p.name:p.read_bytes() for p in pathlib.Path(staging).iterdir()})
                    self.assertEqual(evidence[0], evidence[1])

    def assert_private_legacy_receipt(self, fixture):
        installed = fixture.installed()
        self.assertEqual(json.loads(fixture.owner.read_text()), dict(
            schema=1, platform=fixture.platform,
            artifacts={name: hashlib.sha256(state[2]).hexdigest() for name, state in installed.items()}))
        info = fixture.owner.stat()
        self.assertEqual((info.st_uid, info.st_gid, info.st_mode & 0o777, info.st_nlink), (0, 0, 0o600, 1))

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_verified_sets_start_offline_without_publisher_requests_or_jar_replacement(self):
        for platform in ('fabric', 'neoforge'):
            with self.subTest(platform=platform), tempfile.TemporaryDirectory() as temp:
                f = self.fixture(temp, platform)
                installed, receipt = f.installed(), f.owner.read_bytes()
                result = f.launch(publisher='offline')
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn('local verified artifact set reused', result.stdout)
                self.assertEqual(f.calls.read_text(), '')
                self.assertEqual(f.installed(), installed)
                self.assertEqual(f.owner.read_bytes(), receipt)
                self.assertFalse(f.staging.exists())

                # Even with a reusable set, Switch must verify the exact reviewed artifacts.
                review = f.review()
                self.assertEqual(review.returncode, 0, review.stderr)
                f.calls.write_text('')
                result = f.launch(reviewed=json.loads(review.stdout))
                self.assertNotEqual(result.returncode, 0)
                self.assertIn('Geyser: publisher metadata malformed', result.stderr)
                self.assertNotIn('private fixture value', result.stderr)
                self.assertEqual(f.calls.read_text().splitlines(), [f.catalog_url()])
                self.assertEqual(f.installed(), installed)
                self.assertEqual(f.owner.read_bytes(), receipt)

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_startup_publishes_receipt_previous_images_can_read(self):
        for platform in ('fabric', 'neoforge'):
            with self.subTest(platform=platform), tempfile.TemporaryDirectory() as temp:
                f = self.fixture(temp, platform)
                self.assert_private_legacy_receipt(f)
                self.assertEqual({path.name for path in f.config.iterdir()}, {'config.json', 'crossplay-mods.json'})
                self.assertEqual(json.loads(os.getxattr(f.owner, self.compatibility_attribute)), {
                    'instance': f.id, 'game': '26.3', 'loader': f.loader,
                    'receipt_sha256': hashlib.sha256(f.owner.read_bytes()).hexdigest(),
                })
                metadata = json.loads(os.getxattr(f.owner, self.metadata_attribute))
                self.assertEqual(metadata['binding'], json.loads(os.getxattr(f.owner, self.compatibility_attribute)))
                self.assertEqual(set(metadata['releases']), set(f.projects))

    @unittest.skipUnless(os.geteuid() == 0, 'reviewed Switch ownership fixtures require root')
    def test_reviewed_switch_rechecks_digests_and_preserves_working_set_on_failure(self):
        for platform in ('fabric', 'neoforge'):
            with self.subTest(platform=platform), tempfile.TemporaryDirectory() as temp:
                f = self.fixture(temp, platform)
                installed, receipt = f.installed(), f.owner.read_bytes()
                expected = f.prepare(revision='reviewed')
                review = f.review()
                self.assertEqual(review.returncode, 0, review.stderr)
                reviewed = json.loads(review.stdout)
                self.assertEqual(reviewed, expected)
                self.assertEqual(f.installed(), installed)
                self.assertEqual(f.owner.read_bytes(), receipt)

                f.prepare(revision='publisher changed')
                f.calls.write_text('')
                result = f.launch(publisher='available', reviewed=reviewed, group=24027)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(f.calls.read_text().splitlines(), list(f.responses))
                self.assertEqual(f.installed(), installed)
                self.assertEqual(f.owner.read_bytes(), receipt)
                self.assertFalse(f.staging.exists())

                invalid = f.prepare(revision='bad descriptor', invalid_descriptor='floodgate')
                result = f.launch(publisher='available', reviewed=invalid, group=24027)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn('Floodgate: publisher release or artifact could not be verified', result.stderr)
                self.assertEqual(f.installed(), installed)
                self.assertEqual(f.owner.read_bytes(), receipt)
                self.assertFalse(f.staging.exists())

                self.assertEqual(f.prepare(revision='reviewed'), reviewed)
                result = f.launch(publisher='available', reviewed=reviewed, group=24027)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertFalse(f.staging.exists())
                receipt = f.owner.read_bytes()
                metadata = os.getxattr(f.owner, self.metadata_attribute)
                self.assertEqual(json.loads(metadata)['binding']['receipt_sha256'], hashlib.sha256(receipt).hexdigest())
                for project, (name, _) in f.projects.items():
                    self.assertEqual(json.loads(receipt)['artifacts'][name], reviewed[project]['sha256'])
                    self.assertEqual((f.mods / name).read_bytes(), (f.inputs / f'{project}.jar').read_bytes())

                replacement = f.prepare(revision='uncommitted replacement')
                result = f.launch(publisher='available', reviewed=replacement, group=24027, fail_record=True)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn('fixture: interrupted before recording ownership', result.stderr)
                self.assertFalse(f.staging.exists())
                self.assertEqual(f.owner.read_bytes(), receipt)
                self.assertEqual(os.getxattr(f.owner, self.metadata_attribute), metadata)
                for project, (name, _) in f.projects.items():
                    self.assertEqual(hashlib.sha256((f.mods / name).read_bytes()).hexdigest(),
                                     reviewed[project]['sha256'])
                f.calls.write_text('')
                result = f.launch(publisher='offline')
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(f.calls.read_text(), '')
                with self.subTest(publication='reviewed Switch'):
                    self.assert_private_legacy_receipt(f)

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_legacy_migration_requires_exact_game_and_loader_provenance(self):
        for platform in ('fabric', 'neoforge'):
            for exact in (True, False):
                with self.subTest(platform=platform, exact=exact), tempfile.TemporaryDirectory() as temp:
                    root = pathlib.Path(temp)
                    verified = self.fixture(root / 'verified-startup', platform, exact)
                    f = StartupFixture(root / 'legacy-startup', platform)
                    f.seed_legacy_receipt(verified.installed())
                    legacy, installed = f.owner.read_bytes(), f.installed()
                    result = f.launch()
                    self.assertEqual(f.installed(), installed)
                    if exact:
                        self.assertEqual(result.returncode, 0, result.stderr)
                        self.assertEqual(f.calls.read_text(), '')
                        self.assert_private_legacy_receipt(f)
                    else:
                        self.assertNotEqual(result.returncode, 0)
                        self.assertIn('legacy ownership does not prove', result.stderr)
                        self.assertEqual(f.calls.read_text().splitlines(), [f.catalog_url()])
                        self.assertEqual(f.owner.read_bytes(), legacy)

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_changed_runtime_and_missing_files_require_publishers(self):
        for platform, loader in (('fabric', '0.20.2'), ('neoforge', '26.3.0.120')):
            for changes in ({'game': '26.3.1'}, {'loader': loader}, {}):
                with self.subTest(platform=platform, changes=changes), tempfile.TemporaryDirectory() as temp:
                    f = self.fixture(temp, platform)
                    if not changes:
                        missing = 'fabric-api' if platform == 'fabric' else 'floodgate'
                        (f.mods / f.projects[missing][0]).unlink()
                    installed, receipt = f.installed(), f.owner.read_bytes()
                    result = f.launch(**changes)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn('Geyser: publisher metadata malformed', result.stderr)
                    self.assertEqual(f.calls.read_text().splitlines(), [f.catalog_url(changes.get('game', '26.3'))])
                    self.assertEqual(f.installed(), installed)
                    self.assertEqual(f.owner.read_bytes(), receipt)

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_compatibility_evidence_cannot_authorize_a_different_owned_set(self):
        for platform in ('fabric', 'neoforge'):
            with self.subTest(platform=platform), tempfile.TemporaryDirectory() as temp:
                f = self.fixture(temp, platform)
                original_evidence = os.getxattr(f.owner, self.compatibility_attribute)
                # Simulate schema-1 ownership written by a previous image for a different set.
                f.prepare(revision='previous image')
                name = f.projects['floodgate'][0]
                payload = (f.inputs / 'floodgate.jar').read_bytes()
                self.assertNotEqual((f.mods / name).read_bytes(), payload)
                (f.mods / name).write_bytes(payload)
                hashes = {name: hashlib.sha256(state[2]).hexdigest() for name, state in f.installed().items()}
                f.owner.write_text(json.dumps(dict(schema=1, platform=platform, artifacts=hashes)))
                self.assertEqual(os.getxattr(f.owner, self.compatibility_attribute), original_evidence)
                installed, receipt = f.installed(), f.owner.read_bytes()
                result = f.launch(publisher='offline')
                self.assertNotEqual(result.returncode, 0)
                self.assertIn('Geyser: publisher temporarily unavailable', result.stderr)
                self.assertEqual(f.calls.read_text().splitlines(), [f.catalog_url()])
                self.assertEqual(f.installed(), installed)
                self.assertEqual(f.owner.read_bytes(), receipt)

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_previous_image_atomic_replacement_requires_fresh_verification(self):
        for platform in ('fabric', 'neoforge'):
            with self.subTest(platform=platform), tempfile.TemporaryDirectory() as temp:
                f = self.fixture(temp, platform)
                digests = f.prepare(revision='previous image replacement')
                f.staging.mkdir(mode=0o700)
                previous_image_receipt = f.staging / 'mod-ownership.json'
                hashes = {}
                for project, (name, _) in f.projects.items():
                    (f.mods / name).write_bytes((f.inputs / f'{project}.jar').read_bytes())
                    hashes[name] = digests[project]['sha256']
                previous_image_receipt.write_text(json.dumps(dict(schema=1, platform=platform, artifacts=hashes)))
                previous_image_receipt.chmod(0o600)
                os.replace(previous_image_receipt, f.owner)
                f.staging.rmdir()
                self.assertNotIn(self.compatibility_attribute, os.listxattr(f.owner))
                receipt, installed = f.owner.read_bytes(), f.installed()
                result = f.launch(publisher='offline')
                self.assertNotEqual(result.returncode, 0)
                self.assertIn('legacy ownership does not prove', result.stderr)
                self.assertEqual(f.calls.read_text().splitlines(), [f.catalog_url()])
                self.assertEqual(f.owner.read_bytes(), receipt)
                self.assertEqual(f.installed(), installed)

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_interrupted_compatibility_publication_restores_previous_verified_set(self):
        for platform in ('fabric', 'neoforge'):
            with self.subTest(platform=platform), tempfile.TemporaryDirectory() as temp:
                root = pathlib.Path(temp)
                f = self.fixture(root / 'active', platform)
                candidate = StartupFixture(root / 'candidate', platform)
                candidate.prepare(revision='unpublished replacement')
                result = candidate.launch(publisher='available')
                self.assertEqual(result.returncode, 0, result.stderr)

                previous = f.staging / 'previous'
                f.staging.mkdir(mode=0o700)
                previous.mkdir(mode=0o700)
                original = {name: state[2] for name, state in f.installed().items()}
                for project, (name, _) in f.projects.items():
                    (previous / f'{project}.jar').write_bytes(original[name])
                    replacement = (candidate.mods / name).read_bytes()
                    self.assertNotEqual(replacement, original[name])
                    (f.mods / name).write_bytes(replacement)
                (f.staging / 'replacement-started').touch(mode=0o600)
                before = f.staging / 'ownership-before.json'
                pending = f.staging / 'mod-ownership.json'
                for source, target in ((f.owner, before), (candidate.owner, pending)):
                    target.write_bytes(source.read_bytes())
                    target.chmod(0o600)
                    for attribute in (self.compatibility_attribute, self.metadata_attribute):
                        os.setxattr(target, attribute, os.getxattr(source, attribute))
                # The receipt copy reached staging, then stopped before the
                # compatibility attribute could be copied and the file renamed.
                temporary = f.staging / '.ownership-publish.interrupted'
                temporary.write_bytes(pending.read_bytes())
                temporary.chmod(0o600)
                receipt, compatibility = f.owner.read_bytes(), os.getxattr(f.owner, self.compatibility_attribute)
                metadata = os.getxattr(f.owner, self.metadata_attribute)

                result = f.launch(publisher='offline')
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn('local verified artifact set reused', result.stdout)
                self.assertEqual(f.calls.read_text(), '')
                self.assertEqual({name: state[2] for name, state in f.installed().items()}, original)
                self.assertEqual(f.owner.read_bytes(), receipt)
                self.assertEqual(os.getxattr(f.owner, self.compatibility_attribute), compatibility)
                self.assertEqual(os.getxattr(f.owner, self.metadata_attribute), metadata)
                self.assertFalse(f.staging.exists())

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_unsafe_mods_and_evidence_block_start_before_publisher_requests(self):
        for problem in ('modified', 'unowned', 'duplicate', 'symlink', 'fifo', 'platform', 'writable', 'partial'):
            with self.subTest(problem=problem), tempfile.TemporaryDirectory() as temp:
                f = self.fixture(temp, 'fabric')
                path = f.mods / 'Geyser-Fabric.jar'
                if problem == 'modified':
                    path.write_bytes(b'changed')
                elif problem == 'unowned':
                    f.owner.unlink()
                elif problem == 'duplicate':
                    (f.mods / 'other.jar').write_bytes(path.read_bytes())
                elif problem == 'symlink':
                    path.unlink()
                    path.symlink_to(f.inputs / 'geyser.jar')
                elif problem == 'fifo':
                    os.mkfifo(f.mods / 'other.jar')
                elif problem == 'platform':
                    manifest = json.loads(f.owner.read_text())
                    manifest['platform'] = 'neoforge'
                    f.owner.write_text(json.dumps(manifest))
                elif problem == 'writable':
                    f.owner.chmod(0o660)
                elif problem == 'partial':
                    manifest = json.loads(f.owner.read_text())
                    del manifest['artifacts']['fabric-api.jar']
                    f.owner.write_text(json.dumps(manifest))
                installed = f.installed()
                result = f.launch()
                self.assertNotEqual(result.returncode, 0)
                self.assertIn('Managed mod ownership cannot be verified', result.stderr)
                self.assertEqual(f.calls.read_text(), '')
                self.assertEqual(f.installed(), installed)
                if problem == 'symlink':
                    self.assertTrue(path.is_symlink())
                if problem == 'fifo':
                    self.assertTrue((f.mods / 'other.jar').is_fifo())

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_first_install_rejects_malformed_publisher_metadata(self):
        with tempfile.TemporaryDirectory() as temp:
            f = StartupFixture(pathlib.Path(temp), 'fabric')
            result = f.launch()
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('Geyser: publisher metadata malformed', result.stderr)
            self.assertEqual(f.calls.read_text().splitlines(), [f.catalog_url()])
            self.assertFalse(f.mods.exists())
            self.assertFalse(f.owner.exists())
            self.assertFalse(f.staging.exists())

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_recovery_reuses_committed_set_and_disable_preserves_api_and_identity(self):
        with tempfile.TemporaryDirectory() as temp:
            f = self.fixture(temp, 'fabric')
            f.staging.mkdir(mode=0o700)
            pending = f.staging / 'mod-ownership.json'
            pending.write_bytes(f.owner.read_bytes())
            pending.chmod(0o600)
            installed = f.installed()
            result = f.launch()
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(f.installed(), installed)
            self.assertFalse(f.staging.exists())
            identity = f.data / 'config' / 'floodgate' / 'key.pem'
            identity.parent.mkdir(parents=True)
            identity.write_text('fixture identity')
            result = f.launch(enabled=False)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(f.calls.read_text(), '')
            self.assertEqual(f.installed(), {'fabric-api.jar': installed['fabric-api.jar']})
            self.assertEqual(identity.read_text(), 'fixture identity')
            self.assertEqual(json.loads(f.owner.read_text()), dict(
                schema=1, platform='fabric',
                artifacts={'fabric-api.jar': hashlib.sha256(installed['fabric-api.jar'][2]).hexdigest()}))
            self.assertNotIn(self.compatibility_attribute, os.listxattr(f.owner))

    @unittest.skipUnless(os.geteuid() == 0, 'startup ownership fixtures require root')
    def test_interrupted_replacement_recovers_a_previously_missing_owned_mod(self):
        with tempfile.TemporaryDirectory() as temp:
            f = self.fixture(temp, 'fabric')
            previous = f.staging / 'previous'
            previous.mkdir(parents=True, mode=0o700)
            f.staging.chmod(0o700)
            receipt = f.owner.read_bytes()
            (f.staging / 'ownership-before.json').write_bytes(receipt)
            (f.staging / 'ownership-before.json').chmod(0o600)
            (f.staging / 'replacement-started').touch(mode=0o600)
            original = {}
            for project, (name, _) in f.projects.items():
                if project == 'fabric-api':
                    (previous / 'fabric-api.absent').touch(mode=0o600)
                else:
                    original[name] = (f.mods / name).read_bytes()
                    (previous / f'{project}.jar').write_bytes(original[name])
            geyser = f.mods / f.projects['geyser'][0]
            f.prepare(revision='interrupted')
            replacement = (f.inputs / 'geyser.jar').read_bytes()
            self.assertNotEqual(replacement, original[geyser.name])
            geyser.write_bytes(replacement)
            result = f.launch()
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('Geyser: publisher metadata malformed', result.stderr)
            self.assertEqual(f.calls.read_text().splitlines(), [f.catalog_url()])
            self.assertFalse(f.staging.exists())
            self.assertFalse((f.mods / 'fabric-api.jar').exists())
            self.assertEqual(f.owner.read_bytes(), receipt)
            self.assertEqual({path.name: path.read_bytes() for path in f.mods.glob('*.jar')}, original)


class ManagedModRetirement(unittest.TestCase):
    def test_network_reads_receipt_and_verified_moves_without_changing_evidence(self):
        helper = ROOT/'mjust/libexec/managed-crossplay-mod-ownership'
        for platform,names in [
            ('fabric',['Geyser-Fabric.jar','floodgate-fabric.jar','fabric-api.jar']),
            ('neoforge',['Geyser-NeoForge.jar','floodgate-neoforge.jar']),
        ]:
            with self.subTest(platform=platform), tempfile.TemporaryDirectory() as temp:
                root = pathlib.Path(temp)
                config,mods = root/'jv-a1b2c3',root/'data/mods'
                config.mkdir(mode=0o700)
                os.chown(config,0,0)
                mods.mkdir(parents=True)
                evidence = config/'crossplay-mods.json'
                game,loader = '26.3','0.20.1' if platform=='fabric' else '26.3.0.101'
                raw = json.dumps({'schema':1,'platform':platform,
                                  'artifacts':{name:hashlib.sha256(name.encode()).hexdigest() for name in names}}).encode()
                evidence.write_bytes(raw)
                os.chown(evidence,0,0)
                evidence.chmod(0o600)
                attribute = 'user.justvoxel.crossplay-compatibility'
                compatibility = json.dumps({'instance':config.name,'game':game,'loader':loader,
                                             'receipt_sha256':hashlib.sha256(raw).hexdigest()},sort_keys=True).encode()
                os.setxattr(evidence,attribute,compatibility)
                for name in names:
                    (mods/name).write_bytes(name.encode())
                source,parked = mods/names[0],mods.parent/('.justvoxel-network-standalone-'+names[0]+'.bin')
                cmd = ['bash',str(helper),'network-read',platform,str(mods.parent),str(evidence),'',game,loader]
                expected = {'receipt':hashlib.sha256(raw).hexdigest(),
                            'compatibility':hashlib.sha256(compatibility).hexdigest(),
                            'artifacts':json.loads(raw)['artifacts']}
                self.assertEqual(json.loads(subprocess.check_output(cmd,timeout=10)),expected)
                evidence.chmod(0o640)
                self.assertNotEqual(subprocess.run(cmd,capture_output=True,timeout=10).returncode,0)
                evidence.chmod(0o600)
                source.rename(parked)
                self.assertEqual(json.loads(subprocess.check_output(cmd,timeout=10)),expected)
                source.write_bytes(b'unmanaged')
                self.assertNotEqual(subprocess.run(cmd,capture_output=True,timeout=10).returncode,0)
                source.unlink()
                duplicate = root/'alternate'
                os.link(parked,duplicate)
                self.assertNotEqual(subprocess.run(cmd,capture_output=True,timeout=10).returncode,0)
                duplicate.unlink()
                self.assertNotEqual(subprocess.run(cmd[:-1]+['1.2.3'],capture_output=True,timeout=10).returncode,0)
                self.assertEqual(evidence.read_bytes(),raw)
                self.assertEqual(os.getxattr(evidence,attribute),compatibility)
                self.assertEqual(parked.read_bytes(),names[0].encode())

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
