"""Minimal GameProtocol class structure for offline cross-play fixtures."""
import struct


PROTOCOL_CLASS = 'org/geysermc/geyser/network/bedrock/GameProtocol.class'


def protocol_class(*protocols, platform='fabric'):
    entries = []

    def constant(tag, *references):
        entries.append(struct.pack('>B' + 'H' * len(references), tag, *references))
        return len(entries)

    def utf(value):
        constant(1, len(value))
        entries[-1] += value.encode('ascii')
        return len(entries)

    def member(tag, owner, name, descriptor):
        return constant(tag, constant(7, utf(owner)), constant(12, utf(name), utf(descriptor)))

    owner = PROTOCOL_CLASS.removesuffix('.class')
    this_class = constant(7, utf(owner))
    superclass = constant(7, utf('java/lang/Object'))
    string = constant(7, utf('java/lang/String'))
    prefix = 'org/geysermc/geyser/shaded/' if platform == 'fabric' else ''
    package = prefix + 'org/cloudburstmc/protocol/bedrock/codec'
    codec_type = f'L{package}/BedrockCodec;'
    register = member(10, owner, 'register', f'({codec_type}[Ljava/lang/String;)V')
    bytecode = b''
    for protocol in protocols:
        suffix = '_hotfix4' if protocol == 2168 else ''
        codec = member(9, f'{package}/v{protocol}/Bedrock_v{protocol}{suffix}', 'CODEC', codec_type)
        count = {1001:5, 2168:5, 2193:3, 2225:7}.get(protocol, 1)
        bytecode += struct.pack('>BH', 0xb2, codec)
        bytecode += bytes([3 + count]) if count <= 5 else bytes([0x10, count])
        bytecode += struct.pack('>BH', 0xbd, string)
        for index in range(count):
            label = constant(8, utf(f'fixture-{protocol}-{index}'))
            bytecode += bytes([0x59])
            bytecode += bytes([3 + index]) if index <= 5 else bytes([0x10, index])
            bytecode += bytes([0x12, label, 0x53])
        bytecode += struct.pack('>BH', 0xb8, register)
    bytecode += b'\xb1'
    method, descriptor, code = utf('<clinit>'), utf('()V'), utf('Code')
    body = struct.pack('>HHI', 5, 0, len(bytecode)) + bytecode + bytes(4)
    return (struct.pack('>IHHH', 0xcafebabe, 0, 69, len(entries) + 1) + b''.join(entries)
            + struct.pack('>11HI', 0x21, this_class, superclass, 0, 0, 1, 8, method, descriptor, 1, code, len(body)) + body + bytes(2))
