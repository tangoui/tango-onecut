//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"context"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon"
	"github.com/tangoui/tango/ui/layout"

	"onecut/internal/core/apptext"
	"onecut/internal/core/edit"
)

type FileAction uint8

const (
	NewDraft FileAction = iota
	OpenDraft
	ImportVideo
	ExportVideo
	RelinkVideo
	ImportMusic
	ImportSpeechModel
	ExportSubtitles
	ImportSticker
	RelinkSticker
	ImportSubtitles
	ImportGradeLUT
	ImportBackgroundImage
	ImportCoverImage
	SaveDraftAs
)

// field initializes a view-owned signal lazily so a zero-value form is usable.
func field[T any](slot **ui.Signal[T]) *ui.Signal[T] {
	if *slot == nil {
		var zero T
		*slot = ui.NewSignal(zero)
	}
	return *slot
}

type View struct {
	onRegion            func(string)
	UpdateContext       context.Context
	update              updateDialog
	CustomCaption       bool
	Editor              *Controller
	Pick                func(FileAction) (string, error)
	PickVideos          func() ([]string, error)
	PickAsync           func(FileAction, string, func([]string, error))
	LastDrawnSeq        uint64
	Stage               geom.Rect
	RecentPath          string
	Language            string
	SaveLanguage        func(string) error
	recent              []string
	recentCovers        map[string]image.Image
	recentLoaded        bool
	homeOpen            bool
	draftsOnly          bool
	trashOnly           bool
	draftAction         draftCardAction
	OpenInstaller       func(string) error
	RevealDraft         func(string) error
	draftSearch         *ui.Signal[string]
	draftSort           *ui.Signal[string]
	draftName           *ui.Signal[string]
	nameEditing         bool
	nameFieldID         ui.ID
	relinkAsset         int
	timelineUI          trackView
	libraryRect         geom.Rect
	canvasRect          geom.Rect
	assetTargets        map[int]geom.Rect
	assetDrag           assetDrag
	snapOff             bool
	inspectorUI         appearanceDialog
	curveUI             curveInspector
	transitionUI        appearanceDialog
	inspectorTab        string
	inspectorItem       int
	libraryTab          libraryTab
	textLibraryTab      string
	systemFonts         []string
	fontQuery           *ui.Signal[string]
	aiFocus             aiKind
	exportOpen          *ui.Signal[bool]
	exportName          *ui.Signal[string]
	exportOptions       exportOptions
	exportCustomBitrate bool
	exportEncoderProbe  *encoderProbe
	exportThumbnail     *exportThumbnail
	keysOpen            *ui.Signal[bool]
	statusSeen          string
	statusUntil         time.Time
	canvasDrag          canvasGesture
	canvasBox           geom.Rect
	canvasRotate        geom.Rect
	canvasSelection     int
	maskDrag            maskGesture
	maskHandles         [3]geom.Point
	maskCanvas          geom.Rect
	aiLocale            string
	filler              *ui.Signal[fillerForm]
	backgroundTarget    int
	captionEdit         *captionEdit
	captionTrackEdit    *captionTrackEdit
	captionShiftOpen    *ui.Signal[bool]
	captionShiftFrames  int
	denoiseStrength     int
	gradeUI             gradeInspector
	matteEdit           *matteEdit
	picking             bool
}

func (v *View) Choose(action FileAction) { v.chooseAfter(action, nil) }

func (v *View) chooseAfter(action FileAction, after func()) {
	e := v.Editor
	if v.picking {
		return
	}
	if action == SaveDraftAs && (e.DraftPath() == "" || e.Exporting()) {
		return
	}
	e.Pause()
	if v.PickAsync != nil {
		v.picking = true
		filename := ""
		switch action {
		case SaveDraftAs:
			base := filepath.Base(e.DraftPath())
			filename = strings.TrimSuffix(base, filepath.Ext(base)) + edit.DraftExtension
		case ExportVideo:
			filename = v.ExportFilename()
		case ExportSubtitles:
			filename = e.Project().Name + ".srt"
		}
		v.PickAsync(action, filename, func(paths []string, err error) {
			v.picking = false
			if err != nil {
				e.SetError(err)
			} else if len(paths) != 0 {
				if action == ImportVideo {
					e.SetError(e.ImportVideos(paths))
				} else {
					v.applyFile(action, paths[0], after)
				}
			}
		})
		return
	}
	if action == ImportVideo && v.PickVideos != nil {
		paths, err := v.PickVideos()
		if err == nil {
			err = e.ImportVideos(paths)
		}
		e.SetError(err)
		return
	}
	if v.Pick == nil {
		return
	}
	path, err := v.Pick(action)
	if err != nil {
		e.SetError(err)
		return
	}
	if path != "" {
		v.applyFile(action, path, after)
	}
}

