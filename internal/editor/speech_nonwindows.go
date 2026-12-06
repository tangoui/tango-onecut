//go:build cgo && (darwin || (linux && !android))

package editor

import "context"

func speechArguments(_ context.Context, weights modelFile, wav, prefix string) (string, string, string, error) {
	return weights.Path, wav, prefix, nil
}
