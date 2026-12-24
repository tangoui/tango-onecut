//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"time"

	"github.com/tangoui/tango/ui"
)

// Only the UI thread reads controller state. Workers publish after sending
// their results, keeping the original channel/atomic ownership boundaries.
type pulse = ui.Signal[struct{}]

type publications struct {
	inbox, head, frame, transport, project, selection, visuals, status *pulse
	route, drafts, library, inspector, viewport, zoom, dialogs, locale *pulse
	ai, aiProgress, export, update                                     *pulse
}

func newPublications() publications {
	newPulse := func() *pulse { return ui.NewSignal(struct{}{}) }
	return publications{
		inbox: newPulse(), head: newPulse(), frame: newPulse(), transport: newPulse(),
		project: newPulse(), selection: newPulse(), visuals: newPulse(), status: newPulse(),
		route: newPulse(), drafts: newPulse(), library: newPulse(), inspector: newPulse(),
		viewport: newPulse(), zoom: newPulse(), dialogs: newPulse(), locale: newPulse(),
		ai: newPulse(), aiProgress: newPulse(), export: newPulse(), update: newPulse(),
	}
}

func (v *View) region(c *ui.Context, name string, draw func(), sources ...*pulse) {
	ui.Scope(c, name, func() {
		for _, source := range sources {
			source.Get(c)
		}
		if v.onRegion != nil {
			v.onRegion(name)
		}
		draw()
	})
}

func (v *View) poll(c *ui.Context) {
	e := v.Editor
	e.events.inbox.Get(c)
	e.Poll()
	if e.Playing() || e.audition != nil {
		c.WakeAt(c.Now().Add(12 * time.Millisecond))
	}
}

func (v *View) formChanged() {
	s := v.Editor.events
	if field(&v.exportOpen).Peek() {
		s.export.Notify()
		return
	}
	if v.transitionUI.id != 0 || v.matteEdit != nil || field(&v.captionShiftOpen).Peek() {
		s.dialogs.Notify()
		return
	}
	s.inspector.Notify()
}

// Dispatch runs a UI command. Model edits publish in Controller. Here we
// also account for view state changed by commands, including shortcuts.
func (v *View) Dispatch(action func()) {
	e := v.Editor
	s := e.events
	home, path, picking := v.homeOpen, e.path, v.picking
	tab, text, focus := v.libraryTab, v.textLibraryTab, v.aiFocus
	appearance, grade, curveTab, pointCount := v.inspectorUI, v.gradeUI, v.curveUI.tab, len(v.curveUI.points)
	clipboard, props := e.clipClipboard.Ready(), e.propertyClipboard
	inspector, caption, track := v.inspectorTab, v.captionEdit, v.captionTrackEdit
	transition, matte := v.transitionUI.id, v.matteEdit
	snap, scale, offset := v.snapOff, v.timelineUI.scale, v.timelineUI.offset
	status, aiStatus, aiJob, audition := e.Status, e.aiStatus, e.aiJob, e.audition != nil
	reverse, audio, voice := e.reversing, e.audioTool, e.voiceover
	pick, stopping := e.pickID, e.voiceover != nil && e.voiceover.stopping
	speech, pauses, model := e.speechReview, e.pauseReview, e.aiModel
	exporting := e.job
	action()
	if home != v.homeOpen || path != e.path {
		s.route.Notify()
	}
	if v.homeOpen || e.path == "" {
		s.drafts.Notify()
	}
	if tab != v.libraryTab || text != v.textLibraryTab || focus != v.aiFocus || picking != v.picking {
		s.library.Notify()
	}
	if stopping != (e.voiceover != nil && e.voiceover.stopping) {
		s.library.Notify()
	}
	if caption != v.captionEdit {
		s.viewport.Notify()
	}
	if inspector != v.inspectorTab {
		s.frame.Notify()
	}
	if voice != e.voiceover {
		s.library.Notify()
		s.transport.Notify()
	}
	if appearance != v.inspectorUI || grade != v.gradeUI ||
		curveTab != v.curveUI.tab || pointCount != len(v.curveUI.points) ||
		inspector != v.inspectorTab || caption != v.captionEdit || track != v.captionTrackEdit ||
		reverse != e.reversing || audio != e.audioTool || pick != e.pickID || picking != v.picking {
		s.inspector.Notify()
	}
	if transition != v.transitionUI.id || matte != v.matteEdit || picking != v.picking {
		s.dialogs.Notify()
	}
	if clipboard != e.clipClipboard.Ready() || props != e.propertyClipboard {
		s.selection.Notify()
	}
	if snap != v.snapOff {
		s.inspector.Notify()
		s.zoom.Notify()
	}
	if offset != v.timelineUI.offset {
		s.viewport.Notify()
	}
	if scale != v.timelineUI.scale {
		s.zoom.Notify()
	}
	if status != e.Status {
		s.status.Notify()
	}
	if speech != e.speechReview || pauses != e.pauseReview || model != e.aiModel ||
		aiStatus != e.aiStatus || aiJob != e.aiJob || audition != (e.audition != nil) {
		s.ai.Notify()
		s.inbox.Notify()
	}
	if exporting != e.job {
		s.transport.Notify()
		s.export.Notify()
	}
}
