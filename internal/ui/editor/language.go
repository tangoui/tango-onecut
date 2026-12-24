//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"slices"
	"strings"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/layout"

	"onecut/internal/core/apptext"
)

func tr(s string) string { return apptext.Text(s) }

func joinLabel(first, second string) string {
	if apptext.IsEnglish() {
		return strings.TrimSpace(first) + " " + strings.TrimSpace(second)
	}
	return first + second
}

func exportFieldLabel(label string) string {
	if apptext.IsEnglish() {
		return "Export " + strings.ToLower(tr(label))
	}
	return "导出" + label
}

func localizeMenu(items []ui.MenuItem) []ui.MenuItem {
	for i := range items {
		items[i].Label = tr(items[i].Label)
	}
	return items
}

func selectControl(c *ui.Context, value *ui.Signal[string], options []ui.Option) *ui.SelectW {
	localized := slices.Clone(options)
	for i := range localized {
		localized[i].Label = tr(localized[i].Label)
	}
	return ui.Select(c, value, localized)
}

func (v *View) languageSelect(c *ui.Context, width float32) {
	if v.Language == "" {
		return
	}
	choice := ui.NewSignal(v.Language)
	ui.Row(c, func() {
		ui.Icon(c, lucide.Languages).Size(16).Color(secondary)
		if ui.Select(c, choice, []ui.Option{
			{Label: tr("系统默认"), Value: apptext.System},
			{Label: "简体中文", Value: apptext.Chinese},
			{Label: "English", Value: apptext.English},
		}).Size(ui.Small).Width(width).A11yLabel(tr("界面语言")).Changed() {
			if v.SaveLanguage != nil {
				if err := v.SaveLanguage(choice.Peek()); err != nil {
					v.Editor.SetError(apptext.Errorf("无法保存界面语言: %w", err))
					return
				}
			}
			if err := apptext.Use(choice.Peek()); err != nil {
				v.Editor.SetError(err)
				return
			}
			v.Language = choice.Peek()
			v.Editor.events.locale.Notify()
		}
	}, layout.Middle(), layout.Gap(5))
}
