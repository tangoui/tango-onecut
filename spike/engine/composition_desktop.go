//go:build cgo && (windows || (linux && !android))

package engine

const UsesMetalComposition = false

type Composition = CPUComposition

func OpenComposition(width, height int) (*Composition, error) {
	return OpenCPUComposition(width, height)
}
