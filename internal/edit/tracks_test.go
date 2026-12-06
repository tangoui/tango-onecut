package edit

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLockedTrackRejectsDirectAndRippleEdits(t *testing.T) {
	h := NewHistory(New("locked"))
	if err := h.Import("main.mov", 120); err != nil {
		t.Fatal(err)
	}
	p := h.Project()
	main, asset := p.Items[0].ID, p.Assets[0].ID
	child, ok := h.Add(asset, 60, 1, 30)
	if !ok || !h.Bind(child, main) || !h.SetTrack(1, TrackState{Locked: true}) {
		t.Fatal("lock fixture")
	}
	before := h.Project()
	for name, change := range map[string]func() bool{
		"move out":                     func() bool { return h.Move(child, 2, 0) },
		"move in":                      func() bool { return h.Move(main, 1, 100) },
		"trim":                         func() bool { return h.Trim(child, false, 80) },
		"left and right delete":        func() bool { return h.CutEdge(child, true, 70) || h.CutEdge(child, false, 70) },
		"split":                        func() bool { return h.SplitItem(child, 70) },
		"freeze":                       func() bool { return h.Freeze(child, 70, 10) },
		"delete":                       func() bool { return h.Remove(child) },
		"style":                        func() bool { return h.Style(child, Style{Scale: 100}, "") },
		"unbind":                       func() bool { return h.Bind(child, 0) },
		"relink":                       func() bool { return h.Relink(asset, "replacement.mov", 120) },
		"split locked child's parent":  func() bool { return h.SplitItem(main, 50) },
		"delete locked child's parent": func() bool { return h.Remove(main) },
		"cross-track ripple":           func() bool { return h.RemoveRanges([]Interval{{10, 20}}) },
	} {
		t.Run(name, func(t *testing.T) {
			if change() || !reflect.DeepEqual(h.Project(), before) {
				t.Fatal("edit changed a locked track")
			}
		})
	}
	if !h.RemoveRanges([]Interval{{100, 110}}) {
		t.Fatal("ripple after the locked clip should proceed")
	}
	if _, err := h.Project().DropPosition(before.Assets[0], 0, 0); !errors.Is(err, ErrTrackLocked) {
		t.Fatalf("magnetic insertion would displace a locked child: %v", err)
	}
}

func TestTrackStateEvaluationUndoAndSave(t *testing.T) {
	h := NewHistory(New("state"))
	if err := h.Import("main.mov", 120); err != nil {
		t.Fatal(err)
	}
	if !h.ReplaceCaptions([]Caption{{Start: 0, End: 30, Text: "caption"}}) ||
		!h.SetTrack(CaptionTrack, TrackState{Hidden: true, Locked: true}) ||
		!h.SetTrack(0, TrackState{Hidden: true, Muted: true}) {
		t.Fatal("apply switches")
	}
	p := h.Project()
	layers := p.Scene(5)
	if len(layers) != 1 || layers[0].Visible() || layers[0].Audible() {
		t.Fatalf("hidden/muted video: %+v", layers)
	}
	if _, ok := p.CaptionAt(5); ok || h.ReplaceCaptions(nil) {
		t.Fatal("hidden caption was evaluated, or locked caption was edited")
	}
	if !h.Undo() || !h.Project().Scene(5)[0].Visible() || !h.Project().Scene(5)[0].Audible() ||
		!h.Undo() || h.Project().Track(CaptionTrack).Locked || !h.Redo() || !h.Redo() {
		t.Fatal("switch undo and redo")
	}
	path := filepath.Join(t.TempDir(), "test.yijian")
	if err := Save(path, h.Project()); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := Load(path)
	if err != nil || loaded.Track(0) != p.Track(0) || loaded.Track(CaptionTrack) != p.Track(CaptionTrack) {
		t.Fatalf("track state changed after reopen: %+v %v", loaded, err)
	}
	path = filepath.Join(t.TempDir(), "v4.yijian")
	old := []byte(`{"version":4,"name":"old","assets":[{"id":1,"path":"a.mov","frames":60}],"items":[{"id":2,"asset":1,"track":0,"start":0,"in":0,"duration":60}],"magnet":true,"lanes":1,"nextID":3,"captions":[{"Start":0,"End":10,"Text":"old"}]}`)
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, _, err = Load(path)
	if err != nil || loaded.Version != Version || loaded.Track(0) != (TrackState{}) ||
		!loaded.Scene(0)[0].Visible() || !loaded.Scene(0)[0].Audible() {
		t.Fatalf("v4 migration: %+v %v", loaded, err)
	}
	if _, ok := loaded.CaptionAt(0); !ok {
		t.Fatal("migrated caption is invisible")
	}
}

