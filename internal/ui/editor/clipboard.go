//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"path/filepath"
	"runtime"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/icon/lucide"

	"onecut/internal/core/edit"

	"onecut/internal/core/apptext"
)

func (v *View) CopyClip() { v.storeClip(false) }
func (v *View) CutClip()  { v.storeClip(true) }

func (v *View) canEditTimeline() bool {
	return !v.homeOpen && v.Editor.DraftPath() != "" && !v.picking && !field(&v.exportOpen).Peek() &&
		!field(&v.keysOpen).Peek() && !v.Editor.Exporting() && v.transitionUI.id == 0 && v.matteEdit == nil
}

func (v *View) storeClip(cut bool) {
	e := v.Editor
	if !v.canEditTimeline() {
		return
	}
	clip, ok := e.Project().CopyClip(e.SelectedID, filepath.Dir(e.path))
	if !ok {
		return
	}
	if cut {
		if !e.history.Remove(e.SelectedID) {
			e.SetError(apptext.Error("无法剪切所选片段，请检查轨道锁定"))
			return
		}
		e.edited()
	}
	e.clipClipboard = clip
	if !cut {
		e.Status = "已复制片段"
	}
}

func (v *View) PasteClip() {
	e := v.Editor
	if !v.canEditTimeline() || !e.clipClipboard.Ready() {
		return
	}
	id, err := e.history.PasteClip(e.clipClipboard, filepath.Dir(e.path), e.Head)
	if err != nil {
		e.SetError(err)
		return
	}
	e.Select(id)
	v.captionEdit, v.captionTrackEdit = nil, nil
	e.edited()
}

func (v *View) copyProperties() {
	e := v.Editor
	if item, ok := e.Project().Item(e.SelectedID); ok {
		if e.propertyPreview.before == item {
			item = e.propertyPreview.after
		}
		e.propertyClipboard = item
		e.Status = "已复制属性"
	}
}

func (v *View) pasteProperties() {
	e := v.Editor
	if e.history.PasteProperties(e.SelectedID, e.propertyClipboard) {
		e.edited()
	} else {
		e.SetError(apptext.Error("所选片段的属性相同、类型不兼容或轨道已锁定"))
	}
}

func (v *View) timelineClipboard(c *ui.Context, item edit.Item, selected bool) {
	e := v.Editor
	mod := "Ctrl+"
	if runtime.GOOS == "darwin" {
		mod = "⌘"
	}
	properties := selected && item.Kind != edit.MusicItem
	items := []ui.MenuItem{
		{Key: "copy", Label: "复制片段", Icon: lucide.Copy, Shortcut: mod + "C", Disabled: !selected},
		{Key: "cut", Label: "剪切片段", Icon: lucide.Scissors, Shortcut: mod + "X", Disabled: !selected},
		{Key: "paste", Label: "粘贴片段", Icon: lucide.ClipboardPaste, Shortcut: mod + "V", Disabled: !e.clipClipboard.Ready()},
		{Divider: true},
		{Key: "copy-properties", Label: "复制属性", Icon: lucide.Copy, Disabled: !properties},
		{Key: "paste-properties", Label: "粘贴属性", Icon: lucide.Clipboard, Disabled: !properties || e.propertyClipboard.ID == 0},
	}
	menu := ui.Dropdown(c, localizeMenu(items)).Trigger(ui.TriggerClick).MinWidth(175).Body(func() {
		ui.Button(c, "").Icon(lucide.Clipboard).Size(ui.Small).A11yLabel(tr("剪贴板")).Clicked()
	})
	if menu.Clicked() != "" {
		e.events.status.Notify()
		e.events.selection.Notify()
	}
	switch menu.Clicked() {
	case "copy":
		v.CopyClip()
	case "cut":
		v.CutClip()
	case "paste":
		v.PasteClip()
	case "copy-properties":
		v.copyProperties()
	case "paste-properties":
		v.pasteProperties()
	}
}
