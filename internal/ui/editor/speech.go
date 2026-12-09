//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"

	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"onecut/internal/core/edit"

	"onecut/internal/core/apptext"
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
)

func (m modelFile) verify(ctx context.Context) error {
	info, err := os.Lstat(m.Path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || m.Bytes <= 0 || m.Bytes != info.Size() {
		return apptext.Error("本地模型文件大小不匹配")
	}
	sum, err := fileDigest(ctx, m.Path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(m.SHA256, hex.EncodeToString(sum[:])) {
		return apptext.Error("本地模型 SHA-256 不匹配")
	}
	return nil
}

func loadSpeechModel(ctx context.Context, path string) (*speechModel, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 8192 {
		return nil, apptext.Error("清单必须是大小正常的普通文件")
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
		return nil, apptext.Error("语音清单过大")
	}
	var m speechModel
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, apptext.Error("语音清单包含额外数据")
	}
	if m.Weights.Path == "" || strings.ContainsRune(m.Weights.Path, 0) ||
		m.Weights.Bytes != speechWeightsBytes || m.Weights.SHA256 != speechWeightsSHA {
		return nil, apptext.Error("此版本仅接受已核实的 Whisper tiny 多语权重")
	}
	return &m, nil
}

func trustedEngine(ctx context.Context, contents string) (string, error) {
	path := filepath.Join(contents, "Helpers", speechEngineName)
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return "", apptext.Error("应用内字幕引擎缺失或位置无效")
	}
	if err := (modelFile{Path: path, Bytes: speechEngineSize(), SHA256: speechEngineSHA}).verify(ctx); err != nil {
		return "", apptext.Errorf("应用内字幕引擎校验失败: %w", err)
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

type timedText struct {
	Start, End float64
	Text       string
}

func recognize(ctx context.Context, wav, locale string, m *speechModel, progress func(float64)) ([]timedText, error) {
	lines, _, err := recognizeSpeech(ctx, wav, locale, m, false, progress)
	return lines, err
}

func recognizeSpeech(ctx context.Context, wav, locale string, m *speechModel, words bool, progress func(float64)) ([]timedText, []timedText, error) {
	contents, err := bundleContents()
	if err != nil {
		return nil, nil, err
	}
	engine, err := trustedEngine(ctx, contents)
	if err != nil {
		return nil, nil, err
	}
	if m == nil {
		m = defaultSpeechModel()
	}
	if m == nil || m.Weights.Bytes != speechWeightsBytes || m.Weights.SHA256 != speechWeightsSHA {
		return nil, nil, apptext.Error("缺少已核实的本地语音权重")
	}
	if err := m.Weights.verify(ctx); err != nil {
		return nil, nil, err
	}
	prefix := filepath.Join(filepath.Dir(wav), "speech-result")
	language := strings.Split(locale, "-")[0]
	if language != "en" && language != "zh" {
		return nil, nil, apptext.Error("当前识别仅支持中文和英文")
	}
	dir := filepath.Dir(wav)
	weights, input, result, err := speechArguments(ctx, m.Weights, wav, prefix)
	if err != nil {
		return nil, nil, err
	}
	args := []string{"-m", weights, "-f", input, "-l", language, "-t", "4"}
	args = append(args, speechResultArgs(language, result, words)...)
	if runtime.GOOS == "windows" && language == "zh" && words {
		// Whisper's Windows argv uses the system code page. The response
		// file preserves the prompt's UTF-8 bytes.
		const response = "speech-args.txt"
		if err := os.WriteFile(filepath.Join(dir, response), []byte(strings.Join(args, "\n")+"\n"), 0600); err != nil {
			return nil, nil, err
		}
		args = []string{"@" + response}
	}
	cmd := offlineCommand(ctx, engine, args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if err != nil {
		return nil, nil, apptext.Errorf("Whisper 失败: %w (%s)", err, lastOutput(output))
	}
	data, err := os.ReadFile(prefix + ".json")
	if err != nil {
		return nil, nil, err
	}
	progress(1)
	return decodeRecognition(data, words)
}

func speechResultArgs(language, result string, fillers bool) []string {
	if !fillers {
		return []string{"-oj", "-of", result, "-np"}
	}
	args := []string{"-ojf", "-of", result, "-np"}
	if language == "zh" {
		args = append(args, "--prompt", "嗯，啊，呃，那个。嗯。", "--no-fallback")
	}
	return args
}

type speechOffsets struct{ From, To float64 }

type speechToken struct {
	Text    string
	Offsets *speechOffsets
}

func decodeRecognition(data []byte, includeWords bool) ([]timedText, []timedText, error) {
	var payload struct {
		Transcription []struct {
			Text    string
			Offsets speechOffsets
			Tokens  []speechToken
		}
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, nil, err
	}
	lines := make([]timedText, 0, len(payload.Transcription))
	var words []timedText
	for _, row := range payload.Transcription {
		lines = append(lines, timedText{row.Offsets.From / 1000, row.Offsets.To / 1000, row.Text})
		if includeWords {
			words = appendSpeechWords(words, row.Tokens)
		}
	}
	return lines, words, nil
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
