#!/bin/sh
set -eu
archive=${1:?FFmpeg 8.1.4 source archive}
out=${2:?absolute build directory}
expected=8155bdaf6640bfcec206d543a152832d1737a225eb64edf7d9e4f912f0f04bac
actual=$(shasum -a 256 "$archive" | awk '{print $1}')
test "$actual" = "$expected"
mkdir -p "$out"
test ! -e "$out/ffmpeg-8.1.4"
tar -xf "$archive" -C "$out"
cd "$out/ffmpeg-8.1.4"
export MACOSX_DEPLOYMENT_TARGET=26.0
export PKG_CONFIG_LIBDIR=/var/empty
export PKG_CONFIG_PATH=
./configure --prefix=/usr/local \
  --arch=arm64 --target-os=darwin --cc=/usr/bin/clang \
  --install-name-dir=@rpath --enable-shared --disable-static \
  --disable-autodetect --disable-gpl --disable-version3 --disable-nonfree \
  --disable-programs --disable-doc --disable-avdevice --disable-avfilter \
  --disable-network --disable-debug --disable-everything \
  --enable-videotoolbox --enable-audiotoolbox \
  --enable-protocol=file --enable-demuxer=mov,wav,mp3,aac \
  --enable-muxer=mp4,mov,ipod,wav \
  --enable-parser=h264,hevc,av1,aac,mpegaudio \
  --enable-decoder=h264,hevc,mpeg4,prores,av1,aac,alac,mp3,pcm_s16le,pcm_s24le,pcm_s32le,pcm_f32le,pcm_s16be,pcm_s24be,pcm_s32be,pcm_f32be \
  --enable-encoder=h264_videotoolbox,hevc_videotoolbox,aac,pcm_s16le
make -j "${YIJIAN_RC_JOBS:-6}"
make DESTDIR="$out/prefix" install
cp config.h ffbuild/config.mak "$out/"
