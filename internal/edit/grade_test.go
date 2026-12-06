package edit

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGradeInterpolation(t *testing.T) {
	g := Grade{}
	g.HSL[0][0] = 120
	if r, green, b := g.Apply(1, 0, 0, nil); r > .001 || green < .999 || b > .001 {
		t.Fatalf("red hue shift yielded %f %f %f", r, green, b)
	}
	g = Grade{}
	g.Curves[1][2] = CurvePoint{X: 500, Y: 250}
	if r, g, b := g.Apply(.5, .5, .5, nil); r != .25 || g != .5 || b != .5 {
		t.Fatalf("red curve yielded %f %f %f", r, g, b)
	}
	if r, _, _ := g.Apply(.375, .5, .5, nil); r != .25 {
		t.Fatalf("curve midpoint yielded %f", r)
	}
}

func TestCubeParserAndSampler(t *testing.T) {
	var data strings.Builder
	data.WriteString("# channel permutation\nTITLE \"swap\"\nLUT_3D_SIZE 17\nDOMAIN_MIN 0 0 0\nDOMAIN_MAX 1 1 1\n")
	for b := range 17 {
		for g := range 17 {
			for r := range 17 {
				fmt.Fprintf(&data, "%g %g %g\n", float64(b)/16, float64(g)/16, float64(r)/16)
			}
		}
	}
	lut, err := ParseCube(strings.NewReader(data.String()))
	if err != nil {
		t.Fatal(err)
	}
	for i, got := range lut.Sample([3]float32{.17, .46, .83}) {
		if math.Abs(float64(got-[3]float32{.83, .46, .17}[i])) > 1e-6 {
			t.Fatalf("sample channel %d=%g", i, got)
		}
	}
	for _, malformed := range []string{
		"LUT_3D_SIZE 9\n", "LUT_3D_SIZE 17\n", "LUT_3D_SIZE 17\nNaN 0 0\n",
		data.String() + "0 0 0\n", strings.Replace(data.String(), "DOMAIN_MAX 1 1 1", "DOMAIN_MAX 0 1 1", 1),
	} {
		if _, err := ParseCube(strings.NewReader(malformed)); err == nil {
			t.Fatalf("accepted invalid cube beginning %q", malformed[:min(len(malformed), 40)])
		}
	}
}

func TestGradeKeysAndLUTRelocateWithDraft(t *testing.T) {
	base := t.TempDir()
	dir, moved := filepath.Join(base, "original"), filepath.Join(base, "moved")
	if err := os.MkdirAll(filepath.Join(dir, "luts"), 0700); err != nil {
		t.Fatal(err)
	}
	lut := filepath.Join(dir, "luts", "colors.cube")
	if err := os.WriteFile(lut, []byte("test asset"), 0600); err != nil {
		t.Fatal(err)
	}
	h := NewHistory(New("grade"))
	if err := h.Import(filepath.Join(dir, "main.mov"), 75); err != nil {
		t.Fatal(err)
	}
	id := h.Project().Items[0].ID
	key := GradeCurveKey(1, 2, true)
	if !h.SetGrade(id, Grade{LUT: lut, Strength: 100}) || !h.SetKeyframe(id, key, 0, 400, Linear) ||
		!h.SetKeyframe(id, key, 50, 800, Linear) || !h.SetKeyframe(id, KeyLUTStrength, 0, 25, Linear) ||
		!h.SetKeyframe(id, KeyLUTStrength, 50, 75, Linear) {
		t.Fatal("grade keyframes were rejected")
	}
	if !h.Undo() || !h.Redo() {
		t.Fatal("grade keyframes did not round-trip through history")
	}
	if err := Create(filepath.Join(dir, "project.yijian"), h.Project()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	p, _, err := Load(filepath.Join(moved, "project.yijian"))
	if err != nil {
		t.Fatal(err)
	}
	grade := p.Items[0].Evaluated(25).Grade
	if grade.LUT != filepath.Join(moved, "luts", "colors.cube") || grade.Strength != 50 || grade.Point(1, 2).Y != 600 {
		t.Fatalf("reopened grade: %+v", grade)
	}
}
