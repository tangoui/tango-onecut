//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"slices"
	"strings"
	"testing"
)

func TestSpeechCleanupArguments(t *testing.T) {
	subtitle := []string{"-oj", "-of", "out", "-np"}
	for _, lang := range []string{"en", "zh"} {
		if got := speechResultArgs(lang, "out", false); !slices.Equal(got, subtitle) {
			t.Errorf("%s subtitle changed: %v", lang, got)
		}
	}
	zh := speechResultArgs("zh", "out", true)
	en := speechResultArgs("en", "out", true)
	if !slices.Equal(en, []string{"-ojf", "-of", "out", "-np"}) {
		t.Fatalf("English filler decoding changed: %v", en)
	}
	at := slices.Index(zh, "--prompt")
	if at < 0 || at+1 == len(zh) || !strings.Contains(zh[at+1], "嗯，啊，呃，那个") ||
		!slices.Contains(zh, "--no-fallback") || !slices.Contains(zh, "-ojf") {
		t.Fatalf("Mandarin filler decoding: %v", zh)
	}
}
