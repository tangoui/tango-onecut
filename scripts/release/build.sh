#!/usr/bin/env bash
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
scripts="$repo/scripts/release"
target=${1:?target such as darwin-arm64}
tag=${2:?vMAJOR.MINOR.PATCH or a SemVer prerelease}
out=${3:?output directory}
core=$(python3 "$scripts/version.py" core "$tag")
os=${target%-*}
arch=${target#*-}
case "$arch" in
    amd64) machine=x86_64; nuget_arch=x64 ;;
    arm64) machine=arm64; nuget_arch=arm64 ;;
    *) echo "Unsupported target $target" >&2; exit 2 ;;
esac
host=$(uname -s)-$(uname -m)
case "$os:$host" in
    darwin:Darwin-"$machine"|linux:Linux-"$machine"|linux:Linux-aarch64)
        if [[ $host == Linux-aarch64 && $arch != arm64 ]]; then exit 2; fi
        ;;
    windows:Linux-x86_64|windows:Darwin-*) ;;
    *) echo "Unsupported build host $host for $target" >&2; exit 2 ;;
esac

mkdir -p "$out"
out=$(cd "$out" && pwd)
work=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/onecut-release.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
cache=${ONECUT_DOWNLOADS:-$work/downloads}
mkdir -p "$cache"
cache=$(cd "$cache" && pwd)
jobs=${ONECUT_JOBS:-$(getconf _NPROCESSORS_ONLN)}

hash() { shasum -a 256 "$1" | awk '{print $1}'; }
fetch() {
    local wanted=$1 sha url name download
    while read -r sha url name; do
        [[ $sha != \#* && -n $sha ]] || continue
        name=${name:-${url##*/}}
        [[ $name == "$wanted" ]] || continue
        download="$cache/$wanted"
        if [[ ! -f $download || $(hash "$download") != "$sha" ]]; then
            curl --fail --silent --show-error --location --retry 4 --connect-timeout 30 \
                --output "$work/$wanted" "$url"
            if [[ $(hash "$work/$wanted") != "$sha" ]]; then
                echo "SHA-256 mismatch for $url" >&2
                return 1
            fi
            mv "$work/$wanted" "$download"
        fi
        printf '%s\n' "$download"
        return
    done <"$scripts/dependencies.tsv"
    echo "Missing dependency lock for $wanted" >&2
    return 1
}

export GOWORK=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly CGO_ENABLED=1
go -C "$repo" mod download
go -C "$repo" mod verify

cmake_flags=()
app="$work/stage"
bin="$app"
docs="$app/Documentation"
exe=onecut
helper='whisper-cli'
ld="-X onecut/internal/core/appupdate.Version=$tag"
case "$os" in
    darwin)
        export MACOSX_DEPLOYMENT_TARGET=15.0
        app="$work/image/OneCut.app/Contents"
        bin="$app/MacOS"
        docs="$app/Resources/Documentation"
        libdir="$app/Frameworks"
        cmake_flags=("-DCMAKE_OSX_ARCHITECTURES=$machine")
        extension=dmg
        ;;
    linux)
        libdir="$app/lib"
        extension=deb
        ;;
    windows)
        libdir="$app"
        extension=exe
        exe=onecut.exe
        helper='whisper-cli.exe'
        ld="$ld -H windowsgui"
        case "$host" in
            Linux-*) toolchain=llvm-mingw-20260407-ucrt-ubuntu-22.04-x86_64.tar.xz ;;
            Darwin-*) toolchain=llvm-mingw-20260407-ucrt-macos-universal.tar.xz ;;
        esac
        mkdir "$work/mingw"
        tar -xf "$(fetch "$toolchain")" --strip-components=1 -C "$work/mingw"
        export PATH="$work/mingw/bin:$PATH"
        case "$arch" in amd64) triple=x86_64-w64-mingw32 ;; arm64) triple=aarch64-w64-mingw32 ;; esac
        export CC="$triple-clang" CXX="$triple-clang++"
        cmake_flags=(-DCMAKE_SYSTEM_NAME=Windows "-DCMAKE_SYSTEM_PROCESSOR=$machine"
            "-DCMAKE_C_COMPILER=$CC" "-DCMAKE_CXX_COMPILER=$CXX"
            "-DCMAKE_RC_COMPILER=$triple-windres" -DCMAKE_EXE_LINKER_FLAGS=-static)
        ;;
