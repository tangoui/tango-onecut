#!/bin/sh
set -eu
phase0=${1:?phase 0 report directory}
phase1=${2:?phase 1 report directory}
out=${3:?phase 2 report directory}
mkdir -p "$out/regression"
if [ ! -e "$out/source-a.mov" ]; then ln "$phase1/source-with-audio.mov" "$out/source-a.mov"; fi
if [ ! -e "$out/regression/source-with-audio.mov" ]; then ln "$out/source-a.mov" "$out/regression/source-with-audio.mov"; fi
if [ -e "$out/source-b.mov" ]; then exit 0; fi

ffmpeg -hide_banner -loglevel error -nostdin \
    -i "$phase0/source-hevc.mp4" \
    -f lavfi -i 'aevalsrc=0.08*sin(2*PI*520*t)+0.6*sin(2*PI*1600*t)*between(t\,2\,2.02)|0.12*sin(2*PI*660*t):s=48000:d=6' \
    -map 0:v -map 1:a -t 6 -vf "select='not(eq(mod(n,5),2))',eq=brightness=-0.1,drawbox=x=1700:y=40:w=180:h=100:color=black:t=fill,drawbox=x=1700:y=40:w=180:h=100:color=white:t=fill:enable='between(t,2,2.09)'" \
    -fps_mode vfr -c:v libx264 -threads 4 -preset fast -crf 18 -g 60 -bf 3 -sc_threshold 0 \
    -pix_fmt yuv420p -colorspace bt709 -color_primaries bt709 -color_trc bt709 -color_range tv \
    -c:a aac -b:a 192k -output_ts_offset 0.25 "$out/source-b.mov"
