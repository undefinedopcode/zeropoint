// Package gles draws render.Lists with OpenGL ES 3.0. A renderer must be
// created and used with a GL context current on the calling thread.
package gles

/*
#cgo pkg-config: glesv2
#include <stdlib.h>
#include <GLES3/gl3.h>

static GLuint gp_compile(GLenum type, const char *src, char *log, int loglen) {
	GLuint s = glCreateShader(type);
	glShaderSource(s, 1, &src, NULL);
	glCompileShader(s);
	GLint ok = 0;
	glGetShaderiv(s, GL_COMPILE_STATUS, &ok);
	if (!ok) {
		glGetShaderInfoLog(s, loglen, NULL, log);
		glDeleteShader(s);
		return 0;
	}
	return s;
}

static GLuint gp_program(const char *vs, const char *fs, char *log, int loglen) {
	GLuint v = gp_compile(GL_VERTEX_SHADER, vs, log, loglen);
	if (!v) return 0;
	GLuint f = gp_compile(GL_FRAGMENT_SHADER, fs, log, loglen);
	if (!f) { glDeleteShader(v); return 0; }
	GLuint p = glCreateProgram();
	glAttachShader(p, v);
	glAttachShader(p, f);
	glLinkProgram(p);
	glDeleteShader(v);
	glDeleteShader(f);
	GLint ok = 0;
	glGetProgramiv(p, GL_LINK_STATUS, &ok);
	if (!ok) {
		glGetProgramInfoLog(p, loglen, NULL, log);
		glDeleteProgram(p);
		return 0;
	}
	return p;
}

// gp_pipeline makes a VAO whose instance buffer holds nvec4 vec4
// attributes per instance, at locations 0..nvec4-1.
static void gp_pipeline(int nvec4, GLuint *vao, GLuint *vbo) {
	glGenVertexArrays(1, vao);
	glGenBuffers(1, vbo);
	glBindVertexArray(*vao);
	glBindBuffer(GL_ARRAY_BUFFER, *vbo);
	for (int i = 0; i < nvec4; i++) {
		glEnableVertexAttribArray(i);
		glVertexAttribPointer(i, 4, GL_FLOAT, GL_FALSE, nvec4 * 16, (void *)(intptr_t)(i * 16));
		glVertexAttribDivisor(i, 1);
	}
	glBindVertexArray(0);
}

static void gp_upload(GLuint vbo, const void *data, int bytes) {
	glBindBuffer(GL_ARRAY_BUFFER, vbo);
	glBufferData(GL_ARRAY_BUFFER, bytes, data, GL_STREAM_DRAW);
}

static void gp_begin(int w, int h) {
	glViewport(0, 0, w, h);
	glDisable(GL_DEPTH_TEST);
	glDisable(GL_SCISSOR_TEST);
	glEnable(GL_BLEND);
	glBlendFunc(GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
	glClearColor(0, 0, 0, 0);
	glClear(GL_COLOR_BUFFER_BIT);
}

static void gp_draw(GLuint prog, GLuint vao, GLuint vbo, GLint viewport_loc, int w, int h, int first, int count, int stride_vec4) {
	glUseProgram(prog);
	glUniform2f(viewport_loc, (float)w, (float)h);
	glBindVertexArray(vao);
	glBindBuffer(GL_ARRAY_BUFFER, vbo);
	// Point the attributes at the batch's first instance.
	for (int i = 0; i < stride_vec4; i++) {
		glVertexAttribPointer(i, 4, GL_FLOAT, GL_FALSE, stride_vec4 * 16,
		                      (void *)(intptr_t)((first * stride_vec4 + i) * 16));
	}
	glDrawArraysInstanced(GL_TRIANGLE_STRIP, 0, 4, count);
}

static GLuint gp_atlas_texture(int w, int h) {
	GLuint t;
	glGenTextures(1, &t);
	glBindTexture(GL_TEXTURE_2D, t);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_NEAREST);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_NEAREST);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
	glTexImage2D(GL_TEXTURE_2D, 0, GL_R8, w, h, 0, GL_RED, GL_UNSIGNED_BYTE, NULL);
	return t;
}

static void gp_atlas_upload(GLuint t, int atlas_w, const unsigned char *pix, int x, int y, int w, int h) {
	glBindTexture(GL_TEXTURE_2D, t);
	glPixelStorei(GL_UNPACK_ALIGNMENT, 1);
	glPixelStorei(GL_UNPACK_ROW_LENGTH, atlas_w);
	glTexSubImage2D(GL_TEXTURE_2D, 0, x, y, w, h, GL_RED, GL_UNSIGNED_BYTE, pix + y * atlas_w + x);
	glPixelStorei(GL_UNPACK_ROW_LENGTH, 0);
}

static void gp_bind_atlas(GLuint prog, GLuint t) {
	glActiveTexture(GL_TEXTURE0);
	glBindTexture(GL_TEXTURE_2D, t);
	glUseProgram(prog);
	glUniform1i(glGetUniformLocation(prog, "uAtlas"), 0);
}
*/
import "C"

import (
	"errors"
	"unsafe"

	"github.com/undefinedopcode/gopu/internal/render"
)

type pipeline struct {
	prog     C.GLuint
	vao, vbo C.GLuint
	viewport C.GLint
	stride   int // vec4s per instance
	data     []float32
}

