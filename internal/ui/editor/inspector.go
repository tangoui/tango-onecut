//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"fmt"
	"image/color"
	"path/filepath"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon/lucide"
	"github.com/tangoui/tango/ui/layout"
	"github.com/tangoui/tango/ui/paint"

	"onecut/internal/core/edit"
)

func (v *View) inspector(c *ui.Context, p edit.Project, width float32) {
	item, selected := p.Item(v.Editor.SelectedID)
	if selected && item.Keys != nil {
		v.Editor.events.head.Get(c)
	}
	ui.Column(c, func() {
		if d := v.captionTrackEdit; d != nil {
			if !p.Track(edit.CaptionTrack).Locked && p.CaptionStyle == d.original {
				v.Editor.clearPropertyPreview()
				v.inspectorTabs(c, []string{"字幕轨样式"}, "字幕轨样式", nil)
				inspectorScroll(c, func() { v.captionTrackFields(c, d) }, 12)
				return
			}
			v.captionTrackEdit = nil
		}
		if d := v.captionEdit; d != nil {
			if d.index < 0 || d.index < len(p.Captions) && p.Captions[d.index] == d.original {
				v.Editor.clearPropertyPreview()
				v.inspectorTabs(c, []string{"字幕"}, "字幕", nil)
				inspectorScroll(c, func() { v.captionFields(c, p, d) }, 12)
				return
			}
			v.captionEdit = nil
		}
		if !selected {
			v.Editor.clearPropertyPreview()
			v.inspectorTabs(c, []string{"草稿"}, "草稿", nil)
			inspectorScroll(c, func() { v.projectSettings(c, p) }, 12)
			v.inspectorUI = appearanceDialog{}
			return
		}
		v.itemSettings(c, p, item)
	}, layout.W(width), layout.MinH(0)).Clip().Label(tr("属性"))
}

func inspectorScroll(c *ui.Context, body func(), verticalPadding float32) {
	ui.Scroll(c, body, layout.Grow(1), layout.MinH(0), layout.PadVH(verticalPadding, 14)).
		Always().Label(tr("属性滚动区域"))
}

func (v *View) inspectorTabs(c *ui.Context, tabs []string, active string, selectTab func(string)) {
	if len(tabs) > 5 {
		v.inspectorTabs(c, tabs[:4], active, selectTab)
		v.inspectorTabs(c, tabs[4:], active, selectTab)
		return
	}
	ui.Row(c, func() {
		for _, tab := range tabs {
			if selectTab == nil {
				ui.Row(c, func() { ui.Text(c, tr(tab)).Ellipsis().Strong() }, layout.H(35), layout.PadVH(0, 9), layout.Middle()).PaintOver(tabUnderline)
				continue
			}
			style := toolGhost
			if tab == active {
				style = toolSelected
			}
			v.actionBox(c, tab, false, style, func(ink color.NRGBA) {
				ui.Text(c, tr(tab)).Ellipsis().Strong().Size(12).Color(ink)
			}, func() { selectTab(tab) }, layout.H(30), layout.PadVH(0, 9), layout.Center())
		}
	}, layout.H(37), layout.PadVH(0, 8), layout.Middle(), layout.Gap(3))
	rule(c)
}

func tabUnderline(l *paint.List, r geom.Rect) {
	l.Fill(geom.R(r.X, r.Bottom()-2, r.W, 2), geom.Radii{}, accent)
}

func section(c *ui.Context, name string, body func()) {
	ui.Column(c, func() {
		ui.Text(c, tr(name)).Size(11).Strong().Color(muted)
		body()
	}, layout.Gap(7))
}

func keyValue(c *ui.Context, key, value string) {
	ui.Row(c, func() {
		ui.Text(c, tr(key)).Size(12).Color(muted)
		ui.Spacer(c)
		ui.Text(c, value).Size(11.5).FontFamily("JetBrains Mono, Menlo").Ellipsis().Layout(layout.MaxW(150))
	}, layout.Middle(), layout.Gap(8), layout.H(19))
}

