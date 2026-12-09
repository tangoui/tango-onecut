package edit

import (
	"bytes"

	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"onecut/internal/core/apptext"
)

const MaxSubtitleFile = 8 << 20

var (
	srtClock = regexp.MustCompile(`^([0-9]{2,}):([0-5][0-9]):([0-5][0-9])[,.]([0-9]{3})$`)
	lrcClock = regexp.MustCompile(`^\[([0-9]{1,4}):([0-5][0-9])(?:[.:]([0-9]{1,3}))?\]`)
	lrcTag   = regexp.MustCompile(`^\[([a-zA-Z]+):([^\]]*)\]$`)
)

type subtitleCue struct {
	start, end int
	text       string
}

func ParseCaptions(data []byte, extension string, length int) ([]Caption, error) {
	if len(data) > MaxSubtitleFile || length <= 0 || length > MaxFrames {
		return nil, apptext.Error("字幕文件过大或时间线为空")
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(data) {
		decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(data)
		if err != nil || bytes.Contains(decoded, []byte("\ufffd")) {
			return nil, apptext.Error("字幕编码无效，请使用 UTF-8 或 GBK")
		}
		data = decoded
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, apptext.Error("字幕包含无效字符")
	}
	lines := strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(data)), "\n")
	var cues []subtitleCue
	var err error
	switch strings.ToLower(extension) {
	case ".srt":
		cues, err = parseSRT(lines)
	case ".lrc":
		cues, err = parseLRC(lines, (length*1000+FPS-1)/FPS)
	default:
		return nil, apptext.Error("请选择 SRT 或 LRC 字幕文件")
	}
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(cues, func(a, b subtitleCue) int { return a.start - b.start })
	out := make([]Caption, 0, len(cues))
	for _, cue := range cues {
		start := (max(0, cue.start)*FPS + 500) / 1000
		end := min(length, (max(0, cue.end)*FPS+500)/1000)
		if end <= start {
			continue
		}
		if len(cue.text) > 8192 || len(out) > 0 && start < out[len(out)-1].End {
			return nil, apptext.Error("字幕时间重叠或字幕文字无效")
		}
		out = append(out, Caption{Start: start, End: end, Text: cue.text})
	}
	if len(out) == 0 {
		return nil, apptext.Error("时间线内没有字幕")
	}
	return out, nil
}

func parseSRT(lines []string) ([]subtitleCue, error) {
	var cues []subtitleCue
	for i := 0; i < len(lines); {
		if strings.TrimSpace(lines[i]) == "" {
			i++
			continue
		}
		line := i + 1
		if _, err := strconv.ParseUint(strings.TrimSpace(lines[i]), 10, 32); err == nil {
			i++
		}
		var start, end int
		valid := false
		if i < len(lines) {
			a, b, ok := strings.Cut(lines[i], "-->")
			if tail := strings.Fields(b); ok && len(tail) > 0 {
				start = subtitleMS(srtClock.FindStringSubmatch(strings.TrimSpace(a)))
				end = subtitleMS(srtClock.FindStringSubmatch(tail[0]))
				valid = start >= 0 && end > start
			}
			i++
		}
		first := i
		for i < len(lines) && strings.TrimSpace(lines[i]) != "" {
			i++
		}
		if !valid || i == first || len(cues) == MaxItems {
			return nil, apptext.Errorf("SRT 第 %d 行的字幕无效", line)
		}
		cues = append(cues, subtitleCue{start, end, strings.TrimSpace(strings.Join(lines[first:i], "\n"))})
	}
	return cues, nil
}

func parseLRC(lines []string, length int) ([]subtitleCue, error) {
	var cues []subtitleCue
	offset := 0
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if tag := lrcTag.FindStringSubmatch(line); tag != nil {
			if strings.EqualFold(tag[1], "offset") {
				n, err := strconv.ParseInt(strings.TrimSpace(tag[2]), 10, 32)
				if err != nil || n < -43_200_000 || n > 43_200_000 {
					return nil, apptext.Errorf("LRC 第 %d 行的偏移量无效", i+1)
				}
				offset = int(n)
			}
			continue
		}
		first := len(cues)
		for stamp := lrcClock.FindStringSubmatch(line); stamp != nil; stamp = lrcClock.FindStringSubmatch(line) {
			at := subtitleMS(stamp)
			if len(cues) == MaxItems || at < 0 {
				return nil, apptext.Errorf("LRC 第 %d 行的时间或字幕条数无效", i+1)
			}
			cues = append(cues, subtitleCue{start: at})
			line = line[len(stamp[0]):]
		}
		line = strings.TrimSpace(line)
		if len(cues) == first || strings.HasPrefix(line, "[") && len(line) > 1 && line[1] >= '0' && line[1] <= '9' {
			return nil, apptext.Errorf("LRC 第 %d 行的时间无效", i+1)
		}
		for j := first; j < len(cues); j++ {
			cues[j].text = line
		}
	}
	slices.SortStableFunc(cues, func(a, b subtitleCue) int { return a.start - b.start })
	merged := cues[:0]
	for _, cue := range cues {
		cue.start += offset
		if n := len(merged); n > 0 && merged[n-1].start == cue.start {
			if cue.text != "" && cue.text != merged[n-1].text {
				merged[n-1].text = strings.TrimSpace(merged[n-1].text + "\n" + cue.text)
				if len(merged[n-1].text) > 8192 {
					return nil, apptext.Error("LRC 同一时间的歌词过长")
				}
			}
			continue
		}
		merged = append(merged, cue)
	}
	for i := range merged {
		merged[i].end = length
		if i+1 < len(merged) {
			merged[i].end = merged[i+1].start
		}
	}
	return slices.DeleteFunc(merged, func(c subtitleCue) bool { return c.text == "" }), nil
}

func subtitleMS(groups []string) int {
	if groups == nil {
		return -1
	}
	seconds := 0
	for _, group := range groups[1 : len(groups)-1] {
		n, err := strconv.ParseUint(group, 10, 16)
		if err != nil {
			return -1
		}
		seconds = seconds*60 + int(n)
		if seconds > 43_200 {
			return -1
		}
	}
	fraction := groups[len(groups)-1]
	ms, _ := strconv.Atoi(fraction + strings.Repeat("0", 3-len(fraction)))
	return seconds*1000 + ms
}

func (h *History) ShiftCaptions(frames int) bool {
	if frames == 0 || frames < -MaxFrames || frames > MaxFrames {
		return false
	}
	lines := slices.Clone(h.current.Captions)
	for i := range lines {
		lines[i].Start += frames
		lines[i].End += frames
	}
	return h.ReplaceCaptions(lines)
}