// Renderer draws render.Lists into the current framebuffer.
type Renderer struct {
	quad, shadow, glyph pipeline
	atlasTex            C.GLuint
	atlasW, atlasH      int
	atlasGen            int
}

func newPipeline(vs, fs string, stride int) (pipeline, error) {
	cvs, cfs := C.CString(vs), C.CString(fs)
	defer C.free(unsafe.Pointer(cvs))
	defer C.free(unsafe.Pointer(cfs))
	const n = 4096
	log := (*C.char)(C.calloc(n, 1))
	defer C.free(unsafe.Pointer(log))
	p := pipeline{stride: stride}
	p.prog = C.gp_program(cvs, cfs, log, n)
	if p.prog == 0 {
		return p, errors.New("gles: shader: " + C.GoString(log))
	}
	name := C.CString("uViewport")
	p.viewport = C.glGetUniformLocation(p.prog, name)
	C.free(unsafe.Pointer(name))
	C.gp_pipeline(C.int(stride), &p.vao, &p.vbo)
	return p, nil
}

// New compiles the pipelines. A GL ES 3 context must be current.
func New() (*Renderer, error) {
	r := &Renderer{}
	var err error
	if r.quad, err = newPipeline(quadVert, quadFrag, 6); err != nil {
		return nil, err
	}
	if r.shadow, err = newPipeline(shadowVert, shadowFrag, 4); err != nil {
		return nil, err
	}
	if r.glyph, err = newPipeline(glyphVert, glyphFrag, 5); err != nil {
		return nil, err
	}
	return r, nil
}

func clipVec(c render.Clip) []float32 {
	return []float32{c.Rect.X, c.Rect.Y, c.Rect.W, c.Rect.H}
}

func (r *Renderer) syncAtlas(a *render.Atlas) {
	if a == nil {
		return
	}
	if r.atlasTex == 0 || r.atlasW != a.W || r.atlasH != a.H {
		if r.atlasTex != 0 {
			C.glDeleteTextures(1, &r.atlasTex)
		}
		r.atlasTex = C.gp_atlas_texture(C.int(a.W), C.int(a.H))
		r.atlasW, r.atlasH = a.W, a.H
		a.Dirty = render.Rect{W: float32(a.W), H: float32(a.H)}
	}
	if !a.Dirty.Empty() {
		d := a.Dirty
		C.gp_atlas_upload(r.atlasTex, C.int(a.W), (*C.uchar)(unsafe.Pointer(&a.Pix[0])),
			C.int(d.X), C.int(d.Y), C.int(d.W), C.int(d.H))
		a.Dirty = render.Rect{}
	}
}

// Draw clears the w x h framebuffer to transparent and draws l.
func (r *Renderer) Draw(l *render.List, atlas *render.Atlas, w, h int) {
	r.syncAtlas(atlas)

	q := r.quad.data[:0]
	for _, p := range l.Quads {
		f, b := p.Fill.Premul(p.Opacity), p.Border.Premul(p.Opacity)
		q = append(q, p.Rect.X, p.Rect.Y, p.Rect.W, p.Rect.H)
		q = append(q, p.Radii[0], p.Radii[1], p.Radii[2], p.Radii[3])
		q = append(q, f[:]...)
		q = append(q, b[:]...)
		q = append(q, p.BorderWidth, p.Clip.Radius, 0, 0)
		q = append(q, clipVec(p.Clip)...)
	}
	r.quad.data = q

	s := r.shadow.data[:0]
	for _, p := range l.Shadows {
		c := p.Color.Premul(p.Opacity)
		s = append(s, p.Rect.X, p.Rect.Y, p.Rect.W, p.Rect.H)
		s = append(s, c[:]...)
		s = append(s, p.Radius, p.Sigma, p.Clip.Radius, 0)
		s = append(s, clipVec(p.Clip)...)
	}
	r.shadow.data = s

	g := r.glyph.data[:0]
	for _, p := range l.Glyphs {
		c := p.Color.Premul(p.Opacity)
		g = append(g, p.Rect.X, p.Rect.Y, p.Rect.W, p.Rect.H)
		g = append(g, p.UV[:]...)
		g = append(g, c[:]...)
		g = append(g, clipVec(p.Clip)...)
		g = append(g, p.Clip.Radius, 0, 0, 0)
	}
	r.glyph.data = g

	C.gp_begin(C.int(w), C.int(h))
	for _, p := range []*pipeline{&r.quad, &r.shadow, &r.glyph} {
		if len(p.data) > 0 {
			C.gp_upload(p.vbo, unsafe.Pointer(&p.data[0]), C.int(len(p.data)*4))
		}
	}
	if r.atlasTex != 0 {
		C.gp_bind_atlas(r.glyph.prog, r.atlasTex)
	}
	for _, b := range l.Batches {
		var p *pipeline
		switch b.Kind {
		case render.KindQuad:
			p = &r.quad
		case render.KindShadow:
			p = &r.shadow
		case render.KindGlyph:
			p = &r.glyph
		}
		C.gp_draw(p.prog, p.vao, p.vbo, p.viewport, C.int(w), C.int(h), C.int(b.Start), C.int(b.End-b.Start), C.int(p.stride))
	}
}
