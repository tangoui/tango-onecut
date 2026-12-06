//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"image"
	"image/color"

	"github.com/tangoui/tango/ui/geom"
	"github.com/tangoui/tango/ui/paint"
)

// Original paths in a 100 by 100 view box.
var stickerPaths = map[string]*paint.Path{
	"sparkle":  paint.MustSVGPath("M50 3 Q55 41 94 50 Q55 56 50 97 Q43 57 6 50 Q43 42 50 3Z"),
	"burst":    paint.MustSVGPath("M50 2 L60 28 84 12 81 39 98 50 78 61 85 88 59 76 50 98 39 75 14 88 20 62 2 50 20 39 15 13 39 28Z"),
	"circle":   paint.NewPath().Circle(50, 50, 43),
	"diamond":  paint.MustSVGPath("M50 3 L95 50 50 97 5 50Z"),
	"triangle": paint.MustSVGPath("M50 7 L96 89 H4Z"),
	"square":   paint.NewPath().RRect(geom.R(8, 8, 84, 84), geom.Rad(13)),
	"arrow":    paint.MustSVGPath("M5 37 H57 V15 L96 50 57 85 V63 H5Z"),
	"bolt":     paint.MustSVGPath("M57 3 L17 56 H43 L36 97 83 39 H55Z"),
	"moon":     paint.MustSVGPath("M66 7 C43 16 37 51 57 67 C70 77 85 75 95 68 C85 88 58 101 33 89 C6 76 0 40 20 20 C32 8 49 4 66 7Z"),
	"sun":      paint.MustSVGPath("M50 2 L57 19 74 9 73 28 93 26 83 43 98 50 81 58 91 75 72 72 74 92 57 82 50 98 42 81 25 91 26 72 7 74 17 57 2 50 19 42 9 25 28 27 27 8 43 18Z"),
	"cloud":    paint.MustSVGPath("M25 80 C1 80 -2 48 22 44 C23 14 65 11 75 38 C101 37 107 77 81 80Z"),
	"drop":     paint.MustSVGPath("M50 4 C56 22 82 48 82 65 A32 32 0 0 1 18 65 C18 48 44 22 50 4Z"),
	"leaf":     paint.MustSVGPath("M90 9 C89 71 58 92 26 76 L14 92 9 86 22 71 C4 33 43 13 90 9Z M29 68 Q47 44 72 29 Q51 42 29 60Z"),
	"flower":   paint.MustSVGPath("M50 31 C32 -3 10 13 23 39 C-8 33 -6 69 26 64 C10 92 38 105 50 77 C62 105 90 92 74 64 C106 69 108 33 77 39 C90 13 68 -3 50 31Z"),
	"flag":     paint.MustSVGPath("M13 8 H22 V15 Q40 5 61 18 T92 17 V61 Q75 68 60 60 T22 59 V93 H13Z"),
	"check":    paint.MustSVGPath("M8 52 L20 41 40 62 81 18 93 29 40 86Z"),
	"cross":    paint.MustSVGPath("M39 9 H61 V39 H91 V61 H61 V91 H39 V61 H9 V39 H39Z"),
	"pin":      paint.MustSVGPath("M50 4 C23 4 10 24 15 45 C20 67 44 88 50 97 C56 88 80 67 85 45 C90 24 77 4 50 4Z M50 50 A13 13 0 1 0 50 24 A13 13 0 1 0 50 50Z"),
	"bubble":   paint.MustSVGPath("M22 11 H78 Q95 11 95 29 V58 Q95 75 78 75 H51 L27 93 V75 H22 Q5 75 5 58 V29 Q5 11 22 11Z"),
	"play":     paint.MustSVGPath("M22 10 Q17 7 17 15 V85 Q17 93 24 89 L86 54 Q93 50 86 46Z"),
	"note":     paint.MustSVGPath("M42 18 L87 7 V62 C87 82 58 88 55 72 C53 61 67 55 77 56 V28 L52 34 V77 C52 98 20 101 17 85 C14 73 30 67 42 69Z"),
	"mountain": paint.MustSVGPath("M2 89 L37 24 56 58 68 39 98 89Z M30 51 L37 45 44 52 37 38Z"),
}

func vectorSticker(name string, size int, tint color.NRGBA) *image.RGBA {
	path := stickerPaths[name]
	if size <= 0 || path == nil {
		return nil
	}
	var list paint.List
	list.Path(path.Transformed(float32(size)/100, 0, 0), tint)
	cpu := paint.NewCPU()
	if err := cpu.Render(&list, geom.Size{W: float32(size), H: float32(size)}, 1); err != nil {
		return nil
	}
	return cpu.Image()
}
