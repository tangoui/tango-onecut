"""Verify the phase 0 fixtures and measurements using FFmpeg CLI readback."""

import array
import csv
import itertools
import json
import math
import operator
import statistics
import subprocess
import sys
from pathlib import Path

WIDTH, HEIGHT, FPS, RATE = 1920, 1080, 30, 48000


def command(*args):
    return subprocess.check_output(args)


def assert_value(label, actual, expected):
    if actual != expected:
        raise ValueError(f"{label}: expected {expected}, got {actual}")


def probe(path, *args):
    return json.loads(command("ffprobe", "-v", "error", *args, "-of", "json", str(path)))


def ffmpeg(path, *args):
    return command("ffmpeg", "-v", "error", "-i", str(path), *args, "-")


def rows(path):
    with path.open(newline="") as source:
        return list(csv.DictReader(source))


def p95(values):
    return sorted(values)[math.ceil(0.95 * len(values)) - 1]


def verify_seek(dirpath, codec):
    source = dirpath / f"source-{codec}.mp4"
    frames = probe(source, "-select_streams", "v:0", "-show_frames",
                   "-show_entries", "frame=best_effort_timestamp_time,key_frame")
    (dirpath / f"probe-{codec}-frames.json").write_text(json.dumps(frames, indent=2) + "\n")
    timestamps = [round(float(frame["best_effort_timestamp_time"]) * 1e6)
                  for frame in frames["frames"]]
    linear = rows(dirpath / f"linear-{codec}.csv")
    seeks = rows(dirpath / f"seek-{codec}.csv")
    assert_value(f"{codec} seek count", len(seeks), 120)
    assert_value(f"{codec} sequential count", len(linear), 360)
    assert_value(f"{codec} ffprobe vs sequential PTS", timestamps,
                 [int(row["pts_us"]) for row in linear])
    for row in seeks:
        index = int(row["expected_frame"])
        upper = timestamps[index + 1] if index + 1 < len(timestamps) else 12_000_000
        if not timestamps[index] <= int(row["target_us"]) < upper:
            raise ValueError(f"target {row['target_us']} is outside expected frame {index}")
        assert_value("random vs linear PTS", int(row["actual_pts_us"]), timestamps[index])
        assert_value("random vs linear SHA-256", row["sha256"], linear[index]["sha256"])
    timings = [int(row["ns"]) / 1e6 for row in seeks]
    return {
        "match": len(seeks),
        "median_ms": statistics.median(timings),
        "p95_ms": p95(timings),
        "linear_fps": len(linear) * 1e9 / sum(int(row["ns"]) for row in linear),
    }


def preview_metrics(dirpath, prefix):
    frames = rows(dirpath / f"{prefix}-frames.csv")
    usage = rows(dirpath / f"{prefix}-cpu.csv")
    costs = [int(row["render_ns"]) / 1e6 for row in frames if row["skipped"] == "false"]
    misses = sum(row["missed"] == "true" for row in frames)
    wall = sum(int(row["wall_ns"]) for row in usage)
    return {
        "frames": len(frames),
        "misses": misses,
        "miss_percent": misses * 100 / len(frames),
        "render_p95_ms": p95(costs),
        "core_percent": sum(int(row["cpu_ns"]) for row in usage) * 100 / wall,
        "runs": [{**row, "core_percent": int(row["cpu_ns"]) * 100 / int(row["wall_ns"])}
                 for row in usage],
    }


def verify_export(dirpath, meta):
    path = dirpath / "timeline.mp4"
    container = probe(path, "-show_streams", "-show_format", "-count_frames")
    packets = probe(path, "-show_packets", "-show_entries",
                    "packet=stream_index,pts_time,dts_time,duration_time,side_data_list")
    (dirpath / "probe-export.json").write_text(json.dumps(container, indent=2) + "\n")
    (dirpath / "probe-export-packets.json").write_text(json.dumps(packets, indent=2) + "\n")
    v, a = container["streams"]
    assert_value("video", (v["codec_name"], v["width"], v["height"], v["r_frame_rate"]),
                 ("h264", WIDTH, HEIGHT, "30/1"))
    assert_value("read video frames", int(v["nb_read_frames"]), meta["frames"])
    assert_value("audio", (a["codec_name"], a["sample_rate"], a["channels"]),
                 ("aac", str(RATE), 2))
    for item in (v, a, container["format"]):
        if abs(float(item["duration"]) - meta["duration_s"]) > 1 / FPS:
            raise ValueError(f"track or container duration: {item['duration']}")
        assert_value("start time", float(item["start_time"]), 0)
    video_packets = [p for p in packets["packets"] if p["stream_index"] == v["index"]]
    for frame, packet in enumerate(video_packets):
        if abs(float(packet["pts_time"]) - frame / FPS) > 1e-6:
            raise ValueError(f"unexpected video PTS {packet['pts_time']} at frame {frame}")
    return {"frames": len(video_packets), "frame_rate": v["avg_frame_rate"],
            "video_duration_s": float(v["duration"]), "audio_duration_s": float(a["duration"]),
            "container_duration_s": float(container["format"]["duration"]),
            "wall_s": meta["wall_ns"] / 1e9, "relative_to_realtime": meta["duration_s"] * 1e9 / meta["wall_ns"]}


