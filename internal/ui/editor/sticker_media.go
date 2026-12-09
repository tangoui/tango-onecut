//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	"encoding/binary"

	"hash/crc32"
	"image"
	"image/draw"
	"image/gif"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"onecut/internal/core/edit"

	"onecut/internal/core/apptext"
)

const stickerFileLimit = 32 << 20
const stickerPixelBudget = 120_000_000
const stickerCacheBudget = 24 << 20

var errStickerFormat = apptext.Error("贴纸格式无效或超出尺寸、时长限制")

type stickerImage struct {
	img   *image.RGBA
	until time.Duration
}

type stickerMedia struct {
	frames []stickerImage
	canvas *image.RGBA
	bytes  int
	work   int
}

func (m *stickerMedia) at(frame int) *image.RGBA {
	if len(m.frames) == 1 {
		return m.frames[0].img
	}
	t := time.Duration(max(0, frame)) * time.Second / edit.FPS % m.frames[len(m.frames)-1].until
	return m.frames[sort.Search(len(m.frames), func(i int) bool { return m.frames[i].until > t })].img
}

func stickerDimensions(w, h int) bool {
	return w > 0 && h > 0 && w <= 4096 && h <= 4096
}

func (m *stickerMedia) setCanvas(w, h int) error {
	if !stickerDimensions(w, h) {
		return errStickerFormat
	}
	m.canvas = image.NewRGBA(image.Rect(0, 0, w, h))
	return nil
}

// Each retained frame is a display snapshot, before applying its disposal.
func (m *stickerMedia) add(img image.Image, rect image.Rectangle, delay time.Duration, op draw.Op, disposal byte) error {
	if !rect.In(m.canvas.Bounds()) || rect.Empty() || rect.Size() != img.Bounds().Size() {
		return errStickerFormat
	}
	w, h := m.canvas.Rect.Dx(), m.canvas.Rect.Dy()
	m.work += w * h
	if len(m.frames) >= 600 || m.work > stickerPixelBudget {
		return errStickerFormat
	}
	var previous *image.RGBA
	if disposal == 2 {
		previous = image.NewRGBA(rect)
		draw.Draw(previous, rect, m.canvas, rect.Min, draw.Src)
	}
	draw.Draw(m.canvas, rect, img, img.Bounds().Min, op)
	if side := max(w, h); side > 384 {
		w, h = max(1, w*384/side), max(1, h*384/side)
	}
	m.bytes += w * h * 4
	if m.bytes > stickerCacheBudget {
		return errStickerFormat
	}
	snapshot := image.NewRGBA(image.Rect(0, 0, w, h))
	if snapshot.Rect == m.canvas.Rect {
		copy(snapshot.Pix, m.canvas.Pix)
	} else {
		xdraw.BiLinear.Scale(snapshot, snapshot.Rect, m.canvas, m.canvas.Rect, draw.Src, nil)
	}
	end := max(10*time.Millisecond, delay)
	if len(m.frames) != 0 {
		end += m.frames[len(m.frames)-1].until
	}
	m.frames = append(m.frames, stickerImage{snapshot, end})
	switch disposal {
	case 1:
		draw.Draw(m.canvas, rect, image.Transparent, image.Point{}, draw.Src)
	case 2:
		draw.Draw(m.canvas, rect, previous, rect.Min, draw.Src)
	}
	return nil
}

