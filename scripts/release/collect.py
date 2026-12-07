"""Verify the six CI artifacts and assemble the exact Release attachment set."""

import hashlib
import json
import pathlib
import shutil
import sys
import tarfile

from version import parse

TARGETS = {
    "darwin-amd64": "dmg",
    "darwin-arm64": "dmg",
    "linux-amd64": "deb",
    "linux-arm64": "deb",
    "windows-amd64": "exe",
    "windows-arm64": "exe",
}
SOURCES = ["ffmpeg-8.1.4.tar.xz", "whisper.cpp-1.8.3.tar.gz"]


def digest(path):
    with path.open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def collect(tag, artifacts, out):
    out.mkdir()
    configs = []
    for target, extension in TARGETS.items():
        folder = artifacts / f"onecut-{target}"
        package = f"OneCut-{tag}-{target}.{extension}"
        config = f"{target}-build-config.tar.gz"
        expected = sorted([package, config, *SOURCES])
        lines = (folder / "SHA256SUMS").read_text().splitlines()
        actual = sorted(f"{digest(folder / name)}  {name}" for name in expected)
        if sorted(lines) != actual:
            sys.exit(f"artifact digest mismatch in {folder.name}")
        shutil.copyfile(folder / package, out / package)
        configs.append(folder / config)
        for name in SOURCES:
            if target == next(iter(TARGETS)):
                shutil.copyfile(folder / name, out / name)
            elif digest(folder / name) != digest(out / name):
                sys.exit(f"source archive mismatch for {name} in {folder.name}")

    scripts = pathlib.Path(__file__).resolve().parent
    with tarfile.open(out / f"OneCut-{tag}-FFmpeg-build.tar.gz", "w:gz") as kit:
        for path in [scripts / "build-ffmpeg.sh", scripts / "dependencies.tsv", *configs]:
            kit.add(path, arcname=path.name)
    sums = "".join(f"{digest(path)}  {path.name}\n" for path in sorted(out.iterdir()))
    (out / "SHA256SUMS").write_text(sums)


def verify_remote(out, stream):
    local = {file.name: "sha256:" + digest(file) for file in out.iterdir()}
    assets = [asset for page in json.load(stream) for asset in page]
    remote = {asset["name"]: asset["digest"] for asset in assets if asset["state"] == "uploaded"}
    if local != remote or len(assets) != len(local):
        sys.exit("GitHub Release asset names, upload states or SHA-256 digests do not match the build")


if __name__ == "__main__":
    if sys.argv[1] == "collect":
        _, _, tag, artifacts, out = sys.argv
        parse(tag)
        collect(tag, pathlib.Path(artifacts), pathlib.Path(out))
    elif sys.argv[1] == "verify-remote":
        verify_remote(pathlib.Path(sys.argv[2]), sys.stdin)
    else:
        sys.exit("expected collect or verify-remote")
