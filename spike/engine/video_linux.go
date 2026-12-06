//go:build linux && !android && cgo

package engine

import (
	"fmt"
	"image"
	"runtime"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/tangoui/tango/ui/paint"
)

const windowCompositionName = "OpenGL"

type glVideo struct {
	createShader       func(uint32) uint32
	shaderSource       func(uint32, int32, **byte, *int32)
	compileShader      func(uint32)
	getShaderiv        func(uint32, uint32, *int32)
	getShaderInfoLog   func(uint32, int32, *int32, *byte)
	deleteShader       func(uint32)
	createProgram      func() uint32
	attachShader       func(uint32, uint32)
	linkProgram        func(uint32)
	getProgramiv       func(uint32, uint32, *int32)
	getProgramInfoLog  func(uint32, int32, *int32, *byte)
	deleteProgram      func(uint32)
	useProgram         func(uint32)
	getUniformLocation func(uint32, string) int32
	uniform1i          func(int32, int32)
	uniform4fv         func(int32, int32, *float32)
	genVertexArrays    func(int32, *uint32)
	bindVertexArray    func(uint32)
	deleteVertexArrays func(int32, *uint32)
	genTextures        func(int32, *uint32)
	deleteTextures     func(int32, *uint32)
	activeTexture      func(uint32)
	bindTexture        func(uint32, uint32)
	texParameteri      func(uint32, uint32, int32)
	texImage2D         func(uint32, int32, int32, int32, int32, int32, uint32, uint32, unsafe.Pointer)
	texSubImage2D      func(uint32, int32, int32, int32, int32, int32, uint32, uint32, unsafe.Pointer)
	pixelStorei        func(uint32, int32)
	bindFramebuffer    func(uint32, uint32)
	genFramebuffers    func(int32, *uint32)
	deleteFramebuffers func(int32, *uint32)
	framebufferTexture func(uint32, uint32, uint32, uint32, int32)
	framebufferStatus  func(uint32) uint32
	viewport           func(int32, int32, int32, int32)
	drawArrays         func(uint32, int32, int32)
	getError           func() uint32

	program, vao              uint32
	viewUniform, layerUniform int32
	textures                  [MaxVideoLayers]uint32
	sizes                     [MaxVideoLayers]image.Point
	last                      [MaxVideoLayers]*image.RGBA
	scratch                   [2]uint32
	fbos                      [2]uint32
	scratchSize               image.Point
}

const glVertex = `#version 330 core
void main() {
    vec2 p = vec2((gl_VertexID << 1) & 2, gl_VertexID & 2);
    gl_Position = vec4(p * 2.0 - 1.0, 0.0, 1.0);
}
`

func glFragment() string {
	var src strings.Builder
	src.WriteString(`#version 330 core
#define V2 vec2
#define V3 vec3
#define V4 vec4
#define TEX sampler2D
#define SAMPLE(src, uv) texture(src, uv)
#define MIX mix
uniform vec4 viewport;
uniform vec4 params[64];
out vec4 outputColor;
`)
	for i := range MaxVideoLayers {
		fmt.Fprintf(&src, "uniform sampler2D tex%d;\n", i)
	}
	src.WriteString(videoShader)
	src.WriteString(effectShader)
	src.WriteString("void main() { vec2 pos = gl_FragCoord.xy / viewport.xy; vec3 rgb = vec3(0);\n")
	src.WriteString(videoBody())
	src.WriteString("outputColor = vec4(rgb, 1.0); }")
	return src.String()
}

