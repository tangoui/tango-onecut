//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/appupdate"
	"onecut/internal/core/edit"
)

//go:embed home-reel.png
var homeReelPNG []byte

var homeReel, _ = png.Decode(bytes.NewReader(homeReelPNG))

//go:embed brand.png
var brandPNG []byte

var brandImage, _ = png.Decode(bytes.NewReader(brandPNG))

const AppName = "OneCut"

func (v *View) loadRecent() {
	if v.recentLoaded {
		return
	}
	v.recentLoaded = true
	if data, err := os.ReadFile(v.RecentPath); err == nil {
		_ = json.Unmarshal(data, &v.recent)
	}
}

func (v *View) openRecent(path string) {
	err := v.Editor.OpenDraft(path)
	if v.Editor.DraftPath() == path {
		v.openedDraft()
	}
	v.Editor.SetError(err)
}

func (v *View) openedDraft() {
	defer v.Editor.events.route.Notify()
	v.homeOpen, v.nameEditing = false, false
	v.timelineUI, v.canvasDrag = trackView{}, canvasGesture{}
	v.assetDrag = assetDrag{}
	v.libraryTab, v.inspectorTab = libraryMedia, ""
	v.inspectorUI, v.transitionUI = appearanceDialog{}, appearanceDialog{}
	v.captionEdit, v.captionTrackEdit, v.matteEdit = nil, nil, nil
	v.loadRecent()
	path, err := filepath.Abs(v.Editor.DraftPath())
	if err != nil {
		return
	}
	v.recordRecent(path)
}

func (v *View) recordRecent(path string) {
	v.recent = slices.DeleteFunc(v.recent, func(recent string) bool { return recent == path })
	v.recent = append([]string{path}, v.recent...)
	v.persistRecent()
}

func (v *View) persistRecent() {
	if v.RecentPath != "" && os.MkdirAll(filepath.Dir(v.RecentPath), 0700) == nil {
		data, _ := json.Marshal(v.recent)
		_ = atomicAIWrite(v.RecentPath, data, false)
	}
}

type recentDraft struct {
	path string
	info os.FileInfo
	edit.Project
}

func (v *View) rememberCover(p edit.Project) {
	for _, a := range p.Assets {
		visual := v.Editor.Visuals[a.ID]
		if a.Audio || visual == nil || len(visual.Thumbs) == 0 {
			continue
		}
		path, err := filepath.Abs(v.Editor.DraftPath())
		if err == nil {
			if v.recentCovers == nil {
				v.recentCovers = make(map[string]image.Image)
			}
			v.recentCovers[path] = visual.Thumbs[0]
		}
		return
	}
}

