#!/bin/sh
set -eu
phase2=${1:?absolute phase 2 report path}
dest=${2:?absolute phase 3 report path}
mkdir -p "$dest/regression"
for name in source-a.mov source-b.mov; do
    if [ ! -e "$dest/$name" ]; then ln "$phase2/$name" "$dest/$name"; fi
    if [ ! -e "$dest/regression/$name" ]; then ln "$dest/$name" "$dest/regression/$name"; fi
done
if [ ! -e "$dest/regression/source-with-audio.mov" ]; then
    ln "$dest/source-a.mov" "$dest/regression/source-with-audio.mov"
fi
ffmpeg -hide_banner -loglevel error -nostdin -y -f lavfi -i 'sine=frequency=777:sample_rate=48000:duration=2' \
    -c:a pcm_s16le "$dest/music.wav"
ffmpeg -hide_banner -loglevel error -nostdin -y \
    -f lavfi -i 'color=c=0x151515:s=320x180:r=30:d=180' \
    -f lavfi -i 'aevalsrc=0.65*sin(2*PI*1800*t)*(between(t\,1\,1.02)+between(t\,90\,90.02)+between(t\,178\,178.02)):s=48000:d=180' \
    -vf "drawbox=x=230:y=10:w=75:h=50:color=white:t=fill:enable='between(n,30,32)+between(n,2700,2702)+between(n,5340,5342)'" \
    -c:v libx264 -threads 3 -preset ultrafast -g 30 -c:a aac -shortest "$dest/sync-source.mp4"