func (v *View) projectSettings(c *ui.Context, p edit.Project) {
	e := v.Editor
	ui.Column(c, func() {
		section(c, tr("草稿设置"), func() {
			ui.Row(c, func() {
				ui.Text(c, tr("名称")).Size(12).Color(secondary).Layout(layout.W(48))
				v.nameField(c, p, false)
			}, layout.Middle(), layout.Gap(8))
			ui.Row(c, func() {
				ui.Text(c, tr("比例")).Size(12).Color(secondary).Layout(layout.W(48))
				for _, r := range []edit.Ratio{edit.Wide, edit.Tall, edit.Square, edit.Classic} {
					style := toolSolid
					if string(r) == ratioLabel(p) {
						style = toolSelected
					}
					v.actionBox(c, string(r), false, style, func(ink color.NRGBA) {
						ui.Text(c, string(r)).Size(11).Color(ink).Strong()
					}, func() { e.Ratio(r) }, layout.Size(34, 25), layout.Center())
				}
			}, layout.Gap(5), layout.Middle())
		})
		section(c, tr("信息"), func() {
			w, h := p.Ratio.Dimensions(1080)
			keyValue(c, tr("分辨率"), fmt.Sprintf("%d×%d", w, h))
			keyValue(c, tr("帧率"), "30 fps")
			keyValue(c, tr("时长"), timecode(e.Length))
			keyValue(c, tr("片段"), fmt.Sprintf(tr("%d 个 · %d 条轨道"), len(p.Items), p.Lanes))
			keyValue(c, tr("草稿文件"), filepath.Base(e.DraftPath()))
		})
		section(c, tr("时间线"), func() {
			v.switchRow(c, tr("主轨磁吸"), "主轨片段之间不留空隙", p.Magnet, e.SetMagnet)
			v.switchRow(c, tr("吸附"), "拖动时对齐片段和播放头", !v.snapOff, func(on bool) { v.snapOff = !on })
		})
	}, layout.Gap(14))
}

func (v *View) switchRow(c *ui.Context, name, detail string, on bool, set func(bool)) {
	ui.Row(c, func() {
		ui.Column(c, func() {
			ui.Text(c, tr(name)).Size(12).Strong()
			if detail != "" {
				ui.Text(c, tr(detail)).Size(11).Color(muted)
			}
		}, layout.Grow(1), layout.MinW(0))
		if draft := ui.NewSignal(on); ui.Switch(c, draft).Small().A11yLabel(name).Changed() {
			v.Dispatch(func() { set(draft.Peek()) })
			v.Editor.events.inspector.Notify()
		}
	}, layout.Middle(), layout.PadVH(7, 9), layout.Gap(6)).Bg(panelAlt).Radius(8)
}

func (v *View) itemSettings(c *ui.Context, p edit.Project, item edit.Item) {
	d, e := &v.inspectorUI, v.Editor
	if d.original != item {
		previous := d.original
		previous.Background = item.Background
		if previous == item {
			d.original = item
		} else {
			*d = appearanceDialog{id: item.ID, original: item, style: item.Appearance(), look: item.Look,
				typography: item.Typography(), speed: item.Speed(), frames: item.Duration, label: item.Text}
			v.denoiseStrength = item.Denoise
			if d.id != v.inspectorItem {
				v.inspectorTab, v.inspectorItem = "", d.id
			}
		}
	}
	if item.Kind == edit.EffectItem {
		v.Editor.clearPropertyPreview()
		v.effectSettings(c, p, item, d)
		return
	}
	tabs := []string{"画面", "音频", "调节", "调色", "动画", "蒙版", "抠像", "变速"}
	if item.Frozen {
		tabs = tabs[:len(tabs)-1]
	}
	switch item.Kind {
	case edit.TextItem:
		tabs = []string{"样式", "花字", "动画"}
	case edit.StickerItem:
		tabs = []string{"贴纸", "动画"}
	case edit.MusicItem:
		tabs = []string{"音频", "变速"}
	}
	if v.inspectorTab == "" {
		v.inspectorTab = tabs[0]
	}
	v.inspectorTabs(c, tabs, v.inspectorTab, func(tab string) { v.inspectorTab = tab })
	if v.inspectorTab == "调色" {
		v.advancedGrade(c, p, item)
		return
	}
	inspectorScroll(c, func() {
		ui.Column(c, func() {
			switch v.inspectorTab {
			case "画面", "样式", "贴纸":
				v.visualSettings(c, p, item, d)
			case "花字":
				v.textPresetTiles(c, edit.WordArt, "花字", func(p edit.TextPreset) { d.typography = p.Style })
			case "音频":
				section(c, tr("音量"), func() {
					v.keyAdjustment(c, item, edit.KeyGain, "音量 %", &d.style.Gain, 0, 200)
					v.adjustment(c, tr("淡入帧数"), &d.style.FadeIn, 0, 300)
					v.adjustment(c, tr("淡出帧数"), &d.style.FadeOut, 0, 300)
					if mute := ui.NewSignal(d.style.Mute); ui.Checkbox(c, tr("静音"), mute).Changed() {
						d.style.Mute = mute.Peek()
						v.formChanged()
					}
				})
				v.audioTools(c, p, item)
			case "调节":
				v.gradeSettings(c, item, d)
			case "动画":
				v.animationSettings(c, d)
				if edge, ok := p.Transition(item.ID); ok {
					section(c, tr("片段开头转场"), func() {
						v.button(c, presetName(edit.TransitionKinds, edge.Kind), lucide.Blend, false, func() {
							v.openTransition(p, item.ID, edge.Kind)
						})
					})
				}
			case "变速":
				v.retimeSettings(c, item, d)
			case "蒙版":
				v.maskSettings(c, item)
			case "抠像":
				v.chromaSettings(c, item)
			}
			if v.inspectorTab == tabs[0] {
				section(c, tr("片段信息"), func() {
					ui.Text(c, itemName(p, item)).Strong().Ellipsis()
					keyValue(c, tr("入点"), timecode(item.In))
					if !item.Frozen {
						keyValue(c, tr("出点"), timecode((item.SourceStart()+item.SourceSpan()+99)/100))
					}
					keyValue(c, tr("时长"), timecode(item.Duration))
				})
			}
		}, layout.Gap(13))
	}, 10)
	typography := item.Type
	if item.Kind == edit.TextItem && d.typography != item.Typography() {
		typography = d.typography
	}
	changed := d.style != item.Appearance() || d.label != item.Text || d.look != item.Look || d.speed != item.Speed() || typography != item.Type
	preview := item
	if changed && !p.Track(item.Track).Locked && len(d.label) <= 512 {
		preview.Style, preview.Look, preview.Text, preview.Type = d.style, d.look, d.label, typography
	}
	if preview != item {
		e.setPropertyPreview(item, preview)
	} else {
		e.clearPropertyPreview()
	}
	if item.Track > 0 || changed {
		rule(c)
		ui.Column(c, func() {
			if item.Track > 0 {
				label := "绑定主轨"
				if item.Anchor != 0 {
					label = "解除绑定"
				}
				ui.Row(c, func() { v.button(c, label, lucide.Link, false, e.Bind) }, layout.Middle())
			}
			if changed {
				ui.Row(c, func() {
					ui.Spacer(c)
					v.button(c, tr("取消"), lucide.X, false, func() {
						d.style, d.label, d.look, d.speed = item.Appearance(), item.Text, item.Look, item.Speed()
						d.typography = item.Typography()
						e.clearPropertyPreview()
					})
					v.primary(c, tr("应用"), lucide.Check, false, func() {
						e.setTypography(item, d.style, d.label, d.look, d.speed, typography)
					})
				}, layout.Gap(4), layout.Middle())
			}
		}, layout.PadVH(5, 10), layout.Gap(4))
	}
}

