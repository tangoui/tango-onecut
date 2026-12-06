//go:build cgo && !android

package engine

import "github.com/gen2brain/malgo"

var audioBackends = []malgo.Backend{malgo.BackendPulseaudio, malgo.BackendAlsa}
