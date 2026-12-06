"""Measure generated subtitles, composed readback and mask timing."""

import array
import csv
import json
import math
import re
import statistics
import subprocess
import sys
from pathlib import Path


def run(*args):
    return subprocess.check_output(args)


def media(path, *args):
    return run("ffmpeg", "-v", "error", "-i", str(path), *args, "-")


def dist(a, b):
    row = list(range(len(b) + 1))
    for i, x in enumerate(a, 1):
        next_row = [i]
        for j, y in enumerate(b, 1):
            next_row.append(min(next_row[-1] + 1, row[j] + 1, row[j - 1] + (x != y)))
        row = next_row
    return row[-1]


def voice_bounds(path):
    pcm = array.array("h")
    pcm.frombytes(media(path, "-vn", "-ac", "1", "-ar", "48000", "-f", "s16le"))
    windows = []
    for offset in range(0, len(pcm) - 959, 960):
        block = pcm[offset:offset + 960]
        rms = math.sqrt(sum(v * v for v in block) / len(block)) / 32768
        if rms > 0.007:
            windows.append(offset)
    if not windows:
        raise ValueError(f"no speech found in {path}")
    return windows[0] / 48000, (windows[-1] + 960) / 48000, len(pcm) / 48000


def subtitle_eval(root, directory, lang):
    data = json.loads((directory / "recognition.json").read_text())
    captions = data["Caption"]
    text = " ".join(line["Text"] for line in captions)
    if lang == "en":
        expected = ("The first quiet pause is easy to hear. "
                    "The short pause keeps the sentence natural. "
                    "The final sentence stays in the edited video.")
        tokenize = lambda s: re.findall(r"[a-z]+", s.lower())
        lead, gaps = .5, [1.2, .2, .6]
    else:
        expected = "今天我們測試本地字幕。停頓前後的聲音都要保留。"
        tokenize = lambda s: [c for c in s if "\u3400" <= c <= "\u9fff"]
        lead, gaps = .3, [.8, .4]
    references, start = [], lead
    for letter, gap in zip("abc", gaps):
        a, b, duration = voice_bounds(root / f"{lang}-{letter}.aiff")
        references.append((start + a, start + b))
        start += duration + gap
    times = [(line["Start"] / 30, line["End"] / 30) for line in captions]
    grouped = {}
    for a, b in references:
        selected = max(range(len(times)), key=lambda i: max(0, min(b, times[i][1]) - max(a, times[i][0])))
        group = grouped.setdefault(selected, [])
        group.append((a, b))
    timing = {}
    for i, utterances in grouped.items():
        a, b = times[i]
        timing[str(i + 1)] = {"utterances": len(utterances),
                              "start_delta_ms": 1000 * (a - utterances[0][0]),
                              "stop_delta_ms": 1000 * (b - utterances[-1][1])}
    tokens = tokenize(expected)
    edits = dist(tokens, tokenize(text))
    return {"reference": expected, "recognized": text, "edit_distance": edits,
            "reference_units": len(tokens), "error_rate": edits / len(tokens),
            "elapsed_ms": data["ElapsedMS"], "timing": timing}


def matte_eval(directory):
    path = directory / "composite.mp4"
    info = json.loads(run("ffprobe", "-v", "error", "-show_streams", "-of", "json", str(path)))
    assert (info["streams"][0]["codec_name"], info["streams"][0]["nb_frames"]) == ("h264", "90")
    pngs = sorted(directory.glob("frame-*.png"))
    selector = "+".join(f"eq(n\\,{int(p.stem[-3:])})" for p in pngs)
    filters = "scale=480:270:in_color_matrix=bt709:in_range=tv:out_range=pc"
    decoded = media(path, "-an", "-vf", f"select={selector},{filters}", "-fps_mode", "passthrough",
                    "-pix_fmt", "rgb24", "-f", "rawvideo")
    stride = 480 * 270 * 3
    assert len(decoded) == stride * len(pngs) and len(pngs) == 7
    psnr, differences = [], []
    for i, png in enumerate(pngs):
        original = media(png, "-vf", "scale=480:270", "-pix_fmt", "rgb24", "-f", "rawvideo")
        got = decoded[i * stride:(i + 1) * stride]
        def dot(x, y):
            return got[(x + y * 480) * 3:(x + y * 480) * 3 + 3]
        background = dot(20, 20)
        assert background[0] < 75 and background[1] > 140 and background[2] > 145
        foreground = dot(225, 88)
        assert sum(abs(a - b) for a, b in zip(foreground, background)) > 90
        differences.append(list(background) + list(foreground))
        mse = sum((a - b) ** 2 for a, b in zip(original, got)) / stride
        psnr.append(10 * math.log10(255**2 / max(mse, 1e-12)))
    with (directory / "mask.csv").open() as file:
        rows = list(csv.DictReader(file))
    mean_delta = [float(row["mean_delta"]) for row in rows[1:]]
    soft = [float(row["soft_fraction"]) for row in rows]
    assert len(rows) == 90 and max(mean_delta) < .06
    return {"mask_frames": len(rows), "adjacent_mean_alpha_delta": statistics.mean(mean_delta),
            "adjacent_max_alpha_delta": max(mean_delta), "soft_edge_mean_fraction": statistics.mean(soft),
            "decoded_min_psnr_db_480x270": min(psnr), "decoded_background_and_foreground_rgb": differences}


if __name__ == "__main__":
    root, english, chinese, matte = (Path(x) for x in sys.argv[1:])
    result = {"english": subtitle_eval(root, english, "en"), "chinese": subtitle_eval(root, chinese, "zh"),
              "matte": matte_eval(matte)}
    print(json.dumps(result, indent=2, ensure_ascii=False))
