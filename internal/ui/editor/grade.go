//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"onecut/internal/core/edit"
	"onecut/internal/core/engine"

	"onecut/internal/core/apptext"
)

type cachedCube struct {
	info os.FileInfo
	lut  *edit.Cube
}

type gradeTableKey struct {
	grade edit.Grade
	lut   *edit.Cube
}

func (r *sceneRenderer) gradeTable(grade edit.Grade) (*engine.GradeTable, error) {
	if !grade.Active() {
		return nil, nil
	}
	var cube *edit.Cube
	if grade.LUT != "" && grade.Strength > 0 {
		info, err := os.Stat(grade.LUT)
		if err != nil {
			return nil, apptext.Errorf("读取 LUT %s: %w", filepath.Base(grade.LUT), err)
		}
		cached := r.cubes[grade.LUT]
		if cached.info == nil || !os.SameFile(cached.info, info) || cached.info.Size() != info.Size() || !cached.info.ModTime().Equal(info.ModTime()) {
			f, err := os.Open(grade.LUT)
			if err != nil {
				return nil, err
			}
			lut, err := edit.ParseCube(f)
			_ = f.Close()
			if err != nil {
				return nil, err
			}
			if len(r.cubes) >= 8 || r.cubes == nil {
				r.cubes = make(map[string]cachedCube)
			}
			cached = cachedCube{info, lut}
			r.cubes[grade.LUT] = cached
		}
		cube = cached.lut
	}
	grade.LUT = ""
	key := gradeTableKey{grade, cube}
	if table := r.gradeTables[key]; table != nil {
		return table, nil
	}
	n := 33
	if cube != nil {
		if grade.HSL == ([8][3]int{}) && grade.Curves == ([4][5]edit.CurvePoint{}) {
			n = cube.Size()
		} else {
			n = max(n, cube.Size())
		}
	}
	table := engine.NewGradeTable(n, func(red, green, blue float32) (float32, float32, float32) {
		return grade.Apply(red, green, blue, cube)
	})
	if len(r.gradeTables) >= 8 || r.gradeTables == nil {
		r.gradeTables = make(map[gradeTableKey]*engine.GradeTable)
	}
	r.gradeTables[key] = table
	return table, nil
}

func importCube(path, draft string) (string, error) {
	if !strings.EqualFold(filepath.Ext(path), ".cube") {
		return "", apptext.Error("请选择 .cube LUT 文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, edit.MaxCubeFile+1))
	if err != nil {
		return "", err
	}
	if _, err := edit.ParseCube(bytes.NewReader(data)); err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	dir := filepath.Join(filepath.Dir(draft), "luts")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	dst := filepath.Join(dir, fmt.Sprintf("%x-%s.cube", sum[:12], name))
	if existing, err := os.Open(dst); err == nil {
		hash := sha256.New()
		_, err := io.Copy(hash, io.LimitReader(existing, edit.MaxCubeFile+1))
		_ = existing.Close()
		if err == nil && bytes.Equal(hash.Sum(nil), sum[:]) {
			return dst, nil
		}
	}
	temp, err := os.CreateTemp(dir, ".import-*.cube")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(data)
	if err := errors.Join(err, temp.Sync(), temp.Close()); err != nil {
		return "", err
	}
	return dst, os.Rename(temp.Name(), dst)
}

func (c *Controller) importGradeLUT(id int, path string) error {
	p := c.Project()
	item, ok := p.Item(id)
	if !ok || item.Kind != "" || p.Track(item.Track).Locked {
		return apptext.Error("请选择可编辑的视频片段")
	}
	lut, err := importCube(path, c.path)
	if err != nil {
		return err
	}
	grade := item.Grade
	grade.LUT, grade.Strength = lut, 100
	if c.history.SetGrade(id, grade) {
		c.edited()
	}
	return nil
}
