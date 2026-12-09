//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"onecut/internal/core/edit"

	"onecut/internal/core/apptext"
)

type audioToolJob struct {
	item     edit.Item
	strength int
	asset    edit.Asset
	done     chan struct{}
	cancel   context.CancelFunc
	canceled bool
	beats    []int
	err      error
}

func (c *Controller) startAudioTool(item edit.Item, strength int) {
	if c.audioTool != nil || c.history == nil || !c.Project().ItemAudible(item) {
		return
	}
	if strength == 0 && c.history.SetDenoise(item.ID, 0) {
		c.edited()
	}
	if strength == 0 {
		return
	}
	path := c.audio[item.Asset]
	if path == "" {
		c.SetError(apptext.Error("音频还在准备中"))
		return
	}
	asset, _ := c.Project().Asset(item.Asset)
	ctx, cancel := context.WithCancel(context.Background())
	job := &audioToolJob{item: item, asset: asset, strength: strength, cancel: cancel, done: make(chan struct{})}
	c.audioTool = job
	wake := c.wake
	go func() {
		defer wake()
		defer close(job.done)
		defer cancel()
		if strength > 0 {
			_, job.err = denoiseCache(ctx, asset, path, strength)
			return
		}
		f, err := os.Open(path)
		if err != nil {
			job.err = err
			return
		}
		defer f.Close()
		start := int64(item.SourceStart()) * frameSamples / 100
		samples := int64(item.SourceSpan()) * frameSamples / 100
		onsets, err := detectBeats(ctx, io.NewSectionReader(f, start*4, samples*4))
		job.err = err
		for _, peak := range onsets {
			if item.Reversed {
				peak = int(samples) - 1 - peak
			}
			distance := float64(peak) / frameSamples
			at := sort.Search(item.Duration, func(at int) bool {
				return item.SourceTravel(float64(at)+.5) >= distance
			})
			job.beats = append(job.beats, item.Start+min(item.Duration-1, at))
		}
	}()
}

func (c *Controller) pollAudioTool() {
	job := c.audioTool
	if job == nil {
		return
	}
	select {
	case <-job.done:
	default:
		return
	}
	c.audioTool = nil
	if job.canceled {
		return
	}
	if job.err != nil {
		if !errors.Is(job.err, context.Canceled) {
			c.SetError(job.err)
		}
		return
	}
	p := c.Project()
	item, _ := p.Item(job.item.ID)
	asset, _ := p.Asset(job.asset.ID)
	if c.history == nil || item != job.item || asset != job.asset {
		c.SetError(apptext.Error("片段已改动，请重新处理音频"))
		return
	}
	if job.strength > 0 {
		if c.history.SetDenoise(item.ID, job.strength) {
			c.edited()
		}
	} else if len(job.beats) == 0 {
		c.Status = "未检测到明显节拍"
	} else if c.history.AddBeats(job.beats) {
		c.edited()
	}
}

func (c *Controller) cancelAudioTool() {
	if job := c.audioTool; job != nil {
		job.canceled = true
		job.cancel()
	}
}

func denoiseCache(ctx context.Context, asset edit.Asset, pcm string, strength int) (string, error) {
	info, err := os.Stat(asset.Path)
	if err != nil {
		return "", err
	}
	source, err := os.Open(pcm)
	if err != nil {
		return "", err
	}
	defer source.Close()
	raw, err := source.Stat()
	if err != nil {
		return "", err
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "yijian", "denoise-v1")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	identity := fmt.Sprintf("%q:%d:%d:%d:%t:%d", asset.Path, info.Size(), info.ModTime().UnixNano(), asset.Frames, asset.Audio, strength)
	path := filepath.Join(dir, fmt.Sprintf("%x.pcm", sha256.Sum256([]byte(identity))))
	if cached, err := os.Stat(path); err == nil && cached.Mode().IsRegular() && cached.Size() == raw.Size() {
		return path, ctx.Err()
	}
	out, err := os.CreateTemp(dir, ".processing-*.pcm")
	if err != nil {
		return "", err
	}
	defer os.Remove(out.Name())
	if err := errors.Join(denoisePCM(ctx, source, out, strength), out.Close()); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.Rename(out.Name(), path); err != nil {
		if cached, statErr := os.Stat(path); statErr != nil || cached.Size() != raw.Size() {
			return "", err
		}
	}
	return path, nil
}
