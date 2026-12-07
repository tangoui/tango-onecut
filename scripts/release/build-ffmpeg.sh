#!/usr/bin/env bash
set -euo pipefail

target=${1:?target}
archive=${2:?absolute FFmpeg source archive}
out=${3:?absolute output directory}
jobs=${4:?parallel jobs}
mkdir -p "$out"
tar -xf "$archive" -C "$out"
cd "$out/ffmpeg-8.1.4"

export PKG_CONFIG_PATH=
case "$target" in
    darwin-*)
        export PKG_CONFIG_LIBDIR=/var/empty
        case "$target" in
            darwin-amd64) arch=x86_64 ;;
            darwin-arm64) arch=arm64 ;;
            *) exit 2 ;;
        esac
        options=("--arch=$arch" --cc=/usr/bin/clang "--extra-cflags=-arch $arch"
            --install-name-dir=@rpath "--extra-ldflags=-arch $arch -Wl,-rpath,@loader_path"
            --enable-videotoolbox --enable-audiotoolbox
            '--enable-encoder=h264_videotoolbox,hevc_videotoolbox')
        ;;
    linux-*)
        options=(--enable-vaapi --enable-libopenh264 '--enable-encoder=h264_vaapi,hevc_vaapi,libopenh264')
        ;;
    windows-*)
        export PKG_CONFIG_LIBDIR=/var/empty
        # Use FFmpeg's Win32 clock and sleep implementation.
        sed '/^check_lib   clock_gettime /c\
disable clock_gettime
/^check_func_headers time.h nanosleep /c\
disable nanosleep
/^check_func usleep /c\
disable usleep
' configure > configure.win
        mv configure.win configure
        chmod +x configure
        case "$target" in
            windows-amd64) arch=x86_64; triple=x86_64-w64-mingw32 ;;
            windows-arm64) arch=aarch64; triple=aarch64-w64-mingw32 ;;
            *) exit 2 ;;
        esac
        options=(--target-os=mingw32 "--arch=$arch" --enable-cross-compile
            "--cross-prefix=$triple-" "--cc=$CC" "--cxx=$CXX"
            --disable-pthreads --enable-w32threads
            --enable-d3d11va --enable-mediafoundation '--enable-encoder=h264_mf,hevc_mf')
        ;;
    *) exit 2 ;;
esac

./configure --prefix=/usr/local \
    --enable-shared --disable-static --disable-autodetect --disable-gpl \
    --disable-version3 --disable-nonfree --disable-programs --disable-doc \
    --disable-avdevice --disable-avfilter --disable-network --disable-debug --disable-everything \
    --enable-protocol=file --enable-demuxer=mov,wav,mp3,aac --enable-muxer=mp4,mov,ipod,wav \
    --enable-parser=h264,hevc,av1,aac,mpegaudio \
    --enable-decoder=h264,hevc,mpeg4,prores,av1,aac,alac,mp3,pcm_s16le,pcm_s24le,pcm_s32le,pcm_f32le,pcm_s16be,pcm_s24be,pcm_s32be,pcm_f32be \
    --enable-encoder=aac,pcm_s16le "${options[@]}"

for feature in AAC_ENCODER PCM_S16LE_ENCODER MP4_MUXER MOV_MUXER IPOD_MUXER WAV_MUXER; do
    grep -qx "#define CONFIG_$feature 1" config_components.h
done
case "$target" in
    darwin-*) encoders=(H264_VIDEOTOOLBOX HEVC_VIDEOTOOLBOX) ;;
    linux-*) encoders=(H264_VAAPI HEVC_VAAPI LIBOPENH264) ;;
    windows-*) encoders=(H264_MF HEVC_MF) ;;
esac
for encoder in "${encoders[@]}"; do
    grep -qx "#define CONFIG_${encoder}_ENCODER 1" config_components.h
done

make -j "$jobs"
make DESTDIR="$out/prefix" install
cp config.h config_components.h ffbuild/config.mak "$out/"
