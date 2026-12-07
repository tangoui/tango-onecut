"""Check the architecture of every native component staged for distribution."""

import os
import pathlib
import struct
import subprocess
import sys


def verify(path, platform, arch):
    with path.open("rb") as binary:
        header = binary.read(64)
        if platform == "windows":
            binary.seek(struct.unpack_from("<I", header, 60)[0])
            machine = binary.read(6)
            expected = {"386": 0x014C, "amd64": 0x8664, "arm64": 0xAA64}[arch]
            valid = header[:2] == b"MZ" and machine == struct.pack("<4sH", b"PE\0\0", expected)
        elif platform == "linux":
            expected = {"amd64": 62, "arm64": 183}[arch]
            valid = header[:6] == b"\x7fELF\x02\x01" and struct.unpack_from("<H", header, 18)[0] == expected
        else:
            expected = {"amd64": 0x1000007, "arm64": 0x100000C}[arch]
            valid = header[:8] == struct.pack("<II", 0xFEEDFACF, expected)
    if not valid:
        sys.exit(f"{path} is not a {platform}-{arch} binary")
    print(f"{platform}-{arch}: {path.name}", flush=True)


root = pathlib.Path(sys.argv[2])
if sys.argv[1] == "nsis":
    # NSIS ships an x86 bootstrap. The payload architecture is checked separately.
    verify(root, "windows", "386")
    sys.exit(0)

platform, arch = sys.argv[1].split("-")
libraries = {"avcodec": 62, "avformat": 62, "avutil": 60, "swscale": 9, "swresample": 6}
if platform == "darwin":
    exe = root / "MacOS/onecut"
    helper = root / "Helpers/whisper-cli"
    deps = [root / f"Frameworks/lib{name}.{abi}.dylib" for name, abi in libraries.items()]
elif platform == "windows":
    exe = root / "onecut.exe"
    helper = root / "Helpers/whisper-cli.exe"
    deps = [root / f"{name}-{abi}.dll" for name, abi in libraries.items()]
    deps.append(root / "Resources/Models/onnxruntime.dll")
elif platform == "linux":
    exe = root / "onecut"
    helper = root / "Helpers/whisper-cli"
    deps = [root / f"lib/lib{name}.so.{abi}" for name, abi in libraries.items()]
    deps.append(root / "Resources/Models/libonnxruntime.so")
else:
    sys.exit(f"unsupported platform {platform}")

for path in [exe, helper, *deps]:
    verify(path, platform, arch)

if platform == "darwin":
    for path in [exe, helper, *deps]:
        links = subprocess.check_output(["otool", "-L", path], text=True).splitlines()[1:]
        for link in links:
            if not link.lstrip().startswith(("@rpath/", "@loader_path/", "/System/Library/", "/usr/lib/")):
                sys.exit(f"{path.name} links to an unpackaged dependency: {link.strip()}")
elif platform == "linux":
    for path in [exe, helper, *deps]:
        env = {**os.environ, "LD_LIBRARY_PATH": str(root / "lib")}
        links = subprocess.check_output(["ldd", path], text=True, env=env)
        if "not found" in links:
            sys.exit(f"{path.name} has unresolved dependencies:\n{links}")
elif platform == "windows":
    sections = subprocess.check_output(["llvm-objdump", "-h", exe], text=True)
    if not any(".rsrc" in line.split() for line in sections.splitlines()):
        sys.exit(f"{exe.name} has no Windows icon resources")
    bundled = {path.name.lower() for path in deps}
    # LLVM-MinGW's C++ runtime is linked into Whisper. ONNX Runtime uses the
    # Microsoft redistributable, documented with the Windows download.
    for path in [exe, helper, *deps]:
        imports = subprocess.check_output(["llvm-objdump", "-p", path], text=True)
        for line in imports.splitlines():
            if "DLL Name:" not in line:
                continue
            dll = line.split("DLL Name:")[1].strip().lower()
            if dll.startswith(("libc++", "libunwind", "libgcc", "libwinpthread", "libstdc++")) and dll not in bundled:
                sys.exit(f"{path.name} requires an unpackaged compiler runtime: {dll}")
