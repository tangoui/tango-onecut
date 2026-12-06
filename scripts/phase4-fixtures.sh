#!/bin/sh
set -eu
out=${1:?absolute evidence directory}
mkdir -p "$out"
test -f "$out/astronaut.png"
say -v Samantha -r 145 -o "$out/en-a.aiff" "The first quiet pause is easy to hear."
say -v Samantha -r 145 -o "$out/en-b.aiff" "The short pause keeps the sentence natural."
say -v Samantha -r 145 -o "$out/en-c.aiff" "The final sentence stays in the edited video."
say -v Tingting -r 141 -o "$out/zh-a.aiff" "今天我们测试本地字幕。"
say -v Tingting -r 141 -o "$out/zh-b.aiff" "停顿前后的声音都要保留。"
format='aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo'
ffmpeg -hide_banner -loglevel error -nostdin -y \
  -f lavfi -i 'color=c=0x25364a:s=480x270:r=30' -i "$out/en-a.aiff" -i "$out/en-b.aiff" -i "$out/en-c.aiff" \
  -filter_complex "[1:a]$format,adelay=500:all=1,apad=pad_dur=1.2[a];[2:a]$format,apad=pad_dur=0.2[b];[3:a]$format,apad=pad_dur=0.6[c];[a][b][c]concat=n=3:v=0:a=1[m]" \
  -map 0:v -map '[m]' -c:v libx264 -pix_fmt yuv420p -preset ultrafast -c:a aac -shortest "$out/english.mp4"
ffmpeg -hide_banner -loglevel error -nostdin -y \
  -f lavfi -i 'color=c=0x25364a:s=480x270:r=30' -i "$out/zh-a.aiff" -i "$out/zh-b.aiff" \
  -filter_complex "[1:a]$format,adelay=300:all=1,apad=pad_dur=0.8[a];[2:a]$format,apad=pad_dur=0.4[b];[a][b]concat=n=2:v=0:a=1[m]" \
  -map 0:v -map '[m]' -c:v libx264 -pix_fmt yuv420p -preset ultrafast -c:a aac -shortest "$out/chinese.mp4"
ffmpeg -hide_banner -loglevel error -nostdin -y -loop 1 -framerate 30 -i "$out/astronaut.png" \
  -f lavfi -i 'sine=frequency=330:sample_rate=48000:duration=3' \
  -vf "scale=304:304,crop=304:240:0:0,pad=480:270:88:15:color=0x776458,rotate='0.065*sin(2*PI*t/3)':fillcolor=0x776458" \
  -t 3 -c:v libx264 -threads 2 -pix_fmt yuv420p -preset fast -g 30 -c:a aac "$out/person.mp4"
ffmpeg -hide_banner -loglevel error -nostdin -y \
  -f lavfi -i 'color=c=0x27bdc4:s=480x270:r=30:d=3' -f lavfi -i 'anullsrc=r=48000:cl=stereo:d=3' \
  -c:v libx264 -pix_fmt yuv420p -preset ultrafast -c:a aac -shortest "$out/background.mp4"
