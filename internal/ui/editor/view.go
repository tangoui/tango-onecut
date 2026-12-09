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

type View struct {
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
	draftSearch         string
	draftSort           string
	draftName           string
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
	fontQuery           string
	aiFocus             aiKind
	exportOpen          bool
	exportName          string
	exportOptions       exportOptions
	exportCustomBitrate bool
	exportEncoderProbe  *encoderProbe
	exportThumbnail     *exportThumbnail
	keysOpen            bool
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
	fillerInput         string
	fillerOpen          bool
	backgroundTarget    int
	captionEdit         *captionEdit
	captionTrackEdit    *captionTrackEdit
	captionShiftOpen    bool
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
	name := strings.TrimSpace(v.exportName)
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

func button(c *ui.Context, name string, glyph *icon.Icon, disabled bool, action func()) {
	if ui.Button(c, tr(name)).AutoInsertSpace(false).Icon(glyph).Disabled(disabled).Clicked() {
		action()
		c.Invalidate()
	}
}

func (v *View) Page(c *ui.Context) {
	locale := ui.ZhCN
	if apptext.IsEnglish() {
		locale = ui.EnUS
	}
	ui.ConfigProvider(c).Locale(locale).Body(func() { v.page(c) })
}

func (v *View) page(c *ui.Context) {
	e := v.Editor
	e.Poll()
	if v.nameEditing && c.Focused() != v.nameFieldID {
		v.commitName()
	}
	if e.Playing() || e.aiJob != nil || e.audition != nil {
		c.WakeAt(c.Now().Add(12 * time.Millisecond))
	}
	home := v.homeOpen || e.DraftPath() == ""
	if !home && !v.exportOpen && !v.keysOpen {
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
	if v.assetTargets == nil {
		v.assetTargets = make(map[int]geom.Rect)
	}
	clear(v.assetTargets)
	zone := ui.DropZone(c, func(bool) {
		ui.Column(c, func() {
			if v.CustomCaption {
				v.caption(c, home)
			}
			ui.Column(c, func() {
				if home {
					v.home(c)
				} else {
					v.workspace(c, e.Project())
				}
			}, layout.Grow(1), layout.MinH(0), layout.PadVH(12, 16))
		}, layout.Fill()).Bg(backdrop)
	}).Layout(layout.Fill()).A11yLabel(tr("文件拖放区")).Highlight(home)
	if drop, ok := zone.TakeDrop(); ok && !v.exportOpen && !v.keysOpen && !e.Exporting() && !v.picking {
		v.filesDropped(drop, home)
		c.Invalidate()
	}
	v.dialogs(c)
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