func openWindowComposition(ctx paint.WindowVideoContext) (windowComposition, error) {
	if ctx.Backend != paint.WindowVideoGL || ctx.GLProc == nil {
		return nil, fmt.Errorf("OpenGL window video context unavailable")
	}
	g := &glVideo{}
	for _, entry := range []struct {
		name string
		dst  any
	}{
		{"glCreateShader", &g.createShader}, {"glShaderSource", &g.shaderSource},
		{"glCompileShader", &g.compileShader}, {"glGetShaderiv", &g.getShaderiv},
		{"glGetShaderInfoLog", &g.getShaderInfoLog}, {"glDeleteShader", &g.deleteShader},
		{"glCreateProgram", &g.createProgram}, {"glAttachShader", &g.attachShader},
		{"glLinkProgram", &g.linkProgram}, {"glGetProgramiv", &g.getProgramiv},
		{"glGetProgramInfoLog", &g.getProgramInfoLog}, {"glDeleteProgram", &g.deleteProgram},
		{"glUseProgram", &g.useProgram}, {"glGetUniformLocation", &g.getUniformLocation},
		{"glUniform1i", &g.uniform1i}, {"glUniform4fv", &g.uniform4fv},
		{"glGenVertexArrays", &g.genVertexArrays}, {"glBindVertexArray", &g.bindVertexArray},
		{"glDeleteVertexArrays", &g.deleteVertexArrays}, {"glGenTextures", &g.genTextures},
		{"glDeleteTextures", &g.deleteTextures}, {"glActiveTexture", &g.activeTexture},
		{"glBindTexture", &g.bindTexture}, {"glTexParameteri", &g.texParameteri},
		{"glTexImage2D", &g.texImage2D}, {"glTexSubImage2D", &g.texSubImage2D},
		{"glPixelStorei", &g.pixelStorei}, {"glBindFramebuffer", &g.bindFramebuffer},
		{"glGenFramebuffers", &g.genFramebuffers}, {"glDeleteFramebuffers", &g.deleteFramebuffers},
		{"glFramebufferTexture2D", &g.framebufferTexture}, {"glCheckFramebufferStatus", &g.framebufferStatus},
		{"glViewport", &g.viewport}, {"glDrawArrays", &g.drawArrays}, {"glGetError", &g.getError},
	} {
		proc := ctx.GLProc(entry.name)
		if proc == 0 {
			return nil, fmt.Errorf("OpenGL missing %s", entry.name)
		}
		purego.RegisterFunc(entry.dst, proc)
	}
	vs, err := g.shader(0x8b31, glVertex)
	if err != nil {
		return nil, err
	}
	defer g.deleteShader(vs)
	fs, err := g.shader(0x8b30, glFragment())
	if err != nil {
		return nil, err
	}
	defer g.deleteShader(fs)
	g.program = g.createProgram()
	g.attachShader(g.program, vs)
	g.attachShader(g.program, fs)
	g.linkProgram(g.program)
	var ok int32
	g.getProgramiv(g.program, 0x8b82, &ok) // GL_LINK_STATUS
	if ok == 0 {
		var log [4096]byte
		var n int32
		g.getProgramInfoLog(g.program, int32(len(log)), &n, &log[0])
		g.Close()
		return nil, fmt.Errorf("OpenGL video link: %s", log[:n])
	}
	g.useProgram(g.program)
	g.viewUniform = g.getUniformLocation(g.program, "viewport")
	g.layerUniform = g.getUniformLocation(g.program, "params[0]")
	for i := range MaxVideoLayers {
		g.uniform1i(g.getUniformLocation(g.program, fmt.Sprintf("tex%d", i)), int32(i))
	}
	g.genVertexArrays(1, &g.vao)
	g.genTextures(MaxVideoLayers, &g.textures[0])
	return g, nil
}

func (g *glVideo) shader(kind uint32, source string) (uint32, error) {
	id := g.createShader(kind)
	raw := []byte(source)
	ptr, length := &raw[0], int32(len(raw))
	g.shaderSource(id, 1, &ptr, &length)
	runtime.KeepAlive(raw)
	g.compileShader(id)
	var ok int32
	g.getShaderiv(id, 0x8b81, &ok) // GL_COMPILE_STATUS
	if ok == 0 {
		var log [4096]byte
		var n int32
		g.getShaderInfoLog(id, int32(len(log)), &n, &log[0])
		g.deleteShader(id)
		return 0, fmt.Errorf("OpenGL video shader: %s", log[:n])
	}
	return id, nil
}

func (g *glVideo) Close() {
	if g.fbos[0] != 0 {
		g.deleteFramebuffers(2, &g.fbos[0])
		g.deleteTextures(2, &g.scratch[0])
	}
	g.deleteTextures(MaxVideoLayers, &g.textures[0])
	g.deleteVertexArrays(1, &g.vao)
	g.deleteProgram(g.program)
}

const (
	glTexture2D       = 0x0de1
	glRGBA            = 0x1908
	glUnsignedByte    = 0x1401
	glUnpackRowLength = 0x0cf2
)

