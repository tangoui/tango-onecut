"""Check the exported phase 2 picture and sound against both input assets."""

import array
import bisect
import json
import math
import subprocess
import sys
from pathlib import Path

FPS = 30
RATE = 48000
PIXELS = 320 * 180 * 3


def command(*args):
    return subprocess.check_output(args)


def probe(path, *args):
    return json.loads(command("ffprobe", "-v", "error", *args, "-of", "json", str(path)))


def decode(path, *args):
    return command("ffmpeg", "-v", "error", "-i", str(path), *args, "-")


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def frame_pts(path):
    data = probe(path, "-select_streams", "v:0", "-show_frames",
                 "-show_entries", "frame=best_effort_timestamp_time")
    values = [float(f["best_effort_timestamp_time"]) for f in data["frames"]]
    return values[0], [v - values[0] for v in values]


def frame_images(path, indices):
    indices = sorted(set(indices))
    select = "+".join(f"eq(n\\,{i})" for i in indices)
    raw = decode(path, "-an", "-vf", f"select={select},scale=320:180:flags=bilinear,format=rgb24",
                 "-fps_mode", "passthrough", "-f", "rawvideo")
    require(len(raw) == len(indices) * PIXELS, "decoded frame count")
    return {n: raw[i * PIXELS:(i + 1) * PIXELS] for i, n in enumerate(indices)}


def audio(path):
    pcm = array.array("h")
    pcm.frombytes(decode(path, "-vn", "-ac", "2", "-ar", str(RATE), "-f", "s16le"))
    left, right = pcm[0::2], pcm[1::2]
    onsets = []
    prior = -RATE
    for n, sample in enumerate(left):
        if abs(sample) >= 8000:
            if n - prior > RATE // 10:
                onsets.append(n)
            prior = n
    require(len(onsets) == 2, f"unexpected audio markers {onsets}")
    expected = [30, 255]
    offsets = [1000 * (n / RATE - frame / FPS) for n, frame in zip(onsets, expected)]
    require(max(map(abs, offsets)) < 1000 / FPS, f"audio sync {offsets}")
    peaks = {}
    for label, first, stop in [("leading_gap", 1, 13), ("inner_gap", 92, 103), ("freeze", 138, 222)]:
        a, b = first * 1600, stop * 1600
        peaks[label] = max(max(map(abs, left[a:b])), max(map(abs, right[a:b])))
        require(peaks[label] < 80, f"{label} contains audio")
    def crossings(first, stop):
        channel = right[first * 1600:stop * 1600]
        return sum(a <= 0 < b for a, b in zip(channel, channel[1:])) * FPS / (stop - first)
    fundamental = [crossings(45, 75), crossings(230, 250)]
    require(abs(fundamental[0] - 440) < 10 and abs(fundamental[1] - 660) < 10,
            f"source stereo right-channel tones {fundamental}")
    return {"audio_cue_offsets_ms": offsets, "silent_peak_pcm16": peaks, "right_channel_hz": fundamental}


def verify(root, run):
    sources = [root / "source-a.mov", root / "source-b.mov"]
    target = run / "edit.mp4"
    container = probe(target, "-count_frames", "-show_streams", "-show_format")
    (root / "ffprobe-export.json").write_text(json.dumps(container, indent=2) + "\n")
    v, a = container["streams"]
    require((v["codec_name"], v["width"], v["height"], v["avg_frame_rate"], v["nb_read_frames"])
            == ("h264", 1920, 1080, "30/1", "285"), "video metadata")
    require((a["codec_name"], a["sample_rate"], a["channels"]) == ("aac", "48000", 2), "audio format")
    require(all(float(s["start_time"]) == 0 and float(s["duration"]) == 9.5 for s in (v, a)), "duration")
    pts = [frame_pts(s) for s in sources]
    require(pts[0][0] == 0.5 and pts[1][0] == .25 and len(pts[1][1]) == 144, "source start or VFR")
    require(len({round(b - a, 4) for a, b in zip(pts[1][1], pts[1][1][1:])}) > 1, "unequal PTS")
    maps = [(15, 0, 15), (30, 0, 30), (89, 0, 89), (105, 1, 0), (107, 1, 2),
            (134, 1, 29), (135, 1, 30), (160, 1, 30), (224, 1, 30),
            (225, 1, 30), (255, 1, 60), (284, 1, 89)]
    targets = [5, 14, 90, 97, 104] + [dst for dst, _, _ in maps]
    got = frame_images(target, targets)
    for i in [5, 14, 90, 97, 104]:
        require(max(got[i]) <= 3, f"gap frame {i} is not black")
    resolved = [(dst, source, grid, bisect.bisect_right(pts[source][1], (grid + .5) / FPS) - 1)
                for dst, source, grid in maps]
    src = [frame_images(s, [index for _, source, _, index in resolved if source == i])
           for i, s in enumerate(sources)]
    details = []
    for dst, source, grid, index in resolved:
        mse = sum((a - b) ** 2 for a, b in zip(got[dst], src[source][index])) / PIXELS
        psnr = 10 * math.log10(255 ** 2 / max(mse, 1e-9))
        require(psnr >= 33, f"frame {dst} source {source} frame {index} PSNR {psnr:.2f}")
        details.append({"output": dst, "source": "AB"[source], "source_grid": grid,
                        "source_index": index, "source_pts": pts[source][1][index], "psnr_db": psnr})
    flashes = decode(target, "-an", "-vf", "crop=64:48:1730:60,scale=2:2,format=gray",
                     "-fps_mode", "passthrough", "-f", "rawvideo")
    ons = [i // 4 for i in range(0, len(flashes), 4) if max(flashes[i:i + 4]) > 180]
    require(ons[:3] == [30, 31, 32] and ons[3] == 255, f"video markers {ons}")
    result = {"frames": v["nb_read_frames"], "duration_s": float(v["duration"]),
              "source_start_s": [p[0] for p in pts], "vfr_source_frames": len(pts[1][1]),
              "readback": details, "gap_frames": [5, 14, 90, 97, 104],
              "video_cue_frames": ons, **audio(target)}
    (root / "readback.json").write_text(json.dumps(result, indent=2) + "\n")
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    verify(Path(sys.argv[1]), Path(sys.argv[2]))
