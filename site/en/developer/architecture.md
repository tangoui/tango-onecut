# Architecture

## Editing and native UI {#editing-ui}

OneCut uses Go and Tango. The `internal/core/edit` package owns drafts, clips, tracks, and edit history. The `internal/core/engine` package handles media decoding, compositing, and encoding. The `internal/ui/editor` package contains the controller, Tango-drawn UI, and workflows for preview, export, and local tools. The `internal/ui/desktop` package provides native file dialogs. The `main.go` entry point wires up the window, dialogs, and shortcuts. The three desktop platforms share the same editing logic.

## Media and platform backends {#media-backends}

OneCut dynamically links FFmpeg 8.1.4 for decoding and other media operations. Encoding depends on the platform and driver. macOS uses VideoToolbox, Windows uses Media Foundation, and Linux uses VA-API with system OpenH264 as an H.264 fallback. Preview can use proxies. Export decodes the source media.

Display, audio devices, and inference use platform backends. Speech recognition runs locally through whisper.cpp. Person cutout uses Vision on macOS and PP-HumanSeg with CPU ONNX Runtime in the Windows and Linux desktop candidates.

## Verification {#verification}

Use [Offscreen verification](/en/developer/offscreen) for UI events and output regressions. Check real window presentation and audio devices on the target platforms as well.
