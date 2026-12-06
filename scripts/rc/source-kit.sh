#!/bin/sh
set -eu
repo=$(CDPATH='' cd "$(dirname "$0")/../.." && pwd)
ffarchive=${1:?FFmpeg source archive}
ffbuild=${2:?FFmpeg build directory}
whisper=${3:?phase4 Whisper evidence directory}
out=${4:?absolute source-kit output path}
mkdir -p "$out/sources" "$out/build-record" "$out/licenses"
cp "$ffarchive" "$whisper/v1.8.3.tar.gz" "$out/sources/"
cp "$ffbuild/config.h" "$ffbuild/config.mak" "$out/build-record/"
cp "$repo/scripts/rc/build-ffmpeg.sh" "$repo/scripts/rc/package.sh" "$repo/scripts/rc/audit.py" "$out/"
cp "$repo/docs/rc/"*.md "$out/"
paths=$(CGO_ENABLED=1 go -C "$repo" list -deps -f '{{with .Module}}{{.Path}} {{.Dir}}{{end}}' .)
printf '%s\n' "$paths" | sort -u | while read -r module dir; do
        test -n "$module" || continue
        test "$module" != yijian || continue
        slug=$(printf '%s' "$module" | tr '/' '_')
        mkdir -p "$out/licenses/$slug"
        for f in "$dir"/LICENSE* "$dir"/NOTICE* "$dir"/COPYING*; do
            if [ -f "$f" ]; then install -m 644 "$f" "$out/licenses/$slug/"; fi
        done
    done
cd "$out"
shasum -a 256 sources/* >SOURCE-SHA256SUMS
shasum -a 256 -c SOURCE-SHA256SUMS
