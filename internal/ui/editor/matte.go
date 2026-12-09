//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"image"
	"io"
	"os"
	"path/filepath"
	"sort"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"

	"onecut/internal/core/apptext"
)

const matteMagic = "YJMAT-VISION1-B3"
const matteW, matteH = 160, 90
const matteRecord = 12 + matteW*matteH
const matteHeader = len(matteMagic) + sha256.Size + 16
const matteBudget = 128 << 20

type matteCache struct {
	file *os.File
	pts  []int64
	fit  image.Rectangle
	src  os.FileInfo
}

func aiCache() (string, error) {
	if root := os.Getenv("YIJIAN_AI_CACHE"); root != "" {
		return root, nil
	}
	root, err := os.UserCacheDir()
	return filepath.Join(root, "Yijian", "LocalAI"), err
}

func fileDigest(ctx context.Context, path string) ([32]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return [32]byte{}, err
	}
	defer f.Close()
	digest := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return [32]byte{}, err
		}
		n, err := f.Read(buf)
		digest.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return [32]byte{}, err
		}
	}
	var result [32]byte
	copy(result[:], digest.Sum(nil))
	return result, nil
}

func fitPixels(img *image.RGBA) image.Rectangle {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	x0, x1, y0, y1 := 0, w, 0, h
	for x0 < x1 && img.Pix[img.PixOffset(x0, h/2)+3] == 0 {
		x0++
	}
	for x1 > x0 && img.Pix[img.PixOffset(x1-1, h/2)+3] == 0 {
		x1--
	}
	for y0 < y1 && img.Pix[img.PixOffset(w/2, y0)+3] == 0 {
		y0++
	}
	for y1 > y0 && img.Pix[img.PixOffset(w/2, y1-1)+3] == 0 {
		y1--
	}
	return image.Rect(x0, y0, x1, y1)
}