func (v *View) audioTools(c *ui.Context, p edit.Project, item edit.Item) {
	e := v.Editor
	asset, _ := p.Asset(item.Asset)
	if asset.Silent || item.Frozen {
		return
	}
	locked := p.Track(item.Track).Locked
	section(c, tr("降噪"), func() {
		v.adjustment(c, tr("降噪强度 %"), &v.denoiseStrength, 0, 100)
		if e.audioTool != nil {
			v.button(c, tr("取消音频处理"), lucide.X, false, e.cancelAudioTool)
		} else {
			v.button(c, tr("处理降噪"), lucide.AudioLines, locked || v.denoiseStrength == item.Denoise, func() {
				e.startAudioTool(item, v.denoiseStrength)
			})
		}
	})
	section(c, tr("踩点"), func() {
		v.button(c, tr("自动检测节拍"), lucide.Flag, e.audioTool != nil || e.audio[item.Asset] == "", func() {
			e.startAudioTool(item, -1)
		})
	})
}

func (v *View) visualSettings(c *ui.Context, p edit.Project, item edit.Item, d *appearanceDialog) {
	if item.Matte.Key != "" {
		section(c, tr("人像遮罩"), func() {
			v.button(c, tr("遮罩参数"), lucide.SlidersHorizontal, false, func() { v.matteEdit = &matteEdit{item.ID, item.Matte} })
			v.button(c, tr("移除遮罩"), lucide.Eraser, false, func() { v.Editor.setMatte(item.ID, edit.Matte{}) })
		})
	}
	switch item.Kind {
	case edit.TextItem:
		section(c, tr("内容"), func() {
			draft := ui.NewSignal(d.label)
			if ui.TextArea(c, draft).Rows(2).MaxLength(512).A11yLabel(tr("文字内容")).Changed() {
				d.label = draft.Peek()
				v.formChanged()
			}
		})
		v.typographyFields(c, &d.typography)
	case edit.StickerItem:
		if item.Asset == 0 {
			section(c, tr("形状"), func() {
				v.selectPreset(c, tr("贴纸形状"), &d.label, edit.Stickers)
			})
		}
	}
	section(c, tr("位置与大小"), func() {
		if item.Kind == "" && item.Track > 0 {
			v.pictureInPictureLayout(c, item, &d.style, p.Track(item.Track).Locked)
		}
		v.keyAdjustment(c, item, edit.KeyScale, "缩放 %", &d.style.Scale, 10, 400)
		v.keyAdjustment(c, item, edit.KeyX, "水平位置", &d.style.X, -200, 200)
		v.keyAdjustment(c, item, edit.KeyY, "垂直位置", &d.style.Y, -200, 200)
		v.keyProperty(c, item, edit.KeyRotation, "旋转角度", &d.look.Rotation, func(value *float64, commit func()) {
			v.decimalField(c, tr("旋转角度"), value, -36000, 36000, .1, 1, commit)
		})
		if item.Kind == "" {
			v.keyAdjustment(c, item, edit.KeyRadius, "圆角 %", &d.style.Radius, 0, 100)
		}
	})
	if item.Kind == "" {
		v.backgroundSettings(c, item)
	}
	if item.Kind == "" || item.Kind == edit.StickerItem {
		section(c, tr("镜像与裁剪"), func() {
			ui.Row(c, func() {
				if checked := ui.NewSignal(d.look.FlipX); ui.Checkbox(c, tr("水平镜像"), checked).Changed() {
					d.look.FlipX = checked.Peek()
					v.formChanged()
				}
				if checked := ui.NewSignal(d.look.FlipY); ui.Checkbox(c, tr("垂直镜像"), checked).Changed() {
					d.look.FlipY = checked.Peek()
					v.formChanged()
				}
			}, layout.Gap(8))
			if item.Kind == edit.StickerItem {
				return
			}
			v.adjustment(c, tr("左侧裁剪 %"), &d.look.CropLeft, 0, 99-d.look.CropRight)
			v.adjustment(c, tr("右侧裁剪 %"), &d.look.CropRight, 0, 99-d.look.CropLeft)
			v.adjustment(c, tr("上方裁剪 %"), &d.look.CropTop, 0, 99-d.look.CropBottom)
			v.adjustment(c, tr("下方裁剪 %"), &d.look.CropBottom, 0, 99-d.look.CropTop)
		})
	}
	section(c, tr("混合"), func() {
		v.keyAdjustment(c, item, edit.KeyOpacity, "透明度 %", &d.style.Opacity, 0, 100)
		v.selectPreset(c, tr("混合模式"), &d.look.Blend, edit.BlendModes)
	})
}

