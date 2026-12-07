"""Generate one PNG-backed 256px icon for the Windows resource compiler."""

import pathlib
import struct
import sys

png = pathlib.Path(sys.argv[1]).read_bytes()
if png[:8] != b"\x89PNG\r\n\x1a\n" or struct.unpack_from(">II", png, 16) != (256, 256):
    sys.exit("expected a 256x256 PNG")
header = struct.pack("<HHHBBBBHHII", 0, 1, 1, 0, 0, 0, 0, 1, 32, len(png), 22)
pathlib.Path(sys.argv[2]).write_bytes(header + png)
