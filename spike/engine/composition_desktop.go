//go:build cgo && (windows || (linux && !android))

package engine

type Composition = CPUComposition

func OpenComposition(width, height int) (*Composition, error) {
	return OpenCPUComposition(width, height)
}