esac
mkdir -p "$bin" "$libdir" "$docs" "$app/Helpers" "$app/Resources/Models"

ff=$(fetch ffmpeg-8.1.4.tar.xz)
whisper=$(fetch whisper.cpp-1.8.3.tar.gz)
weights=$(fetch ggml-tiny.bin)
bash "$scripts/build-ffmpeg.sh" "$target" "$ff" "$work/ffmpeg" "$jobs"
tar -xf "$whisper" -C "$work"
cmake -S "$work/whisper.cpp-1.8.3" -B "$work/whisper" \
    -DCMAKE_POLICY_VERSION_MINIMUM=3.5 -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF \
    -DWHISPER_BUILD_TESTS=OFF -DWHISPER_BUILD_SERVER=OFF -DWHISPER_COREML=OFF \
    -DGGML_METAL=OFF -DGGML_NATIVE=OFF -DGGML_OPENMP=OFF -DGGML_LLAMAFILE=OFF \
    -DGGML_AVX=OFF -DGGML_AVX2=OFF -DGGML_FMA=OFF -DGGML_F16C=OFF \
    ${cmake_flags[@]+"${cmake_flags[@]}"}
cmake --build "$work/whisper" --target whisper-cli --parallel "$jobs"
install -m 755 "$work/whisper/bin/$helper" "$app/Helpers/$helper"
install -m 644 "$weights" "$app/Resources/Models/ggml-tiny.bin"

case "$os" in
    darwin) codesign --force --sign - --timestamp=none "$app/Helpers/$helper" ;;
    linux|windows)
        models="$app/Resources/Models"
        ort=$(fetch microsoft.ml.onnxruntime.1.20.1.nupkg)
        case "$os" in
            linux) nuget_os=linux; ortlib=libonnxruntime.so ;;
            windows) nuget_os=win; ortlib=onnxruntime.dll ;;
        esac
        unzip -p "$ort" "runtimes/$nuget_os-$nuget_arch/native/$ortlib" >"$models/$ortlib"
        install -m 644 "$(fetch person.onnx)" "$models/person.onnx"
        install -m 644 "$(fetch PP-HumanSeg-LICENSE)" "$docs/PP-HumanSeg-LICENSE"
        unzip -p "$ort" LICENSE >"$docs/ONNX-Runtime-LICENSE"
        unzip -p "$ort" ThirdPartyNotices.txt >"$docs/ONNX-Runtime-ThirdPartyNotices.txt"
        ld="$ld -X onecut/internal/core/engine.personRuntimeSHA=$(hash "$models/$ortlib")"
        ;;
esac
helper_digest=$(hash "$app/Helpers/$helper")
helper_size=$(wc -c <"$app/Helpers/$helper" | tr -d '[:space:]')
ld="$ld -X onecut/internal/ui/editor.speechEngineSHA=$helper_digest -X onecut/internal/ui/editor.speechEngineBytes=$helper_size"

prefix="$work/ffmpeg/prefix/usr/local"
export GOOS="$os" GOARCH="$arch"
export PKG_CONFIG_LIBDIR="$prefix/lib/pkgconfig" PKG_CONFIG_PATH=
export PKG_CONFIG_SYSROOT_DIR="$work/ffmpeg/prefix"
# Go's build cache does not key on the pkg-config environment.
export CGO_CPPFLAGS="-I$prefix/include"
case "$os" in
    darwin) export CGO_LDFLAGS="-Wl,-rpath,@executable_path/../Frameworks" ;;
    linux) export CGO_LDFLAGS="-Wl,-rpath,\$ORIGIN/lib -Wl,-rpath-link,$prefix/lib" ;;
    windows)
        if [[ $host == Darwin-* ]]; then
            sips -z 256 256 "$repo/icon.png" --out "$work/icon.png" >/dev/null
        else
            convert "$repo/icon.png" -resize 256x256 "$work/icon.png"
        fi
        python3 "$scripts/windows-icon.py" "$work/icon.png" "$work/OneCut.ico"
        printf '1 ICON "OneCut.ico"\n' >"$work/icon.rc"
        (cd "$work" && "$triple-windres" -O coff -i icon.rc -o icon.syso)
        ld="$ld -linkmode=external -extldflags '$work/icon.syso'"
        install -m 644 "$work/OneCut.ico" "$app/OneCut.ico"
        ;;
