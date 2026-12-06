"""Audit the packaged Mach-O dependency graph and deployment targets."""

import hashlib
import json
import plistlib
import re
import subprocess
import sys
from pathlib import Path


def run(*args):
    return subprocess.check_output(args, text=True)


def audit(app):
    contents = app.resolve() / "Contents"
    plist = plistlib.loads((contents / "Info.plist").read_bytes())
    assert plist["LSMinimumSystemVersion"] == "26.0"
    main = contents / "MacOS" / plist["CFBundleExecutable"]
    helper = contents / "Helpers/whisper-cli"
    libs = set((contents / "Frameworks").glob("*.dylib"))
    assert {x.name for x in libs} == {
        "libavcodec.62.dylib", "libavformat.62.dylib", "libavutil.60.dylib",
        "libswscale.9.dylib", "libswresample.6.dylib",
    }
    manifest = []
    for item in sorted(libs | {main, helper}):
        assert item.is_file() and not item.is_symlink()
        assert run("lipo", "-archs", item).strip() == "arm64", item
        build = run("vtool", "-show-build", item)
        assert re.findall(r"\bminos\s+(\S+)", build) == [plist["LSMinimumSystemVersion"]], item
        commands = run("otool", "-l", item)
        rpaths = re.findall(r"cmd LC_RPATH\s+cmdsize \d+\s+path (.*?) \(offset", commands)
        expected_paths = {main: ["@executable_path/../Frameworks"], helper: []}
        assert rpaths == expected_paths.get(item, ["@loader_path"]), (item, rpaths)
        dylibs = [line.strip().split(" (compatibility", 1)[0]
                  for line in run("otool", "-L", item).splitlines()[1:] if line.strip()]
        for dep in dylibs:
            if dep.startswith("@rpath/"):
                assert (contents / "Frameworks" / dep[7:]) in libs and item != helper, (item, dep)
            else:
                assert dep.startswith(("/usr/lib/", "/System/Library/Frameworks/")), (item, dep)
        manifest.append({
            "path": str(item.relative_to(contents)), "arch": "arm64", "minos": "26.0",
            "rpaths": rpaths, "loads": dylibs, "sha256": hashlib.sha256(item.read_bytes()).hexdigest(),
        })
    assert all(f"@rpath/{lib.name}" in manifest[-1]["loads"] for lib in libs), "missing media libraries"
    weights = contents / "Resources/Models/ggml-tiny.bin"
    assert weights.stat().st_size == 77691713
    assert hashlib.sha256(weights.read_bytes()).hexdigest() == "be07e048e1e599ad46341c8d2a135645097a538221678b7acdd1b1919c6e1b21"
    assert hashlib.sha256(helper.read_bytes()).hexdigest() == "6c5af632f96f09bd28438cd1ee276c032737b12d5e6f0df5e521a4bbe0977343"
    subprocess.run(["codesign", "--verify", "--deep", "--strict", app], check=True)
    return manifest


if __name__ == "__main__":
    print(json.dumps(audit(Path(sys.argv[1])), indent=2))
