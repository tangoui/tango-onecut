//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"

	"sync/atomic"

	"onecut/internal/core/edit"

	"onecut/internal/core/apptext"
)

type reverseJob struct {
	item     edit.Item
	asset    edit.Asset
	ctx      context.Context
	cancel   context.CancelFunc
	progress atomic.Uint32
}

type reverseResult struct {
	job   *reverseJob
	proxy *proxy
	err   error
}

func (c *Controller) reverse(item edit.Item) {
	p := c.Project()
	a, ok := p.Asset(item.Asset)
	if !ok || item.Frozen || p.Track(item.Track).Locked || c.session == nil || c.reversing != nil {
		return
	}
	if item.Reversed || a.Audio {
		if c.history.SetReverse(item.ID, !item.Reversed) {
			c.edited()
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &reverseJob{item: item, asset: a, ctx: ctx, cancel: cancel}
	select {
	case c.session.reverse <- job:
		c.reversing = job
		c.Status = "正在生成倒放代理"
	default:
		cancel()
		c.SetError(apptext.Error("上一项倒放代理正在结束，请重试"))
	}
}

func (c *Controller) cancelReverse() {
	if c.reversing != nil {
		c.reversing.cancel()
		c.reversing = nil
		if c.session != nil {
			select {
			case <-c.session.reverse:
			default:
			}
		}
		c.Status = "已取消生成倒放代理"
	}
}

func (c *Controller) finishReverse(r *reverseResult) {
	if c.reversing != r.job {
		return
	}
	defer r.job.cancel()
	c.reversing = nil
	if r.err != nil {
		c.Status = tr("倒放代理失败 · ") + r.err.Error()
		return
	}
	p := c.Project()
	current, _ := p.Item(r.job.item.ID)
	if current != r.job.item || !c.history.SetReverse(current.ID, true) {
		c.Status = "片段已变更，倒放代理未应用"
		return
	}
	c.Status = "倒放代理已就绪"
	c.edited()
}
