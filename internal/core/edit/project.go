package edit

import (
	"encoding/json"
	"errors"

	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"onecut/internal/core/apptext"
)

const FPS = 30
const Version = 10

type Clip struct {
	In  int `json:"in"`
	Out int `json:"out"`
}

type Project struct {
	Version      int                `json:"version"`
	Name         string             `json:"name"`
	Source       string             `json:"-"`
	SourceFrames int                `json:"-"`
	Clips        []Clip             `json:"-"`
	Assets       []Asset            `json:"assets"`
	Items        []Item             `json:"items"`
	Magnet       bool               `json:"magnet"`
	Lanes        int                `json:"lanes"`
	NextID       int                `json:"nextID"`
	Ratio        Ratio              `json:"ratio,omitempty"`
	Transitions  []Transition       `json:"transitions,omitempty"`
	Captions     []Caption          `json:"captions,omitempty"`
	Lyrics       []Caption          `json:"lyrics,omitempty"`
	Fillers      *string            `json:"fillers,omitempty"`
	Cover        Cover              `json:"cover,omitzero"`
	Beats        []int              `json:"beats,omitempty"`
	CaptionStyle CaptionStyle       `json:"captionStyle,omitzero"`
	Tracks       map[int]TrackState `json:"tracks,omitempty"`
}

func New(name string) Project {
	return Project{Version: Version, Name: name, Magnet: true, Lanes: 1, NextID: 1}
}

func (p Project) Length() int {
	length := 0
	for _, c := range p.Items {
		length = max(length, c.End())
	}
	if len(p.Items) == 0 {
		for _, c := range p.Clips {
			length += c.Out - c.In
		}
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
	if len(p.Items) > 0 {
		_, n, ok := p.Sample(frame)
		return n, ok
	}
	i, offset, ok := p.locate(frame)
	if !ok {
		return 0, false
	}
	return p.Clips[i].In + offset, true
}

func (p Project) ClipAt(frame int) int {
	if len(p.Items) > 0 {
		index := 0
		for _, c := range p.Items {
			if c.Track != 0 {
				continue
			}
			if c.Start <= frame && frame < c.End() {
				return index
			}
			index++
		}
		return -1
	}
	i, _, ok := p.locate(frame)
	if !ok {
		return -1
	}
	return i
}

func (p Project) CheckSource() error {
	if len(p.Assets) == 0 {
		return apptext.Error("草稿没有素材")
	}
	for _, asset := range p.Assets {
		if err := asset.Check(); err != nil {
			return err
		}
	}
	return nil
}

func (a Asset) Check() error {
	info, err := os.Stat(a.Path)
	if err != nil {
		return apptext.Errorf("读取素材 %s: %w", a.Path, err)
	}
	if !info.Mode().IsRegular() {
		return apptext.Error("素材必须是普通文件")
	}
	return nil
}

type History struct {
	current    Project
	undo, redo []Project
}

func NewHistory(p Project) *History {
	if len(p.Assets) == 0 && p.Source != "" {
		p = migrate(p.Name, p.Source, p.SourceFrames, p.Clips)
	}
	return &History{current: clone(p)}
}

func clone(p Project) Project {
	p.Clips = slices.Clone(p.Clips)
	p.Assets = slices.Clone(p.Assets)
	p.Items = slices.Clone(p.Items)
	p.Transitions = slices.Clone(p.Transitions)
	p.Captions = slices.Clone(p.Captions)
	p.Lyrics = slices.Clone(p.Lyrics)
	if p.Fillers != nil {
		p.Fillers = new(*p.Fillers)
	}
	p.Beats = slices.Clone(p.Beats)
	p.Tracks = maps.Clone(p.Tracks)
	return p
}

func (h *History) Project() Project { return clone(h.current) }
func (h *History) CanUndo() bool    { return len(h.undo) != 0 }
func (h *History) CanRedo() bool    { return len(h.redo) != 0 }

func (h *History) Rename(name string) bool {
	if name == "" || name == h.current.Name {
		return false
	}
	project := h.Project()
	project.Name = name
	h.commit(project)
	return true
}

func (h *History) commit(p Project) {
	p.refreshLegacy()
	h.undo = append(h.undo, h.current)
	if len(h.undo) > 100 {
		h.undo = h.undo[1:]
	}
	h.current = p
	h.redo = nil
}

func (h *History) Import(path string, frames int) error {
	return h.ImportAssets([]Asset{{Path: path, Frames: frames}})
}

func (h *History) ImportAssets(assets []Asset) error {
	if len(assets) == 0 {
		return nil
	}
	p := h.Project()
	if len(p.Assets)+len(assets) > MaxAssets {
		return apptext.Error("素材数量已达上限")
	}
	known := make(map[string]bool, len(p.Assets))
	for _, a := range p.Assets {
		known[a.Path] = true
	}
	at := p.MainLength()
	for _, a := range assets {
		if a.Path == "" || a.Frames <= 0 || a.Frames > MaxFrames {
			return apptext.Error("素材时长无效或超出上限")
		}
		path, err := filepath.Abs(a.Path)
		if err != nil {
			return err
		}
		if known[path] {
			return apptext.Error("素材已在草稿中")
		}
		known[path] = true
		a.ID, a.Path = p.id(), path
		p.Assets = append(p.Assets, a)
		p.Items = append(p.Items, Item{ID: p.id(), Asset: a.ID, Start: at, Duration: a.Frames})
		at += a.Frames
	}
	p.sort()
	if !h.current.preservesLocked(p) {
		return ErrTrackLocked
	}
	if err := p.validate(); err != nil {
		return err
	}
	h.commit(p)
	return nil
}

func (h *History) Split(frame int) bool {
	c, _, ok := h.current.Sample(frame)
	return ok && h.SplitItem(c.ID, frame)
}

func (h *History) Delete(index int) bool {
	for _, c := range h.current.Items {
		if c.Track == 0 {
			if index == 0 {
				return h.Remove(c.ID)
			}
			index--
		}
	}
	return false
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
	return parseDraftAt(path, filepath.Dir(path))
}

func parseDraftAt(path, assetDir string) (Project, []byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Project{}, nil, err
	}
	var p Project
	if err := json.Unmarshal(data, &p); err != nil {
		return p, nil, err
	}
	if p.Version == 1 {
		var old struct {
			Source       string
			SourceFrames int
			Clips        []Clip
		}
		if err := json.Unmarshal(data, &old); err != nil {
			return p, nil, err
		}
		p = migrate(p.Name, old.Source, old.SourceFrames, old.Clips)
	}
	if p.Version >= 2 && p.Version <= 4 {
		p.Tracks = nil
	}
	if p.Version >= 2 && p.Version <= 5 {
		for i := range p.Items {
			c := &p.Items[i]
			if c.Style.Filter != "" {
				c.Look.Filter, c.Look.Strength = c.Style.Filter, 100
				c.Style.Filter = ""
			}
		}
	}
	if p.Version >= 2 && p.Version <= 9 {
		p.Version = Version
	}
	if err := p.validate(); err != nil {
		return p, nil, err
	}
	for i, a := range p.Assets {
		p.Assets[i].Path = resolveAssetPath(assetDir, a.Path)
	}
	for i, item := range p.Items {
		if path := item.Grade.LUT; path != "" {
			p.Items[i].Grade.LUT = resolveAssetPath(assetDir, path)
		}
		if path := item.Background.Image; path != "" {
			p.Items[i].Background.Image = resolveAssetPath(assetDir, path)
		}
	}
	if p.Cover.Image != "" {
		p.Cover.Image = resolveAssetPath(assetDir, p.Cover.Image)
	}
	p.refreshLegacy()
	return p, data, nil
}

