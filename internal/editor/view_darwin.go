//go:build darwin && cgo

package editor

import (
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"time"

	"github.com/tangoui/tango/ui"
	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/icon"
	"github.com/tangoui/tango/ui/layout"

	"yijian/internal/edit"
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
)

type View struct {
	Editor        *Controller
	Pick          func(FileAction) (string, error)
	PickVideos    func() ([]string, error)
	LastDrawnSeq  uint64
	Stage         geom.Rect
	RecentPath    string
	recent        []string
	recentCovers  map[string]image.Image
	recentLoaded  bool
	homeOpen      bool
	draftsOnly    bool
	draftSearch   string
	draftSort     string
	draftName     string
	nameEditing   bool
	nameFieldID   ui.ID
	relinkAsset   int
	timelineUI    trackView
	snapOff       bool
	inspectorUI   appearanceDialog
	transitionUI  appearanceDialog
	inspectorTab  string
	inspectorItem int
	libraryTab    libraryTab
	aiFocus       aiKind
	exportOpen    bool
	exportShort   int
	exportName    string
	keysOpen      bool
	statusSeen    string
	statusUntil   time.Time
	canvasDrag    canvasGesture
	canvasBox     geom.Rect
	aiLocale      string
	captionEdit   *captionEdit
	matteEdit     *matteEdit
}

func (v *View) Choose(action FileAction) {
	e := v.Editor
	e.Pause()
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
	if path == "" {
		return
	}
	switch action {
	case NewDraft:
		err = e.NewDraft(path)
		if err == nil {
			v.openedDraft()
		}
	case OpenDraft:
		v.openRecent(path)
		return
	case ImportVideo:
		err = e.Import(path)
	case ExportVideo:
		e.StartExportSize(path, max(720, v.exportShort))
	case RelinkVideo:
		err = e.Relink(v.relinkAsset, path)
	case ImportMusic:
		err = e.AddMusic(path)
	case ImportSpeechModel:
		e.importSpeech(path)
	case ExportSubtitles:
		err = e.exportCaptions(path)
		if err == nil {
			e.aiStatus = "SRT 已导出"
		}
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
	name = strings.NewReplacer("/", "_", "\\", "_", ":", "_", "\x00", "_").Replace(name)
	if !strings.HasSuffix(strings.ToLower(name), ".mp4") {
		name += ".mp4"
	}
	return name
}

func button(c *ui.Context, name string, glyph *icon.Icon, disabled bool, action func()) {
	if ui.Button(c, name).AutoInsertSpace(false).Icon(glyph).Disabled(disabled).Clicked() {
		action()
		c.Invalidate()
	}
}

func (v *View) Page(c *ui.Context) {
	e := v.Editor
	e.Poll()
	if v.nameEditing && c.Focused() != v.nameFieldID {
		v.commitName()
	}
	if e.Playing() || e.Exporting() || e.aiJob != nil || e.audition != nil {
		c.WakeAt(c.Now().Add(12 * time.Millisecond))
	}
	ui.Column(c, func() {
		if v.homeOpen || e.DraftPath() == "" {
			v.home(c)
		} else {
			v.workspace(c, e.Project())
		}
	}, layout.Fill(), layout.PadVH(12, 16)).Bg(backdrop)
	v.dialogs(c)
}

func itemName(p edit.Project, item edit.Item) string {
	if a, ok := p.Asset(item.Asset); ok {
		return filepath.Base(a.Path)
	}
	if item.Kind == edit.StickerItem {
		if item.Text == "heart" {
			return "心形"
		}
		return "星形"
	}
	return item.Text
}
