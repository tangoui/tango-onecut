#!/bin/sh
set -eu
target=${1:?windows-amd64 or linux native}
archive=${2:?FFmpeg source archive}
out=${3:?absolute output directory}
expected=8155bdaf6640bfcec206d543a152832d1737a225eb64edf7d9e4f912f0f04bac
test "$(openssl dgst -sha256 "$archive" | awk '{print $NF}')" = "$expected"
mkdir -p "$out"
test ! -e "$out/ffmpeg-8.1.4"
tar -xf "$archive" -C "$out"
cd "$out/ffmpeg-8.1.4"
export PKG_CONFIG_PATH=
case "$target" in
    windows-amd64)
        export PKG_CONFIG_LIBDIR=/var/empty
        # MinGW may expose these POSIX calls through a separate DLL even
        # with Win32 threads. Use FFmpeg's built-in Win32 timing fallback.
        sed '/^check_lib   clock_gettime /c\
disable clock_gettime
/^check_func_headers time.h nanosleep /c\
disable nanosleep
/^check_func usleep /c\
disable usleep
' configure > configure.win
        mv configure.win configure
        chmod +x configure
        set -- --arch=x86_64 --target-os=mingw32 --enable-cross-compile \
            --cross-prefix=x86_64-w64-mingw32- --disable-pthreads --enable-w32threads \
            --enable-d3d11va --enable-mediafoundation --enable-encoder=h264_mf,hevc_mf
        ;;
    linux)
        export PKG_CONFIG_LIBDIR=${YIJIAN_BUILD_PKGCONFIG:-$(pkg-config --variable=pc_path pkg-config)}
        set -- --enable-vaapi --enable-libopenh264 --enable-encoder=h264_vaapi,hevc_vaapi,libopenh264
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
    --enable-encoder=aac,pcm_s16le "$@"
make -j "${YIJIAN_RC_JOBS:-6}"
make DESTDIR="$out/prefix" install
cp config.h ffbuild/config.mak "$out/"
