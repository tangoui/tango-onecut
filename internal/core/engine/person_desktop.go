//go:build cgo && (windows || (linux && !android))

package engine

import (
	"crypto/sha256"
	"encoding/hex"

	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	ort "github.com/yalue/onnxruntime_go"
	"golang.org/x/image/draw"

	"onecut/internal/core/apptext"
)

const matteInput = 192
const personModelSHA = "552d8a984054e59b5d773d24b9b12022b22046ceb2bbc4c9aaeaceb36a9ddf24"

// The desktop package pins the platform-specific ONNX Runtime library.
var personRuntimeSHA string
var personMu sync.Mutex

type PersonMatte struct {
	session *ort.AdvancedSession
	input   *ort.Tensor[float32]
	output  *ort.Tensor[float32]
	resized *image.RGBA
}

func OpenPersonMatte() (m *PersonMatte, err error) {
	personMu.Lock()
	defer personMu.Unlock()
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(filepath.Dir(exe), "Resources", "Models")
	model, err := verifiedPersonResource(filepath.Join(root, "person.onnx"), personModelSHA)
	if err != nil {
		return nil, err
	}
	if !ort.IsInitialized() {
		libName := "libonnxruntime.so"
		if runtime.GOOS == "windows" {
			libName = "onnxruntime.dll"
		}
		lib := filepath.Join(root, libName)
		if _, err := verifiedPersonResource(lib, personRuntimeSHA); err != nil {
			return nil, err
		}
		ort.SetSharedLibraryPath(lib)
		if err := ort.InitializeEnvironment(); err != nil {
			return nil, apptext.Errorf("无法初始化人像推理: %w", err)
		}
	}
	in, out, err := ort.GetInputOutputInfoWithONNXData(model)
	if err != nil {
		return nil, err
	}
	if len(in) != 1 || len(out) != 1 {
		return nil, apptext.Error("人像模型输入或输出无效")
	}
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, err
	}
	defer opts.Destroy()
	if err := opts.SetIntraOpNumThreads(min(4, runtime.GOMAXPROCS(0))); err != nil {
		return nil, err
	}
	p := &PersonMatte{resized: image.NewRGBA(image.Rect(0, 0, matteInput, matteInput))}
	defer func() {
		if err != nil {
			p.Close()
		}
	}()
	p.input, err = ort.NewEmptyTensor[float32](ort.NewShape(1, 3, matteInput, matteInput))
	if err != nil {
		return nil, err
	}
	if len(out[0].Dimensions) != 4 || out[0].Dimensions[0] != 1 ||
		out[0].Dimensions[1] != 2 || out[0].Dimensions[2] != matteInput || out[0].Dimensions[3] != matteInput {
		return nil, apptext.Errorf("人像模型输出尺寸无效: %v", out[0].Dimensions)
	}
	p.output, err = ort.NewEmptyTensor[float32](out[0].Dimensions)
	if err != nil {
		return nil, err
	}
	p.session, err = ort.NewAdvancedSessionWithONNXData(model, []string{in[0].Name}, []string{out[0].Name},
		[]ort.Value{p.input}, []ort.Value{p.output}, opts)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func verifiedPersonResource(path, expected string) ([]byte, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path || len(expected) != 64 {
		return nil, apptext.Errorf("缺少可信人像模型组件: %s", filepath.Base(path))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != expected {
		return nil, apptext.Errorf("人像模型组件 SHA-256 不匹配: %s", filepath.Base(path))
	}
	return data, nil
}

func (p *PersonMatte) Close() {
	if p.session != nil {
		_ = p.session.Destroy()
	}
	if p.input != nil {
		_ = p.input.Destroy()
	}
	if p.output != nil {
		_ = p.output.Destroy()
	}
}

func (p *PersonMatte) Mask(img *image.RGBA, dst []byte, width, height int) error {
	if width <= 0 || height <= 0 || len(dst) != width*height {
		return apptext.Error("无效的人像遮罩尺寸")
	}
	draw.ApproxBiLinear.Scale(p.resized, p.resized.Bounds(), img, img.Bounds(), draw.Src, nil)
	const plane = matteInput * matteInput
	input := p.input.GetData()
	for i := range plane {
		for channel := range 3 {
			input[channel*plane+i] = float32(p.resized.Pix[4*i+channel])/127.5 - 1
		}
	}
	if err := p.session.Run(); err != nil {
		return err
	}
	foreground := p.output.GetData()[plane:]
	for y := range height {
		row := y * matteInput / height * matteInput
		for x := range width {
			probability := min(float32(1), max(0, foreground[row+x*matteInput/width]))
			dst[y*width+x] = byte(math.Round(float64(probability * 255)))
		}
	}
	return nil
}