esac
go -C "$repo" build -tags tango_release -trimpath -buildvcs=false -ldflags "$ld" -o "$bin/$exe" .

printf '%s\n' avcodec:62 avformat:62 avutil:60 swscale:9 swresample:6 |
    while IFS=: read -r lib abi; do
        case "$os" in
            darwin)
                name="lib$lib.$abi.dylib"
                install -m 755 "$prefix/lib/$name" "$libdir/$name"
                codesign --force --sign - --timestamp=none "$libdir/$name"
                ;;
            linux) install -m 644 "$prefix/lib/lib$lib.so.$abi" "$libdir/lib$lib.so.$abi" ;;
            windows) install -m 644 "$prefix/bin/$lib-$abi.dll" "$libdir/$lib-$abi.dll" ;;
        esac
    done

python3 "$scripts/verify-binaries.py" "$target" "$app"
if [[ $os != windows ]]; then
    "$app/Helpers/$helper" --help >"$work/whisper-help.txt" 2>&1
    grep -Fq -- '--model' "$work/whisper-help.txt"
fi
if [[ ${ONECUT_TAG_BUILD:-false} == true ]]; then
    go tool nm "$bin/$exe" >"$work/symbols"
    grep -E ' [Dd] onecut/internal/core/appupdate\.Version$' "$work/symbols"
    grep -Fq "$helper_digest" "$bin/$exe"
fi

install -m 644 "$repo/LICENSE" "$docs/OneCut-LICENSE"
install -m 644 "$work/ffmpeg/ffmpeg-8.1.4/COPYING.LGPLv2.1" "$docs/FFmpeg-COPYING.LGPLv2.1"
install -m 644 "$work/ffmpeg/ffmpeg-8.1.4/LICENSE.md" "$docs/FFmpeg-LICENSE.md"
install -m 644 "$work/whisper.cpp-1.8.3/LICENSE" "$docs/Whisper-MIT-LICENSE"
install -m 644 "$(fetch OpenAI-Whisper-MIT-LICENSE)" "$docs/OpenAI-Whisper-MIT-LICENSE"
install -m 644 "$repo"/internal/ui/editor/fonts/*-OFL.txt "$docs/"
install -m 644 "$repo/docs/rc/release.md" "$docs/Release-build.md"
go -C "$repo" list -tags tango_release -deps -f '{{with .Module}}{{.Path}} {{.Dir}}{{end}}' . |
    sort -u | while read -r module dir; do
        [[ -n $module && $module != onecut ]] || continue
        slug=${module//\//_}
        mkdir -p "$docs/Go/$slug"
        for license in "$dir"/LICENSE* "$dir"/NOTICE* "$dir"/COPYING*; do
            if [[ -f $license ]]; then install -m 644 "$license" "$docs/Go/$slug/"; fi
        done
    done
if [[ $os == windows ]]; then
    install -m 644 "$work/mingw/LICENSE.TXT" "$docs/LLVM-MinGW-LICENSE.TXT"
    ff_sources="$docs/FFmpeg Source"
    mkdir -p "$ff_sources"
    install -m 644 "$ff" "$scripts/build-ffmpeg.sh" "$scripts/dependencies.tsv" \
        "$work/ffmpeg/config.h" "$work/ffmpeg/config_components.h" "$work/ffmpeg/config.mak" "$ff_sources/"
fi

package="OneCut-$tag-$target.$extension"
bash "$scripts/package.sh" "$target" "$tag" "$core" "$app" "$out/$package"
install -m 644 "$ff" "$out/ffmpeg-8.1.4.tar.xz"
install -m 644 "$whisper" "$out/whisper.cpp-1.8.3.tar.gz"
tar -czf "$out/$target-build-config.tar.gz" -C "$work/ffmpeg" config.h config_components.h config.mak
(cd "$out" && shasum -a 256 "$package" ffmpeg-8.1.4.tar.xz whisper.cpp-1.8.3.tar.gz \
    "$target-build-config.tar.gz" >SHA256SUMS)
