//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"strings"
	"testing"
)

func TestSpeechManifestDataOnly(t *testing.T) {
	valid := `{"Weights":{"Path":"ggml-tiny.bin","Bytes":77691713,"SHA256":"be07e048e1e599ad46341c8d2a135645097a538221678b7acdd1b1919c6e1b21"}}`
	if _, err := decodeSpeechManifest([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(valid, `"Weights":`, `"Engine":{},"Weights":`, 1),
		strings.Replace(valid, `"Path":`, `"Unknown":1,"Path":`, 1),
		strings.Replace(valid, "77691713", "1", 1),
		strings.Replace(valid, "be07e", "00000", 1),
		valid + "{}",
	} {
		if _, err := decodeSpeechManifest([]byte(bad)); err == nil {
			t.Fatalf("accepted invalid manifest %s", bad)
		}
	}
}
