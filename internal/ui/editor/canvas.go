//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"

	"onecut/internal/core/apptext"
)

const maxCanvasImage = 32 << 20

func fitCanvas(source, canvas image.Point, fill bool) (float32, float32) {
	ratio := float64(source.X) * float64(canvas.Y) / (float64(source.Y) * float64(canvas.X))
	if fill {
		return float32(max(1, ratio)), float32(max(1, 1/ratio))
	}
	return float32(min(1, ratio)), float32(min(1, 1/ratio))
}

func canvasContent(img *image.RGBA) *image.RGBA {
	bounds := fitPixels(img)
	if bounds.Empty() || bounds == img.Bounds() {
		return img
	}
	content := image.NewRGBA(image.Rectangle{Max: bounds.Size()})
	draw.Draw(content, content.Bounds(), img, bounds.Min, draw.Src)
	return content
}

func loadCanvasImage(path string) (*image.RGBA, []byte, string, error) {
	if err := checkImportFile(path); err != nil {
		return nil, nil, "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxCanvasImage+1))
	if err != nil {
		return nil, nil, "", err
	}
	if len(data) > maxCanvasImage {
		return nil, nil, "", apptext.Error("图片超过 32 MiB")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "jpeg" && format != "png" {
		return nil, nil, "", apptext.Error("请选择有效的 JPG 或 PNG 图片")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > 24_000_000 {
		return nil, nil, "", apptext.Error("图片尺寸超出上限")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, nil, "", err
	}
	rgba := image.NewRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	draw.Draw(rgba, rgba.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Over)
	return rgba, data, format, nil
}

func importCanvasImage(path, draft string) (string, error) {
	_, data, format, err := loadCanvasImage(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	dir := filepath.Join(filepath.Dir(draft), "images")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	name := filepath.Join(dir, fmt.Sprintf("%x.%s", sum, format))
	if err := atomicAIWrite(name, data, true); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
		_, existing, _, err := loadCanvasImage(name)
		if err != nil || sha256.Sum256(existing) != sum {
			return "", apptext.Error("草稿中的同名图片已损坏")
		}
	}
	return name, nil
}

func (r *sceneRenderer) backgroundLayers(bg edit.CanvasBackground, shot picture, canvas image.Point) ([]engine.VideoLayer, error) {
	source := shot.img
	planes := shot.planes
	switch bg.Mode {
	case edit.BackgroundColor:
		source = image.NewRGBA(image.Rect(0, 0, 1, 1))
		source.Set(0, 0, rgb(bg.Color))
		planes = nil
	case edit.BackgroundImage:
		planes = nil
		if r.backgroundPath != bg.Image {
			img, _, _, err := loadCanvasImage(bg.Image)
			if err != nil {
				return nil, apptext.Errorf("读取画布背景: %w", err)
			}
			r.backgroundPath, r.backgroundImage = bg.Image, img
		}
		source = r.backgroundImage
	}
	var size image.Point
	if planes != nil {
		size = planes.Size
	} else {
		size = source.Bounds().Size()
	}
	x, y := fitCanvas(size, canvas, true)
	layers := []engine.VideoLayer{{Image: source, Planes: planes, Params: engine.LayerParams{.5, .5, x, y, 1, 1}}}
	if bg.Mode == edit.BackgroundBlur && bg.Blur > 0 {
		strength := float32(bg.Blur) / 100
		layers = append(layers,
			engine.VideoLayer{Effect: engine.VideoEffect{Kind: engine.EffectGaussianHorizontal, Strength: strength}},
			engine.VideoLayer{Effect: engine.VideoEffect{Kind: engine.EffectGaussianVertical, Strength: strength}},
		)
	}
	return layers, nil
}