func loadSticker(path string) (*stickerMedia, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > stickerFileLimit {
		return nil, errStickerFormat
	}
	data, err := io.ReadAll(io.LimitReader(f, stickerFileLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > stickerFileLimit {
		return nil, errStickerFormat
	}
	var m stickerMedia
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".apng":
		err = m.png(data)
	case ".gif":
		err = m.gif(data)
	case ".webp":
		err = m.webp(data)
	default:
		err = errStickerFormat
	}
	if err != nil {
		return nil, apptext.Errorf("读取贴纸 %s: %w", filepath.Base(path), err)
	}
	if len(m.frames) == 0 {
		return nil, errStickerFormat
	}
	m.canvas = nil
	return &m, nil
}

func (m *stickerMedia) still(data []byte, config func(io.Reader) (image.Config, error), decode func(io.Reader) (image.Image, error)) error {
	cfg, err := config(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if err := m.setCanvas(cfg.Width, cfg.Height); err != nil {
		return err
	}
	img, err := decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	return m.add(img, m.canvas.Rect, time.Second, draw.Src, 0)
}

func (m *stickerMedia) gif(data []byte) error {
	cfg, err := gif.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if !stickerDimensions(cfg.Width, cfg.Height) || !boundedGIF(data, cfg.Width*cfg.Height) {
		return errStickerFormat
	}
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if err := m.setCanvas(cfg.Width, cfg.Height); err != nil {
		return err
	}
	for i, img := range g.Image {
		var disposal byte
		switch g.Disposal[i] {
		case gif.DisposalBackground:
			disposal = 1
		case gif.DisposalPrevious:
			disposal = 2
		}
		if err := m.add(img, img.Bounds(), time.Duration(g.Delay[i])*10*time.Millisecond, draw.Over, disposal); err != nil {
			return err
		}
	}
	return nil
}

// Count GIF image blocks before DecodeAll allocates their pixel storage.
func boundedGIF(data []byte, canvas int) bool {
	if len(data) < 13 {
		return false
	}
	skipPalette := func(at int, flags byte) int {
		if flags&0x80 != 0 {
			return at + 3*(2<<int(flags&7))
		}
		return at
	}
	at, count, pixels := skipPalette(13, data[10]), 0, 0
	for at < len(data) {
		switch data[at] {
		case 0x3b:
			return count > 0
		case 0x21:
			at += 2
		case 0x2c:
			if at+10 > len(data) {
				return false
			}
			w, h := int(binary.LittleEndian.Uint16(data[at+5:])), int(binary.LittleEndian.Uint16(data[at+7:]))
			if !stickerDimensions(w, h) {
				return false
			}
			count++
			pixels += max(w*h, canvas)
			if count > 600 || pixels > stickerPixelBudget {
				return false
			}
			at = skipPalette(at+10, data[at+9]) + 1
		default:
			return false
		}
		for {
			if at >= len(data) {
				return false
			}
			n := int(data[at])
			at += n + 1
			if n == 0 {
				break
			}
		}
	}
	return false
}

const pngSignature = "\x89PNG\r\n\x1a\n"

func pngChunk(out *bytes.Buffer, name string, data []byte) {
	out.Write(binary.BigEndian.AppendUint32(nil, uint32(len(data))))
	out.WriteString(name)
	out.Write(data)
	sum := crc32.Update(crc32.ChecksumIEEE([]byte(name)), crc32.IEEETable, data)
	out.Write(binary.BigEndian.AppendUint32(nil, sum))
}

func (m *stickerMedia) png(data []byte) error {
	if !bytes.HasPrefix(data, []byte(pngSignature)) {
		return errStickerFormat
	}
	var header, palette, alpha []byte
	var rect image.Rectangle
	var delay time.Duration
	var disposal byte
	var op draw.Op
	var stream bytes.Buffer
	var animated, active bool
	var expected, seq uint32
	flush := func() error {
		if !active {
			return nil
		}
		if stream.Len() == 0 {
			return errStickerFormat
		}
		var frame bytes.Buffer
		frame.WriteString(pngSignature)
		h := append([]byte(nil), header...)
		binary.BigEndian.PutUint32(h, uint32(rect.Dx()))
		binary.BigEndian.PutUint32(h[4:], uint32(rect.Dy()))
		pngChunk(&frame, "IHDR", h)
		if palette != nil {
			pngChunk(&frame, "PLTE", palette)
		}
		if alpha != nil {
			pngChunk(&frame, "tRNS", alpha)
		}
		pngChunk(&frame, "IDAT", stream.Bytes())
		pngChunk(&frame, "IEND", nil)
		img, err := png.Decode(&frame)
		if err != nil {
			return err
		}
		stream.Reset()
		return m.add(img, rect, delay, op, disposal)
	}
	for at := len(pngSignature); at+12 <= len(data); {
		n := int(binary.BigEndian.Uint32(data[at:]))
		if n > len(data)-at-12 {
			return errStickerFormat
		}
		chunk := data[at+8 : at+8+n]
		if crc32.ChecksumIEEE(data[at+4:at+8+n]) != binary.BigEndian.Uint32(data[at+8+n:]) {
			return errStickerFormat
		}
		switch string(data[at+4 : at+8]) {
		case "IHDR":
			if n != 13 || header != nil {
				return errStickerFormat
			}
			header = chunk
		case "PLTE":
			palette = chunk
		case "tRNS":
			alpha = chunk
		case "acTL":
			if n != 8 || header == nil || animated {
				return errStickerFormat
			}
			expected = binary.BigEndian.Uint32(chunk)
			if expected == 0 || expected > 600 {
				return errStickerFormat
			}
			animated = true
			if err := m.setCanvas(int(binary.BigEndian.Uint32(header)), int(binary.BigEndian.Uint32(header[4:]))); err != nil {
				return err
			}
		case "fcTL":
			if n != 26 || !animated || binary.BigEndian.Uint32(chunk) != seq || chunk[24] > 2 || chunk[25] > 1 {
				return errStickerFormat
			}
			seq++
			if err := flush(); err != nil {
				return err
			}
			w, h := int(binary.BigEndian.Uint32(chunk[4:])), int(binary.BigEndian.Uint32(chunk[8:]))
			x, y := int(binary.BigEndian.Uint32(chunk[12:])), int(binary.BigEndian.Uint32(chunk[16:]))
			rect = image.Rect(x, y, x+w, y+h)
			if !stickerDimensions(w, h) || !rect.In(m.canvas.Rect) {
				return errStickerFormat
			}
			den := binary.BigEndian.Uint16(chunk[22:])
			if den == 0 {
				den = 100
			}
			delay = time.Duration(binary.BigEndian.Uint16(chunk[20:])) * time.Second / time.Duration(den)
			disposal, active = chunk[24], true
			op = draw.Op(1 - chunk[25]) // APNG 0=source, 1=over.
		case "IDAT":
			if !animated {
				return m.still(data, png.DecodeConfig, png.Decode)
			}
			if active {
				stream.Write(chunk)
			}
		case "fdAT":
			if n < 4 || !active || binary.BigEndian.Uint32(chunk) != seq {
				return errStickerFormat
			}
			seq++
			stream.Write(chunk[4:])
		case "IEND":
			if err := flush(); err != nil {
				return err
			}
			if uint32(len(m.frames)) != expected {
				return errStickerFormat
			}
			return nil
		}
		at += n + 12
	}
	return errStickerFormat
}

func uint24(data []byte) int { return int(data[0]) | int(data[1])<<8 | int(data[2])<<16 }

func (m *stickerMedia) webp(data []byte) error {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return errStickerFormat
	}
	length := 8 + int(binary.LittleEndian.Uint32(data[4:8]))
	if length > len(data) || length < 20 {
		return errStickerFormat
	}
	if string(data[12:16]) != "VP8X" || length == 20 || data[20]&2 == 0 {
		return m.still(data, webp.DecodeConfig, webp.Decode)
	}
	if length < 30 || binary.LittleEndian.Uint32(data[16:20]) != 10 {
		return errStickerFormat
	}
	if err := m.setCanvas(1+uint24(data[24:]), 1+uint24(data[27:])); err != nil {
		return err
	}
	for at := 30; at+8 <= length; {
		n := int(binary.LittleEndian.Uint32(data[at+4:]))
		if n > length-at-8 || n%2 > length-at-8-n {
			return errStickerFormat
		}
		chunk := data[at+8 : at+8+n]
		switch string(data[at : at+4]) {
		case "ANMF":
			if n < 24 || chunk[15]&0xfc != 0 {
				return errStickerFormat
			}
			x, y := 2*uint24(chunk), 2*uint24(chunk[3:])
			w, h := 1+uint24(chunk[6:]), 1+uint24(chunk[9:])
			rect := image.Rect(x, y, x+w, y+h)
			if !rect.In(m.canvas.Rect) {
				return errStickerFormat
			}
			frame := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(n-16+22))...)
			frame = append(frame, []byte("WEBPVP8X\x0a\x00\x00\x00")...)
			flags := byte(0)
			if string(chunk[16:20]) == "ALPH" {
				flags = 0x10
			}
			frame = append(frame, flags, 0, 0, 0)
			frame = append(frame, chunk[6:12]...)
			frame = append(frame, chunk[16:]...)
			cfg, err := webp.DecodeConfig(bytes.NewReader(frame))
			if err != nil || cfg.Width != w || cfg.Height != h {
				return errStickerFormat
			}
			decoded, err := webp.Decode(bytes.NewReader(frame))
			if err != nil {
				return err
			}
			if err := m.add(decoded, rect, time.Duration(uint24(chunk[12:]))*time.Millisecond,
				draw.Op(chunk[15]>>1), chunk[15]&1); err != nil {
				return err
			}
		}
		at += 8 + n + n%2
	}
	return nil
}

func (r *sceneRenderer) importedSticker(path string, frame int) (*image.RGBA, error) {
	m := r.stickers[path]
	if m == nil {
		var err error
		m, err = loadSticker(path)
		if err != nil {
			return nil, err
		}
		if r.stickerBytes+m.bytes > 2*stickerCacheBudget {
			clear(r.stickers)
			r.stickerBytes = 0
		}
		if r.stickers == nil {
			r.stickers = make(map[string]*stickerMedia)
		}
		r.stickerBytes += m.bytes
		r.stickers[path] = m
	}
	src := m.at(frame)
	short := min(r.w, r.h) / 5
	key := rasterKey{kind: edit.StickerItem, label: path, source: src}
	if img := r.rasters[key]; img != nil {
		return img, nil
	}
	side := max(src.Rect.Dx(), src.Rect.Dy())
	img := image.NewRGBA(image.Rect(0, 0, max(1, src.Rect.Dx()*short/side), max(1, src.Rect.Dy()*short/side)))
	xdraw.CatmullRom.Scale(img, img.Rect, src, src.Rect, draw.Src, nil)
	r.cacheRaster(key, img)
	return img, nil
}
