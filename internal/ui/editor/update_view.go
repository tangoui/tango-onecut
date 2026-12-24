//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"errors"
	"fmt"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/layout"

	"onecut/internal/core/appupdate"
)

type updateResult struct {
	release *appupdate.Release
	path    string
	err     error
}
type updateDialog struct {
	open        *ui.Signal[bool]
	pending     chan updateResult
	cancel      context.CancelFunc
	result      updateResult
	downloading bool
}

func (v *View) startUpdate(download bool) {
	u := &v.update
	if u.cancel != nil {
		u.cancel()
	}
	parent := v.UpdateContext
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	ch := make(chan updateResult, 1)
	release := u.result.release
	*u = updateDialog{open: ui.NewSignal(true), pending: ch, cancel: cancel, downloading: download}
	changed := v.Editor.events.update
	changed.Notify()
	go func() {
		var r updateResult
		if download {
			r.release = release
			r.path, r.err = release.Download(ctx)
		} else {
			r.release, r.err = appupdate.Check(ctx)
		}
		ch <- r
		changed.Notify()
	}()
}

func (v *View) cancelUpdate() {
	if v.update.cancel != nil {
		v.update.cancel()
	}
	v.update = updateDialog{}
}
func (v *View) updateDialog(c *ui.Context) {
	u := &v.update
	if !field(&u.open).Get(c) {
		return
	}
	if u.pending != nil {
		select {
		case u.result = <-u.pending:
			u.cancel()
			u.cancel = nil
			u.pending = nil
		default:

		}
	}
	ui.Modal(c, u.open, tr("检查更新")).Width(440).Centered().NoFooter().Body(func() {
		ui.Column(c, func() {
			ui.Text(c, fmt.Sprintf(tr("当前版本：%s"), appupdate.Version)).Strong()
			r := u.result
			msg := "已是最新正式版本"
			switch {
			case u.pending != nil && u.downloading:
				msg = "正在下载并校验安装包…"
			case u.pending != nil:
				msg = "正在检查 GitHub Releases…"
			case errors.Is(r.err, appupdate.ErrNoRelease):
				msg = "暂时没有公开的正式版本"
			case errors.Is(r.err, appupdate.ErrNoAsset):
				msg = "此版本缺少适配本机且可校验的安装包"
			case r.err != nil:
				msg = "更新失败，请检查网络后重试"
			case r.path != "":
				msg = "安装包已校验。请先保存草稿，再打开安装包完成更新。"
			case r.release != nil:
				msg = "有新版本可用"
			}
			ui.Paragraph(c, tr(msg))
			if r.release != nil {
				ui.Text(c, r.release.Asset.Name).Size(12)
			}
			if r.err != nil && !errors.Is(r.err, appupdate.ErrNoRelease) && !errors.Is(r.err, appupdate.ErrNoAsset) {
				ui.Paragraph(c, r.err.Error()).Size(12)
			}
			ui.Row(c, func() {
				if ui.Button(c, tr("关闭")).Clicked() {
					u.open.Set(false)
				}
				if u.pending == nil {
					switch {
					case r.path != "":
						if ui.Button(c, tr("打开安装包")).Primary().Clicked() && v.OpenInstaller != nil {
							v.Editor.SetError(v.OpenInstaller(r.path))
						}
						if ui.Button(c, tr("显示安装包")).Clicked() && v.RevealDraft != nil {
							v.Editor.SetError(v.RevealDraft(r.path))
						}
					case r.release != nil:
						if ui.Button(c, tr("下载更新")).Primary().Clicked() {
							v.startUpdate(true)
						}
					case r.err != nil:
						if ui.Button(c, tr("重新检查")).Clicked() {
							v.startUpdate(false)
						}
					}
				}
			}, layout.Gap(8))
		}, layout.Gap(12))
	})
	if !field(&u.open).Get(c) {
		v.cancelUpdate()
	}
}