func (v *View) applyFile(action FileAction, path string, after func()) {
	e := v.Editor
	var err error
	switch action {
	case NewDraft:
		err = e.NewDraft(path)
		if err == nil {
			v.openedDraft()
			if after != nil {
				after()
			}
		}
	case OpenDraft:
		v.openRecent(path)
		return
	case SaveDraftAs:
		err = e.saveDraftAs(path)
		if err == nil {
			v.openedDraft()
		}
	case ImportVideo:
		err = e.Import(path)
	case ExportVideo:
		e.startConfiguredExport(path, v.currentExportOptions())
	case RelinkVideo, RelinkSticker:
		err = e.Relink(v.relinkAsset, path)
	case ImportMusic:
		err = e.AddMusic(path)
	case ImportSticker:
		err = e.AddSticker(path)
	case ImportSpeechModel:
		e.importSpeech(path)
	case ImportBackgroundImage:
		err = v.importBackground(path)
	case ImportCoverImage:
		err = e.importCover(path)
	case ExportSubtitles:
		err = e.exportCaptions(path)
		if err == nil {
			e.aiStatus = "SRT 已导出"
		}
	case ImportSubtitles:
		err = e.importCaptions(path)
	case ImportGradeLUT:
		err = e.importGradeLUT(v.gradeUI.lutItem, path)
	}
	e.SetError(err)
}

func timecode(frame int) string {
	return fmt.Sprintf("%02d:%02d:%02d:%02d", frame/108000, frame/1800%60, frame/30%60, frame%30)
}

func (v *View) ExportFilename() string {
	name := strings.TrimSpace(field(&v.exportName).Peek())
	if name == "" {
		name = v.Editor.Project().Name
	}
	name = strings.NewReplacer("/", "_", "\\", "_", ":", "_", "\x00", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_").Replace(name)
	extension := "." + string(v.currentExportOptions().Format)
	if !strings.EqualFold(filepath.Ext(name), extension) {
		name += extension
	}
	return name
}

func (v *View) button(c *ui.Context, name string, glyph *icon.Icon, disabled bool, action func()) {
	if ui.Button(c, tr(name)).AutoInsertSpace(false).Icon(glyph).Disabled(disabled).Clicked() {
		v.Dispatch(action)
	}
}

func (v *View) Page(c *ui.Context) {
	v.Editor.events.locale.Get(c)
	locale := ui.ZhCN
	if apptext.IsEnglish() {
		locale = ui.EnUS
	}
	ui.ConfigProvider(c).Locale(locale).Body(func() { v.page(c) })
}

func (v *View) page(c *ui.Context) {
	e := v.Editor
	s := e.events
	ui.Scope(c, "poll", func() { v.poll(c) })
	s.route.Get(c)
	ui.Scope(c, "name-focus", func() {
		focus := c.Focused()
		if v.nameEditing && focus != v.nameFieldID {
			v.commitName()
		}
	})
	home := v.homeOpen || e.DraftPath() == ""
	ui.Scope(c, "asset-pointer", func() {
		previous := v.timelineUI.drop
		if !home && !field(&v.exportOpen).Peek() && !field(&v.keysOpen).Peek() {
			v.assetPointer(c, e.Project())
			if v.assetDrag.id == 0 {
				v.timelineUI.drop = dropMarker{}
				if pos, ok := c.FileDrag(); ok {
					v.timelineUI.drop = v.markDrop(e.Project(), pos, edit.Asset{})
				}
			}
		} else {
			v.assetDrag, v.timelineUI.drop = assetDrag{}, dropMarker{}
		}
		if previous != v.timelineUI.drop {
			s.viewport.Notify()
		}
	})
	if v.assetTargets == nil {
		v.assetTargets = make(map[int]geom.Rect)
	}

	zone := ui.DropZone(c, func(bool) {
		ui.Column(c, func() {
			if v.CustomCaption {
				v.region(c, "caption", func() { v.caption(c, home) }, s.project, s.status, s.transport)
			}
			ui.Column(c, func() {
				if home {
					v.region(c, "drafts", func() { v.home(c) }, s.drafts, s.status)
				} else {
					v.workspace(c)
				}
			}, layout.Grow(1), layout.MinH(0), layout.PadVH(12, 16))
		}, layout.Fill()).Bg(backdrop)
	}).Layout(layout.Fill()).A11yLabel(tr("文件拖放区")).Highlight(home)
	if drop, ok := zone.TakeDrop(); ok && !field(&v.exportOpen).Peek() && !field(&v.keysOpen).Peek() && !e.Exporting() && !v.picking {
		v.Dispatch(func() { v.filesDropped(drop, home) })
	}
	v.region(c, "dialogs", func() { v.dialogs(c) }, s.dialogs, s.project)
}

func itemName(p edit.Project, item edit.Item) string {
	if item.Kind == edit.EffectItem {
		return tr(presetName(edit.Effects, item.Text))
	}
	if a, ok := p.Asset(item.Asset); ok {
		return filepath.Base(a.Path)
	}
	if item.Kind == edit.StickerItem {
		return tr(presetName(edit.Stickers, item.Text))
	}
	return item.Text
}