func (v *View) pictureInPictureLayout(c *ui.Context, item edit.Item, style *edit.Style, locked bool) {
	if locked || len(item.KeyframesFor(edit.KeyX))+len(item.KeyframesFor(edit.KeyY))+len(item.KeyframesFor(edit.KeyScale)) > 0 {
		return
	}
	layouts := []struct {
		name        string
		x, y, scale int
	}{
		{"左上角", -30, -30, 32}, {"右上角", 30, -30, 32},
		{"左下角", -30, 30, 32}, {"右下角", 30, 30, 32},
		{"居中", 0, 0, 50},
	}
	var names []string
	selected := ""
	for _, p := range layouts {
		names = append(names, p.name)
		if style.X == p.x && style.Y == p.y && style.Scale == p.scale {
			selected = p.name
		}
	}
	ui.Row(c, func() {
		ui.Text(c, tr("画中画布局")).Size(12).Color(secondary)
		ui.Spacer(c)
		choice := ui.NewSignal(selected)
		if selectControl(c, choice, ui.Opts(names...)).Size(ui.Small).Width(100).
			Placeholder(tr("自定义")).A11yLabel(tr("画中画布局")).Changed() {
			selected = choice.Peek()
			for _, p := range layouts {
				if selected == p.name {
					style.X, style.Y, style.Scale = p.x, p.y, p.scale
					v.formChanged()
					break
				}
			}
		}
	}, layout.Middle(), layout.Gap(8))
	for _, p := range layouts {
		if selected == p.name {
			style.X, style.Y, style.Scale = p.x, p.y, p.scale
			break
		}
	}
}

func (v *View) effectSettings(c *ui.Context, p edit.Project, item edit.Item, d *appearanceDialog) {
	v.inspectorTabs(c, []string{"特效"}, "特效", nil)
	inspectorScroll(c, func() {
		section(c, itemName(p, item), func() {
			v.number(c, tr("特效时长（帧）"), &d.frames, 1, edit.MaxFrames-item.Start)
			v.keyAdjustment(c, item, edit.KeyStrength, "特效强度 %", &d.look.Strength, 0, 100)
		})
	}, 10)
	if d.frames != item.Duration || d.look.Strength != item.Look.Strength {
		ui.Row(c, func() {
			ui.Spacer(c)
			v.button(c, tr("取消"), lucide.X, false, func() { d.frames, d.look = item.Duration, item.Look })
			v.primary(c, tr("应用"), lucide.Check, false, func() {
				if v.Editor.history.SetEffect(item.ID, d.frames, d.look.Strength) {
					v.Editor.edited()
				} else {
					v.Editor.SetError(edit.ErrDropOverlap)
				}
			})
		}, layout.Pad(8))
	}
}
