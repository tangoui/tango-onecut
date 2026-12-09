package edit

import (
	"path/filepath"

	"onecut/internal/core/apptext"
)

type ClipClipboard struct {
	item     Item
	asset    Asset
	relative string
}

func (c ClipClipboard) Ready() bool { return c.item.ID != 0 }

func (p Project) CopyClip(id int, draftDir string) (ClipClipboard, bool) {
	item, ok := p.Item(id)
	if !ok {
		return ClipClipboard{}, false
	}
	clip := ClipClipboard{item: item}
	if item.Asset != 0 {
		clip.asset, ok = p.Asset(item.Asset)
		if !ok {
			return ClipClipboard{}, false
		}
		clip.asset.Path = resolveAssetPath(draftDir, clip.asset.Path)
		if relative, err := filepath.Rel(draftDir, clip.asset.Path); err == nil && filepath.IsLocal(relative) {
			clip.relative = relative
		}
	}
	return clip, true
}

func (h *History) PasteClip(clip ClipClipboard, draftDir string, at int) (int, error) {
	if !clip.Ready() {
		return 0, apptext.Error("没有可粘贴的片段")
	}
	p := h.Project()
	item := clip.item
	if at < 0 || at > MaxFrames-item.Duration || len(p.Items) >= MaxItems {
		return 0, apptext.Error("片段超出时间线上限")
	}
	canUse := func(track int) bool {
		return !p.Track(track).Locked && p.compatibleTrack(track, item.Kind) &&
			(track != 0 || !p.Magnet || at == p.MainLength()) && !p.overlaps(track, at, at+item.Duration)
	}
	track := item.Track
	if !canUse(track) {
		track = -1
		for lane := range MaxLanes {
			if canUse(lane) {
				track = lane
				break
			}
		}
	}
	if track < 0 {
		return 0, apptext.Error("播放头位置没有可用的轨道")
	}
	if item.Asset != 0 {
		asset := clip.asset
		if clip.relative != "" && asset.Check() != nil {
			candidate := asset
			candidate.Path = filepath.Join(draftDir, clip.relative)
			if candidate.Check() == nil {
				asset = candidate
				item.Matte = Matte{}
			}
		}
		asset.ID = 0
		for _, existing := range p.Assets {
			match := existing
			match.ID = 0
			if match == asset {
				asset.ID = existing.ID
				break
			}
		}
		if asset.ID == 0 {
			if len(p.Assets) >= MaxAssets {
				return 0, apptext.Error("素材数量已达上限")
			}
			asset.ID = p.id()
			p.Assets = append(p.Assets, asset)
		}
		item.Asset = asset.ID
	}
	item.ID, item.Track, item.Start, item.Anchor = p.id(), track, at, 0
	p.Items = append(p.Items, item)
	p.Lanes = max(p.Lanes, track+1)
	if err := h.normalize(&p); err != nil {
		return 0, err
	}
	h.commit(p)
	return item.ID, nil
}

func (h *History) PasteProperties(id int, from Item) bool {
	target, ok := h.current.Item(id)
	if !ok || from.ID == 0 || from.Kind == MusicItem || target.Kind == MusicItem ||
		(from.Kind == EffectItem) != (target.Kind == EffectItem) {
		return false
	}
	style, source := target.Appearance(), from.Appearance()
	style.X, style.Y, style.Scale, style.Opacity = source.X, source.Y, source.Scale, source.Opacity
	style.Light, style.Saturation, style.Filter = source.Light, source.Saturation, source.Filter
	look, typography := from.Look, target.Type
	if target.Kind == TextItem && from.Kind == TextItem {
		typography = from.Type
	}
	if target.Kind != TextItem {
		if look.In.glyph() {
			look.In = Animation{}
		}
		if look.Out.glyph() {
			look.Out = Animation{}
		}
		if look.Loop.glyph() {
			look.Loop = Animation{}
		}
	}
	target.Style, target.Look, target.Type = style, look, typography
	if from.Kind == "" && target.Kind == "" {
		target.Mask, target.Chroma = from.Mask, from.Chroma
		if target.Chroma.Enabled {
			target.Matte = Matte{}
		}
	}
	if from.Keys != nil {
		from.mapKeyframes(0, float64(target.Duration)/float64(from.Duration))
	}
	tracks := make(map[Property][]Keyframe)
	if from.Keys != nil {
		for property, keys := range from.Keys.tracks {
			if _, _, ok := target.PropertyRange(property); ok && property != KeyGain {
				tracks[property] = keys
			}
		}
	}
	if oldGain := target.keyTrack(KeyGain); len(oldGain) > 0 {
		tracks[KeyGain] = oldGain
	}
	target.Keys = nil
	if len(tracks) > 0 {
		target.Keys = &Keyframes{tracks: tracks}
	}
	p := h.Project()
	for i := range p.Items {
		if p.Items[i].ID == id {
			p.Items[i] = target
			return h.finish(p)
		}
	}
	return false
}
