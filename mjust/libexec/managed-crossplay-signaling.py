#!/usr/bin/python3 -I
"""Offline-testable checks for managed gateways."""
import http.client
import json
import re
import signal


def transport(config):
    section = False
    values = []
    for raw in config.splitlines():
        line = raw.split('#', 1)[0].rstrip()
        if not line:
            continue
        if not line[0].isspace():
            section = line == 'bedrock:'
            depth = None
        elif section:
            indent = len(line) - len(line.lstrip())
            if depth is None:
                depth = indent
            if indent == depth and line.strip().startswith('transport:'):
                values.append(line.partition(':')[2].strip().strip("\"'").lower())
    if values not in (['nethernet'], ['raknet']):
        raise SystemExit('Missing, ambiguous or unknown Bedrock transport')
    return values[0]


def udp_bound(table, port):
    for row in table.splitlines():
        fields = row.split()
        if len(fields) >= 4 and fields[3] == '07' and fields[1] in (
                f'00000000:{port:04X}', f'00000000000000000000000000000000:{port:04X}'):
            return True
    return False


def unique(pairs):
    if len(dict(pairs)) != len(pairs):
        raise ValueError('Duplicate signaling field')
    return dict(pairs)


def validate_join(body):
    info = json.loads(body.decode('utf-8'), object_pairs_hook=unique)
    if not isinstance(info, dict) or info.get('onlineAuth') is not True:
        raise ValueError('Expected online authentication')
    version = info.get('version', info.get('minecraftVersion'))
    protocol = info.get('protocol', info.get('protocolVersion'))
    if (not isinstance(version, str) or not re.fullmatch(r'\d+(?:\.\d+){1,3}', version)
            or type(protocol) != int or protocol <= 0):
        raise ValueError('Invalid Bedrock version or protocol')
    return f'Bedrock {version}, protocol {protocol}, onlineAuth true'


def join(address, port):
    def timeout(*_):
        raise TimeoutError
    connection = http.client.HTTPConnection(address, port, timeout=3)
    previous = signal.signal(signal.SIGALRM, timeout)
    signal.alarm(4)
    try:
        connection.request('GET', '/v1/join')
        response = connection.getresponse()
        body = response.read(65537)
        if response.status != 200 or len(body) > 65536:
            raise ValueError('Invalid signaling response')
        return validate_join(body)
    except (http.client.HTTPException, RecursionError) as error:
        raise ValueError('Invalid signaling response') from error
    finally:
        signal.alarm(0)
        signal.signal(signal.SIGALRM, previous)
        connection.close()
