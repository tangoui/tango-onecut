//go:build cgo

package engine

import "github.com/gen2brain/malgo"

var audioBackends = []malgo.Backend{malgo.BackendWasapi, malgo.BackendDsound, malgo.BackendWinmm}
