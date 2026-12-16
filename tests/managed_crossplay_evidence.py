"""Offline regression controls only. No publisher lookup or installation."""
import hashlib
import io
import sys
import tempfile
import zipfile
from pathlib import Path

LIB = Path(__file__).resolve().parents[1] / 'mjust/libexec'
# Digests of the previously collected publisher samples. Never used by the resolver.
SAMPLES = [
    ('fabric', '26.2', '0.20.1', '2.11.3-b1254', '8a0df2ee84b703fdd93a154607627390c47ba83223be49b9fb9329959ec7282f'),
    ('fabric', '26.3', '0.20.1', '2.12.2-b1338', '3181ba5dc6187d7c9fef9c9cbbeeb6f7313a3861d05924c9ad3f9f5b2021d8ff'),
    ('neoforge', '26.2', '26.2.0.95', '2.11.3-b1254', 'f91bc469ff1db3ae3c1a5c01ef62728cdc7213f5eef4eea665fad1f131e48226'),
    ('neoforge', '26.3', '26.3.0.119', '2.12.2-b1338', '957c31ac890f232067208534a06037a544ae5fc810eb799fbc413580c3feb887'),
]


def inspect(directory):
    runtime = {'__name__': 'offline_evidence'}
    source = LIB/'minecraft-network-runtime'
    payload = source.read_text().split("<<'PYTHON'\n", 1)[1].rsplit('\nPYTHON', 1)[0]
    exec(compile(payload, str(source), 'exec'), runtime)
    source = LIB/'managed-crossplay-mods'
    definitions = source.read_text().split("<<'PY'\n", 1)[1].split('try:\n    prepare()', 1)[0]
    for platform, game, loader, build, digest in SAMPLES:
        path = directory/f'geyser-{platform}-{build}.jar'
        data = runtime['read'](str(path), runtime['MAX_JAR'])
        if hashlib.sha256(data).hexdigest() != digest:
            raise ValueError(f'Offline sample checksum mismatch for {path.name}')
        with tempfile.TemporaryDirectory() as staging:
            sys.argv = [str(source), platform, game, loader, staging]
            resolver = {}
            exec(compile(definitions, str(source), 'exec'), resolver)
            resolver['verify_mod'](io.BytesIO(data), 'geyser')
            protocols = resolver['bedrock_protocols'](data)
            if game == '26.2' and protocols != [1001, 2168, 2169, 2193] or game == '26.3' and 2259 not in protocols:
                raise ValueError(f'Unexpected registration evidence for {path.name}: {protocols}')
            root = Path(staging).resolve()
            mods = root/'mods'
            mods.mkdir()
            reviewed = {}
            for name, identity in runtime['STANDALONE_MODS'][platform].items():
                if identity == 'floodgate':
                    # Suspension requires both parents. Only Geyser is a real sample.
                    with zipfile.ZipFile(mods/name, 'w') as jar:
                        if platform == 'fabric':
                            jar.writestr('fabric.mod.json', '{"id":"floodgate","version":"1.0.0"}')
                        else:
                            jar.writestr('META-INF/neoforge.mods.toml', '[[mods]]\nmodId="floodgate"\nversion="1.0.0"\n')
                    reviewed[name] = hashlib.sha256((mods/name).read_bytes()).hexdigest()
                else:
                    (mods/name).write_bytes(data)
                    reviewed[name] = digest
            runtime['inspect_suspension'](None, {'runtime': {'software': platform}}, str(root),
                                          enrolling=True, reviewed_artifacts=reviewed)
            print(f'OFFLINE {path.name} SHA256={digest} protocols={protocols} suspension verified with fixture Floodgate')


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit('Supply one directory of previously verified samples')
    inspect(Path(sys.argv[1]).resolve())
