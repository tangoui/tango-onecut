package edit

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

const FPS = 30
const Version = 1

type Clip struct {
	In  int `json:"in"`
	Out int `json:"out"`
}

type Project struct {
	Version      int    `json:"version"`
	Name         string `json:"name"`
	Source       string `json:"source,omitempty"`
	SourceFrames int    `json:"sourceFrames,omitempty"`
	Clips        []Clip `json:"clips"`
}

func New(name string) Project { return Project{Version: Version, Name: name, Clips: []Clip{}} }

func (p Project) Length() int {
	length := 0
	for _, c := range p.Clips {
		length += c.Out - c.In
	}
	return length
}

func (p Project) locate(frame int) (index, offset int, ok bool) {
	if frame < 0 {
		return 0, 0, false
	}
	for i, c := range p.Clips {
		length := c.Out - c.In
		if frame < length {
			return i, frame, true
		}
		frame -= length
	}
	return 0, 0, false
}

func (p Project) SourceFrame(frame int) (int, bool) {
	i, offset, ok := p.locate(frame)
	if !ok {
		return 0, false
	}
	return p.Clips[i].In + offset, true
}

func (p Project) ClipAt(frame int) int {
	i, _, ok := p.locate(frame)
	if !ok {
		return -1
	}
	return i
}

func (p Project) CheckSource() error {
	if p.Source == "" {
		return errors.New("草稿没有素材")
	}
	info, err := os.Stat(p.Source)
	if err != nil {
		return fmt.Errorf("读取素材 %s: %w", p.Source, err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("素材必须是普通文件")
	}
	return nil
}

func (p Project) validate() error {
	if p.Version != Version || p.Name == "" || p.SourceFrames < 0 ||
		(p.Source == "") != (p.SourceFrames == 0) {
		return errors.New("不支持或无法读取此草稿")
	}
	end := 0
	for _, c := range p.Clips {
		if c.In < end || c.In >= c.Out || c.Out > p.SourceFrames {
			return errors.New("草稿含有无效片段")
		}
		end = c.Out
	}
	return nil
}

type History struct {
	current    Project
	undo, redo []Project
}

func NewHistory(p Project) *History { return &History{current: clone(p)} }

func clone(p Project) Project {
	p.Clips = slices.Clone(p.Clips)
	return p
}

func (h *History) Project() Project { return clone(h.current) }
func (h *History) CanUndo() bool    { return len(h.undo) != 0 }
func (h *History) CanRedo() bool    { return len(h.redo) != 0 }

func (h *History) commit(p Project) {
	h.undo = append(h.undo, h.current)
	if len(h.undo) > 100 {
		h.undo = h.undo[1:]
	}
	h.current = p
	h.redo = nil
}

func (h *History) Import(path string, frames int) error {
	if h.current.Source != "" || path == "" || frames <= 0 {
		return errors.New("每个草稿支持导入一个视频")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	p := h.Project()
	p.Source, p.SourceFrames, p.Clips = absolute, frames, []Clip{{0, frames}}
	h.commit(p)
	return nil
}

func (h *History) Split(frame int) bool {
	index, offset, ok := h.current.locate(frame)
	if !ok || offset == 0 {
		return false
	}
	p := h.Project()
	c := p.Clips[index]
	at := c.In + offset
	p.Clips[index].Out = at
	p.Clips = slices.Insert(p.Clips, index+1, Clip{at, c.Out})
	h.commit(p)
	return true
}

func (h *History) Delete(index int) bool {
	if index < 0 || index >= len(h.current.Clips) {
		return false
	}
	p := h.Project()
	p.Clips = slices.Delete(p.Clips, index, index+1)
	h.commit(p)
	return true
}

func (h *History) Undo() bool {
	if !h.CanUndo() {
		return false
	}
	h.redo = append(h.redo, h.current)
	last := len(h.undo) - 1
	h.current = h.undo[last]
	h.undo = h.undo[:last]
	return true
}

func (h *History) Redo() bool {
	if !h.CanRedo() {
		return false
	}
	h.undo = append(h.undo, h.current)
	last := len(h.redo) - 1
	h.current = h.redo[last]
	h.redo = h.redo[:last]
	return true
}

func parse(path string) (Project, []byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Project{}, nil, err
	}
	var p Project
	if err := json.Unmarshal(data, &p); err != nil {
		return p, nil, err
	}
	if err := p.validate(); err != nil {
		return p, nil, err
	}
	if p.Source != "" && !filepath.IsAbs(p.Source) {
		p.Source = filepath.Join(filepath.Dir(path), p.Source)
	}
	return p, data, nil
}

func Load(path string) (Project, bool, error) {
	p, _, err := parse(path)
	if err == nil {
		return p, false, nil
	}
	p, _, backup := parse(path + ".bak")
	if backup == nil {
		return p, true, nil
	}
	return Project{}, false, err
}

func Save(path string, p Project) error {
	if err := p.validate(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if p.Source != "" {
		rel, err := filepath.Rel(dir, p.Source)
		if err == nil && filepath.IsLocal(rel) {
			p.Source = rel
		}
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if _, previous, err := parse(path); err == nil {
		if err := atomicWrite(path+".bak", previous, false); err != nil {
			return err
		}
	}
	return atomicWrite(path, append(data, '\n'), false)
}

func Create(path string, p Project) error {
	if err := p.validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, append(data, '\n'), true)
}

func atomicWrite(path string, data []byte, exclusive bool) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".draft-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if exclusive {
		err = os.Link(f.Name(), path)
	} else {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return err
	}
	directory, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}
