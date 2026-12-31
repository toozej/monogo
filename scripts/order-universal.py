"""Put Mach-O slices in CPU order before GoReleaser archives the executable."""

import os
import struct
import sys
from pathlib import Path

HEADER = struct.Struct(">II")
ARCH = struct.Struct(">IIIII")


def normalize(path: Path) -> None:
    stat = path.stat()
    data = path.read_bytes()
    magic, count = HEADER.unpack_from(data)
    if magic != 0xCAFEBABE or not count:
        raise ValueError(f"Expected a universal Mach-O executable at {path}")

    start = HEADER.size + count * ARCH.size
    if start > len(data):
        raise ValueError(f"Truncated Mach-O header in {path}")

    slices = sorted(ARCH.iter_unpack(data[HEADER.size : start]))
    output = bytearray(data[:start])
    for index, (cpu, subtype, source, size, align) in enumerate(slices):
        if source < start or source + size > len(data) or align > 31:
            raise ValueError(f"Invalid Mach-O slice in {path}")
        # Each slice must start on a multiple of 2**align bytes.
        output.extend(bytes(-len(output) % (1 << align)))
        entry = HEADER.size + index * ARCH.size
        ARCH.pack_into(output, entry, cpu, subtype, len(output), size, align)
        output.extend(data[source : source + size])

    path.write_bytes(output)
    os.utime(path, ns=(stat.st_atime_ns, stat.st_mtime_ns))


if __name__ == "__main__":
    normalize(Path(sys.argv[1]))
