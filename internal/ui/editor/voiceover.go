//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"encoding/binary"
	"errors"

	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/gen2brain/malgo"

	"onecut/internal/core/apptext"
)

type captureSource func(context.Context, func([]byte)) (func(), error)

type voiceoverJob struct {
	at       int
	stop     context.CancelFunc
	done     chan struct{}
	stopping bool
	discard  bool
	path     string
	err      error
}

func (c *Controller) startVoiceover(start captureSource) {
	if c.voiceover != nil || c.history == nil {
		return
	}
	c.Pause()
	ctx, stop := context.WithCancel(context.Background())
	job := &voiceoverJob{at: c.Head, stop: stop, done: make(chan struct{})}
	c.voiceover = job
	dir := filepath.Join(filepath.Dir(c.path), "recordings")
	wake := c.wake
	go func() {
		defer wake()
		defer close(job.done)
		defer stop()
		job.path, job.err = captureWAV(ctx, dir, start)
	}()
}

func (c *Controller) stopVoiceover(discard bool) {
	if job := c.voiceover; job != nil {
		job.stopping = true
		job.discard = job.discard || discard
		job.stop()
	}
}

func (c *Controller) pollVoiceover() {
	job := c.voiceover
	if job == nil {
		return
	}
	select {
	case <-job.done:
	default:
		return
	}
	c.voiceover = nil
	if job.discard || c.history == nil {
		_ = os.Remove(job.path)
		return
	}
	if job.err != nil {
		if !errors.Is(job.err, context.Canceled) {
			c.SetError(job.err)
		}
		return
	}
	asset, err := probeMusic(job.path)
	if err == nil {
		if id, ok := c.history.AddMusic(asset, job.at); ok {
			c.Select(id)
			c.edited()
			return
		}
		err = apptext.Error("录音位置没有可用音频轨")
	}
	_ = os.Remove(job.path)
	c.SetError(err)
}

func captureWAV(ctx context.Context, dir string, start captureSource) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".voiceover-*.partial")
	if err != nil {
		return "", err
	}
	defer f.Close()
	defer os.Remove(f.Name())
	var header [44]byte
	if _, err := f.Write(header[:]); err != nil {
		return "", err
	}
	// The capture callback owns a device buffer that is reused on return.
	// Queue a bounded copy and write it on the recording worker.
	blocks := make(chan []byte, 32)
	overrun := make(chan struct{})
	var overrunOnce sync.Once
	closeDevice, err := start(ctx, func(p []byte) {
		if len(p) == 0 {
			return
		}
		select {
		case blocks <- append([]byte(nil), p...):
		default:
			overrunOnce.Do(func() { close(overrun) })
		}
	})
	if err != nil {
		return "", err
	}
	var length int
	write := func(data []byte) error {
		if len(data)%4 != 0 || len(data) > maxPCM-length {
			return apptext.Error("录音格式无效或达到 640 MiB 上限")
		}
		n, err := f.Write(data)
		length += n
		return err
	}
	for err == nil && ctx.Err() == nil {
		select {
		case data := <-blocks:
			err = write(data)
		case <-overrun:
			err = apptext.Error("音频设备缓冲区溢出，请重新录制")
		case <-ctx.Done():
		}
	}
	closeDevice()
	close(blocks)
	select {
	case <-overrun:
		err = apptext.Error("音频设备缓冲区溢出，请重新录制")
	default:
	}
	for data := range blocks {
		if err == nil {
			err = write(data)
		}
	}
	if err != nil {
		return "", err
	}
	if length == 0 {
		return "", apptext.Error("没有录到音频，请检查麦克风或系统权限")
	}
	copy(header[:], "RIFF")
	binary.LittleEndian.PutUint32(header[4:], uint32(length+36))
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], 2)
	binary.LittleEndian.PutUint32(header[24:], 48000)
	binary.LittleEndian.PutUint32(header[28:], 192000)
	binary.LittleEndian.PutUint16(header[32:], 4)
	binary.LittleEndian.PutUint16(header[34:], 16)
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[40:], uint32(length))
	_, err = f.WriteAt(header[:], 0)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return "", err
	}
	path := f.Name()[:len(f.Name())-len(".partial")] + ".wav"
	return path, os.Rename(f.Name(), path)
}

func startMicrophone(ctx context.Context, write func([]byte)) (func(), error) {
	if err := microphonePermission(ctx); err != nil {
		return nil, err
	}
	var backends []malgo.Backend
	switch runtime.GOOS {
	case "darwin":
		backends = []malgo.Backend{malgo.BackendCoreaudio}
	case "windows":
		backends = []malgo.Backend{malgo.BackendWasapi, malgo.BackendDsound, malgo.BackendWinmm}
	case "linux":
		backends = []malgo.Backend{malgo.BackendPulseaudio, malgo.BackendAlsa}
	}
	audio, err := malgo.InitContext(backends, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, apptext.Errorf("无法初始化录音设备: %w", err)
	}
	closeContext := func() {
		_ = audio.Uninit()
		audio.Free()
	}
	if err := ctx.Err(); err != nil {
		closeContext()
		return nil, err
	}
	config := malgo.DefaultDeviceConfig(malgo.Capture)
	config.Capture.Format, config.Capture.Channels, config.SampleRate = malgo.FormatS16, 2, 48000
	device, err := malgo.InitDevice(audio.Context, config, malgo.DeviceCallbacks{
		Data: func(_, input []byte, _ uint32) { write(input) },
	})
	if err == nil {
		err = device.Start()
	}
	if err != nil {
		if device != nil {
			device.Uninit()
		}
		closeContext()
		return nil, apptext.Errorf("无法访问麦克风，请检查输入设备及系统隐私设置: %w", err)
	}
	return func() {
		device.Uninit()
		closeContext()
	}, nil
}
