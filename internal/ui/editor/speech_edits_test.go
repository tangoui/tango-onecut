//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"image"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"onecut/internal/core/edit"
)

func TestWhisperWordCandidates(t *testing.T) {
	data := []byte(`{"transcription":[
		{"text":" Um we we","offsets":{"from":0,"to":1000},"tokens":[
			{"text":" U","offsets":{"from":100,"to":160}},
			{"text":"m","offsets":{"from":160,"to":200}},
			{"text":" we","offsets":{"from":300,"to":400}},
			{"text":" we","offsets":{"from":400,"to":500}}]},
		{"text":"那个","offsets":{"from":1000,"to":2000},"tokens":[
			{"text":"那","offsets":{"from":1100,"to":1160}},
			{"text":"个","offsets":{"from":1160,"to":1200}}]}
	]}`)
	_, words, err := decodeRecognition(data, true)
	if err != nil {
		t.Fatal(err)
	}
	item := edit.Item{Start: 20, Duration: 60, In: 45}
	want := []speechCandidate{
		{edit.Interval{Start: 23, End: 26}, "Um", false},
		{edit.Interval{Start: 29, End: 32}, "we", true},
		{edit.Interval{Start: 53, End: 56}, "那个", false},
	}
	if got := speechCandidates(words, item, defaultFillers); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestPhase11SpeechReadback(t *testing.T) {
	dir, out := os.Getenv("YIJIAN_PHASE11_FIXTURES"), os.Getenv("YIJIAN_PHASE11_OUTPUT")
	if dir == "" || out == "" {
		t.Skip("requires phase 11 fixtures and a trusted helper beside the test executable")
	}
	e := NewController()
	defer e.Close()
	run := func(kind aiKind, language string) {
		t.Helper()
		e.runAI(kind, language)
		if e.aiJob == nil {
			t.Fatalf("%s: %s", kind, e.aiStatus)
		}
		select {
		case <-e.aiJob.done:
		case <-time.After(time.Minute):
			t.Fatalf("%s timed out", kind)
		}
		e.pollAI()
		t.Log(e.aiStatus)
	}
	for _, language := range []string{"en", "zh"} {
		if err := e.NewDraft(filepath.Join(t.TempDir(), language+".yijian")); err != nil {
			t.Fatal(err)
		}
		if err := e.Import(filepath.Join(dir, "speech-"+language+".mp4")); err != nil {
			t.Fatal(err)
		}
		e.Select(e.Project().Items[0].ID)
		run(aiSpeech, language)
		review := e.speechReview
		if review == nil {
			t.Fatalf("%s: %s", language, e.aiStatus)
		}
		t.Logf("%s candidates: %+v", language, review.rows)
		if language == "zh" {
			if !slices.ContainsFunc(review.rows, func(row speechCandidate) bool {
				return !row.Repeated && row.Text == "嗯" && row.Start >= 31 && row.Start <= 36 &&
					row.End >= 39 && row.End <= 45
			}) {
				t.Fatalf("Mandarin filler was not detected in the expected range: %+v", review.rows)
			}
			continue
		}
		original := e.Project()
		for i, row := range review.rows {
			if strings.EqualFold(row.Text, "um") && row.Start >= 31 && row.Start <= 36 && row.End >= 41 && row.End <= 45 {
				review.use[i] = true
			}
		}
		e.applySpeech()
		p := e.Project()
		removed := original.Length() - p.Length()
		if removed < 6 || removed > 14 || len(p.Items) != 2 {
			t.Fatalf("unexpected cut: removed %d, status=%s", removed, e.aiStatus)
		}
		if !e.history.Undo() || !reflect.DeepEqual(original, e.Project()) || !e.history.Redo() {
			t.Fatal("could not undo and redo selected mouth edit")
		}
		options := defaultExportOptions()
		options.Short = 480
		frames := 0
		if err := exportWithOptions(t.Context(), p, filepath.Join(out, "speech-en-cut.mp4"), options, nil, func(_ int, _ *image.RGBA) {
			frames++
		}); err != nil {
			t.Fatal(err)
		}
		if frames != p.Length() {
			t.Fatalf("exported %d of %d frames", frames, p.Length())
		}
		t.Logf("English original=%d removed=%d export=%d frames; retained windows: %d–%d and %d–%d",
			original.Length(), removed, frames, p.Items[0].In, p.Items[0].In+p.Items[0].Duration,
			p.Items[1].In, p.Items[1].In+p.Items[1].Duration)
	}
	if err := e.AddMusic(filepath.Join(dir, "lyrics.wav")); err != nil {
		t.Fatal(err)
	}
	run(aiLyrics, "en")
	if got := e.Project().Lyrics; len(got) == 0 || !strings.Contains(strings.ToLower(got[0].Text), "under the moon") {
		t.Fatalf("unexpected lyrics: %+v", got)
	} else {
		t.Logf("lyric track: %+v", got)
	}
}

func TestSpeechCandidatesRespectEditAndWordBoundaries(t *testing.T) {
	item := edit.Item{Start: 100, Duration: 30, In: 300}
	words := []timedText{
		{-.1, .02, "um"}, {.1, .2, "album"}, {.3, .4, "I"}, {.41, .5, "think"},
		{.51, .6, "i"}, {.61, .7, "think"}, {.9, 1.1, "uh"},
	}
	got := speechCandidates(words, item, defaultFillers)
	if len(got) != 1 || got[0].Text != "I think" || !got[0].Repeated {
		t.Fatalf("got %+v", got)
	}
}

func TestLyricsUseAudibleClipTimeline(t *testing.T) {
	item := edit.Item{Start: 50, Duration: 30, In: 140}
	lines := []timedText{{-.2, .10, " first "}, {.08, .20, "second"}, {.85, 1.4, "last"}}
	got := subtitleRanges(lines, item)
	want := []edit.Caption{{Start: 50, End: 53, Text: "first"}, {Start: 53, End: 56, Text: "second"}, {Start: 75, End: 80, Text: "last"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestAlignIsolatedFillersLeavesRepeatsAndAdjacentSpeech(t *testing.T) {
	item := edit.Item{Start: 100, Duration: 30}
	levels := make([]float64, item.Duration)
	for i := 6; i < 12; i++ {
		levels[i] = .04
	}
	for i := 20; i < 30; i++ {
		levels[i] = .04
	}
	candidates := []speechCandidate{
		{edit.Interval{Start: 108, End: 111}, "um", false},
		{edit.Interval{Start: 124, End: 125}, "uh", false},
		{edit.Interval{Start: 108, End: 110}, "we", true},
	}
	alignIsolatedFillers(candidates, levels, item)
	if candidates[0].Interval != (edit.Interval{Start: 106, End: 112}) ||
		candidates[1].Interval != (edit.Interval{Start: 124, End: 125}) ||
		candidates[2].Interval != (edit.Interval{Start: 108, End: 110}) {
		t.Fatalf("got %+v", candidates)
	}
}
