#!/bin/sh
set -eu
dir=${1:?usage: sh spike/fixtures.sh /path/to/phase0}
mkdir -p "$dir"

ffmpeg -hide_banner -loglevel error -y -f lavfi -i 'testsrc2=size=1920x1080:rate=30:duration=12' \
    -c:v libx264 -threads 4 -preset fast -crf 19 -g 60 -bf 3 -sc_threshold 0 \
    -pix_fmt yuv420p -colorspace bt709 -color_primaries bt709 -color_trc bt709 -color_range tv \
    "$dir/source-h264.mp4"
ffmpeg -hide_banner -loglevel error -y -f lavfi -i 'testsrc2=size=1920x1080:rate=30:duration=12' \
    -vf 'hflip,hue=h=50' -c:v libx265 -preset ultrafast -crf 20 \
    -x265-params 'keyint=60:min-keyint=60:scenecut=0:bframes=3:pools=4:frame-threads=2:log-level=error' \
    -pix_fmt yuv420p -colorspace bt709 -color_primaries bt709 -color_trc bt709 -color_range tv \
    -tag:v hvc1 "$dir/source-hevc.mp4"

# Two low-level sine tones. The three 1800 Hz sync cues start at
# project frames 30, 143 and 245, exactly on 48 kHz sample boundaries.
ffmpeg -hide_banner -loglevel error -y -f lavfi \
    -i 'aevalsrc=0.07*sin(2*PI*220*t)+0.04*sin(2*PI*330*t)+0.58*sin(2*PI*1800*t)*(between(n\,48000\,48959)+between(n\,228800\,229759)+between(n\,392000\,392959)):s=48000:d=9' \
    -c:a pcm_s16le -f s16le "$dir/music.s16le"
