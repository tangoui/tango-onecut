"""Verify phase 1 export after running TestNativeDraftWorkflow."""

import array
import csv
import itertools
import json
import math
import statistics
import subprocess
import sys
from pathlib import Path

FPS, RATE = 30, 48000


def command(*args):
    return subprocess.check_output(args)


def probe(path):
    return json.loads(command("ffprobe", "-v", "error", "-show_streams",
                              "-count_frames", "-show_format", "-of", "json", str(path)))


def decode(path, *args):
    return command("ffmpeg", "-v", "error", "-i", str(path), *args, "-")


def require(condition, message):
    if not condition:
        raise ValueError(message)


def metrics(rows, field):
    ns = sorted(int(row[field]) for row in rows)
    return {"p50_ms": statistics.median(ns) / 1e6,
            "p95_ms": ns[math.ceil(.95 * len(ns)) - 1] / 1e6}


def seek_metrics(report):
    rows = []
    filenames = ["seek.csv"]
    if (report / "seek-metal.csv").exists():
        filenames.append("seek-metal.csv")
    for name in filenames:
        with (report / name).open() as f:
            rows.extend(csv.DictReader(f))
    out = {}
    key = lambda row: (row["codec"], row["mode"])
    for (codec, mode), group in itertools.groupby(sorted(rows, key=key), key=key):
        samples = list(group)
        require(len(samples) == 120 and all(row["hash_match"] == "true" for row in samples),
                f"missing or incorrect frames for {codec} {mode}")
        out.setdefault(codec, {})[mode] = {"frames": len(samples),
                                           "seek": metrics(samples, "seek_ns"),
                                           "open": metrics(samples, "open_ns")}
    expected_modes = 9 if len(filenames) == 2 else 7
    require(all(len(modes) == expected_modes for modes in out.values()) and len(out) == 2, "missing seek modes")
    return out


def video_markers(path, expected):
    raw = decode(path, "-an", "-vf", "crop=64:48:1730:60,scale=2:2,format=gray",
                 "-fps_mode", "passthrough", "-f", "rawvideo")
    markers = [i // 4 for i in range(0, len(raw), 4) if max(raw[i:i + 4]) > 180]
    require(markers == expected, f"video markers: {markers}, expected {expected}")
    return markers


def audio_markers(path, expected):
    pcm = array.array("h")
    pcm.frombytes(decode(path, "-vn", "-ac", "2", "-ar", str(RATE), "-f", "s16le"))
    left, right = pcm[0::2], pcm[1::2]
    require(max(map(abs, right)) > 1200 and max(map(abs, right)) < 6000, "right channel changed")
    heard = [i for i, value in enumerate(left) if abs(value) >= 8000]
    starts = [sample for prev, sample in itertools.pairwise([-RATE] + heard)
              if sample - prev > RATE // 10]
    require(len(starts) == len(expected), f"audio marker count {starts}")
    offsets = []
    for frame, sample in zip(expected, starts):
        delta = (sample / RATE - frame / FPS) * 1000
        require(abs(delta) <= 1000 / FPS, f"audio marker at frame {frame} drifts by {delta} ms")
        offsets.append({"frame": frame, "audio_sample": sample, "audio_minus_video_ms": delta})
    return offsets


def frames(path, indices):
    selector = "+".join(f"eq(n\\,{n})" for n in indices)
    raw = decode(path, "-an", "-vf", f"select={selector},scale=320:180:flags=bilinear,format=rgb24",
                 "-fps_mode", "passthrough", "-f", "rawvideo")
    stride = 320 * 180 * 3
    require(len(raw) == len(indices) * stride, "unexpected decoded frame count")
    return [raw[i:i + stride] for i in range(0, len(raw), stride)]


def verify(report, workflow):
    source = report / "source-with-audio.mov"
    target = workflow / "rough-cut.mp4"
    original, result = probe(source), probe(target)
    (report / "ffprobe-source.json").write_text(json.dumps(original, indent=2) + "\n")
    (report / "ffprobe-export.json").write_text(json.dumps(result, indent=2) + "\n")
    require(float(original["streams"][0]["start_time"]) == .5, "fixture lacks offset")
    require(original["streams"][1]["sample_rate"] == "44100", "fixture lacks resampling")
    v, a = result["streams"]
    require((v["codec_name"], v["width"], v["height"], v["avg_frame_rate"], v["nb_read_frames"])
            == ("h264", 1920, 1080, "30/1", "210"), "video properties")
    require((a["codec_name"], a["sample_rate"], a["channels"]) == ("aac", "48000", 2), "audio properties")
    for stream in (v, a):
        require(float(stream["start_time"]) == 0 and float(stream["duration"]) == 7, "stream timing")
    require(float(result["format"]["duration"]) == 7, "container duration")
    source_indices = [0, 30, 58, 59, 120, 121, 150, 240, 269]
    result_indices = [0, 30, 58, 59, 60, 61, 90, 180, 209]
    cut = []
    for src_num, dst_num, src, dst in zip(source_indices, result_indices,
                                           frames(source, source_indices), frames(target, result_indices)):
        mse = sum((b - a) ** 2 for a, b in zip(src, dst)) / len(src)
        psnr = 10 * math.log10(255 ** 2 / max(mse, 1e-9))
        require(psnr > 35, f"export frame {dst_num} does not match source frame {src_num}: {psnr}")
        cut.append({"source_frame": src_num, "export_frame": dst_num, "psnr_db_320x180": psnr})
    flashes = video_markers(target, [30, 31, 32, 90, 91, 92, 180, 181, 182])
    out = {"cut_readback": cut, "video_flash_frames": flashes, "audio_sync": audio_markers(target, [30, 90, 180])}
    if (report / "seek.csv").exists():
        out["seek"] = seek_metrics(report)
    (report / "summary.json").write_text(json.dumps(out, indent=2) + "\n")
    print(json.dumps(out, indent=2))


if __name__ == "__main__":
    verify(Path(sys.argv[1]), Path(sys.argv[2]))
