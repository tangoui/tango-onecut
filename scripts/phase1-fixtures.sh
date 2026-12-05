#!/bin/sh
set -eu
phase0=${1:?phase 0 report directory}
report=${2:?phase 1 report directory}
mkdir -p "$report"

ffmpeg -hide_banner -loglevel error -nostdin -y \
    -i "$phase0/source-h264.mp4" \
    -f lavfi -i 'aevalsrc=0.07*sin(2*PI*220*t)+0.56*sin(2*PI*1800*t)*(between(t\,1\,1.018)+between(t\,5\,5.018)+between(t\,8\,8.018))|0.08*sin(2*PI*440*t):s=44100:d=9' \
    -map 0:v:0 -map 1:a:0 -t 9 \
    -vf "drawbox=x=1700:y=40:w=180:h=100:color=black:t=fill,drawbox=x=1700:y=40:w=180:h=100:color=white:t=fill:enable='between(n,30,32)+between(n,150,152)+between(n,240,242)'" \
    -c:v libx264 -threads 4 -preset fast -crf 17 -g 60 -bf 3 -sc_threshold 0 \
    -pix_fmt yuv420p -colorspace bt709 -color_primaries bt709 -color_trc bt709 -color_range tv \
    -c:a aac -b:a 192k -output_ts_offset 0.5 "$report/source-with-audio.mov"
