#!/bin/sh
set -eu
dmg=${1:?absolute DMG path}
inputs=${2:?absolute fixture directory}
work=${3:?absolute isolated evidence directory}
mkdir "$work"
mkdir -p "$work/mount" "$work/Applications" "$work/home" "$work/tmp" "$work/cache"
hdiutil attach -readonly -nobrowse -mountpoint "$work/mount" "$dmg" >"$work/install.log"
trap 'hdiutil detach "$work/mount" >>"$work/install.log" 2>&1 || true' EXIT
ditto "$work/mount/OneCut.app" "$work/Applications/OneCut.app"
codesign --verify --deep --strict "$work/Applications/OneCut.app"
hdiutil detach "$work/mount" >>"$work/install.log"
trap - EXIT
env -i PATH=/usr/bin:/bin HOME="$work/home" TMPDIR="$work/tmp" YIJIAN_AI_CACHE="$work/cache" \
    /usr/bin/sandbox-exec -p '(version 1) (allow default) (deny network*)' \
    "$work/Applications/OneCut.app/Contents/MacOS/onecut" --verify-local "$inputs" "$work/workflow" >"$work/workflow.log" 2>&1