func resolveAssetPath(dir, name string) string {
	// Preserve absolute paths from other operating systems for manual relinking.
	if filepath.IsAbs(name) || strings.HasPrefix(name, `\\`) ||
		(len(name) >= 3 && name[1] == ':' && (name[2] == '/' || name[2] == '\\')) {
		return name
	}
	local := filepath.Join(dir, filepath.FromSlash(name))
	if filepath.Separator == '/' && strings.ContainsRune(name, '\\') {
		// Existing Unix drafts can also refer to a literal backslash in a name.
		if _, err := os.Stat(local); errors.Is(err, os.ErrNotExist) {
			return filepath.Join(dir, strings.ReplaceAll(name, `\`, "/"))
		}
	}
	return local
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
	data, err := draftData(path, p)
	if err != nil {
		return err
	}
	if _, previous, err := parse(path); err == nil {
		if err := atomicWrite(path+".bak", previous, false); err != nil {
			return err
		}
	}
	return atomicWrite(path, data, false)
}

func Create(path string, p Project) error {
	data, err := draftData(path, p)
	if err != nil {
		return err
	}
	return atomicWrite(path, data, true)
}

func draftData(path string, p Project) ([]byte, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	p = clone(p)
	for i, a := range p.Assets {
		rel, err := filepath.Rel(dir, a.Path)
		if err == nil && filepath.IsLocal(rel) {
			p.Assets[i].Path = filepath.ToSlash(rel)
		}
	}
	for i, item := range p.Items {
		if path := item.Grade.LUT; path != "" {
			if rel, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(rel) {
				p.Items[i].Grade.LUT = filepath.ToSlash(rel)
			}
		}
		if path := item.Background.Image; path != "" {
			if rel, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(rel) {
				p.Items[i].Background.Image = filepath.ToSlash(rel)
			}
		}
	}
	if rel, err := filepath.Rel(dir, p.Cover.Image); err == nil && filepath.IsLocal(rel) {
		p.Cover.Image = filepath.ToSlash(rel)
	}
	data, err := json.MarshalIndent(p, "", "  ")
	return append(data, '\n'), err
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
		err = replaceDraft(f.Name(), path)
	}
	if err != nil {
		return err
	}
	return syncDraftDirectory(dir)
}
