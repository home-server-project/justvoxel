import importlib.util
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
HELPER_PATH = ROOT / 'mjust/libexec/playit-nethernet-geyser.py'
SPEC = importlib.util.spec_from_file_location('playit_nethernet_geyser', HELPER_PATH)
HELPER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(HELPER)

MINIMAL_CONFIG = """bedrock:
  address: 0.0.0.0
  port: 19132
  clone-remote-port: false
  transport: nethernet
remote:
  address: auto
  auth-type: floodgate
"""

FULL_GEYSER_CONFIG = """# Geyser header comment
bedrock:
  address: 0.0.0.0
  port: 19132
  webrtc-port: 0
  transport: nethernet
  clone-remote-port: false

  # Signaling settings
  signaling:
    mode: builtin
    # Keep comment
    advertise-addresses: []
    stun-discovery: true
    builtin:
      https:
        certificate: ''
    nxs:
      token: ''
      endpoint: https://agent.warden.cloud

java:
  auth-type: floodgate

motd:
  primary-motd: Geyser

config-version: 12
"""


class PlayitNetherNetHelperTests(unittest.TestCase):
    def test_valid_token(self):
        self.assertTrue(HELPER.valid_token('pnx1.5327035.example_token-value'))
        for bad in ('', 'short', 'has space token', "has'quote", 'has"quote', 'bad\ntoken', 'a' * 4097):
            self.assertFalse(HELPER.valid_token(bad), bad)

    def test_minimal_config_enable_idempotent_and_disable(self):
        addrs = ['147.185.221.213:34433', '192.168.0.59:19132', '100.114.55.113:19132']
        enabled = HELPER.update_geyser_yaml(
            MINIMAL_CONFIG,
            enabled=True,
            container_token_path='/server/plugins/Geyser-Velocity/playit-nxs.token',
            advertise_addresses=addrs,
        )
        self.assertIn('  signaling:\n', enabled)
        self.assertIn('    mode: hybrid\n', enabled)
        self.assertIn('    stun-discovery: false\n', enabled)
        self.assertIn('      - "147.185.221.213:34433"\n', enabled)
        self.assertIn('      - "192.168.0.59:19132"\n', enabled)
        self.assertIn('      - "100.114.55.113:19132"\n', enabled)
        self.assertIn("      token: 'file:/server/plugins/Geyser-Velocity/playit-nxs.token'\n", enabled)
        self.assertIn('      endpoint: https://nethernet.playit.gg\n', enabled)
        self.assertIn('remote:\n  address: auto\n  auth-type: floodgate\n', enabled)

        second = HELPER.update_geyser_yaml(
            enabled,
            enabled=True,
            container_token_path='/server/plugins/Geyser-Velocity/playit-nxs.token',
            advertise_addresses=addrs,
        )
        self.assertEqual(enabled, second)

        disabled = HELPER.update_geyser_yaml(
            enabled,
            enabled=False,
            container_token_path='/server/plugins/Geyser-Velocity/playit-nxs.token',
            advertise_addresses=[],
        )
        self.assertIn('    mode: builtin\n', disabled)
        self.assertIn('    advertise-addresses: []\n', disabled)
        self.assertIn('    stun-discovery: true\n', disabled)
        self.assertIn("      token: ''\n", disabled)
        self.assertIn('remote:\n  address: auto\n  auth-type: floodgate\n', disabled)

    def test_full_geyser_config_preserves_comments_and_sections(self):
        enabled = HELPER.update_geyser_yaml(
            FULL_GEYSER_CONFIG,
            enabled=True,
            container_token_path='/server/plugins/Geyser-Velocity/playit-nxs.token',
            advertise_addresses=['147.185.221.213:34433', '192.168.0.59:19132'],
        )
        for keep in (
            '# Geyser header comment',
            '# Signaling settings',
            '# Keep comment',
            '    builtin:\n      https:\n        certificate: \'\'',
            'java:\n  auth-type: floodgate',
            'motd:\n  primary-motd: Geyser',
            'config-version: 12',
        ):
            self.assertIn(keep, enabled)
        self.assertIn('    mode: hybrid\n', enabled)
        self.assertIn('    stun-discovery: false\n', enabled)
        self.assertIn('      - "147.185.221.213:34433"\n', enabled)
        self.assertIn('      - "192.168.0.59:19132"\n', enabled)
        self.assertIn("      token: 'file:/server/plugins/Geyser-Velocity/playit-nxs.token'\n", enabled)
        self.assertIn('      endpoint: https://nethernet.playit.gg\n', enabled)
        self.assertNotIn('advertise-addresses: []', enabled)

        # Updating a multi-line advertise-addresses list with a different list replaces cleanly.
        updated = HELPER.update_geyser_yaml(
            enabled,
            enabled=True,
            container_token_path='/server/plugins/Geyser-Velocity/playit-nxs.token',
            advertise_addresses=['100.114.55.113:19132'],
        )
        self.assertNotIn('147.185.221.213:34433', updated)
        self.assertIn('      - "100.114.55.113:19132"\n', updated)

        # When advertise_addresses is empty, stun-discovery remains true.
        no_addrs = HELPER.update_geyser_yaml(
            updated,
            enabled=True,
            container_token_path='/server/plugins/Geyser-Velocity/playit-nxs.token',
            advertise_addresses=[],
        )
        self.assertIn('    advertise-addresses: []\n', no_addrs)
        self.assertIn('    stun-discovery: true\n', no_addrs)

        # Disabling resets back to builtin and clears token.
        disabled = HELPER.update_geyser_yaml(
            updated,
            enabled=False,
            container_token_path='/server/plugins/Geyser-Velocity/playit-nxs.token',
            advertise_addresses=[],
        )
        self.assertIn('    mode: builtin\n', disabled)
        self.assertIn('    advertise-addresses: []\n', disabled)
        self.assertIn('    stun-discovery: true\n', disabled)
        self.assertIn("      token: ''\n", disabled)
        self.assertIn('    builtin:\n      https:\n        certificate: \'\'', disabled)
        self.assertIn('config-version: 12', disabled)

        # Unrelated builtin config without Playit references is left untouched.
        self.assertEqual(
            HELPER.update_geyser_yaml(
                FULL_GEYSER_CONFIG,
                enabled=False,
                container_token_path='/server/plugins/Geyser-Velocity/playit-nxs.token',
                advertise_addresses=[],
            ),
            FULL_GEYSER_CONFIG,
        )

    def test_host_ipv4_addresses_filters_virtual_interfaces(self):
        fake_ip_output = json.dumps([
            {'ifname': 'lo', 'addr_info': [{'family': 'inet', 'scope': 'global', 'local': '127.0.0.1'}]},
            {'ifname': 'enp1s0', 'addr_info': [{'family': 'inet', 'scope': 'global', 'local': '192.168.0.59'}]},
            {'ifname': 'tailscale0', 'addr_info': [{'family': 'inet', 'scope': 'global', 'local': '100.114.55.113'}]},
            {'ifname': 'wt0', 'addr_info': [{'family': 'inet', 'scope': 'global', 'local': '100.80.1.5'}]},
            {'ifname': 'nordlynx', 'addr_info': [{'family': 'inet', 'scope': 'global', 'local': '100.96.0.10'}]},
            {'ifname': 'podman0', 'addr_info': [{'family': 'inet', 'scope': 'global', 'local': '10.88.0.1'}]},
            {'ifname': 'docker0', 'addr_info': [{'family': 'inet', 'scope': 'global', 'local': '172.17.0.1'}]},
            {'ifname': 'br-1234', 'addr_info': [{'family': 'inet', 'scope': 'global', 'local': '10.89.0.1'}]},
            {'ifname': 'vethabc', 'addr_info': [{'family': 'inet', 'scope': 'global', 'local': '10.89.0.2'}]},
            {'ifname': 'cni-podman0', 'addr_info': [{'family': 'inet', 'scope': 'global', 'local': '10.90.0.1'}]},
            {'ifname': 'virbr0', 'addr_info': [{'family': 'inet', 'scope': 'global', 'local': '192.168.122.1'}]},
        ])
        completed = subprocess.CompletedProcess([], 0, stdout=fake_ip_output)
        with patch.object(HELPER.subprocess, 'run', return_value=completed):
            self.assertEqual(
                HELPER.host_ipv4_addresses(),
                ['192.168.0.59', '100.114.55.113', '100.80.1.5', '100.96.0.10'],
            )

    def test_playit_udp_endpoints_resolution_and_filtering(self):
        ipc_payload = json.dumps({
            'tunnels': [
                {'display_address': 'psychic-evidently.tun.ply.gg:34433', 'destination': '127.0.0.1:19132', 'is_disabled': False},
                {'display_address': '147.185.221.213:34434', 'destination': '192.168.0.59:19132', 'is_disabled': False},
                {'display_address': 'disabled.tun.ply.gg:34435', 'destination': '127.0.0.1:19132', 'is_disabled': True},
                {'display_address': 'other-port.tun.ply.gg:34436', 'destination': '127.0.0.1:19139', 'is_disabled': False},
                {'display_address': 'offline.tun.ply.gg:34437', 'destination': '127.0.0.1:19132', 'is_disabled': False},
                {'display_address': 'bare.tun.ply.gg', 'destination': '127.0.0.1:19132', 'is_disabled': False},
            ]
        })

        def fake_getaddrinfo(host, port, family):
            if host == 'psychic-evidently.tun.ply.gg':
                return [(socket.AF_INET, socket.SOCK_DGRAM, 17, '', ('147.185.221.213', 0))]
            raise OSError('temporary DNS failure')

        completed = subprocess.CompletedProcess([], 0, stdout=ipc_payload)
        with patch.object(HELPER.subprocess, 'run', return_value=completed), \
             patch.object(HELPER.socket, 'getaddrinfo', side_effect=fake_getaddrinfo):
            endpoints = HELPER.playit_udp_endpoints(19132, ['192.168.0.59'])
        self.assertEqual(endpoints, ['147.185.221.213:34433', '147.185.221.213:34434'])

    def test_sync_rejects_symlinks_and_handles_missing_token(self):
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            geyser = base / 'Geyser-Velocity'
            geyser.mkdir()
            (geyser / 'config.yml').write_text(MINIMAL_CONFIG)
            token_dir = base / 'tokens'
            token_dir.mkdir()

            # Symlink config is rejected.
            sym_dir = base / 'sym'
            sym_dir.mkdir()
            (sym_dir / 'config.yml').symlink_to(geyser / 'config.yml')
            with self.assertRaises(ValueError):
                HELPER.sync_geyser_playit_nethernet(sym_dir, 19132, 1000, 1000, '/x', token_dir=token_dir)

            # Symlink token target is rejected.
            sym_tok = base / 'symtok'
            sym_tok.mkdir()
            (sym_tok / 'config.yml').write_text(MINIMAL_CONFIG)
            (sym_tok / 'playit-nxs.token').symlink_to(geyser / 'config.yml')
            with self.assertRaises(ValueError):
                HELPER.sync_geyser_playit_nethernet(sym_tok, 19132, 1000, 1000, '/x', token_dir=token_dir)

            # Missing token removes stale playit-nxs.token and resets config.
            stale = HELPER.update_geyser_yaml(
                MINIMAL_CONFIG,
                enabled=True,
                container_token_path='/server/plugins/Geyser-Velocity/playit-nxs.token',
                advertise_addresses=['147.185.221.213:34433'],
            )
            (geyser / 'config.yml').write_text(stale)
            (geyser / 'playit-nxs.token').write_text('pnx1.old.token')
            changed = HELPER.sync_geyser_playit_nethernet(
                geyser,
                19132,
                1000,
                1000,
                '/server/plugins/Geyser-Velocity/playit-nxs.token',
                token_dir=token_dir,
            )
            self.assertFalse(changed)
            self.assertFalse((geyser / 'playit-nxs.token').exists())
            self.assertIn('mode: builtin', (geyser / 'config.yml').read_text())


if __name__ == '__main__':
    unittest.main()
