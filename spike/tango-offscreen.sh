#!/bin/sh
set -eu
dir=${1:?usage: sh spike/tango-offscreen.sh /absolute/path/to/phase0 [/absolute/path/to/tango]}
tango=${2:-/Users/admin/min/tango}
repo=$(CDPATH='' cd -- "$(dirname "$0")/.." && pwd)
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT HUP INT TERM

# The overlay uses Tango's internal Metal test harness without writing to
# the Tango checkout, including its go.mod, go.sum and go.work.sum.
cp "$tango/go.mod" "$scratch/test.mod"
cat "$tango/go.sum" "$repo/go.sum" > "$scratch/test.sum"

# A temporary module under the onecut import path can access the internal engine.
bridge="$scratch/phase0test"
mkdir "$bridge"
printf 'module onecut/phase0test\n\ngo 1.27\n' > "$bridge/go.mod"
cat > "$bridge/engine.go" <<'EOF'
package phase0test

import "onecut/internal/core/engine"

const (
	Width         = engine.Width
	Height        = engine.Height
	FrameBytes    = engine.FrameBytes
	PreviewFrames = engine.PreviewFrames
	FPS           = engine.FPS
)

func OpenPreview(a, b string) (*engine.Timeline, error) {
	return engine.OpenPreview(a, b)
}
EOF
GOWORK=off go mod edit -modfile="$scratch/test.mod" \
    -require=onecut@v0.0.0 -replace="onecut=$repo" \
    -require=onecut/phase0test@v0.0.0 -replace="onecut/phase0test=$bridge"
python3 -c 'import json, sys; json.dump({"Replace": {sys.argv[1]: sys.argv[2]}}, sys.stdout)' \
    "$tango/internal/render/gpu/metal/yijian_phase0_darwin_test.go" "$repo/spike/tango_offscreen_test.go.txt" > "$scratch/overlay.json"
YIJIAN_PHASE0_REPORT_DIR="$dir" CGO_ENABLED=1 GOWORK=off GOTOOLCHAIN=local \
    go -C "$tango" test -mod=mod -modfile="$scratch/test.mod" -overlay="$scratch/overlay.json" \
    -count=1 -v -run '^TestYijianPhase0Offscreen$' ./internal/render/gpu/metal