def sync_metrics(dirpath, meta):
    path = dirpath / "timeline.mp4"
    video = ffmpeg(path, "-an", "-vf", "crop=64:48:1760:60,scale=2:2,format=gray", "-f", "rawvideo")
    assert_value("marker samples", len(video), meta["frames"] * 4)
    flashes = [i for i in range(meta["frames"]) if max(video[i * 4:i * 4 + 4]) > 180]
    assert_value("decoded flash frames", flashes,
                 [i for frame in meta["flash_frames"] for i in range(frame, frame + 3)])
    raw = ffmpeg(path, "-vn", "-ac", "1", "-ar", str(RATE), "-f", "s16le")
    pcm = array.array("h")
    pcm.frombytes(raw)
    heard = [i for i, value in enumerate(pcm) if abs(value) > 7900]
    starts = [sample for prev, sample in itertools.pairwise([-RATE] + heard)
              if sample - prev > RATE // 20]
    assert_value("audio cue count", len(starts), len(meta["flash_frames"]))
    result = []
    for frame, sample in zip(meta["flash_frames"], starts):
        offset_ms = (sample / RATE - frame / FPS) * 1000
        if abs(offset_ms) > 1000 / FPS:
            raise ValueError(f"audio vs video sync offset {offset_ms:.2f} ms at {frame}")
        result.append({"frame": frame, "video_pts_s": frame / FPS,
                       "audio_sample": sample, "audio_minus_video_ms": offset_ms})
    return result


def pixel_metrics(dirpath, meta):
    preencode = rows(dirpath / "preencode.csv")
    assert_value("compared frames", [int(row["frame"]) for row in preencode], meta["samples"])
    assert_value("equal pre-encode frame hashes", all(row["match"] == "true" for row in preencode), True)
    selection = "+".join(f"eq(n\\,{n})" for n in meta["samples"])
    filtered = f"select={selection},scale=flags=bilinear:in_color_matrix=bt709:in_range=tv:out_range=pc"
    video = ffmpeg(dirpath / "timeline.mp4", "-an", "-vf", filtered, "-fps_mode", "passthrough",
                   "-pix_fmt", "bgra", "-f", "rawvideo")
    size = WIDTH * HEIGHT * 4
    assert_value("decoded pixel bytes", len(video), size * len(meta["samples"]))
    result = []
    for i, frame in enumerate(meta["samples"]):
        reference = (dirpath / f"preview-{frame:03d}.bgra").read_bytes()
        assert_value("reference pixel bytes", len(reference), size)
        actual = video[i * size:(i + 1) * size]
        histogram = [0] * 256
        different_pixels = 0
        for offset in (0, 1, 2):
            for diff in map(operator.sub, actual[offset::4], reference[offset::4]):
                histogram[abs(diff)] += 1
        for b, g, r in zip((a != b for a, b in zip(actual[0::4], reference[0::4])),
                           (a != b for a, b in zip(actual[1::4], reference[1::4])),
                           (a != b for a, b in zip(actual[2::4], reference[2::4]))):
            different_pixels += b or g or r
        n = WIDTH * HEIGHT * 3
        mae = sum(k * count for k, count in enumerate(histogram)) / n
        mse = sum(k * k * count for k, count in enumerate(histogram)) / n
        result.append({"frame": frame, "mae": mae, "mse": mse, "psnr_db": 10 * math.log10(255**2 / mse),
                       "max_channel_error": max(k for k, count in enumerate(histogram) if count),
                       "different_pixels": different_pixels, "channel_error_histogram": histogram})
    return result


def main(dirpath):
    meta = json.loads((dirpath / "export.json").read_text())
    summary = {
        "seek": {codec: verify_seek(dirpath, codec) for codec in ("h264", "hevc")},
        "preview": preview_metrics(dirpath, "preview"),
        "export": verify_export(dirpath, meta),
        "sync": sync_metrics(dirpath, meta),
        "pixels": pixel_metrics(dirpath, meta),
    }
    if (dirpath / "tango-preview-frames.csv").exists():
        summary["tango_offscreen"] = preview_metrics(dirpath, "tango-preview")
    (dirpath / "summary.json").write_text(json.dumps(summary, indent=2) + "\n")
    print(json.dumps({**summary, "pixels": [{k: v for k, v in row.items() if k != "channel_error_histogram"}
                                           for row in summary["pixels"]]}, indent=2))


if __name__ == "__main__":
    main(Path(sys.argv[1]))
