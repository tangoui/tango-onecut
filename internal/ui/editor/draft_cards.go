//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/layout"

	"onecut/internal/core/edit"

	"onecut/internal/core/apptext"
)

type draftCardAction struct {
	kind  string
	name  *ui.Signal[string]
	draft recentDraft
}

func (v *View) draftCardMenu(c *ui.Context, d recentDraft) {
	items := []ui.MenuItem{
		{Key: "open", Label: "打开", Icon: lucide.FolderOpen},
		{Key: "rename", Label: "重命名", Icon: lucide.Pencil},
		{Key: "copy", Label: "创建副本", Icon: lucide.Copy},
		{Key: "reveal", Label: "在文件管理器中显示", Icon: lucide.FolderSearch, Disabled: v.RevealDraft == nil},
		{Divider: true},
		{Key: "trash", Label: "移到回收站", Icon: lucide.Trash2, Danger: true},
	}
	if v.trashOnly {
		items = []ui.MenuItem{
			{Key: "restore", Label: "恢复", Icon: lucide.RotateCcw},
			{Key: "purge", Label: "永久删除", Icon: lucide.Trash2, Danger: true},
		}
	}
	menu := ui.Dropdown(c, localizeMenu(items)).Trigger(ui.TriggerClick).MinWidth(180).Body(func() {
		ui.Button(c, "").Icon(lucide.Ellipsis).Size(ui.Small).A11yLabel(tr("草稿菜单 ") + d.Name).Clicked()
	})
	if menu.Clicked() != "" {
		v.Editor.events.drafts.Notify()
	}
	switch menu.Clicked() {
	case "open":
		v.openRecent(d.path)
	case "rename", "purge":
		v.draftAction = draftCardAction{kind: menu.Clicked(), name: ui.NewSignal(d.Name), draft: d}
	case "copy", "reveal", "trash", "restore":
		v.performDraftAction(draftCardAction{kind: menu.Clicked(), draft: d})
	}
}

func (v *View) draftCardDialog(c *ui.Context) {
	a := &v.draftAction
	if a.kind == "" {
		return
	}
	open := ui.NewSignal(true)
	var modal *ui.ModalW
	switch a.kind {
	case "rename":
		modal = ui.Modal(c, open, tr("重命名草稿")).Width(400).Centered().OkText(tr("保存名称")).CancelText(tr("取消")).Body(func() {
			ui.Input(c, a.name).MaxLength(120).Layout(layout.Fill()).A11yLabel(tr("草稿新名称")).Changed()
		})
	case "purge":
		modal = ui.Modal(c, open, tr("永久删除草稿？")).Width(420).Centered().Danger().OkText(tr("永久删除")).CancelText(tr("取消")).Body(func() {
			ui.Paragraph(c, fmt.Sprintf(tr("将永久删除草稿「%s」及其备份，保留素材文件。"), a.draft.Name))
		})
	case "restore":
		v.performDraftAction(*a)
		*a = draftCardAction{}
		v.Editor.events.drafts.Notify()
		return
	}
	if modal != nil && modal.Ok() {
		v.performDraftAction(*a)
		v.Editor.events.drafts.Notify()
	}
	if !open.Peek() || modal != nil && modal.Cancelled() {
		*a = draftCardAction{}
	}
}

func (v *View) performDraftAction(action draftCardAction) {
	d, e := action.draft, v.Editor
	var err error
	switch action.kind {
	case "rename":
		err = edit.RenameDraft(d.path, action.name.Peek())
		if err == nil && e.DraftPath() == d.path {
			err = e.OpenDraft(d.path)
		}
	case "copy":
		var path string
		path, err = copyRecentDraft(d)
		if err == nil {
			v.recordRecent(path)
			if cover := v.recentCovers[d.path]; cover != nil {
				v.recentCovers[path] = cover
			}
		}
	case "reveal":
		if v.RevealDraft != nil {
			err = v.RevealDraft(d.path)
		}
	case "trash":
		err = edit.TrashDraft(d.path)
		if err == nil {
			if current, absErr := filepath.Abs(e.DraftPath()); absErr == nil && current == d.path {
				e.closeDraft()
			}
		}
	case "restore":
		err = edit.RestoreDraft(d.path)
	case "purge":
		err = edit.PurgeDraft(d.path)
		if err == nil {
			if _, statErr := os.Stat(d.path); errors.Is(statErr, os.ErrNotExist) {
				v.recent = slices.DeleteFunc(v.recent, func(path string) bool { return path == d.path })
				v.persistRecent()
			}
			delete(v.recentCovers, d.path)
		}
	}
	if err != nil {
		e.SetError(err)
	} else {
		e.Status = "已保存"
	}
}

func copyRecentDraft(d recentDraft) (string, error) {
	ext := filepath.Ext(d.path)
	base := strings.TrimSuffix(d.path, ext)
	for i := 1; i <= 1000; i++ {
		suffix := tr(" 副本")
		if i > 1 {
			suffix += fmt.Sprintf(" %d", i)
		}
		path := base + suffix + edit.DraftExtension
		if _, _, err := edit.LoadTrashedDraft(path); err == nil {
			continue
		}
		name := []rune(d.Name)
		name = name[:min(len(name), 120-len([]rune(suffix)))]
		if err := edit.CopyDraft(d.path, path, string(name)+suffix); !errors.Is(err, os.ErrExist) {
			return path, err
		}
	}
	return "", apptext.Error("副本名称已被占用")
}
