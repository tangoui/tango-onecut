//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	"context"
	"errors"

	"image"
	"image/jpeg"
	"os"
	"path/filepath"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"

	"onecut/internal/core/apptext"
)

func (c *Controller) setCover(cover edit.Cover) {
	if c.history != nil && c.history.SetCover(cover) {
		c.edited()
	}
}

func (c *Controller) importCover(path string) error {
	if c.history == nil {
		return apptext.Error("请先新建草稿")
	}
	path, err := importCanvasImage(path, c.path)
	if err != nil {
		return err
	}
	c.setCover(edit.Cover{Kind: edit.CoverImage, Image: path})
	return nil
}

func renderCover(ctx context.Context, p edit.Project, options exportOptions) ([]byte, image.Point, error) {
	if err := ctx.Err(); err != nil {
		return nil, image.Point{}, err
	}
	img, err := coverPicture(p, options.shortSide(), options.BurnCaptions)
	if err != nil {
		return nil, image.Point{}, err
	}
	var encoded bytes.Buffer
	err = jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 90})
	return encoded.Bytes(), img.Bounds().Size(), errors.Join(err, ctx.Err())
}

func coverPicture(p edit.Project, short int, burnCaptions bool) (*image.RGBA, error) {
	var img *image.RGBA
	switch p.Cover.Kind {
	case edit.CoverFrame:
		if p.Cover.Frame < 0 || p.Cover.Frame >= p.Length() {
			return nil, apptext.Error("封面帧已超出时间线")
		}
		if !burnCaptions {
			p.Captions, p.Lyrics = nil, nil
		}
		pool := previewPool{readers: make(map[int]*Preview), renderer: sceneRenderer{cpuCutouts: !engine.UsesMetalComposition}}
		defer func() {
			for _, reader := range pool.readers {
				reader.source.reader.Close()
			}
			pool.renderer.close()
		}()
		pic, err := pool.frame(p, p.Cover.Frame, short)
		if err != nil {
			return nil, apptext.Errorf("生成封面帧: %w", err)
		}
		img = pic.img
	case edit.CoverImage:
		var err error
		img, _, _, err = loadCanvasImage(p.Cover.Image)
		if err != nil {
			return nil, apptext.Errorf("读取封面: %w", err)
		}
	default:
		return nil, apptext.Error("请选择有效的封面")
	}
	return img, nil
}

func stageCover(path string, data []byte) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".onecut-cover-*.jpg")
	if err != nil {
		return "", err
	}
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func publishCover(temp, path, tempJPEG, coverPath string) error {
	if tempJPEG != "" {
		if err := os.Link(tempJPEG, coverPath); err != nil {
			return apptext.Errorf("保存封面: %w", err)
		}
	}
	if err := os.Link(temp, path); err != nil {
		if tempJPEG != "" {
			created, _ := os.Stat(tempJPEG)
			target, _ := os.Lstat(coverPath)
			if created != nil && target != nil && os.SameFile(created, target) {
				return errors.Join(err, os.Remove(coverPath))
			}
		}
		return err
	}
	return nil
}
