# Licenses and third-party components

OneCut is released under the GNU Affero General Public License version 3 only (AGPL-3.0-only). Installers include notices for OneCut and its third-party components. [Repository license](https://github.com/tangoui/tango-onecut/blob/main/LICENSE)

| Component | License and use |
| --- | --- |
| FFmpeg 8.1.4 | Dynamically linked LGPL-2.1-or-later build with GPL and nonfree components disabled. |
| whisper.cpp v1.8.3 and multilingual Whisper tiny weights | MIT. Speech recognition runs locally. |
| PP-HumanSeg | Apache-2.0. Segments people from the background. |
| ONNX Runtime | MIT. CPU inference on Windows and Linux. |
| Bundled fonts | SIL Open Font License 1.1. License texts accompany the font files. |

## Replace FFmpeg libraries {#replace-ffmpeg}

Quit the app before replacing the packaged FFmpeg libraries with ABI-compatible builds. The candidate packages provide corresponding source and build scripts. On Windows the DLLs are in the app folder. On Ubuntu the libraries are in `/usr/lib/onecut/lib`. See the [rebuild and replacement instructions](https://github.com/tangoui/tango-onecut/blob/main/docs/rc/rebuild.md) for macOS paths, build commands, and restoration steps.

H.264, HEVC, and AAC patent terms apply separately and depend on use and distribution region. See the [full third-party list](https://github.com/tangoui/tango-onecut/blob/main/docs/rc/third-party.md) and [bundled font licenses](https://github.com/tangoui/tango-onecut/tree/main/internal/ui/editor/fonts).
