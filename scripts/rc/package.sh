#!/bin/sh
set -eu
repo=$(CDPATH='' cd "$(dirname "$0")/../.." && pwd)
ff=${1:?FFmpeg evidence build directory}
whisper=${2:?approved phase4 Whisper directory}
out=${3:?absolute RC output}
test "$(uname -m)" = arm64
prefix="$ff/prefix/usr/local"
mkdir -p "$out"
app="$out/OneCut.app"
test ! -e "$app"
contents="$app/Contents"
mac="$contents/MacOS"
res="$contents/Resources"
mkdir -p "$mac" "$contents/Frameworks" "$contents/Helpers" "$res/Models" "$res/licenses/ffmpeg"

verify() {
    test "$(shasum -a 256 "$1" | awk '{print $1}')" = "$2"
}
verify "$whisper/build/bin/whisper-cli" 6c5af632f96f09bd28438cd1ee276c032737b12d5e6f0df5e521a4bbe0977343
verify "$whisper/ggml-tiny.bin" be07e048e1e599ad46341c8d2a135645097a538221678b7acdd1b1919c6e1b21
install -m 755 "$whisper/build/bin/whisper-cli" "$contents/Helpers/whisper-cli"
install -m 444 "$whisper/ggml-tiny.bin" "$res/Models/ggml-tiny.bin"
install -m 444 "$repo/LICENSE" "$res/licenses/OneCut-LICENSE.txt"
install -m 444 "$whisper/whisper.cpp-1.8.3/LICENSE" "$res/licenses/whisper.cpp-MIT.txt"
install -m 444 "$ff/ffmpeg-8.1.4/COPYING.LGPLv2.1" "$res/licenses/ffmpeg/COPYING.LGPLv2.1"
install -m 444 "$ff/ffmpeg-8.1.4/LICENSE.md" "$res/licenses/ffmpeg/LICENSE.md"
install -m 444 "$repo/docs/rc/third-party.md" "$res/第三方组件.md"
install -m 444 "$repo/docs/rc/usage.md" "$res/本地候选说明.md"
install -m 444 "$repo"/internal/ui/editor/fonts/*-OFL.txt "$repo/internal/ui/editor/fonts/README.md" "$res/licenses/"
install -m 444 "$(go env GOMODCACHE)/golang.org/x/text@v0.43.0/LICENSE" "$res/licenses/Go-x-text-LICENSE"
install -m 444 "$(go env GOMODCACHE)/github.com/gen2brain/malgo@v0.11.28/LICENSE" "$res/licenses/malgo-LICENSE"

for lib in libavcodec.62 libavformat.62 libavutil.60 libswscale.9 libswresample.6; do
    install -m 755 "$prefix/lib/$lib.dylib" "$contents/Frameworks/$lib.dylib"
    install_name_tool -add_rpath @loader_path "$contents/Frameworks/$lib.dylib"
    codesign --force --sign - --timestamp=none "$contents/Frameworks/$lib.dylib"
done

export MACOSX_DEPLOYMENT_TARGET=26.0 CGO_ENABLED=1 GOOS=darwin GOARCH=arm64
export PKG_CONFIG_LIBDIR="$prefix/lib/pkgconfig" PKG_CONFIG_PATH=
export PKG_CONFIG_SYSROOT_DIR="$ff/prefix"
export CGO_LDFLAGS="-Wl,-rpath,@executable_path/../Frameworks"

# Check the staged libraries themselves. An older prefix can have the same
# dylib versions but lack encoders and muxers enabled by build-ffmpeg.sh.
verify_dir=$(mktemp -d)
trap 'rm -rf "$verify_dir"' EXIT
clang -I"$prefix/include" -x c - -x none \
    "$contents/Frameworks/libavcodec.62.dylib" "$contents/Frameworks/libavformat.62.dylib" \
    -Wl,-rpath,"$contents/Frameworks" -o "$verify_dir/verify-ffmpeg" <<'EOF'
#include <libavcodec/avcodec.h>
#include <libavformat/avformat.h>
#include <stdio.h>

int main(void) {
    const char *encoders[] = {"h264_videotoolbox", "hevc_videotoolbox", "aac", "pcm_s16le"};
    const char *muxers[] = {"mp4", "mov", "ipod", "wav"};
    int missing = 0;
    for (size_t i = 0; i < sizeof encoders / sizeof *encoders; i++) {
        if (!avcodec_find_encoder_by_name(encoders[i])) {
            fprintf(stderr, "Staged FFmpeg is missing encoder %s\n", encoders[i]);
            missing = 1;
        }
    }
    for (size_t i = 0; i < sizeof muxers / sizeof *muxers; i++) {
        if (!av_guess_format(muxers[i], NULL, NULL)) {
            fprintf(stderr, "Staged FFmpeg is missing muxer %s\n", muxers[i]);
            missing = 1;
        }
    }
    return missing;
}
EOF
(unset DYLD_LIBRARY_PATH DYLD_FALLBACK_LIBRARY_PATH DYLD_INSERT_LIBRARIES; "$verify_dir/verify-ffmpeg") || {
    echo 'Rebuild the macOS FFmpeg prefix with scripts/rc/build-ffmpeg.sh.' >&2
    exit 1
}
go -C "$repo" build -tags tango_release -trimpath -buildvcs=false -o "$mac/onecut" .

plist="$contents/Info.plist"
plutil -create xml1 "$plist"
plutil -insert CFBundleName -string OneCut "$plist"
plutil -insert CFBundleDisplayName -string OneCut "$plist"
plutil -insert CFBundleIdentifier -string com.onecut.desktop "$plist"
plutil -insert CFBundleExecutable -string onecut "$plist"
plutil -insert CFBundlePackageType -string APPL "$plist"
plutil -insert CFBundleShortVersionString -string 0.1.0 "$plist"
plutil -insert CFBundleVersion -string 1 "$plist"
plutil -insert LSMinimumSystemVersion -string 26.0 "$plist"
plutil -insert LSArchitecturePriority -json '["arm64"]' "$plist"
plutil -insert NSHighResolutionCapable -bool YES "$plist"
plutil -insert NSMicrophoneUsageDescription -string 'OneCut 使用麦克风，在时间线上录制旁白。' "$plist"
if [ -f "$repo/icon.png" ]; then
    iconset="$out/OneCut.iconset"
    mkdir -p "$iconset"
    for size in 16 32 128 256 512; do
        sips -z "$size" "$size" "$repo/icon.png" --out "$iconset/icon_${size}x${size}.png" >/dev/null
        sips -z "$((2*size))" "$((2*size))" "$repo/icon.png" --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
    done
    iconutil -c icns -o "$res/OneCut.icns" "$iconset"
    plutil -insert CFBundleIconFile -string OneCut.icns "$plist"
fi
plutil -lint "$plist"
codesign --force --sign - --timestamp=none "$app"
codesign --verify --deep --strict "$app"
hdiutil create -fs HFS+ -format UDZO -volname 'OneCut RC 本地候选' -srcfolder "$app" "$out/OneCut-macOS-arm64-local-RC.dmg"
shasum -a 256 "$out/OneCut-macOS-arm64-local-RC.dmg" "$mac/onecut"