func (g *glVideo) draw(target paint.WindowVideoTarget, layers []VideoLayer) error {
	passes, err := videoPasses(layers)
	if err != nil {
		return err
	}
	if len(passes) > 1 {
		if err := g.prepareScratch(target.Size); err != nil {
			return err
		}
	}
	for i, pass := range passes {
		framebuffer := target.GLFramebuffer
		if i < len(passes)-1 {
			framebuffer = g.fbos[i%2]
		}
		var previous uint32
		if pass.previous {
			previous = g.scratch[(i-1)%2]
		}
		g.drawPass(framebuffer, target.Size, pass, previous)
	}
	if code := g.getError(); code != 0 {
		return fmt.Errorf("OpenGL video draw: %#x", code)
	}
	return nil
}

func (g *glVideo) initTexture(size image.Point, pixels unsafe.Pointer) {
	g.texParameteri(glTexture2D, 0x2800, 0x2601) // GL_TEXTURE_MAG_FILTER = GL_LINEAR
	g.texParameteri(glTexture2D, 0x2801, 0x2601) // GL_TEXTURE_MIN_FILTER = GL_LINEAR
	g.texParameteri(glTexture2D, 0x2802, 0x812f) // GL_TEXTURE_WRAP_S = GL_CLAMP_TO_EDGE
	g.texParameteri(glTexture2D, 0x2803, 0x812f) // GL_TEXTURE_WRAP_T = GL_CLAMP_TO_EDGE
	g.texImage2D(glTexture2D, 0, 0x8058, int32(size.X), int32(size.Y), 0, glRGBA, glUnsignedByte, pixels)
}

func (g *glVideo) prepareScratch(size image.Point) error {
	if g.scratchSize == size {
		return nil
	}
	if g.fbos[0] == 0 {
		g.genFramebuffers(2, &g.fbos[0])
		g.genTextures(2, &g.scratch[0])
	}
	g.activeTexture(0x84c0)
	for i, texture := range g.scratch {
		g.bindTexture(glTexture2D, texture)
		g.initTexture(size, nil)
		g.bindFramebuffer(0x8d40, g.fbos[i])
		g.framebufferTexture(0x8d40, 0x8ce0, glTexture2D, texture, 0)
		if status := g.framebufferStatus(0x8d40); status != 0x8cd5 {
			return fmt.Errorf("OpenGL video framebuffer: %#x", status)
		}
	}
	g.scratchSize = size
	return nil
}

func (g *glVideo) drawPass(framebuffer uint32, size image.Point, pass videoPass, previous uint32) {
	offset := 0
	if pass.previous {
		offset = 1
		g.activeTexture(0x84c0)
		g.bindTexture(glTexture2D, previous)
	}
	for j, layer := range pass.layers {
		i := j + offset
		img := layer.Image
		size := img.Rect.Size()
		w, h := int32(size.X), int32(size.Y)
		g.activeTexture(0x84c0 + uint32(i)) // GL_TEXTURE0
		g.bindTexture(glTexture2D, g.textures[i])
		if g.last[i] == img {
			continue
		}
		g.pixelStorei(glUnpackRowLength, int32(img.Stride/4))
		if g.sizes[i] != size {
			g.initTexture(size, unsafe.Pointer(&img.Pix[0]))
			g.sizes[i] = size
		} else {
			g.texSubImage2D(glTexture2D, 0, 0, 0, w, h, glRGBA, glUnsignedByte, unsafe.Pointer(&img.Pix[0]))
		}
		g.last[i] = img
	}
	clear(g.last[len(pass.layers)+offset:])
	g.pixelStorei(glUnpackRowLength, 0)
	g.bindFramebuffer(0x8d40, framebuffer) // GL_FRAMEBUFFER
	g.viewport(0, 0, int32(size.X), int32(size.Y))
	g.useProgram(g.program)
	g.bindVertexArray(g.vao)
	u := passParameters(size.X, size.Y, pass)
	g.uniform4fv(g.viewUniform, 1, &u.viewport[0])
	g.uniform4fv(g.layerUniform, MaxVideoLayers*8, &u.layers[0][0])
	g.drawArrays(4, 0, 3) // GL_TRIANGLES
}
