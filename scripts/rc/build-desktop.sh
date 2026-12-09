#!/bin/sh
set -eu
repo=$(CDPATH='' cd "$(dirname "$0")/../.." && pwd)
target=${1:?windows-amd64, linux-arm64 or linux-amd64}
ff=${2:?FFmpeg build prefix containing usr/local}
helper=${3:?verified Whisper CLI path}
weights=${4:?verified Whisper weights}
person=${5:?verified person model}
ort=${6:?verified ONNX Runtime shared library}
out=${7:?output directory}

hash() { openssl dgst -sha256 "$1" | awk '{print $NF}'; }
case "$target" in
    windows-amd64)
        GOOS=windows GOARCH=amd64
        CC=${CC:-x86_64-w64-mingw32-gcc}
        CXX=${CXX:-x86_64-w64-mingw32-g++}
        engine=whisper-cli.exe executable=onecut.exe runtime=onnxruntime.dll
        ort_sha=4cb41e89b8bf30578e1dd95e9c40292d61974a4bfcd666409302c4f0c5aa8ce0
        ;;
    linux-arm64|linux-amd64)
        GOOS=linux GOARCH=${target#linux-}
        CC=${CC:-gcc}
        CXX=${CXX:-g++}
        engine=whisper-cli executable=onecut runtime=libonnxruntime.so
        case "$GOARCH" in
            arm64) ort_sha=f8407a59e7e4c4dddf3b6e01198a24444aa66ac4ad93b4b4284b6e98d1f938b1 ;;
            amd64) ort_sha=a5faaf78a37590d3fe640f887620e74f6022d34550172b91ad2131bf0ad77d64 ;;
        esac
        ;;
    *) exit 2 ;;
esac
test "$(hash "$weights")" = be07e048e1e599ad46341c8d2a135645097a538221678b7acdd1b1919c6e1b21
test "$(hash "$person")" = 552d8a984054e59b5d773d24b9b12022b22046ceb2bbc4c9aaeaceb36a9ddf24
test "$(hash "$ort")" = "$ort_sha"
# Pin the locally built engine in the application, never in the user manifest.
helper_sha=$(hash "$helper")
helper_size=$(wc -c <"$helper" | tr -d '[:space:]')
export GOOS GOARCH CGO_ENABLED=1 CC CXX
export PKG_CONFIG_LIBDIR="$ff/usr/local/lib/pkgconfig" PKG_CONFIG_SYSROOT_DIR="$ff" PKG_CONFIG_PATH=
ld="-X onecut/internal/ui/editor.speechEngineSHA=$helper_sha -X onecut/internal/ui/editor.speechEngineBytes=$helper_size -X onecut/internal/core/engine.personRuntimeSHA=$ort_sha"
if [ "$GOOS" = windows ]; then
    ld="$ld -H windowsgui"
fi
mkdir -p "$out/Helpers" "$out/Resources/Models"
install -m 755 "$helper" "$out/Helpers/$engine"
install -m 644 "$weights" "$out/Resources/Models/ggml-tiny.bin"
install -m 644 "$person" "$out/Resources/Models/person.onnx"
install -m 644 "$ort" "$out/Resources/Models/$runtime"
go -C "$repo" build -tags tango_release -trimpath -buildvcs=false -ldflags "$ld" -o "$out/$executable" .

if [ "$GOOS" = windows ]; then
    for lib in avcodec-62 avformat-62 avutil-60 swscale-9 swresample-6; do
        install -m 644 "$ff/usr/local/bin/$lib.dll" "$out/$lib.dll"
    done
else
    mkdir -p "$out/lib"
    for lib in libavcodec.so.62 libavformat.so.62 libavutil.so.60 libswscale.so.9 libswresample.so.6; do
        install -m 644 "$ff/usr/local/lib/$lib" "$out/lib/$lib"
    done
fi
