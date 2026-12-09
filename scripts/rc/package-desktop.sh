#!/bin/sh
set -eu
repo=$(CDPATH='' cd "$(dirname "$0")/../.." && pwd)
target=${1:?windows-amd64, linux-arm64 or linux-amd64}
app=${2:?staging directory from build-desktop.sh}
ff=${3:?FFmpeg 8.1.4 source archive}
whisper=${4:?Whisper LICENSE file}
person=${5:?PP-HumanSeg LICENSE file}
ort=${6:?ONNX Runtime directory containing LICENSE and ThirdPartyNotices.txt}
out=${7:?absolute package output directory}
mkdir -p "$out"
kit=$(mktemp -d)
trap 'rm -rf "$kit"' EXIT HUP INT TERM
docs="$kit/docs"
mkdir -p "$docs"
install -m 644 "$repo/docs/rc/desktop.md" "$docs/README.md"
install -m 644 "$repo/LICENSE" "$docs/OneCut-LICENSE.txt"
mkdir -p "$docs/fonts"
install -m 644 "$repo"/internal/ui/editor/fonts/*-OFL.txt "$repo/internal/ui/editor/fonts/README.md" "$docs/fonts/"
tar -xOf "$ff" ffmpeg-8.1.4/COPYING.LGPLv2.1 >"$docs/FFmpeg-COPYING.LGPLv2.1"
tar -xOf "$ff" ffmpeg-8.1.4/LICENSE.md >"$docs/FFmpeg-LICENSE.md"
install -m 644 "$whisper" "$docs/Whisper-LICENSE.txt"
install -m 644 "$person" "$docs/PPHumanSeg-LICENSE.txt"
install -m 644 "$ort/LICENSE" "$docs/ONNX-Runtime-LICENSE.txt"
install -m 644 "$ort/ThirdPartyNotices.txt" "$docs/ONNX-Runtime-ThirdPartyNotices.txt"
install -m 644 "$(go env GOMODCACHE)/github.com/gen2brain/malgo@v0.11.28/LICENSE" "$docs/malgo-LICENSE"
install -m 644 "$(go env GOMODCACHE)/golang.org/x/text@v0.43.0/LICENSE" "$docs/Go-x-text-LICENSE"
install -m 644 "$(go env GOMODCACHE)/github.com/yalue/onnxruntime_go@v1.17.0/LICENSE" "$docs/ONNX-Runtime-Go-LICENSE"
mkdir "$kit/ffmpeg-source"
install -m 644 "$ff" "$kit/ffmpeg-source/ffmpeg-8.1.4.tar.xz"
install -m 644 "$repo/scripts/rc/build-ffmpeg-desktop.sh" "$kit/ffmpeg-source/build-ffmpeg-desktop.sh"
tar -czf "$out/OneCut-$target-FFmpeg-sources.tar.gz" -C "$kit" ffmpeg-source
case "$target" in
    windows-amd64)
        mkdir "$kit/OneCut"
        cp -R "$app/." "$kit/OneCut/"
        mv "$docs" "$kit/OneCut/Documentation"
        cd "$kit"
        zip -qr "$out/OneCut-Windows-x64.zip" OneCut
        ;;
    linux-arm64|linux-amd64)
        arch=${target#linux-}
        root="$kit/deb"
        mkdir -p "$root/DEBIAN" "$root/usr/lib/onecut" "$root/usr/bin" \
            "$root/usr/share/doc" "$root/usr/share/applications" "$root/usr/share/pixmaps"
        cp -R "$app/." "$root/usr/lib/onecut/"
        mv "$docs" "$root/usr/share/doc/onecut"
        cp "$root/usr/share/doc/onecut/FFmpeg-COPYING.LGPLv2.1" "$root/usr/share/doc/onecut/copyright"
        install -m 755 "$repo/scripts/rc/onecut-linux" "$root/usr/bin/onecut"
        install -m 644 "$repo/scripts/rc/onecut.desktop" "$root/usr/share/applications/onecut.desktop"
        install -m 644 "$repo/icon.png" "$root/usr/share/pixmaps/onecut.png"
        sed "s/@ARCH@/$arch/" "$repo/scripts/rc/onecut-deb-control" >"$root/DEBIAN/control"
        dpkg-deb --root-owner-group -b "$root" "$out/onecut_0.1.0_$arch.deb"
        ;;
    *) exit 2 ;;
esac
