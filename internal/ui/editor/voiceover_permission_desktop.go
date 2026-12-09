//go:build cgo && (windows || (linux && !android))

package editor

import "context"

func microphonePermission(ctx context.Context) error { return ctx.Err() }
