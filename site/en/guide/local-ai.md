# Local AI

Open **AI Tools** (AI 工具) for caption and lyric recognition, pause and verbal-slip detection, and person cutout. Speech recognition runs through the local whisper.cpp engine and verified multilingual Whisper tiny weights. The recognition language can be Chinese or English.

## Generate captions {#generate-captions}

In the captions tool, choose the language and run **Recognize captions** (识别字幕). Review and edit text and timing on the caption track. You can import `.srt` or `.lrc`, export a separate SRT, or burn captions into a video.

## Remove pauses and verbal slips {#remove-pauses-and-slips}

Run **Detect pauses** (检测停顿) or **Detect verbal slips** (检测口误) in the respective tab. Candidate ranges can include filler words and repeated speech. Listen to the surrounding audio, select the ranges you want to remove, and apply the edit. Play through the resulting cuts and undo if needed.

## Recognize lyrics {#recognize-lyrics}

Run **Recognize lyrics** (识别歌词) in the lyrics tab. The result appears on a dedicated lyrics track. Check the wording and timing against the source because background music and mixing can affect recognition.

## Engine and models {#engine-and-models}

The candidate installers include the local engine and default speech weights. Open **AI Tools → Resources** (AI 工具 → 资源) to check their status or import a model manifest. OneCut checks the file size and SHA-256 against the verified multilingual Whisper tiny weights. The person cutout backend differs by OS. See [Architecture](/en/developer/architecture).