func buildMatte(ctx context.Context, a edit.Asset, progress func(float64)) (string, error) {
	sum, err := fileDigest(ctx, a.Path)
	if err != nil {
		return "", err
	}
	key := sha256.Sum256(append([]byte(matteMagic), sum[:]...))
	name := hex.EncodeToString(key[:])
	root, err := aiCache()
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	dest := filepath.Join(root, name+".mask")
	if known, err := openMatte(a.Path, name); err == nil {
		known.file.Close()
		return name, nil
	}
	temp, err := os.CreateTemp(root, ".matte-*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	reader, err := engine.OpenReaderSize(a.Path, 320, 180)
	if err != nil {
		return "", err
	}
	defer reader.Close()
	segmenter, err := engine.OpenPersonMatte()
	if err != nil {
		return "", err
	}
	defer segmenter.Close()
	writer := bufio.NewWriterSize(temp, 256<<10)
	raw, record := make([]byte, 320*180*4), make([]byte, matteRecord)
	last := int64(-1 << 62)
	n := 0
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		pts, err := reader.Next(raw)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		if pts <= last {
			continue
		}
		if (n+1)*matteRecord+matteHeader > matteBudget {
			return "", apptext.Error("遮罩超过 128 MiB，请使用更短素材")
		}
		im := frameImageSized(raw, 320, 180)
		if n == 0 {
			fit := fitPixels(im)
			head := append([]byte(matteMagic), sum[:]...)
			for _, v := range []int{fit.Min.X, fit.Min.Y, fit.Max.X, fit.Max.Y} {
				head = binary.LittleEndian.AppendUint32(head, uint32(v))
			}
			if _, err := writer.Write(head); err != nil {
				return "", err
			}
		}
		if err := segmenter.Mask(im, record[12:], matteW, matteH); err != nil {
			return "", err
		}
		binary.LittleEndian.PutUint64(record, uint64(pts))
		binary.LittleEndian.PutUint32(record[8:], crc32.ChecksumIEEE(record[12:]))
		if _, err := writer.Write(record); err != nil {
			return "", err
		}
		n++
		last = pts
		progress(min(.99, float64(pts)*30/1e6/float64(a.Frames)))
	}
	if n == 0 {
		return "", apptext.Error("素材没有可分割帧")
	}
	if err := writer.Flush(); err != nil {
		return "", err
	}
	if err := temp.Sync(); err != nil {
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if current, err := fileDigest(ctx, a.Path); err != nil || current != sum {
		return "", apptext.Error("生成遮罩期间素材已修改")
	}
	return name, os.Rename(temp.Name(), dest)
}

func openMatte(source, key string) (*matteCache, error) {
	if !(edit.Matte{Key: key}).Valid() {
		return nil, apptext.Error("遮罩标识无效")
	}
	root, err := aiCache()
	if err != nil {
		return nil, err
	}
	src, err := os.Stat(source)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(root, key+".mask"))
	if err != nil {
		return nil, apptext.Error("遮罩缓存缺失，请重新运行人像抠像")
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := fi.Size()
	if size <= int64(matteHeader) || size > matteBudget || (size-int64(matteHeader))%matteRecord != 0 {
		return nil, apptext.Error("遮罩缓存大小错误")
	}
	head := make([]byte, matteHeader)
	if _, err := io.ReadFull(f, head); err != nil {
		return nil, err
	}
	sum, err := fileDigest(context.Background(), source)
	if err != nil {
		return nil, err
	}
	name := sha256.Sum256(append([]byte(matteMagic), sum[:]...))
	if string(head[:len(matteMagic)]) != matteMagic || string(head[len(matteMagic):len(matteMagic)+32]) != string(sum[:]) ||
		hex.EncodeToString(name[:]) != key {
		return nil, apptext.Error("遮罩与当前源素材不符")
	}
	tail := head[len(head)-16:]
	fit := image.Rect(int(binary.LittleEndian.Uint32(tail)), int(binary.LittleEndian.Uint32(tail[4:])),
		int(binary.LittleEndian.Uint32(tail[8:])), int(binary.LittleEndian.Uint32(tail[12:])))
	if fit.Empty() || !fit.In(image.Rect(0, 0, 320, 180)) {
		return nil, apptext.Error("遮罩空间索引损坏")
	}
	p := &matteCache{file: f, fit: fit, src: src, pts: make([]int64, (size-int64(matteHeader))/matteRecord)}
	var stamp [8]byte
	for i := range p.pts {
		if _, err := f.ReadAt(stamp[:], int64(matteHeader+i*matteRecord)); err != nil {
			return nil, err
		}
		p.pts[i] = int64(binary.LittleEndian.Uint64(stamp[:]))
		if i > 0 && p.pts[i] <= p.pts[i-1] {
			return nil, apptext.Error("遮罩 PTS 损坏")
		}
	}
	ok = true
	return p, nil
}

func (m *matteCache) mask(pts int64) ([]byte, error) {
	i := sort.Search(len(m.pts), func(i int) bool { return m.pts[i] >= pts })
	if i >= len(m.pts) || m.pts[i] != pts {
		return nil, apptext.Error("该源帧缺少遮罩")
	}
	buf := make([]byte, matteRecord-8)
	if _, err := m.file.ReadAt(buf, int64(matteHeader+i*matteRecord+8)); err != nil {
		return nil, err
	}
	if crc32.ChecksumIEEE(buf[4:]) != binary.LittleEndian.Uint32(buf) {
		return nil, apptext.Error("遮罩帧损坏")
	}
	return buf[4:], nil
}

func applyMatte(src *image.RGBA, fit image.Rectangle, mask []byte, settings edit.Matte) *image.RGBA {
	dest := image.NewRGBA(src.Rect)
	target := fitPixels(src)
	if target.Empty() {
		return dest
	}
	width := max(1, settings.Feather*255/100)
	strength := settings.Strength
	xcoord := make([]int, target.Dx())
	for x := range xcoord {
		xcoord[x] = max(0, min((matteW-1)*256, (fit.Min.X*256+(2*x+1)*fit.Dx()*128/target.Dx())*matteW/320-128))
	}
	for y := target.Min.Y; y < target.Max.Y; y++ {
		yq := max(0, min((matteH-1)*256, (fit.Min.Y*256+(2*(y-target.Min.Y)+1)*fit.Dy()*128/target.Dy())*matteH/180-128))
		sy, fy := yq/256, yq%256
		row, next := sy*matteW, min(sy+1, matteH-1)*matteW
		for x := target.Min.X; x < target.Max.X; x++ {
			xq := xcoord[x-target.Min.X]
			sx, fx := xq/256, xq%256
			right := min(sx+1, matteW-1)
			top := int(mask[row+sx])*(256-fx) + int(mask[row+right])*fx
			bottom := int(mask[next+sx])*(256-fx) + int(mask[next+right])*fx
			value := (top*(256-fy) + bottom*fy + 32768) >> 16
			a := min(255, max(0, (value-128+width/2)*255/width))
			a = (255*(100-strength) + a*strength) / 100
			i := src.PixOffset(x, y)
			for j := range 4 {
				dest.Pix[i+j] = uint8(int(src.Pix[i+j]) * a / 255)
			}
		}
	}
	return dest
}
