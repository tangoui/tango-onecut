#!/bin/sh
set -eu
tango=${1:?absolute Tango checkout path}
phase0=${2:?absolute phase 0 report path}
phase1=${3:?absolute phase 1 report path}
repo=$(CDPATH='' cd -- "$(dirname "$0")/.." && pwd)
overlay=$(mktemp)
trap 'unlink "$overlay"' EXIT HUP INT TERM
python3 -c 'import json, sys; json.dump({"Replace": {sys.argv[1]: sys.argv[2]}}, sys.stdout)' \
    "$tango/ui/yijian_metal_driver_darwin.go" "$repo/scripts/metal-driver.go.txt" > "$overlay"
YIJIAN_PHASE0_REPORT="$phase0" YIJIAN_PHASE1_REPORT="$phase1" YIJIAN_SEEK_OUTPUT=seek-metal.csv YIJIAN_SEEK_UI_ONLY=1 CGO_ENABLED=1 \
    go -C "$repo" test -overlay="$overlay" -tags yijian_metal_test -count=1 -v ./internal/ui/editor -run "${4:-^TestPhase1SeekMeasurements$}"