func TestDropAssetsUsesCompatibleTracksAndOneUndo(t *testing.T) {
	h := NewHistory(New("drop"))
	if err := h.ImportAssets([]Asset{{Path: "first.mov", Frames: 60}, {Path: "second.mov", Frames: 60}}); err != nil {
		t.Fatal(err)
	}
	before := h.Project()
	assets := []Asset{{Path: "drop-a.mov", Frames: 20}, {Path: "drop-b.mov", Frames: 25}}
	preview, err := before.DropPosition(assets[0], 0, 46)
	if err != nil || preview != (Placement{Track: 0, Start: 60}) {
		t.Fatalf("main insertion preview: %+v %v", preview, err)
	}
	ids, err := h.DropAssets(assets, 0, 46)
	p := h.Project()
	if err != nil || len(ids) != 2 || len(p.Items) != 4 || p.Items[1].ID != ids[0] || p.Items[2].ID != ids[1] || p.Items[3].Start != 105 {
		t.Fatalf("ordered magnetic insert: %+v %v", p.Items, err)
	}
	if !h.Undo() || !reflect.DeepEqual(h.Project(), before) || !h.Redo() || !reflect.DeepEqual(h.Project(), p) {
		t.Fatal("multi-file placement must undo both import and placement")
	}
	audio := Asset{Path: "music.wav", Frames: 15, Audio: true}
	if _, err := p.DropPosition(audio, 0, 0); !errors.Is(err, ErrTrackIncompatible) {
		t.Fatalf("main accepted audio: %v", err)
	}
	if _, err := h.DropAssets([]Asset{audio}, NewTrack, 50); err != nil || h.Project().Items[4].Kind != MusicItem {
		t.Fatalf("audio did not create a lane: %v", err)
	}
	if _, err := h.Project().DropPosition(assets[0], 1, 0); !errors.Is(err, ErrTrackIncompatible) {
		t.Fatalf("audio lane accepted video: %v", err)
	}
	if !h.SetTrack(1, TrackState{Locked: true}) {
		t.Fatal("lock audio lane")
	}
	if _, err := h.Project().DropPosition(audio, 1, 0); !errors.Is(err, ErrTrackLocked) {
		t.Fatalf("drop on locked lane: %v", err)
	}
	if !h.SetMagnet(false) {
		t.Fatal("disable magnet")
	}
	if _, err := h.Project().DropPosition(assets[0], 0, 20); !errors.Is(err, ErrDropOverlap) {
		t.Fatalf("nonmagnetic overlapping placement: %v", err)
	}
	if place, err := h.Project().DropPosition(assets[0], 0, 180); err != nil || place.Start != 180 {
		t.Fatalf("nonmagnetic placement: %+v %v", place, err)
	}
	ids, err = h.DropAssets(assets[:1], NewTrack, 80)
	if err != nil || len(ids) != 1 {
		t.Fatalf("drop video as PIP: %v", err)
	}
	pip, _ := h.Project().Item(ids[0])
	if pip.Appearance().Scale != 40 {
		t.Fatalf("drop video as PIP should use the prototype scale: %+v", pip.Appearance())
	}
}

func TestTrackMuteStacksWithClipMuteAndHideIsVisual(t *testing.T) {
	h := NewHistory(New("mix"))
	if err := h.Import("main.mov", 90); err != nil {
		t.Fatal(err)
	}
	main := h.Project().Items[0]
	style := main.Appearance()
	style.Mute = true
	if !h.Style(main.ID, style, "") || !h.SetTrack(0, TrackState{Hidden: true, Muted: true}) ||
		!h.SetTrack(0, TrackState{Hidden: true}) {
		t.Fatal("prepare clip mute and toggle track mute")
	}
	if layer := h.Project().Scene(5)[0]; layer.Visible() || layer.Audible() {
		t.Fatal("track unmute must retain clip mute")
	}
	style.Mute = false
	if !h.Style(main.ID, style, "") {
		t.Fatal("unmute clip")
	}
	if layer := h.Project().Scene(5)[0]; layer.Visible() || !layer.Audible() {
		t.Fatal("hiding a track only suppresses its picture")
	}
}
