"""Validate release tags and provide versions for OS package metadata."""

import re
import sys

NUMBER = r"(?:0|[1-9][0-9]*)"
IDENTIFIER = rf"(?:{NUMBER}|[0-9]*[A-Za-z-][0-9A-Za-z-]*)"
SEMVER = re.compile(
    rf"v(?P<core>{NUMBER}\.{NUMBER}\.{NUMBER})"
    rf"(?:-(?P<pre>{IDENTIFIER}(?:\.{IDENTIFIER})*))?"
)


def parse(tag):
    match = SEMVER.fullmatch(tag)
    if not match:
        sys.exit(f"expected vMAJOR.MINOR.PATCH or a SemVer prerelease, got {tag!r}")
    return match["core"], match["pre"]


if __name__ == "__main__":
    core, prerelease = parse(sys.argv[2])
    if sys.argv[1] == "deb":
        print(f"{core}~{prerelease}-1" if prerelease else core)
    elif sys.argv[1] == "core":
        print(core)
    elif sys.argv[1] == "prerelease":
        print("true" if prerelease else "false")
    else:
        sys.exit("expected deb, core or prerelease")
