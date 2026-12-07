# Build from source

## Toolchain {#toolchain}

- Install Go 1.27, a cgo toolchain, `pkg-config`, and the FFmpeg 8.1.4 shared libraries. The Tango version is pinned in `go.mod`.
- Install the Xcode command-line tools on macOS. Use MinGW-w64 and NASM for Windows cross-compilation. Linux requires the libva and OpenH264 development packages.

## Build and debug {#build-and-debug}

Run these commands from the repository root.

```sh
CGO_ENABLED=1 go vet ./...
CGO_ENABLED=1 go test ./...
CGO_ENABLED=1 go build -o build/onecut .
```

For hot reload, use `tan dev`. To develop against a local Tango checkout, create a workspace with `go work init . /path/to/tango`.

## Candidate packages {#packages}

For macOS, use `scripts/rc/build-ffmpeg.sh` and `scripts/rc/package.sh`. For Windows and Linux, use `scripts/rc/build-ffmpeg-desktop.sh`, `scripts/rc/build-desktop.sh`, and `scripts/rc/package-desktop.sh`. Follow the packaging steps to supply the resources for local speech recognition. See the [library rebuild and replacement instructions](https://github.com/tangoui/tango-onecut/blob/main/docs/rc/rebuild.md) and [desktop package notes](https://github.com/tangoui/tango-onecut/blob/main/docs/rc/desktop.md).

## Environment variables {#environment}

| Variable | Purpose |
| --- | --- |
| `TANGO_RENDERER` | Rendering backend. The Ubuntu launcher defaults to `cpu`. Set `gpu` on desktops with OpenGL. |
| `YIJIAN_AI_CACHE` | Overrides the local AI cache root for data such as cutout masks. The variable retains its legacy name. |
| `ONECUT_PLAYBACK_TRACE` | Set an absolute file path to write per-frame preparation, submission, and deadline timestamps as JSONL after playback. Off by default. |
