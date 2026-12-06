"""Independent FFmpeg picture, format, mix and long-sync checks."""

import array
import itertools
import json
import math
import operator
import subprocess
import sys
from pathlib import Path

RATE = 48000
FPS = 30


def run(*args):
    return subprocess.check_output(args)


def require(test, detail):
    if not test:
        raise ValueError(detail)


def probe(path):
    return json.loads(run("ffprobe", "-v", "error", "-show_streams", "-show_format", "-of", "json", str(path)))


def decode(path, *args):
    return run("ffmpeg", "-v", "error", "-i", str(path), *args, "-")


def format_check(path, size, length):
    p = probe(path)
    video, audio = p["streams"]
    require((video["codec_name"], video["width"], video["height"], video["avg_frame_rate"], int(video["nb_frames"]))
            == ("h264", *size, "30/1", length), f"{path}: video metadata {video}")
    require((audio["codec_name"], audio["sample_rate"], audio["channels"]) == ("aac", "48000", 2),
            f"{path}: audio format")
    require(all(abs(float(s["duration"]) - length / FPS) <= 1 / FPS for s in (video, audio)), f"{path}: duration")
    return p


def samples(path):
    pcm = array.array("h")
    pcm.frombytes(decode(path, "-vn", "-ac", "2", "-ar", str(RATE), "-f", "s16le"))
    return pcm


def phase3_sample(directory, size):
    target = directory / "export.mp4"
    data = format_check(target, size, 300)
    (directory / "ffprobe.json").write_text(json.dumps(data, indent=2) + "\n")
    selected = sorted(directory.glob("frame-*.png"))
    frames = [int(path.stem.split("-")[-1]) for path in selected]
    require(len(frames) == 10, "expected ten preview frames")
    mux_filter = "+".join(f"eq(n\\,{frame})" for frame in frames)
    rgb = decode(target, "-an", "-vf", f"select={mux_filter},scale=in_color_matrix=bt709:in_range=tv:out_range=pc",
                 "-fps_mode", "passthrough", "-pix_fmt", "rgb24", "-f", "rawvideo")
    stride = size[0] * size[1] * 3
    require(len(rgb) == len(frames) * stride, "sample frame count")
    metrics = []
    for i, (frame, png) in enumerate(zip(frames, selected)):
        before = decode(png, "-pix_fmt", "rgb24", "-f", "rawvideo")
        actual = rgb[i * stride:(i + 1) * stride]
        histogram = [0] * 256
        for d in map(operator.sub, actual, before):
            histogram[abs(d)] += 1
        mse = sum(n * x * x for x, n in enumerate(histogram)) / stride
        mae = sum(n * x for x, n in enumerate(histogram)) / stride
        metrics.append({"frame": frame, "mae": mae, "psnr_db": 10 * math.log10(255**2 / max(mse, 1e-9)),
                        "max_error": max(i for i, count in enumerate(histogram) if count)})

    pcm = samples(target)
    def tone(frequency, begin, end, channel=0):
        section = pcm[round(begin * RATE) * 2 + channel:round(end * RATE) * 2:2]
        t = 2 * math.pi * frequency / RATE
        a = sum(s * math.sin(i * t) for i, s in enumerate(section))
        b = sum(s * math.cos(i * t) for i, s in enumerate(section))
        return 2 * math.hypot(a, b) / (32768 * len(section))

    mix = {key: tone(777, lo, hi) for key, lo, hi in
           [("before", 3.3, 3.7), ("fade_in", 4.02, 4.12), ("steady", 4.6, 5.3),
            ("fade_out", 5.88, 5.98), ("after", 6.3, 6.7)]}
    mix["muted_pip_660_hz"] = tone(660, 2.5, 3.2, 1)
    mix["main_after_660_hz"] = tone(660, 6.2, 6.7, 1)
    require(.035 <= mix["steady"] <= .055, f"music at 50% {mix}")
    require(max(mix["before"], mix["after"], mix["muted_pip_660_hz"]) < .004, f"mix bleed {mix}")
    require(mix["main_after_660_hz"] > .09, f"missing main audio {mix}")
    require(max(mix["fade_in"], mix["fade_out"]) < mix["steady"] * .4, f"audio fade {mix}")
    return {"frames": metrics, "audio_gain": mix}


def long_sync(path):
    format_check(path, (1280, 720), 5400)
    pictures = decode(path, "-an", "-vf", "crop=180:100:965:55,scale=2:2,format=gray", "-f", "rawvideo")
    flashes = [i // 4 for i in range(0, len(pictures), 4) if max(pictures[i:i + 4]) > 200]
    starts = [x for prev, x in itertools.pairwise([-10] + flashes) if x - prev > 1]
    require(starts == [30, 2700, 5340], f"visual sync markers {starts}")
    sound = samples(path)[0::2]
    loud = [i for i, sample in enumerate(sound) if abs(sample) >= 6000]
    onsets = [i for prev, i in itertools.pairwise([-RATE] + loud) if i - prev > RATE // 10]
    require(len(onsets) == 3, f"audio sync markers {onsets}")
    offsets = [1000 * (s / RATE - f / FPS) for f, s in zip(starts, onsets)]
    require(max(map(abs, offsets)) <= 1000 / FPS, f"long sync offset {offsets}")
    return dict(zip((str(x / FPS) for x in starts), offsets))


def main(root, wide, tall):
    result = {"wide": phase3_sample(wide, (1920, 1080)),
              "tall": phase3_sample(tall, (1080, 1920))}
    for ratio, widths in {"16:9": [(1280, 720), (1920, 1080)], "9:16": [(720, 1280), (1080, 1920)],
                          "1:1": [(720, 720), (1080, 1080)], "4:3": [(960, 720), (1440, 1080)]}.items():
        for short, size in zip((720, 1080), widths):
            format_check(root / f"format-{ratio}-{short}.mp4", size, 12)
    result["sync_180s_ms"] = long_sync(root / "sync-180s.mp4")
    (root / "verification.json").write_text(json.dumps(result, indent=2) + "\n")
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main(*(Path(x) for x in sys.argv[1:]))
