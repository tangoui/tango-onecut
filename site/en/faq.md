# FAQ

## What systems are supported? {#system-requirements}

The current candidate packages target macOS 26 or later on Apple Silicon, Windows 11 x64, and Ubuntu 24.04 x64 or ARM64. See [Download and install](/en/guide/install) for Windows N and runtime requirements.

## Can I open both `.onecut` and `.yijian` files? {#draft-formats}

New drafts use `.onecut`. OneCut opens legacy `.yijian` drafts directly and keeps the original extension when saving in place. If a file is damaged, reopening it lets OneCut try the adjacent `.bak` copy.

## Why is media missing after moving a project? {#move-media}

Keep the draft and source files together and preserve the folder layout. OneCut can find media in the draft folder or its subfolders by relative path. Sources outside that folder use absolute paths. Use Relink (重定位) in the media panel to locate a source after moving it.

## Do I need to download the AI models separately? {#ai-models}

Candidate installers include the speech engine and verified multilingual Whisper tiny weights. Check the status under AI Tools → Resources. A standalone binary built from source needs the local resources supplied by the packaging process. See [Build from source](/en/developer/build) and [Local AI](/en/guide/local-ai).

## What can I do about stuttering preview? {#preview-performance}

Set the player to the smooth preview mode (流畅). OneCut prepares lower-resolution proxies for eligible clips in the background. Exports still decode the originals. The Ubuntu launcher defaults to CPU rendering. On a desktop with OpenGL, try `TANGO_RENDERER=gpu onecut`.

## Does OneCut upload media or AI results? {#privacy}

Media, drafts, and exports stay on your computer. Speech recognition, person cutout, and noise reduction run locally. You can edit and export offline once the app and models are installed.
