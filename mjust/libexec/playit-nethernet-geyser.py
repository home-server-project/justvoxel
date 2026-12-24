#!/usr/bin/python3
"""Sync per-port Playit.gg NetherNet NXS credentials and advertise addresses into Geyser."""
import ipaddress
import json
import os
from pathlib import Path
import re
import socket
import stat
import subprocess
import sys
import tempfile

TOKEN_DIR = '/etc/justvoxel/playit-nethernet'
PLAYIT_ENDPOINT = 'https://nethernet.playit.gg'
PLAYIT_STATUS_HELPER = '/usr/libexec/justvoxel/remote-access-status'
EXCLUDED_IFACE_PREFIXES = ('lo', 'podman', 'cni-', 'docker', 'br-', 'veth', 'virbr')
TOKEN_FILENAME = 'playit-nxs.token'
MAX_CONFIG_BYTES = 1024 * 1024
MAX_TOKEN_BYTES = 4096


def valid_token(value):
    return (
        isinstance(value, str)
        and 8 <= len(value) <= MAX_TOKEN_BYTES
        and all(0x21 <= ord(c) <= 0x7e and c not in ("'", '"') for c in value)
    )


def _valid_port(port):
    return type(port) is int and 1024 <= port <= 65535


def read_port_token(port, token_dir=TOKEN_DIR):
    if not _valid_port(port):
        return None
    directory = Path(token_dir)
    target = directory / f'{port}.token'
    try:
        dir_fd = os.open(str(directory), os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    except OSError:
        return None
    try:
        try:
            fd = os.open(target.name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=dir_fd)
        except OSError:
            return None
        with os.fdopen(fd, 'rb') as stream:
            info = os.fstat(stream.fileno())
            if (
                not stat.S_ISREG(info.st_mode)
                or info.st_nlink != 1
                or info.st_uid != 0
                or stat.S_IMODE(info.st_mode) != 0o600
                or info.st_size <= 0
                or info.st_size > MAX_TOKEN_BYTES
            ):
                return None
            raw = stream.read(MAX_TOKEN_BYTES + 1)
            if len(raw) > MAX_TOKEN_BYTES:
                return None
    finally:
        os.close(dir_fd)
    try:
        token = raw.decode('ascii').strip()
    except UnicodeDecodeError:
        return None
    return token if valid_token(token) else None


def _is_usable_ipv4(value):
    try:
        addr = ipaddress.ip_address(value)
    except (ValueError, TypeError):
        return False
    return (
        addr.version == 4
        and not addr.is_unspecified
        and not addr.is_loopback
        and not addr.is_link_local
        and not addr.is_multicast
        and not addr.is_reserved
    )


def _split_host_port(value):
    if not isinstance(value, str):
        return None, None
    text = value.strip()
    if not text or any(c.isspace() for c in text):
        return None, None
    if text.startswith('['):
        match = re.fullmatch(r'\[([^\]]+)\]:([0-9]{1,5})', text)
        if not match:
            return None, None
        host, port_text = match.group(1), match.group(2)
    else:
        if text.count(':') != 1:
            return None, None
        host, port_text = text.rsplit(':', 1)
    if not host or not port_text.isdigit():
        return None, None
    port = int(port_text)
    if not (1 <= port <= 65535):
        return None, None
    return host, port


def _dedupe(items):
    seen = set()
    result = []
    for item in items:
        if item not in seen:
            seen.add(item)
            result.append(item)
    return result


def host_ipv4_addresses():
    try:
        proc = subprocess.run(
            ['ip', '-j', '-4', 'address', 'show', 'scope', 'global'],
            capture_output=True,
            timeout=2,
            check=True,
            text=True,
        )
        interfaces = json.loads(proc.stdout)
    except (OSError, subprocess.SubprocessError, ValueError):
        return []
    if not isinstance(interfaces, list):
        return []
    addresses = []
    for iface in interfaces:
        if not isinstance(iface, dict):
            continue
        name = iface.get('ifname', '')
        if not isinstance(name, str) or name.startswith(EXCLUDED_IFACE_PREFIXES):
            continue
        for entry in iface.get('addr_info', []):
            if not isinstance(entry, dict):
                continue
            if entry.get('family') != 'inet' or entry.get('scope') != 'global':
                continue
            local = entry.get('local')
            if isinstance(local, str) and _is_usable_ipv4(local):
                addresses.append(local)
    return _dedupe(addresses)


def _resolve_ipv4(host):
    if _is_usable_ipv4(host):
        return host
    try:
        ipaddress.ip_address(host)
        return None
    except ValueError:
        pass
    previous = socket.getdefaulttimeout()
    socket.setdefaulttimeout(2.0)
    try:
        infos = socket.getaddrinfo(host, None, socket.AF_INET)
    except OSError:
        return None
    finally:
        socket.setdefaulttimeout(previous)
    for info in infos:
        candidate = info[4][0]
        if _is_usable_ipv4(candidate):
            return candidate
    return None


def playit_udp_endpoints(bedrock_port, host_ips):
    try:
        proc = subprocess.run(
            [PLAYIT_STATUS_HELPER, 'playit', '--ipc-only', '--json'],
            capture_output=True,
            timeout=2,
            check=True,
            text=True,
        )
        payload = json.loads(proc.stdout)
    except (OSError, subprocess.SubprocessError, ValueError):
        return []
    tunnels = payload.get('tunnels') if isinstance(payload, dict) else None
    if not isinstance(tunnels, list):
        return []
    allowed_hosts = {'127.0.0.1', '::1', *host_ips}
    endpoints = []
    for tunnel in tunnels:
        if not isinstance(tunnel, dict) or tunnel.get('is_disabled'):
            continue
        dest_host, dest_port = _split_host_port(tunnel.get('destination'))
        if dest_port != bedrock_port or dest_host not in allowed_hosts:
            continue
        pub_host, pub_port = _split_host_port(tunnel.get('display_address'))
        if not pub_host or pub_port is None:
            continue
        resolved = _resolve_ipv4(pub_host)
        if resolved:
            endpoints.append(f'{resolved}:{pub_port}')
    return _dedupe(endpoints)


def collect_advertise_addresses(bedrock_port):
    host_ips = host_ipv4_addresses()
    playit = playit_udp_endpoints(bedrock_port, host_ips)
    local = [f'{ip}:{bedrock_port}' for ip in host_ips]
    return _dedupe(playit + local)


def _line_indent(line):
    return len(line) - len(line.lstrip(' '))


def _is_content(line):
    stripped = line.strip()
    return bool(stripped) and not stripped.startswith('#')


def _find_block(lines, start, end, key, target_indent):
    """Return (key_index, block_end) for key at target_indent within lines[start:end]."""
    prefix = key + ':'
    for idx in range(start, end):
        line = lines[idx]
        if not _is_content(line):
            continue
        if _line_indent(line) != target_indent:
            continue
        stripped = line.strip()
        if stripped == prefix or stripped.startswith(prefix + ' ') or stripped.startswith(prefix + '\t'):
            b_end = idx + 1
            while b_end < end:
                nxt = lines[b_end]
                if _is_content(nxt) and _line_indent(nxt) <= target_indent:
                    break
                b_end += 1
            return idx, b_end
    return None, None


def _trim_block_end(lines, start, end):
    while end > start and not lines[end - 1].strip():
        end -= 1
    return end


def _child_indent(lines, key_idx, block_end, fallback):
    parent = _line_indent(lines[key_idx])
    for idx in range(key_idx + 1, block_end):
        if _is_content(lines[idx]) and _line_indent(lines[idx]) > parent:
            return _line_indent(lines[idx])
    return fallback


def _set_scalar_in_block(lines, key_idx, block_end, key, rendered_value, fallback_indent):
    child_ind = _child_indent(lines, key_idx, block_end, fallback_indent)
    ind_str = ' ' * child_ind
    prefix = key + ':'
    for idx in range(key_idx + 1, block_end):
        line = lines[idx]
        if not _is_content(line) or _line_indent(line) != child_ind:
            continue
        stripped = line.strip()
        if stripped == prefix or stripped.startswith(prefix + ' ') or stripped.startswith(prefix + '\t'):
            lines[idx] = f'{ind_str}{key}: {rendered_value}'
            return 0
    insert_at = _trim_block_end(lines, key_idx + 1, block_end)
    lines.insert(insert_at, f'{ind_str}{key}: {rendered_value}')
    return 1


def _set_list_in_block(lines, key_idx, block_end, key, values, fallback_indent):
    child_ind = _child_indent(lines, key_idx, block_end, fallback_indent)
    ind_str = ' ' * child_ind
    item_ind_str = ' ' * (child_ind + 2)
    replacement = (
        [f'{ind_str}{key}:'] + [f'{item_ind_str}- "{v}"' for v in values]
        if values
        else [f'{ind_str}{key}: []']
    )
    prefix = key + ':'
    for idx in range(key_idx + 1, block_end):
        line = lines[idx]
        if not _is_content(line) or _line_indent(line) != child_ind:
            continue
        stripped = line.strip()
        if stripped == prefix or stripped.startswith(prefix + ' ') or stripped.startswith(prefix + '\t'):
            val_end = idx + 1
            while val_end < block_end:
                nxt = lines[val_end]
                if not _is_content(nxt):
                    break
                nxt_ind = _line_indent(nxt)
                nxt_stripped = nxt.strip()
                if nxt_ind > child_ind:
                    val_end += 1
                elif nxt_ind == child_ind and (nxt_stripped == '-' or nxt_stripped.startswith('- ')):
                    val_end += 1
                else:
                    break
            old_len = val_end - idx
            lines[idx:val_end] = replacement
            return len(replacement) - old_len
    insert_at = _trim_block_end(lines, key_idx + 1, block_end)
    lines[insert_at:insert_at] = replacement
    return len(replacement)


def update_geyser_yaml(text, *, enabled, container_token_path, advertise_addresses):
    if not enabled and TOKEN_FILENAME not in text and PLAYIT_ENDPOINT not in text:
        return text
    lines = text.splitlines()
    bedrock_idx, bedrock_end = _find_block(lines, 0, len(lines), 'bedrock', 0)
    if bedrock_idx is None:
        return text
    bedrock_child_ind = _child_indent(lines, bedrock_idx, bedrock_end, 2)
    sig_idx, sig_end = _find_block(lines, bedrock_idx + 1, bedrock_end, 'signaling', bedrock_child_ind)

    if not enabled:
        if sig_idx is None:
            return text
        sig_child_ind = _child_indent(lines, sig_idx, sig_end, bedrock_child_ind + 2)
        sig_end += _set_scalar_in_block(lines, sig_idx, sig_end, 'mode', 'builtin', sig_child_ind)
        sig_end += _set_list_in_block(lines, sig_idx, sig_end, 'advertise-addresses', [], sig_child_ind)
        sig_end += _set_scalar_in_block(lines, sig_idx, sig_end, 'stun-discovery', 'true', sig_child_ind)
        nxs_idx, nxs_end = _find_block(lines, sig_idx + 1, sig_end, 'nxs', sig_child_ind)
        if nxs_idx is not None:
            _set_scalar_in_block(lines, nxs_idx, nxs_end, 'token', "''", sig_child_ind + 2)
        return '\n'.join(lines) + '\n'

    if sig_idx is None:
        insert_at = _trim_block_end(lines, bedrock_idx + 1, bedrock_end)
        sig_ind_str = ' ' * bedrock_child_ind
        lines.insert(insert_at, f'{sig_ind_str}signaling:')
        sig_idx = insert_at
        sig_end = insert_at + 1
    sig_child_ind = _child_indent(lines, sig_idx, sig_end, bedrock_child_ind + 2)
    sig_end += _set_scalar_in_block(lines, sig_idx, sig_end, 'mode', 'hybrid', sig_child_ind)
    sig_end += _set_list_in_block(lines, sig_idx, sig_end, 'advertise-addresses', list(advertise_addresses), sig_child_ind)
    stun_value = 'false' if advertise_addresses else 'true'
    sig_end += _set_scalar_in_block(lines, sig_idx, sig_end, 'stun-discovery', stun_value, sig_child_ind)
    nxs_idx, nxs_end = _find_block(lines, sig_idx + 1, sig_end, 'nxs', sig_child_ind)
    if nxs_idx is None:
        insert_at = _trim_block_end(lines, sig_idx + 1, sig_end)
        nxs_ind_str = ' ' * sig_child_ind
        lines.insert(insert_at, f'{nxs_ind_str}nxs:')
        nxs_idx = insert_at
        nxs_end = insert_at + 1
        sig_end += 1
    nxs_child_ind = _child_indent(lines, nxs_idx, nxs_end, sig_child_ind + 2)
    nxs_end += _set_scalar_in_block(lines, nxs_idx, nxs_end, 'token', f"'file:{container_token_path}'", nxs_child_ind)
    _set_scalar_in_block(lines, nxs_idx, nxs_end, 'endpoint', PLAYIT_ENDPOINT, nxs_child_ind)
    return '\n'.join(lines) + '\n'


def _write_atomic(directory, name, data, mode, uid, gid):
    target = Path(directory) / name
    if os.path.lexists(target) and (os.path.islink(target) or not stat.S_ISREG(os.lstat(target).st_mode)):
        raise ValueError(f'unsafe target file: {name}')
    fd, tmp_path = tempfile.mkstemp(prefix='.justvoxel-playit-', dir=directory)
    try:
        with os.fdopen(fd, 'wb') as stream:
            stream.write(data)
            stream.flush()
            os.fchmod(stream.fileno(), mode)
            if os.geteuid() == 0:
                os.fchown(stream.fileno(), uid, gid)
            os.fsync(stream.fileno())
        os.replace(tmp_path, target)
    finally:
        if os.path.exists(tmp_path):
            os.unlink(tmp_path)


def sync_geyser_playit_nethernet(
    geyser_dir,
    bedrock_port,
    uid,
    gid,
    container_token_path,
    *,
    token_dir=TOKEN_DIR,
):
    folder = Path(geyser_dir)
    if os.path.islink(folder):
        raise ValueError('unsafe geyser directory symlink')
    if not folder.is_dir():
        return False
    config_path = folder / 'config.yml'
    token_path = folder / TOKEN_FILENAME
    if os.path.islink(config_path):
        raise ValueError('unsafe geyser config symlink')
    if os.path.islink(token_path):
        raise ValueError('unsafe playit token symlink')

    token = read_port_token(int(bedrock_port), token_dir=token_dir)
    if token is None:
        if os.path.lexists(token_path):
            info = os.lstat(token_path)
            if not stat.S_ISREG(info.st_mode):
                raise ValueError('unsafe playit token target')
            os.unlink(token_path)
        if config_path.exists():
            info = os.lstat(config_path)
            if not stat.S_ISREG(info.st_mode) or info.st_size > MAX_CONFIG_BYTES:
                raise ValueError('unsafe geyser config')
            text = config_path.read_text(encoding='utf-8')
            updated = update_geyser_yaml(
                text,
                enabled=False,
                container_token_path=container_token_path,
                advertise_addresses=[],
            )
            if updated != text:
                _write_atomic(folder, 'config.yml', updated.encode('utf-8'), 0o644, int(uid), int(gid))
        return False

    _write_atomic(folder, TOKEN_FILENAME, token.encode('ascii'), 0o600, int(uid), int(gid))
    if not config_path.exists():
        return True
    info = os.lstat(config_path)
    if not stat.S_ISREG(info.st_mode) or info.st_size > MAX_CONFIG_BYTES:
        raise ValueError('unsafe geyser config')
    text = config_path.read_text(encoding='utf-8')
    advertise = collect_advertise_addresses(int(bedrock_port))
    updated = update_geyser_yaml(
        text,
        enabled=True,
        container_token_path=container_token_path,
        advertise_addresses=advertise,
    )
    if updated != text:
        _write_atomic(folder, 'config.yml', updated.encode('utf-8'), 0o644, int(uid), int(gid))
    return True


def main(argv=None):
    args = sys.argv[1:] if argv is None else list(argv)
    if len(args) != 5:
        print(
            'Usage: playit-nethernet-geyser.py <geyser_dir> <bedrock_port> <uid> <gid> <container_token_path>',
            file=sys.stderr,
        )
        return 2
    geyser_dir, bedrock_port, uid, gid, container_token_path = args
    sync_geyser_playit_nethernet(
        geyser_dir,
        int(bedrock_port),
        int(uid),
        int(gid),
        container_token_path,
    )
    return 0


if __name__ == '__main__':
    sys.exit(main())
