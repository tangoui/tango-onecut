package edit

import (
	"bufio"

	"io"
	"math"
	"strconv"
	"strings"

	"onecut/internal/core/apptext"
)

const MaxCubeFile = 24 << 20

type Cube struct {
	size   int
	low    [3]float32
	high   [3]float32
	values [][3]float32
}

func (c *Cube) Size() int { return c.size }

func ParseCube(r io.Reader) (*Cube, error) {
	lut := &Cube{high: [3]float32{1, 1, 1}}
	limited := &io.LimitedReader{R: r, N: MaxCubeFile + 1}
	s := bufio.NewScanner(limited)
	s.Buffer(make([]byte, 4096), 4096)
	seen := make(map[string]bool)
	for line := 1; s.Scan(); line++ {
		raw := strings.TrimSpace(strings.TrimPrefix(s.Text(), "\ufeff"))
		before, _, _ := strings.Cut(raw, "#")
		if strings.HasPrefix(raw, `TITLE "`) {
			if end := strings.LastIndexByte(raw, '"'); end > 6 {
				before = raw[:end+1]
				if tail := strings.TrimSpace(raw[end+1:]); tail != "" && !strings.HasPrefix(tail, "#") {
					before = raw
				}
			}
		}
		fields := strings.Fields(before)
		if len(fields) == 0 {
			continue
		}
		invalid := apptext.Errorf("LUT 第 %d 行格式无效", line)
		directive := fields[0]
		switch directive {
		case "TITLE", "LUT_3D_SIZE", "DOMAIN_MIN", "DOMAIN_MAX", "LUT_3D_INPUT_RANGE":
			if seen[directive] || len(lut.values) > 0 {
				return nil, invalid
			}
			seen[directive] = true
			if seen["LUT_3D_INPUT_RANGE"] && (seen["DOMAIN_MIN"] || seen["DOMAIN_MAX"]) {
				return nil, invalid
			}
			switch directive {
			case "TITLE":
				title := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(before), "TITLE"))
				if len(title) < 2 || title[0] != '"' || title[len(title)-1] != '"' || strings.ContainsRune(title[1:len(title)-1], '"') {
					return nil, invalid
				}
			case "LUT_3D_SIZE":
				if len(fields) != 2 || fields[1] != "17" && fields[1] != "33" && fields[1] != "65" {
					return nil, apptext.Error("LUT 仅支持 17、33、65 点的 3D .cube")
				}
				lut.size, _ = strconv.Atoi(fields[1])
				lut.values = make([][3]float32, 0, lut.size*lut.size*lut.size)
			case "DOMAIN_MIN", "DOMAIN_MAX":
				n, ok := cubeTriple(fields[1:])
				if !ok {
					return nil, invalid
				}
				if directive == "DOMAIN_MIN" {
					lut.low = n
				} else {
					lut.high = n
				}
			case "LUT_3D_INPUT_RANGE":
				if len(fields) != 3 {
					return nil, invalid
				}
				low, okLow := cubeNumber(fields[1])
				high, okHigh := cubeNumber(fields[2])
				if !okLow || !okHigh {
					return nil, invalid
				}
				lut.low, lut.high = [3]float32{low, low, low}, [3]float32{high, high, high}
			}
		default:
			v, ok := cubeTriple(fields)
			if !ok || len(lut.values) >= cap(lut.values) {
				return nil, invalid
			}
			lut.values = append(lut.values, v)
		}
	}
	if err := s.Err(); err != nil {
		return nil, apptext.Errorf("读取 LUT: %w", err)
	}
	if limited.N <= 0 || lut.size == 0 || len(lut.values) != cap(lut.values) {
		return nil, apptext.Error("LUT 数据量与指定点数不符，或文件过大")
	}
	for i := range lut.low {
		if lut.high[i] <= lut.low[i] {
			return nil, apptext.Error("LUT 输入范围无效")
		}
	}
	return lut, nil
}

func cubeNumber(s string) (float32, bool) {
	x, err := strconv.ParseFloat(s, 32)
	return float32(x), err == nil && !math.IsNaN(x) && math.Abs(x) <= 65504
}

func cubeTriple(fields []string) ([3]float32, bool) {
	var rgb [3]float32
	if len(fields) != len(rgb) {
		return rgb, false
	}
	for i, f := range fields {
		v, ok := cubeNumber(f)
		if !ok {
			return rgb, false
		}
		rgb[i] = v
	}
	return rgb, true
}

func (c *Cube) Sample(rgb [3]float32) (out [3]float32) {
	n := c.size
	var low, high [3]int
	var f [3]float32
	for i, value := range rgb {
		x := unit((value-c.low[i])/(c.high[i]-c.low[i])) * float32(n-1)
		low[i], high[i] = int(x), min(n-1, int(x)+1)
		f[i] = x - float32(low[i])
	}
	for index := range 8 {
		weight := float32(1)
		at := 0
		for i := 2; i >= 0; i-- {
			at *= n
			if index&(1<<i) == 0 {
				at += low[i]
				weight *= 1 - f[i]
			} else {
				at += high[i]
				weight *= f[i]
			}
		}
		for i, value := range c.values[at] {
			out[i] += weight * value
		}
	}
	return out
}