func (v *View) recentDrafts() []recentDraft {
	v.loadRecent()
	var drafts []recentDraft
	for _, path := range v.recent {
		trashed, trashInfo, trashErr := edit.LoadTrashedDraft(path)
		if v.trashOnly {
			if trashErr == nil {
				drafts = append(drafts, recentDraft{path, trashInfo, trashed})
			}
			continue
		}
		if trashErr == nil {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if project, _, err := edit.Load(path); err == nil {
			drafts = append(drafts, recentDraft{path, info, project})
		}
	}
	return drafts
}

func (v *View) home(c *ui.Context) {
	drafts := v.recentDrafts()
	ui.Row(c, func() {
		lineRight(ui.Column(c, func() {
			v.homeNav(c, tr("首页"), lucide.House, !v.draftsOnly && !v.trashOnly, func() { v.draftsOnly, v.trashOnly = false, false })
			v.homeNav(c, tr("我的草稿"), lucide.FolderOpen, v.draftsOnly, func() { v.draftsOnly, v.trashOnly = true, false })
			v.homeNav(c, tr("回收站"), lucide.Trash2, v.trashOnly, func() { v.draftsOnly, v.trashOnly = false, true })
			ui.Spacer(c)
			v.languageSelect(c, 138)
			v.button(c, tr("检查更新"), lucide.Download, false, func() { v.startUpdate(false) })
			ui.Column(c, func() {
				ui.Text(c, tr("导出不带水印")).Size(12).Strong()
				ui.Text(c, "OneCut "+appupdate.Version).Size(11).Color(muted)
			}, layout.Pad(12), layout.Gap(5)).Bg(panelAlt).Radius(10)
		}, layout.W(220), layout.PadVH(18, 12), layout.Gap(4)))
		ui.Scroll(c, func() {
			ui.Column(c, func() {
				if !v.draftsOnly && !v.trashOnly {
					v.homeHero(c, drafts)
				}
				ui.Row(c, func() {
					title := "我的草稿"
					if v.trashOnly {
						title = "回收站"
					}
					ui.Text(c, tr(title)).Size(17).FontFamily(displayFont).Strong()
					ui.Text(c, fmt.Sprint(len(drafts))).Size(11).Color(muted)
					ui.Spacer(c)
					ui.Input(c, field(&v.draftSearch)).Width(166).Prefix(lucide.Search).Placeholder(tr("搜索草稿")).A11yLabel(tr("搜索草稿")).Changed()
					if field(&v.draftSort).Get(c) == "" {
						field(&v.draftSort).Set("最近修改")
					}
					selectControl(c, field(&v.draftSort), ui.Opts("最近修改", "名称")).Width(98).A11yLabel(tr("排序草稿")).Changed()
					if v.draftsOnly {
						v.button(c, tr("打开草稿"), lucide.FolderOpen, false, func() { v.Choose(OpenDraft) })
					}
				}, layout.Gap(10), layout.Middle())
				v.draftCards(c, drafts)
				if v.Editor.Status != "" && v.Editor.Status != "已保存" {
					ui.Paragraph(c, tr(v.Editor.Status)).Size(12).Color(secondary)
				}
			}, layout.PadVH(28, 32), layout.Gap(20))
		}, layout.Grow(1), layout.MinW(0))
	}, layout.Fill()).Bg(panel).Border(1, line).Radius(12).Clip()
	v.draftCardDialog(c)
}

func (v *View) homeNav(c *ui.Context, name string, glyph *icon.Icon, selected bool, action func()) {
	style := toolGhost
	if selected {
		style = toolSolid
	}
	v.actionBox(c, name, false, style, func(ink color.NRGBA) {
		ui.Icon(c, glyph).Size(16).Color(ink)
		ui.Text(c, tr(name)).Strong().Color(ink)
	}, action, layout.Dir(layout.Row), layout.H(36), layout.PadVH(0, 10), layout.Middle(), layout.Gap(10))
}

func (v *View) homeHero(c *ui.Context, drafts []recentDraft) {
	ui.Row(c, func() {
		ui.Column(c, func() {
			ui.Spacer(c)
			ui.Text(c, tr("开始创作")).Size(30).FontFamily(displayFont).Strong()
			ui.Text(c, fmt.Sprintf(tr("新建草稿，或打开已有的 %s 草稿。"), AppName)).Color(secondary).Size(12)
			ui.Row(c, func() {
				v.primary(c, tr("新建草稿"), lucide.Plus, false, func() { v.Choose(NewDraft) })
				v.button(c, tr("导入素材"), lucide.Import, false, func() {
					v.chooseAfter(NewDraft, func() { v.Choose(ImportVideo) })
				})
				v.button(c, tr("打开草稿"), lucide.FolderOpen, false, func() { v.Choose(OpenDraft) })
			}, layout.Gap(8), layout.Middle(), layout.WrapItems())
		}, layout.Grow(1.1), layout.Basis(0), layout.H(268), layout.Gap(10), layout.Pad(26)).
			Bg(panelAlt).Radius(14).DashedBorder(1, lineStrong).Paint(func(l *paint.List, r geom.Rect) {
			if homeReel != nil && r.W >= 326 {
				w, h := float32(homeReel.Bounds().Dx()), float32(homeReel.Bounds().Dy())
				l.DrawImage(homeReel, geom.R(r.Right()-w-13, r.Y+5, w, h), geom.Radii{})
			}
		})
		ui.Column(c, func() {
			ui.Row(c, func() {
				v.quickCard(c, drafts, "识别字幕", lucide.Subtitles)
				v.quickCard(c, drafts, "智能去停顿", lucide.AudioLines)
			}, layout.Grow(1), layout.Gap(10))
			ui.Row(c, func() {
				v.quickCard(c, drafts, "智能抠像", lucide.ScanFace)
				ui.Div(c, layout.Grow(1), layout.Basis(0))
			}, layout.Grow(1), layout.Gap(10))
		}, layout.Grow(1), layout.Basis(0), layout.Gap(10))
	}, layout.Gap(14))
}

func (v *View) quickCard(c *ui.Context, drafts []recentDraft, name string, glyph *icon.Icon) {
	v.actionBox(c, name, false, toolSolid, func(ink color.NRGBA) {
		ui.Column(c, func() { ui.Icon(c, glyph).Size(16).Color(accent) }, layout.Size(30, 30), layout.Center()).
			Bg(accentSoft).Radius(8)
		ui.Text(c, tr(name)).Strong().Color(ink)
		ui.Text(c, tr("本地运行")).Size(11).Strong().Color(success)
	}, func() {
		focus := func() {
			v.libraryTab = libraryAI
			v.aiFocus = map[string]aiKind{"识别字幕": aiSubtitle, "智能去停顿": aiSilence, "智能抠像": aiMatte}[name]
		}
		if len(drafts) != 0 {
			v.openRecent(drafts[0].path)
			if !v.homeOpen && v.Editor.DraftPath() != "" {
				focus()
			}
		} else {
			v.chooseAfter(NewDraft, focus)
		}
	}, layout.Grow(1), layout.Basis(0), layout.Pad(14), layout.Gap(6))
}

func (v *View) draftCards(c *ui.Context, drafts []recentDraft) {
	var filtered []recentDraft
	for _, d := range drafts {
		if strings.Contains(strings.ToLower(d.Name), strings.ToLower(field(&v.draftSearch).Get(c))) {
			filtered = append(filtered, d)
		}
	}
	if len(filtered) == 0 {
		message := "还没有草稿，点「新建草稿」开始"
		if field(&v.draftSearch).Get(c) != "" {
			message = "没有找到匹配的草稿"
		} else if v.draftsOnly {
			message = "还没有最近草稿"
		} else if v.trashOnly {
			message = "回收站是空的"
		}
		ui.Column(c, func() { ui.Text(c, tr(message)).Color(muted) }, layout.H(98), layout.Center()).DashedBorder(1, lineStrong).Radius(12)
		return
	}
	slices.SortStableFunc(filtered, func(a, b recentDraft) int {
		if field(&v.draftSort).Get(c) == "名称" {
			return strings.Compare(a.Name, b.Name)
		}
		return b.info.ModTime().Compare(a.info.ModTime())
	})
	cardWidth := max(158, min(224, (c.Size().W-345)/3))
	ui.Row(c, func() {
		for _, d := range filtered {
			ui.Key(c, d.path, func() {
				ui.Column(c, func() {
					label := tr("打开 ") + d.Name
					action := func() { v.openRecent(d.path) }
					if v.trashOnly {
						label = d.Name
						action = func() { v.draftAction = draftCardAction{kind: "restore", draft: d} }
					}
					v.actionBox(c, label, false, toolGhost, func(ink color.NRGBA) {
						ui.Column(c, func() {
							if v.recentCovers[d.path] == nil {
								ui.Icon(c, lucide.Film).Size(28).Color(muted)
							}
							ui.Row(c, func() { ui.Text(c, timecode(d.Length())).Size(10) },
								layout.Abs(layout.Unset, layout.Unset, 6, 5), layout.PadVH(1, 6)).Bg(shade).Radius(4)
						}, layout.H(cardWidth*9/16), layout.Center()).Bg(panelAlt).Radius(10).Border(1, line).
							Paint(func(l *paint.List, r geom.Rect) {
								if cover := v.recentCovers[d.path]; cover != nil {
									l.DrawImage(cover, r, geom.Rad(10))
								}
							})
						ui.Text(c, d.Name).Color(ink).Strong().Ellipsis()
						ui.Text(c, d.info.ModTime().Format("01-02 15:04")).Size(11).Color(muted)
					}, action, layout.W(cardWidth), layout.Gap(5))
					ui.Row(c, func() { v.draftCardMenu(c, d) }, layout.Abs(layout.Unset, 7, 7, layout.Unset))
				}, layout.W(cardWidth))
			})
		}
	}, layout.WrapItems(), layout.Gap(16))
}

func (v *View) nameField(c *ui.Context, p edit.Project, top bool) {
	if !v.nameEditing {
		field(&v.draftName).Set(p.Name)
	}
	nameInput := ui.Input(c, field(&v.draftName)).Size(ui.Small).MaxLength(120).A11yLabel(tr("草稿名称"))
	if top {
		width := float32(190)
		if v.CustomCaption && c.Size().W < 1040 {
			width = 112
		}
		nameInput.Borderless().Width(width)
	} else {
		nameInput.Layout(layout.Grow(1), layout.MinW(0))
	}
	if nameInput.Changed() {
		v.nameEditing = true
		v.nameFieldID = nameInput.ID()
	}
	if v.nameEditing && v.nameFieldID == nameInput.ID() && nameInput.Submitted() {
		v.commitName()
	}
}

func (v *View) commitName() {
	if name := strings.TrimSpace(field(&v.draftName).Peek()); name != "" && v.Editor.history != nil && v.Editor.history.Rename(name) {
		v.Editor.edited()
	}
	v.nameEditing = false
	field(&v.draftName).Set(v.Editor.Project().Name)
}
