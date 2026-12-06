//go:build darwin && cgo

package editor

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	Weights modelFile
}

const (
	speechVersion      = "Whisper tiny · v1.8.3"
	speechWeightsSHA   = "be07e048e1e599ad46341c8d2a135645097a538221678b7acdd1b1919c6e1b21"
	speechWeightsBytes = 77691713
	speechEngineSHA    = "6c5af632f96f09bd28438cd1ee276c032737b12d5e6f0df5e521a4bbe0977343"
	speechEngineBytes  = 2219432
)

func (m modelFile) verify(ctx context.Context) error {
	info, err := os.Lstat(m.Path)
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
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 8192 {
		return nil, errors.New("清单必须是大小正常的普通文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil {
		return nil, err
	}
	m, err := decodeSpeechManifest(data)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(m.Weights.Path) {
		m.Weights.Path = filepath.Join(filepath.Dir(path), m.Weights.Path)
	}
	if err := m.Weights.verify(ctx); err != nil {
		return nil, err
	}
	return m, nil
}

func decodeSpeechManifest(data []byte) (*speechModel, error) {
	if len(data) > 8192 {
		return nil, errors.New("语音清单过大")
	}
	var m speechModel
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("语音清单包含额外数据")
	}
	if m.Weights.Path == "" || strings.ContainsRune(m.Weights.Path, 0) ||
		m.Weights.Bytes != speechWeightsBytes || m.Weights.SHA256 != speechWeightsSHA {
		return nil, errors.New("此版本仅接受已核实的 Whisper tiny 多语权重")
	}
	return &m, nil
}

func bundleContents() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	macos := filepath.Dir(exe)
	contents := filepath.Dir(macos)
	if filepath.Base(macos) != "MacOS" || filepath.Base(contents) != "Contents" ||
		!strings.HasSuffix(filepath.Base(filepath.Dir(contents)), ".app") {
		return "", errors.New("字幕需要从可信应用包运行")
	}
	return contents, nil
}

func trustedEngine(ctx context.Context, contents string) (string, error) {
	path := filepath.Join(contents, "Helpers", "whisper-cli")
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return "", errors.New("应用内字幕引擎缺失或位置无效")
	}
	if err := (modelFile{Path: path, Bytes: speechEngineBytes, SHA256: speechEngineSHA}).verify(ctx); err != nil {
		return "", fmt.Errorf("应用内字幕引擎校验失败: %w", err)
	}
	return path, nil
}

func defaultSpeechModel() *speechModel {
	contents, err := bundleContents()
	if err != nil {
		return nil
	}
	return &speechModel{Weights: modelFile{
		Path: filepath.Join(contents, "Resources", "Models", "ggml-tiny.bin"), Bytes: speechWeightsBytes, SHA256: speechWeightsSHA,
	}}
}

func offlineCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	prefix := []string{"-p", "(version 1) (allow default) (deny network*)", path}
	cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append(prefix, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + os.Getenv("HOME"), "TMPDIR=" + os.TempDir(), "LANG=en_US.UTF-8"}
	return cmd
}

type timedText struct {
	Start, End float64
	Text       string
}

func recognize(ctx context.Context, wav, locale string, m *speechModel, progress func(float64)) ([]timedText, error) {
	contents, err := bundleContents()
	if err != nil {
		return nil, err
	}
	engine, err := trustedEngine(ctx, contents)
	if err != nil {
		return nil, err
	}
	if m == nil {
		m = defaultSpeechModel()
	}
	if m == nil || m.Weights.Bytes != speechWeightsBytes || m.Weights.SHA256 != speechWeightsSHA {
		return nil, errors.New("缺少已核实的本地语音权重")
	}
	if err := m.Weights.verify(ctx); err != nil {
		return nil, err
	}
	prefix := filepath.Join(filepath.Dir(wav), "speech-result")
	language := strings.Split(locale, "-")[0]
	if language != "en" && language != "zh" {
		return nil, errors.New("当前字幕仅支持中文和英文")
	}
	cmd := offlineCommand(ctx, engine, "-m", m.Weights.Path, "-f", wav, "-l", language, "-t", "4", "-oj", "-of", prefix, "-np")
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
