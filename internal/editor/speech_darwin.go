//go:build darwin && cgo

package editor

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"yijian/internal/edit"
)

type modelFile struct {
	Path, SHA256 string
	Bytes        int64
}
type speechModel struct {
	Version, EngineLicense, WeightsLicense string
	Engine, Weights                        modelFile
}

func (m modelFile) verify(ctx context.Context) error {
	info, err := os.Stat(m.Path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || m.Bytes <= 0 || m.Bytes != info.Size() {
		return errors.New("本地模型文件大小不匹配")
	}
	sum, err := fileDigest(ctx, m.Path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(m.SHA256, hex.EncodeToString(sum[:])) {
		return errors.New("本地模型 SHA-256 不匹配")
	}
	return nil
}

func loadSpeechModel(ctx context.Context, path string) (*speechModel, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m speechModel
	if err = json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.Version == "" || m.EngineLicense == "" || m.WeightsLicense == "" {
		return nil, errors.New("模型清单缺少版本或许可")
	}
	for _, f := range []*modelFile{&m.Engine, &m.Weights} {
		if !filepath.IsAbs(f.Path) {
			f.Path = filepath.Join(filepath.Dir(path), f.Path)
		}
		if err := f.verify(ctx); err != nil {
			return nil, err
		}
	}
	return &m, nil
}

func speechHelper() string {
	if p := os.Getenv("YIJIAN_LOCAL_SPEECH"); p != "" {
		return p
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "yijian-local-speech")
}

func offlineCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	prefix := []string{"-p", "(version 1) (allow default) (deny network*)", path}
	return exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append(prefix, args...)...)
}

type timedText struct {
	Start, End float64
	Text       string
}

func recognize(ctx context.Context, wav, locale string, m *speechModel, progress func(float64)) ([]timedText, error) {
	if m != nil {
		if err := m.Engine.verify(ctx); err != nil {
			return nil, err
		}
		if err := m.Weights.verify(ctx); err != nil {
			return nil, err
		}
		prefix := filepath.Join(filepath.Dir(wav), "speech-result")
		language := strings.Split(locale, "-")[0]
		cmd := offlineCommand(ctx, m.Engine.Path, "-m", m.Weights.Path, "-f", wav, "-l", language, "-t", "4", "-oj", "-of", prefix, "-np")
		output, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, fmt.Errorf("Whisper 失败: %w (%s)", err, lastOutput(output))
		}
		data, err := os.ReadFile(prefix + ".json")
		if err != nil {
			return nil, err
		}
		var payload struct {
			Transcription []struct {
				Text    string
				Offsets struct{ From, To float64 }
			}
		}
		if err := json.Unmarshal(data, &payload); err != nil {
			return nil, err
		}
		lines := make([]timedText, 0, len(payload.Transcription))
		for _, row := range payload.Transcription {
			lines = append(lines, timedText{row.Offsets.From / 1000, row.Offsets.To / 1000, row.Text})
		}
		progress(1)
		return lines, nil
	}
	helper := speechHelper()
	if _, err := os.Stat(helper); err != nil {
		return nil, errors.New("缺少系统语音助手。构建助手或导入本地 Whisper 清单")
	}
	status, err := offlineCommand(ctx, helper, "status", locale).Output()
	if err != nil {
		return nil, fmt.Errorf("无法检查端侧语言资产: %w", err)
	}
	if strings.TrimSpace(string(status)) != "installed" {
		return nil, fmt.Errorf("%s 端侧语音模型未安装", locale)
	}
	data, err := offlineCommand(ctx, helper, "transcribe", locale, wav).Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		var process *exec.ExitError
		if errors.As(err, &process) {
			return nil, fmt.Errorf("系统语音识别失败: %s", lastOutput(process.Stderr))
		}
		return nil, err
	}
	var lines []timedText
	s := bufio.NewScanner(strings.NewReader(string(data)))
	s.Buffer(make([]byte, 4096), 1<<20)
	for s.Scan() {
		var row timedText
		if err := json.Unmarshal(s.Bytes(), &row); err != nil {
			return nil, err
		}
		lines = append(lines, row)
	}
	progress(1)
	return lines, s.Err()
}

func lastOutput(raw []byte) string {
	if len(raw) > 1200 {
		raw = raw[len(raw)-1200:]
	}
	return strings.TrimSpace(string(raw))
}

func subtitleRanges(lines []timedText, item edit.Item) []edit.Caption {
	var out []edit.Caption
	at := item.Start
	for _, row := range lines {
		if math.IsNaN(row.Start) || math.IsNaN(row.End) || math.IsInf(row.Start, 0) || math.IsInf(row.End, 0) {
			continue
		}
		a := max(at, item.Start+int(math.Floor(row.Start*edit.FPS)))
		b := min(item.End(), item.Start+int(math.Ceil(row.End*edit.FPS)))
		body := strings.TrimSpace(row.Text)
		if b <= a || body == "" {
			continue
		}
		out = append(out, edit.Caption{Start: a, End: b, Text: body})
		at = b
	}
	return out
}

func trimCaptionSilence(lines []edit.Caption, levels []float64, from int) {
	const floor = .009
	const pad = 2
	pauses := silences(levels, from)
	for i, c := range lines {
		begin, end := c.Start-from, c.End-from
		for _, pause := range pauses {
			a, b := pause.Start-from, pause.End-from
			if begin < a && end > b && end-b <= 8 && a-begin > 8 {
				end = a
			}
			if begin < a && end > b && a-begin <= 8 && end-b > 8 {
				begin = b
			}
		}
		a, b := begin, end
		for a < b && levels[a] < floor {
			a++
		}
		for b > a && levels[b-1] < floor {
			b--
		}
		if a < b {
			lines[i].Start = from + max(begin, a-pad)
			lines[i].End = from + min(end, b+pad)
		}
	}
}
