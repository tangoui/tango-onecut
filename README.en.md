# OneCut

[简体中文](README.md) · English · [中文文档](https://tangoui.github.io/tango-onecut/) · [English docs](https://tangoui.github.io/tango-onecut/en/)

[![License AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0--only-blue)](LICENSE)
[![Platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey)](#installation)

OneCut is a free, open-source video editor for macOS, Windows, and Linux. It needs no account and adds no watermark. Caption recognition, pause and verbal-slip detection, person cutout, and noise reduction run locally, so you can edit offline and keep your media on your computer.

The interface uses [Tango](https://github.com/tangoui/tango), a cross-platform Go toolkit that draws its own UI. FFmpeg handles media, and whisper.cpp powers speech recognition.

> Current status: local release candidate 0.1.0. The installation packages are for testing and have no code signing or notarization.

## Screenshots

![OneCut editor with a media bin, a person cutout in the preview, and separate video, audio, text, and caption tracks](site/public/images/onecut-editor.webp)

*Multitrack editing. The media bin, player, and inspector sit above the timeline.*

![A rounded test clip over a blurred background, with effect controls in the inspector](site/public/images/onecut-effects.webp)

*Picture effects. Fill the canvas with a blurred copy of the source and round the foreground clip’s corners.*

![OneCut export dialog with a color-bar cover preview, MP4, 30 fps, and H.264](site/public/images/onecut-export.webp)

*Export dialog. Check the cover and set the output format, frame rate, and codec.*

## Features

**Drafts and timeline**

- Create, open, search, sort, rename, duplicate, and trash local drafts, with autosave and backup recovery.
- Import multiple video and audio files or drag them in from Finder or a file manager.
- Use a magnetic main track, multiple tracks, snapping, cross-track dragging, and edge trimming. Lock, hide, or mute individual tracks.
- Split, trim to the left or right of the playhead, freeze frames, copy, cut, paste, and copy or paste properties. Undo and redo edit operations.
- Choose a 16:9, 9:16, 1:1, or 4:3 aspect ratio.

**Picture**

- Adjust position, scale, rotation, mirroring, cropping, opacity, blend mode, and corner radius.
- Keyframe position, scale, rotation, opacity, adjustments, volume, effect intensity, and mask parameters with linear or ease-in/ease-out interpolation.
- Choose linear, mirror, circular, rectangular, heart, or star masks, with feathering and inversion.
- Isolate people locally or use chroma key for a green-screen background.
- Fill the canvas with a solid color, a blurred copy of the source, or a local image.
- Use constant speed from 0.1× to 10× with optional pitch preservation, speed curves, or reverse playback.

**Color and effects**

- Apply filters and adjust brightness, contrast, saturation, and color temperature.
- Grade with HSL across eight hue ranges, RGB curves, and imported `.cube` LUTs.
- Add transitions, picture effects, and entrance or exit animations.
- Add text, stylized text, templates, and stickers.

**Audio**

- Add music, adjust source volume and fades, and read clip waveforms.
- Record voiceovers, reduce noise locally, and mark beats automatically or by hand.

**Local AI**

- Generate captions, export SRT, and import SRT or LRC.
- Detect pauses, fillers such as “um,” and repeated words. Review candidate segments before applying the cuts.
- Recognize lyrics and put them on a dedicated lyrics track.

**Export**

- Render MP4 or MOV with H.264 or HEVC where supported, at up to 4K and 24, 25, 30, 50, or 60 fps. Set the bitrate as needed.
- Export WAV or AAC/M4A audio on its own.
- Choose a video frame or import an image as the cover. OneCut embeds it in MP4 and saves a separate JPG.

## Installation

| Platform | Package | Details |
| --- | --- | --- |
| macOS 26 or later, Apple Silicon | `OneCut-macOS-arm64-local-RC.dmg` | [macOS notes](docs/rc/usage.md) |
| Windows 11 x64 | Extract `OneCut-Windows-x64.zip` and run `onecut.exe` | [Windows and Linux notes](docs/rc/desktop.md) |
| Ubuntu 24.04, x64 or ARM64 | `onecut_0.1.0_amd64.deb` or `onecut_0.1.0_arm64.deb` | [Windows and Linux notes](docs/rc/desktop.md) |

See the English [download and installation guide](https://tangoui.github.io/tango-onecut/en/guide/install.html) for launch steps and package availability.

New drafts use `.onecut`. You can open legacy `.yijian` drafts and save them in place with their original extension. If you keep source files in the draft folder or its subfolders, you can move the entire folder to another computer and retain the relative media paths.

## Build from source

- Go 1.27, a cgo toolchain, `pkg-config`, and FFmpeg 8.1.4 shared libraries.
- Xcode command-line tools on macOS, MinGW-w64 and NASM for Windows cross-builds, and libva and OpenH264 development packages on Linux.

The Tango version is pinned in `go.mod`.

```sh
CGO_ENABLED=1 go vet ./...
CGO_ENABLED=1 go test ./...
CGO_ENABLED=1 go build -o build/onecut .
```

Use `tan dev` for hot reload. To debug with a local Tango checkout, create a `go.work` file, which Git ignores.

```sh
go work init . /path/to/tango
```

For macOS packages, use `scripts/rc/build-ffmpeg.sh` and `scripts/rc/package.sh`. For Windows and Linux, use `scripts/rc/build-ffmpeg-desktop.sh`, `scripts/rc/build-desktop.sh`, and `scripts/rc/package-desktop.sh`. See [rebuild and library replacement](docs/rc/rebuild.md).

See the [desktop release guide](docs/rc/release.md) for GitHub Actions builds, package verification and tag-based releases.

Features share one implementation across the three desktop platforms. Media, display, audio, and inference use platform backends. Run the [offscreen regression commands](docs/dev/offscreen-verification.md) when developing features.

### Environment variables

| Variable | Purpose |
| --- | --- |
| `TANGO_RENDERER` | Selects the renderer. The Linux launcher defaults to `cpu`. Set `gpu` on desktops with OpenGL. |
| `YIJIAN_AI_CACHE` | Overrides the local AI cache root for data such as cutout masks. The variable retains its legacy name. |
| `ONECUT_PLAYBACK_TRACE` | Set an absolute path to write per-frame preparation, submission, and deadline timestamps as JSONL after playback. Off by default. |

## Third-party components

- FFmpeg 8.1.4 is dynamically linked and built under LGPL-2.1-or-later with GPL and nonfree components disabled. The corresponding source and build scripts accompany the packages. You can replace the shared libraries with ABI-compatible builds.
- whisper.cpp v1.8.3 and the multilingual Whisper tiny weights use the MIT License.
- PP-HumanSeg uses Apache-2.0. ONNX Runtime uses MIT. The bundled fonts use the SIL Open Font License.
- On macOS, person cutout uses Vision and video encoding uses VideoToolbox.

H.264, HEVC, and AAC patent terms apply separately from source-code licenses and depend on use and distribution region. See the [third-party list](docs/rc/third-party.md) and [desktop package notes](docs/rc/desktop.md).

## License

OneCut is released under the [GNU Affero General Public License version 3 only](LICENSE) (AGPL-3.0-only). The installers include this license and third-party notices. The corresponding OneCut source is available in this repository.
