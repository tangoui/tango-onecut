# Export

Choose **Export** (导出) in the top-right corner, then choose video, audio, or captions. OneCut renders video from the original media.

## Video settings {#video-settings}

| Setting | Options |
| --- | --- |
| Container | MP4, MOV |
| Codec | H.264, HEVC (H.265, when an encoder is available) |
| Resolution | Match draft, 480p, 720p, 1080p, 2K, 4K |
| Frame rate | 24, 25, 30, 50, 60 fps |
| Bitrate | Low, recommended, high, custom (kbps) |
| Captions | Optional burn-in |

Resolution follows the aspect ratio. A 16:9 video at 1080p is 1920×1080, while 9:16 at 1080p is 1080×1920. The export panel checks whether HEVC works at the current settings. Choose H.264 if the system or driver reports HEVC as unavailable.

## Cover {#cover}

Move the playhead to the frame you want and use the current frame as the cover. You can also import a JPG, JPEG, or PNG. MP4 exports embed the cover and save a separate JPG.

![OneCut export panel showing a color-bar cover preview, MP4 format, 30 fps, and H.264 encoding](/images/onecut-export.webp)

*Actual export dialog with the cover preview on the left and format and codec settings on the right.*

## Audio and captions only {#audio-and-subtitles}

- Export compressed AAC in an M4A container or export WAV.
- If the draft contains captions, export a separate SRT. To include them in the picture, choose video and enable caption burn-in.
