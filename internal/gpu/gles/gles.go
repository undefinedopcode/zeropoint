// Package gles draws render.Lists with OpenGL ES 3.0, or on macOS its
// desktop counterpart, OpenGL 4.1 core (the shaders' "#version 300 es"
// becomes "#version 410 core"; the rest is common to both). A renderer
// must be created and used with a GL context current on the calling
// thread.
package gles

/*
#cgo linux pkg-config: glesv2
#cgo darwin CFLAGS: -DGL_SILENCE_DEPRECATION
#cgo darwin LDFLAGS: -framework OpenGL
#include <stdlib.h>
#include <stdint.h>
#ifdef __APPLE__
#include <OpenGL/gl3.h>
#else
#include <GLES3/gl3.h>
#endif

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

static void gp_draw(GLuint prog, GLuint vao, GLuint vbo, GLint viewport_loc, GLint origin_loc, int w, int h,
                    float ox, float oy, int first, int count, int stride_vec4) {
	glUseProgram(prog);
	glUniform2f(viewport_loc, (float)w, (float)h);
	glUniform2f(origin_loc, ox, oy);
	glBindVertexArray(vao);
	glBindBuffer(GL_ARRAY_BUFFER, vbo);
	// Point the attributes at the batch's first instance.
	for (int i = 0; i < stride_vec4; i++) {
		glVertexAttribPointer(i, 4, GL_FLOAT, GL_FALSE, stride_vec4 * 16,
		                      (void *)(intptr_t)((first * stride_vec4 + i) * 16));
	}
	glDrawArraysInstanced(GL_TRIANGLE_STRIP, 0, 4, count);
}

// gp_target makes a w x h RGBA texture with a framebuffer drawing into
// it, for offscreen layers and blurs.
static int gp_target(int w, int h, GLuint *fbo, GLuint *tex) {
	glGenTextures(1, tex);
	glBindTexture(GL_TEXTURE_2D, *tex);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_LINEAR);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
	glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA8, w, h, 0, GL_RGBA, GL_UNSIGNED_BYTE, NULL);
	glGenFramebuffers(1, fbo);
	glBindFramebuffer(GL_FRAMEBUFFER, *fbo);
	glFramebufferTexture2D(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_TEXTURE_2D, *tex, 0);
	int ok = glCheckFramebufferStatus(GL_FRAMEBUFFER) == GL_FRAMEBUFFER_COMPLETE;
	glBindFramebuffer(GL_FRAMEBUFFER, 0);
	return ok;
}

static void gp_delete_target(GLuint fbo, GLuint tex) {
	glDeleteFramebuffers(1, &fbo);
	glDeleteTextures(1, &tex);
}

// gp_bind draws into fbo (0: the window) through a w x h viewport at its
// bottom left; clear empties that area.
// gp_blend_mask makes what's drawn multiply what's there by its alpha
// (on), or blend normally (off).
static void gp_blend_mask(int on) {
	if (on) glBlendFunc(GL_ZERO, GL_SRC_ALPHA);
	else glBlendFunc(GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
}

// gp_blend_punch makes what's drawn clear what's there by its alpha
// (gp_blend_mask(0) blends normally again).
static void gp_blend_punch(void) { glBlendFunc(GL_ZERO, GL_ONE_MINUS_SRC_ALPHA); }

// gp_blend_plus makes what's drawn add to what's there (gp_blend_mask(0)
// blends normally again).
static void gp_blend_plus(void) { glBlendFunc(GL_ONE, GL_ONE); }

// gp_white fills fbo's 1 x 1 texture with opaque white.
static void gp_white(GLuint fbo) {
	glBindFramebuffer(GL_FRAMEBUFFER, fbo);
	glViewport(0, 0, 1, 1);
	glClearColor(1, 1, 1, 1);
	glClear(GL_COLOR_BUFFER_BIT);
	glClearColor(0, 0, 0, 0);
	glBindFramebuffer(GL_FRAMEBUFFER, 0);
}

static void gp_bind(GLuint fbo, int w, int h, int clear) {
	glBindFramebuffer(GL_FRAMEBUFFER, fbo);
	glViewport(0, 0, w, h);
	if (clear) {
		glEnable(GL_SCISSOR_TEST);
		glScissor(0, 0, w, h);
		glClearColor(0, 0, 0, 0);
		glClear(GL_COLOR_BUFFER_BIT);
		glDisable(GL_SCISSOR_TEST);
	}
}

// gp_blit copies (sx0, sy0)-(sx1, sy1) of src to the bottom left w x h
// of dst, scaling with filtering when the sizes differ.
static void gp_blit(GLuint src, int sx0, int sy0, int sx1, int sy1, GLuint dst, int w, int h) {
	glBindFramebuffer(GL_READ_FRAMEBUFFER, src);
	glBindFramebuffer(GL_DRAW_FRAMEBUFFER, dst);
	int scaled = sx1 - sx0 != w || sy1 - sy0 != h;
	glBlitFramebuffer(sx0, sy0, sx1, sy1, 0, 0, w, h, GL_COLOR_BUFFER_BIT, scaled ? GL_LINEAR : GL_NEAREST);
	glBindFramebuffer(GL_FRAMEBUFFER, 0);
}

// gp_copy copies the w x h pixels at (sx, sy) of src to (dx, dy) of dst.
static void gp_copy(GLuint src, int sx, int sy, GLuint dst, int dx, int dy, int w, int h) {
	glBindFramebuffer(GL_READ_FRAMEBUFFER, src);
	glBindFramebuffer(GL_DRAW_FRAMEBUFFER, dst);
	glBlitFramebuffer(sx, sy, sx + w, sy + h, dx, dy, dx + w, dy + h, GL_COLOR_BUFFER_BIT, GL_NEAREST);
	glBindFramebuffer(GL_FRAMEBUFFER, dst);
}

// gp_blur runs one Gaussian pass from src's texture into dst over the
// bottom left w x h, replacing what's there.
// vao is an empty one: desktop GL's core profile draws nothing without
// one bound.
static void gp_blur(GLuint prog, GLuint vao, GLuint src, GLuint dst, int w, int h, int dx, int dy, float sigma, int mirror) {
	glBindFramebuffer(GL_FRAMEBUFFER, dst);
	glViewport(0, 0, w, h);
	glDisable(GL_BLEND);
	glUseProgram(prog);
	glActiveTexture(GL_TEXTURE1);
	glBindTexture(GL_TEXTURE_2D, src);
	glUniform1i(glGetUniformLocation(prog, "uImage"), 1);
	glUniform2i(glGetUniformLocation(prog, "uDir"), dx, dy);
	glUniform2i(glGetUniformLocation(prog, "uMax"), w - 1, h - 1);
	glUniform1f(glGetUniformLocation(prog, "uSigma"), sigma);
	glUniform1i(glGetUniformLocation(prog, "uMirror"), mirror);
	glBindVertexArray(vao);
	glDrawArrays(GL_TRIANGLE_STRIP, 0, 4);
	glEnable(GL_BLEND);
	glActiveTexture(GL_TEXTURE0);
}

// gp_image binds tex (tw x th) for the image pipeline, its used region
// starting at (ox, oy), its rows top first if top_down.
static void gp_image(GLuint prog, GLuint tex, int tw, int th, float ox, float oy, int top_down, float sat, float bright) {
	glUseProgram(prog);
	glActiveTexture(GL_TEXTURE1);
	glBindTexture(GL_TEXTURE_2D, tex);
	glUniform1i(glGetUniformLocation(prog, "uImage"), 1);
	glUniform2f(glGetUniformLocation(prog, "uTexSize"), (float)tw, (float)th);
	glUniform2f(glGetUniformLocation(prog, "uTexOrigin"), ox, oy);
	glUniform1f(glGetUniformLocation(prog, "uTopDown"), top_down ? 1.0f : 0.0f);
	glUniform2f(glGetUniformLocation(prog, "uColor"), sat, bright);
	glUniform1i(glGetUniformLocation(prog, "uMatrixOn"), 0);
	glUniform2f(glGetUniformLocation(prog, "uRepeat"), 0, 0);
	glUniform1i(glGetUniformLocation(prog, "uBlend"), 0);
	glUniform1i(glGetUniformLocation(prog, "uBack"), 2);
	glUniform3f(glGetUniformLocation(prog, "uXformX"), 1, 0, 0);
	glUniform3f(glGetUniformLocation(prog, "uXformY"), 0, 1, 0);
	glUniform3f(glGetUniformLocation(prog, "uXformW"), 0, 0, 1);
	glActiveTexture(GL_TEXTURE0);
}

// gp_image_blend mixes what the image pipeline draws, by mode, with what's
// there: back, a copy of it from (x, y) (after gp_image).
static void gp_image_blend(GLuint prog, int mode, GLuint back, int x, int y) {
	glActiveTexture(GL_TEXTURE2);
	glBindTexture(GL_TEXTURE_2D, back);
	glUniform1i(glGetUniformLocation(prog, "uBlend"), mode);
	glUniform2i(glGetUniformLocation(prog, "uBackAt"), x, y);
	glActiveTexture(GL_TEXTURE0);
}

// gp_image_matrix puts what the image pipeline draws through a color
// matrix, four rows of five (after gp_image).
static void gp_image_matrix(GLuint prog, const float *m) {
	float rows[16], add[4];
	for (int i = 0; i < 4; i++) {
		for (int j = 0; j < 4; j++) rows[i * 4 + j] = m[i * 5 + j];
		add[i] = m[i * 5 + 4];
	}
	glUniform1i(glGetUniformLocation(prog, "uMatrixOn"), 1);
	glUniform4fv(glGetUniformLocation(prog, "uMatrix"), 4, rows);
	glUniform4fv(glGetUniformLocation(prog, "uMatrixAdd"), 1, add);
}

// gp_image_repeat repeats the image pipeline's source along x, y (after
// gp_image).
static void gp_image_repeat(GLuint prog, int rx, int ry) {
	glUniform2f(glGetUniformLocation(prog, "uRepeat"), rx ? 1.0f : 0.0f, ry ? 1.0f : 0.0f);
}

// gp_image_xform maps what the image pipeline draws by the transform
// a b c d e f, projective by g h i (after gp_image).
static void gp_image_xform(GLuint prog, float a, float b, float c, float d, float e, float f, float g, float h, float i) {
	glUniform3f(glGetUniformLocation(prog, "uXformX"), a, c, e);
	glUniform3f(glGetUniformLocation(prog, "uXformY"), b, d, f);
	glUniform3f(glGetUniformLocation(prog, "uXformW"), g, h, i);
}

// gp_upload_image puts w x h premultiplied RGBA pixels (rows top first)
// into tex, creating it if 0, with mipmaps for drawing it smaller.
static GLuint gp_upload_image(GLuint tex, int w, int h, const void *pix) {
	if (!tex) glGenTextures(1, &tex);
	glBindTexture(GL_TEXTURE_2D, tex);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_LINEAR_MIPMAP_LINEAR);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
	glPixelStorei(GL_UNPACK_ALIGNMENT, 1);
	glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA8, w, h, 0, GL_RGBA, GL_UNSIGNED_BYTE, pix);
	glGenerateMipmap(GL_TEXTURE_2D);
	glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
	return tex;
}

// gp_upload_live puts a w x h image that changes often into tex,
// creating it if 0: no mipmaps.
static GLuint gp_upload_live(GLuint tex, int w, int h, const void *pix) {
	if (!tex) glGenTextures(1, &tex);
	glBindTexture(GL_TEXTURE_2D, tex);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_LINEAR);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
	glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
	glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA8, w, h, 0, GL_RGBA, GL_UNSIGNED_BYTE, pix);
	return tex;
}

// gp_update_rect uploads the rectangle x, y, w, h of a stride-wide image
// into tex.
static void gp_update_rect(GLuint tex, int stride, const unsigned char *pix, int x, int y, int w, int h) {
	glBindTexture(GL_TEXTURE_2D, tex);
	glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
	glPixelStorei(GL_UNPACK_ROW_LENGTH, stride);
	glTexSubImage2D(GL_TEXTURE_2D, 0, x, y, w, h, GL_RGBA, GL_UNSIGNED_BYTE, pix + ((size_t)y * stride + x) * 4);
	glPixelStorei(GL_UNPACK_ROW_LENGTH, 0);
}

// gp_image_texture is an empty w x h texture like gp_upload_image's.
static GLuint gp_image_texture(int w, int h) {
	GLuint tex;
	glGenTextures(1, &tex);
	glBindTexture(GL_TEXTURE_2D, tex);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_LINEAR_MIPMAP_LINEAR);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
	glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA8, w, h, 0, GL_RGBA, GL_UNSIGNED_BYTE, NULL);
	return tex;
}

static void gp_mipmaps(GLuint tex) {
	glBindTexture(GL_TEXTURE_2D, tex);
	glGenerateMipmap(GL_TEXTURE_2D);
}

static void gp_delete_texture(GLuint tex) { glDeleteTextures(1, &tex); }

static GLuint gp_atlas_texture(int w, int h) {
	GLuint t;
	glGenTextures(1, &t);
	glBindTexture(GL_TEXTURE_2D, t);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_NEAREST);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_NEAREST);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
	glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA8, w, h, 0, GL_RGBA, GL_UNSIGNED_BYTE, NULL);
	return t;
}

static void gp_atlas_upload(GLuint t, int atlas_w, const unsigned char *pix, int x, int y, int w, int h) {
	glBindTexture(GL_TEXTURE_2D, t);
	glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
	glPixelStorei(GL_UNPACK_ROW_LENGTH, atlas_w);
	glTexSubImage2D(GL_TEXTURE_2D, 0, x, y, w, h, GL_RGBA, GL_UNSIGNED_BYTE, pix + (y * atlas_w + x) * 4);
	glPixelStorei(GL_UNPACK_ROW_LENGTH, 0);
}

// gp_channel limits writes to one color channel (0-2 for R, G, B, 3 for
// alpha), or restores all of them (-1).
static void gp_channel(int c) {
	glColorMask(c < 0 || c == 0, c < 0 || c == 1, c < 0 || c == 2, c < 0 || c == 3);
}

// gp_custom_begin sets up for app drawing: the viewport and scissor.
static void gp_custom_begin(int vx, int vy, int vw, int vh, int sx, int sy, int sw, int sh) {
	glBindVertexArray(0);
	glViewport(vx, vy, vw, vh);
	glEnable(GL_SCISSOR_TEST);
	glScissor(sx, sy, sw, sh);
}

// gp_custom_end restores the state the renderer relies on after app
// drawing into fbo (w x h).
static void gp_custom_end(GLuint fbo, int w, int h) {
	glBindFramebuffer(GL_FRAMEBUFFER, fbo);
	glViewport(0, 0, w, h);
	glDisable(GL_SCISSOR_TEST);
	glDisable(GL_DEPTH_TEST);
	glDisable(GL_STENCIL_TEST);
	glDisable(GL_CULL_FACE);
	glEnable(GL_BLEND);
	glBlendEquation(GL_FUNC_ADD);
	glBlendFunc(GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
	glColorMask(1, 1, 1, 1);
	glBindVertexArray(0);
	glBindBuffer(GL_ARRAY_BUFFER, 0);
	glActiveTexture(GL_TEXTURE0);
	glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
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
	"hash/maphash"
	"log"
	"math"
	"strings"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/internal/gpu/upload"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

type pipeline struct {
	prog     C.GLuint
	vao, vbo C.GLuint
	viewport C.GLint
	origin   C.GLint
	stride   int // vec4s per instance
	data     []float32
}

// Renderer draws render.Lists into the current framebuffer.
type Renderer struct {
	quad, shadow, glyph pipeline
	image               pipeline
	blur, blurVAO       C.GLuint // blurVAO: empty, for its attribute-less draw
	targets             []*rtarget
	kept                map[uint64]keptTex // Layer.Keep: textures kept between frames
	filtered            map[filterKey]*filteredTex
	frame               int
	atlasTex            C.GLuint
	channelLoc          C.GLint
	atlasW, atlasH      int
	pace                upload.Pace
	atlasSubpixel       bool
	atlasGen            int
	images              map[uint64]*imageTex
	// noBlur: a software rasterizer, too slow to blur backdrops at a
	// frame's pace; the elements' own translucent backgrounds still dim.
	noBlur bool
	// white is a 1 x 1 opaque white texture: what punches draw.
	white *rtarget
}

// softwareGL reports whether a GL_RENDERER string names a rasterizer
// running on the CPU: macOS's in a VM without Metal, Mesa's llvmpipe
// and softpipe, SwiftShader.
func softwareGL(name string) bool {
	n := strings.ToLower(name)
	for _, s := range []string{"software", "llvmpipe", "softpipe", "swiftshader", "swrast"} {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}

// imageTex is an ImageSource's texture.
type imageTex struct {
	tex     C.GLuint
	w, h    int
	version uint64
	last    int // frame it was last drawn
	// live: made without mipmaps, so a partial upload leaves nothing
	// stale.
	live bool
	next *nextTex // a version on its way
}

// nextTex is a picture being uploaded over more than one frame.
type nextTex struct {
	tex     C.GLuint
	small   C.GLuint // its upload.Preview, to draw meanwhile, if it's needed
	w, h    int
	version uint64
	rows    int // how many are uploaded
}

func (n *nextTex) free() {
	C.gp_delete_texture(n.tex)
	C.gp_delete_texture(n.small)
}

// imageKeep is how many frames an image's texture outlives its last use.
const imageKeep = 120

// upload uploads src over as many frames as it takes, and returns what to
// draw for now, or 0 if it's to be uploaded at once: it's small, or it's
// changing faster than it's uploaded, or the frame's to be kept.
func (r *Renderer) upload(t *imageTex, src *render.ImageSource) C.GLuint {
	n := t.next
	if n == nil && (r.pace.Whole || src.W*src.H*4 <= upload.Small) ||
		n != nil && (n.version != src.Version || n.w != src.W || n.h != src.H) {
		return 0
	}
	if n == nil {
		n = &nextTex{tex: C.gp_image_texture(C.int(src.W), C.int(src.H)), w: src.W, h: src.H, version: src.Version}
		t.next = n
	}
	n.rows = r.pace.Rows(n.rows, src.H, src.W*4, func(y, k int) {
		C.gp_update_rect(n.tex, C.int(src.W), (*C.uchar)(unsafe.Pointer(&src.Pix[0])), 0, C.int(y), C.int(src.W), C.int(k))
	})
	if n.rows == src.H {
		C.gp_mipmaps(n.tex)
		C.gp_delete_texture(t.tex)
		C.gp_delete_texture(n.small)
		t.tex, t.next = n.tex, nil
		t.w, t.h, t.version, t.live = src.W, src.H, src.Version, false
		return t.tex
	}
	if t.tex != 0 && t.w == src.W && t.h == src.H {
		return t.tex // as it was
	}
	if n.small == 0 {
		w, h, pix := upload.Preview(src.W, src.H, src.Pix)
		n.small = C.gp_upload_live(0, C.int(w), C.int(h), unsafe.Pointer(&pix[0]))
	}
	return n.small
}

// SetWhole says whether the frames drawn next are to have their pictures
// whole, however long that takes: they'll be read back.
func (r *Renderer) SetWhole(on bool) { r.pace.Whole = on }

// Late reports whether a picture in the last frame is still being
// uploaded: another frame's needed.
func (r *Renderer) Late() bool { return r.pace.Late }

// drawSource draws im from its source's texture, uploading it first if
// it's new or changed.
func (r *Renderer) drawSource(cur target, im render.Image) {
	src := im.Src
	if len(src.Pix) < src.W*src.H*4 {
		return
	}
	if r.images == nil {
		r.images = map[uint64]*imageTex{}
	}
	t, tex := r.images[src.ID], C.GLuint(0)
	if t == nil || t.version != src.Version || t.w != src.W || t.h != src.H {
		if t == nil {
			t = &imageTex{}
			r.images[src.ID] = t
		}
		if !src.Live {
			tex = r.upload(t, src)
		}
		if tex == 0 && t.next != nil {
			t.next.free()
			t.next = nil
		}
		switch {
		case tex != 0:
		case t.tex != 0 && t.live && src.Live && src.Dirty != nil && t.version+1 == src.Version && t.w == src.W && t.h == src.H:
			for _, d := range src.Dirty { // just what changed
				x0, y0 := max(0, int(d.X)), max(0, int(d.Y))
				x1, y1 := min(src.W, int(d.X+d.W)), min(src.H, int(d.Y+d.H))
				if x1 > x0 && y1 > y0 {
					C.gp_update_rect(t.tex, C.int(src.W), (*C.uchar)(unsafe.Pointer(&src.Pix[0])), C.int(x0), C.int(y0), C.int(x1-x0), C.int(y1-y0))
				}
			}
		case src.Live:
			t.tex = C.gp_upload_live(t.tex, C.int(src.W), C.int(src.H), unsafe.Pointer(&src.Pix[0]))
		default:
			t.tex = C.gp_upload_image(t.tex, C.int(src.W), C.int(src.H), unsafe.Pointer(&src.Pix[0]))
		}
		if tex == 0 {
			t.w, t.h, t.version, t.live = src.W, src.H, src.Version, src.Live
		}
	}
	if tex == 0 {
		tex = t.tex
	}
	t.last = r.frame
	sr := im.SrcRect
	if sr.Empty() {
		sr = render.Rect{W: float32(src.W), H: float32(src.H)}
	}
	p := &r.image
	dst, clip := im.Rect, im.Clip
	at := dst // where the source goes
	tiled := !im.Tile.Empty()
	if tiled {
		at = im.Tile
	}
	p.data = append(p.data[:0],
		dst.X, dst.Y, dst.W, dst.H,
		im.Radii[0], im.Radii[1], im.Radii[2], im.Radii[3],
		clip.Rect.X, clip.Rect.Y, clip.Rect.W, clip.Rect.H,
		im.Opacity, clip.Packed(), sr.W, sr.H,
		at.X, at.Y, at.W, at.H)
	C.gp_upload(p.vbo, unsafe.Pointer(&p.data[0]), C.int(len(p.data)*4))
	C.gp_image(p.prog, tex, C.int(src.W), C.int(src.H), C.float(sr.X), C.float(sr.Y), 1, 1, 1)
	if tiled {
		C.gp_image_repeat(p.prog, cbool(im.RepeatX), cbool(im.RepeatY))
	}
	C.gp_draw(p.prog, p.vao, p.vbo, p.viewport, p.origin, C.int(cur.w), C.int(cur.h), C.float(cur.ox), C.float(cur.oy), 0, 1, C.int(p.stride))
}

// dropImages deletes the textures of images not drawn for a while.
func (r *Renderer) dropImages() {
	for id, t := range r.images {
		if r.frame-t.last > imageKeep {
			C.gp_delete_texture(t.tex)
			if t.next != nil {
				t.next.free()
			}
			delete(r.images, id)
		}
	}
}

func newPipeline(vs, fs string, stride int) (pipeline, error) {
	cvs, cfs := C.CString(glsl(vs)), C.CString(glsl(fs))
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
	p.viewport = uniform(p.prog, "uViewport")
	p.origin = uniform(p.prog, "uOrigin")
	C.gp_pipeline(C.int(stride), &p.vao, &p.vbo)
	return p, nil
}

func uniform(prog C.GLuint, name string) C.GLint {
	c := C.CString(name)
	defer C.free(unsafe.Pointer(c))
	return C.glGetUniformLocation(prog, c)
}

func program(vs, fs string) (C.GLuint, error) {
	cvs, cfs := C.CString(glsl(vs)), C.CString(glsl(fs))
	defer C.free(unsafe.Pointer(cvs))
	defer C.free(unsafe.Pointer(cfs))
	const n = 4096
	log := (*C.char)(C.calloc(n, 1))
	defer C.free(unsafe.Pointer(log))
	p := C.gp_program(cvs, cfs, log, n)
	if p == 0 {
		return 0, errors.New("gles: shader: " + C.GoString(log))
	}
	return p, nil
}

// New compiles the pipelines. A GL ES 3 context must be current.
func New() (*Renderer, error) {
	r := &Renderer{}
	var err error
	if r.quad, err = newPipeline(quadVert, quadFrag, 10); err != nil {
		return nil, err
	}
	if r.shadow, err = newPipeline(shadowVert, shadowFrag, 9); err != nil {
		return nil, err
	}
	if r.glyph, err = newPipeline(glyphVert, glyphFrag, 5); err != nil {
		return nil, err
	}
	if r.image, err = newPipeline(imageVert, imageFrag, 5); err != nil {
		return nil, err
	}
	if r.blur, err = program(blurVert, blurFrag); err != nil {
		return nil, err
	}
	C.glGenVertexArrays(1, &r.blurVAO)
	r.channelLoc = uniform(r.glyph.prog, "uChannel")
	if s := C.glGetString(C.GL_RENDERER); s != nil {
		name := C.GoString((*C.char)(unsafe.Pointer(s)))
		if r.noBlur = softwareGL(name); r.noBlur {
			log.Printf("zeropoint: %s renders on the CPU: backdrops are dimmed, not blurred", name)
		}
	}
	return r, nil
}

func clipVec(c render.Clip) []float32 {
	return []float32{c.Rect.X, c.Rect.Y, c.Rect.W, c.Rect.H}
}

// SyncAtlas uploads what's changed in the glyph atlas since the last.
func (r *Renderer) SyncAtlas(a *render.Atlas) {
	if a == nil {
		return
	}
	r.atlasSubpixel = a.Subpixel
	if r.atlasTex == 0 || r.atlasW != a.W || r.atlasH != a.H {
		if r.atlasTex != 0 {
			C.glDeleteTextures(1, &r.atlasTex)
		}
		r.atlasTex = C.gp_atlas_texture(C.int(a.W), C.int(a.H))
		r.atlasW, r.atlasH = a.W, a.H
		a.MarkAll()
	}
	for _, d := range a.Dirty {
		C.gp_atlas_upload(r.atlasTex, C.int(a.W), (*C.uchar)(unsafe.Pointer(&a.Pix[0])),
			C.int(d.X), C.int(d.Y), C.int(d.W), C.int(d.H))
	}
	a.Dirty = a.Dirty[:0]
}

// rtarget is a pooled offscreen texture with its framebuffer.
type rtarget struct {
	fbo, tex C.GLuint
	w, h     int // texture size (a bucket: drawing uses its bottom left)
	busy     bool
	kept     bool // held between frames (Layer.Keep): not free
	last     int  // frame it was last used
	uw, uh   int  // a blur's used size
}

// target is where batches are drawn: the window or a layer.
type target struct {
	fbo    C.GLuint
	w, h   int     // viewport
	ox, oy float32 // top left in window coordinates
	rt     *rtarget
	skip   bool // an empty layer: draw nothing until its end
	xf     bool // a layer composited through a transform
	ly     *render.Layer
}

// get returns a free target at least w x h. Sizes are rounded up to
// buckets, so layers whose bounds change during an animation reuse one.
func (r *Renderer) get(w, h int) *rtarget {
	const bucket = 128
	bw, bh := (w+bucket-1)/bucket*bucket, (h+bucket-1)/bucket*bucket
	for _, t := range r.targets {
		if !t.busy && !t.kept && t.w == bw && t.h == bh {
			t.busy, t.last = true, r.frame
			return t
		}
	}
	t := &rtarget{w: bw, h: bh, busy: true, last: r.frame}
	if C.gp_target(C.int(bw), C.int(bh), &t.fbo, &t.tex) == 0 {
		C.gp_delete_target(t.fbo, t.tex)
		return nil
	}
	r.targets = append(r.targets, t)
	return t
}

// keptTex is a layer's texture kept between frames, and the area it
// covered.
type keptTex struct {
	rt   *rtarget
	rect render.Rect
}

// keep holds on to t under id (freeing what id held before).
func (r *Renderer) keep(id uint64, t *rtarget, rect render.Rect) {
	if r.kept == nil {
		r.kept = map[uint64]keptTex{}
	}
	if old, ok := r.kept[id]; ok && old.rt != t {
		old.rt.kept = false
	}
	t.kept, t.busy = true, false
	r.kept[id] = keptTex{t, rect}
}

// drop frees kept textures, back to the pool.
func (r *Renderer) drop(ids []uint64) {
	for _, id := range ids {
		if k, ok := r.kept[id]; ok {
			k.rt.kept = false
			delete(r.kept, id)
		}
	}
}

// Finish waits for the GPU to finish drawing (for timing frames).
func (r *Renderer) Finish() { C.glFinish() }

// filterKey is what a layer's filter (Layer.Filter) was given.
type filterKey struct {
	filter string
	pix    uint64 // a hash of its pixels
	w, h   int
}

type filteredTex struct {
	rt   *rtarget
	last int // frame it was last drawn
}

var filterSeed = maphash.MakeSeed()

// filter is what f makes of layer cur, in a texture that's kept while the
// next frames ask for the same.
func (r *Renderer) filter(cur target, f render.PixelFilter) *rtarget {
	pix := readPixels(cur.fbo, cur.w, cur.h, cur.h)
	k := filterKey{f.Key(), maphash.Bytes(filterSeed, pix), cur.w, cur.h}
	if t := r.filtered[k]; t != nil {
		t.last = r.frame
		return t.rt
	}
	f.Filter(pix, cur.w, cur.h)
	t := r.get(cur.w, cur.h)
	if t == nil {
		return nil
	}
	flipRows(pix, cur.w, cur.h)
	C.gp_update_rect(t.tex, C.int(cur.w), (*C.uchar)(unsafe.Pointer(&pix[0])), 0, 0, C.int(cur.w), C.int(cur.h))
	t.kept = true
	if r.filtered == nil {
		r.filtered = map[filterKey]*filteredTex{}
	}
	r.filtered[k] = &filteredTex{t, r.frame}
	return t
}

// trim frees targets unused for a while.
func (r *Renderer) trim() {
	for k, t := range r.filtered {
		if r.frame-t.last > 2 {
			t.rt.kept = false
			delete(r.filtered, k)
		}
	}
	keep := r.targets[:0]
	for _, t := range r.targets {
		t.busy = false
		if t.kept {
			t.last = r.frame
			keep = append(keep, t)
			continue
		}
		if r.frame-t.last > 120 {
			C.gp_delete_target(t.fbo, t.tex)
			continue
		}
		keep = append(keep, t)
	}
	clear(r.targets[len(keep):])
	r.targets = keep
}

// drawImage draws texture t, which holds the window region src (scaled
// to used), into dst masked by radii and clip.
func (r *Renderer) drawImage(cur target, t *rtarget, dst, src render.Rect, used [2]float32, radii render.Radii, clip render.Clip, opacity float32) {
	r.drawImageXform(cur, t, dst, src, used, radii, clip, opacity, 1, 1, render.ColorMatrix{}, nil, nil)
}

func cbool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// drawImageXform is drawImage through color matrices (saturation and
// brightness, then colors) and mapped by a transform (nil: none).
func (r *Renderer) drawImageXform(cur target, t *rtarget, dst, src render.Rect, used [2]float32, radii render.Radii, clip render.Clip, opacity, sat, bright float32, colors render.ColorMatrix, xf *[9]float32, bk *behind) {
	p := &r.image
	p.data = append(p.data[:0],
		dst.X, dst.Y, dst.W, dst.H,
		radii[0], radii[1], radii[2], radii[3],
		clip.Rect.X, clip.Rect.Y, clip.Rect.W, clip.Rect.H,
		opacity, clip.Packed(), used[0], used[1],
		src.X, src.Y, src.W, src.H)
	C.gp_upload(p.vbo, unsafe.Pointer(&p.data[0]), C.int(len(p.data)*4))
	C.gp_image(p.prog, t.tex, C.int(t.w), C.int(t.h), 0, 0, 0, C.float(sat), C.float(bright))
	if colors != (render.ColorMatrix{}) {
		C.gp_image_matrix(p.prog, (*C.float)(unsafe.Pointer(&colors[0])))
	}
	if xf != nil {
		C.gp_image_xform(p.prog, C.float(xf[0]), C.float(xf[1]), C.float(xf[2]), C.float(xf[3]), C.float(xf[4]), C.float(xf[5]),
			C.float(xf[6]), C.float(xf[7]), C.float(xf[8]))
	}
	if bk != nil {
		C.gp_image_blend(p.prog, C.int(bk.mode), bk.rt.tex, C.int(bk.x), C.int(bk.y))
	}
	C.gp_draw(p.prog, p.vao, p.vbo, p.viewport, p.origin, C.int(cur.w), C.int(cur.h), C.float(cur.ox), C.float(cur.oy), 0, 1, C.int(p.stride))
}

// behind is a copy of what's in a target where a layer goes, from (x, y)
// (rows counting up), for mixing the layer's colours with it by mode.
type behind struct {
	rt   *rtarget
	x, y int
	mode render.Blend
}

// behind copies what of cur layer ly goes over; nil if it's normal, or
// none of it shows.
func (r *Renderer) behind(cur target, ly *render.Layer) *behind {
	if ly.Blend == render.BlendNormal {
		return nil
	}
	x, y, w, h := ly.Over(cur.ox, cur.oy, cur.w, cur.h)
	if w <= 0 || h <= 0 {
		return nil
	}
	t := r.get(w, h)
	if t == nil {
		return nil
	}
	y = cur.h - y - h
	C.gp_blit(cur.fbo, C.int(x), C.int(y), C.int(x+w), C.int(y+h), t.fbo, C.int(w), C.int(h))
	return &behind{t, x, y, ly.Blend}
}

// copy fills t, layer ly's, with what's under it in from.
func (r *Renderer) copy(from, t target, ly *render.Layer) {
	if sx, sy, dx, dy, w, h := ly.From(from.ox, from.oy, from.w, from.h); w > 0 && h > 0 {
		C.gp_copy(from.fbo, C.int(sx), C.int(from.h-sy-h), t.fbo, C.int(dx), C.int(t.h-dy-h), C.int(w), C.int(h))
	}
}

// under fills layer t with what's drawn under it in the targets of stack,
// the last of which it's Behind, and those that one's seen through to.
func (r *Renderer) under(t target, ly *render.Layer, stack []target) {
	i := len(stack) - 1
	for i > 0 && stack[i].ly != nil && stack[i].ly.Through && !stack[i-1].skip {
		i--
	}
	if i == len(stack)-1 {
		r.copy(stack[i], t, ly)
		return
	}
	var between []*render.Layer
	for _, s := range stack[i+1:] {
		between = append(between, s.ly)
	}
	for ; i < len(stack); i++ {
		s := stack[i]
		from, m, ok := render.Sees(between, ly.Rect)
		if len(between) > 0 {
			between = between[1:]
		}
		if from = from.Intersect(render.Rect{X: s.ox, Y: s.oy, W: float32(s.w), H: float32(s.h)}); !ok || from.Empty() {
			continue
		}
		part := render.Layer{Rect: from}
		c := r.get(int(from.W), int(from.H))
		if c == nil {
			return
		}
		at := target{fbo: c.fbo, rt: c, w: int(from.W), h: int(from.H), ox: from.X, oy: from.Y}
		C.gp_bind(c.fbo, C.int(at.w), C.int(at.h), 1)
		r.copy(s, at, &part)
		C.gp_bind(t.fbo, C.int(t.w), C.int(t.h), 0)
		r.drawImageXform(t, c, from, from, [2]float32{from.W, from.H}, render.Radii{}, render.NoClip, 1, 1, 1, render.ColorMatrix{}, &m, nil)
		c.busy = false
	}
}

// backdrop blurs what cur holds under b and draws it back, masked.
func (r *Renderer) backdrop(cur target, b render.Backdrop) {
	if b.Sigma <= 0 && b.Colors == (render.ColorMatrix{}) || b.Opacity <= 0 {
		return
	}
	// The region to read: the backdrop and the blur's reach around it,
	// within the target.
	e := float32(math.Ceil(float64(3 * b.Sigma)))
	if b.Within {
		e = 0
	}
	x0 := max(float32(math.Floor(float64(b.Rect.X-e))), cur.ox)
	y0 := max(float32(math.Floor(float64(b.Rect.Y-e))), cur.oy)
	x1 := min(float32(math.Ceil(float64(b.Rect.X+b.Rect.W+e))), cur.ox+float32(cur.w))
	y1 := min(float32(math.Ceil(float64(b.Rect.Y+b.Rect.H+e))), cur.oy+float32(cur.h))
	if x1 <= x0 || y1 <= y0 {
		return
	}
	region := render.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	// Wide blurs work on a downsampled copy: the result is smooth anyway,
	// and it keeps the kernel short.
	ds := float32(1)
	for b.Sigma/ds > 6 && ds < 8 {
		ds *= 2
	}
	dw, dh := int(math.Ceil(float64(region.W/ds))), int(math.Ceil(float64(region.H/ds)))
	a, c := r.get(dw, dh), r.get(dw, dh)
	if a == nil || c == nil {
		return
	}
	defer func() { a.busy, c.busy = false, false }()
	sx0 := int(region.X - cur.ox)
	sy0 := cur.h - int(region.Y-cur.oy+region.H) // GL rows count up
	C.gp_blit(cur.fbo, C.int(sx0), C.int(sy0), C.int(sx0+int(region.W)), C.int(sy0+int(region.H)), a.fbo, C.int(dw), C.int(dh))
	sigma, mirror := C.float(b.Sigma/ds), C.int(0)
	if b.Within {
		mirror = 1
	}
	if sigma > 0 {
		C.gp_blur(r.blur, r.blurVAO, a.tex, c.fbo, C.int(dw), C.int(dh), 1, 0, sigma, mirror)
		C.gp_blur(r.blur, r.blurVAO, c.tex, a.fbo, C.int(dw), C.int(dh), 0, 1, sigma, mirror)
	}
	C.gp_bind(cur.fbo, C.int(cur.w), C.int(cur.h), 0)
	r.drawImageXform(cur, a, b.Rect, region, [2]float32{float32(dw), float32(dh)}, b.Radii, b.Clip, b.Opacity, 1, 1, b.Colors, nil, nil)
}

// punch clears b's rounded rectangle in the target being drawn into and
// those under it on the stack (the layers it's composited into, then the
// window), so what's behind the window shows through all of them. A
// layer composited through a transform maps the rectangle elsewhere in
// its parent: the punch stops there.
func (r *Renderer) punch(stack []target, b render.Backdrop) {
	if r.white == nil {
		t := &rtarget{w: 1, h: 1}
		if C.gp_target(1, 1, &t.fbo, &t.tex) == 0 {
			C.gp_delete_target(t.fbo, t.tex)
			return
		}
		C.gp_white(t.fbo)
		r.white = t
	}
	C.gp_blend_punch()
	for i := len(stack) - 1; i >= 0; i-- {
		t := stack[i]
		if t.skip {
			break
		}
		C.gp_bind(t.fbo, C.int(t.w), C.int(t.h), 0)
		r.drawImage(t, r.white, b.Rect, b.Rect, [2]float32{1, 1}, b.Radii, b.Clip, 1)
		if t.xf {
			break
		}
	}
	C.gp_blend_mask(0)
	cur := stack[len(stack)-1]
	C.gp_bind(cur.fbo, C.int(cur.w), C.int(cur.h), 0)
}

// blurLayer blurs the layer being drawn into (cur) into another target,
// downsampled for wide blurs, whose used size it sets; nil if it can't.
func (r *Renderer) blurLayer(cur target, sigma float32, mirror C.int) *rtarget {
	ds := 1
	for sigma/float32(ds) > 6 && ds < 8 {
		ds *= 2
	}
	dw, dh := (cur.w+ds-1)/ds, (cur.h+ds-1)/ds
	a, c := r.get(dw, dh), r.get(dw, dh)
	if a == nil || c == nil {
		if a != nil {
			a.busy = false
		}
		if c != nil {
			c.busy = false
		}
		return nil
	}
	C.gp_blit(cur.fbo, 0, 0, C.int(cur.w), C.int(cur.h), a.fbo, C.int(dw), C.int(dh))
	s := C.float(sigma / float32(ds))
	C.gp_blur(r.blur, r.blurVAO, a.tex, c.fbo, C.int(dw), C.int(dh), 1, 0, s, mirror)
	C.gp_blur(r.blur, r.blurVAO, c.tex, a.fbo, C.int(dw), C.int(dh), 0, 1, s, mirror)
	c.busy = false
	a.uw, a.uh = dw, dh
	return a
}

// custom runs app drawing in c.Rect of the current target.
func (r *Renderer) custom(cur target, c render.Custom) {
	// To the target's pixels, then to GL's bottom-left origin.
	box := func(rc render.Rect) [4]int {
		x0 := int(math.Floor(float64(rc.X - cur.ox)))
		y0 := int(math.Floor(float64(rc.Y - cur.oy)))
		x1 := int(math.Ceil(float64(rc.X + rc.W - cur.ox)))
		y1 := int(math.Ceil(float64(rc.Y + rc.H - cur.oy)))
		return [4]int{x0, cur.h - y1, x1 - x0, y1 - y0}
	}
	vp := box(c.Rect)
	sc := box(c.Rect.Intersect(c.Clip.Rect).Intersect(render.Rect{X: cur.ox, Y: cur.oy, W: float32(cur.w), H: float32(cur.h)}))
	if vp[2] <= 0 || vp[3] <= 0 || sc[2] <= 0 || sc[3] <= 0 || c.Draw == nil {
		return
	}
	C.gp_custom_begin(C.int(vp[0]), C.int(vp[1]), C.int(vp[2]), C.int(vp[3]), C.int(sc[0]), C.int(sc[1]), C.int(sc[2]), C.int(sc[3]))
	c.Draw(render.CustomTarget{Framebuffer: uint32(cur.fbo), Viewport: vp, Scissor: sc})
	C.gp_custom_end(cur.fbo, C.int(cur.w), C.int(cur.h))
}

// Draw clears the w x h framebuffer to transparent and draws l.
func (r *Renderer) Draw(l *render.List, w, h int) {
	l.Merge()

	q := r.quad.data[:0]
	for _, p := range l.Quads {
		f, b := p.Fill.Premul(p.Opacity), p.Border.Premul(p.Opacity)
		q = append(q, p.Rect.X, p.Rect.Y, p.Rect.W, p.Rect.H)
		q = append(q, p.Radii[0], p.Radii[1], p.Radii[2], p.Radii[3])
		q = append(q, f[:]...)
		q = append(q, b[:]...)
		seg := float32(0)
		if p.Segment {
			seg = 1
		}
		q = append(q, p.BorderWidth, p.Clip.Packed(), seg, float32(p.Fade))
		q = append(q, clipVec(p.Clip)...)
		b2, b3 := p.Border2.Premul(p.Opacity), p.Border3.Premul(p.Opacity)
		q = append(q, b2[:]...)
		q = append(q, b3[:]...)
		conic := float32(0)
		if p.BorderConic {
			conic = 1
		}
		fillGrad := float32(0)
		if p.FillGrad {
			fillGrad = 1
		}
		f2 := p.Fill2.Premul(p.Opacity)
		q = append(q, float32(p.BorderStops), p.BorderAngle, conic, fillGrad)
		q = append(q, f2[:]...)
	}
	r.quad.data = q

	s := r.shadow.data[:0]
	for _, p := range l.Shadows {
		c := p.Color.Premul(p.Opacity)
		s = append(s, p.Rect.X, p.Rect.Y, p.Rect.W, p.Rect.H)
		s = append(s, c[:]...)
		box := float32(0) // 1: inside the box (inset), -1: outside it
		switch {
		case p.Inset:
			box = 1
		case !p.Box.Empty():
			box = -1
		}
		s = append(s, box, p.Sigma, p.Clip.Packed(), 0)
		s = append(s, clipVec(p.Clip)...)
		s = append(s, p.Box.X, p.Box.Y, p.Box.W, p.Box.H)
		for _, c := range [2]*render.Corners{&p.Corners, &p.BoxCorners} {
			s = append(s, c[0][0], c[0][1], c[1][0], c[1][1], c[2][0], c[2][1], c[3][0], c[3][1])
		}
	}
	r.shadow.data = s

	g := r.glyph.data[:0]
	for _, p := range l.Glyphs {
		c := p.Color.Premul(p.Opacity)
		g = append(g, p.Rect.X, p.Rect.Y, p.Rect.W, p.Rect.H)
		g = append(g, p.UV[:]...)
		g = append(g, c[:]...)
		g = append(g, clipVec(p.Clip)...)
		colored := float32(0)
		if p.Colored {
			colored = 1
		}
		gray := float32(0)
		if p.Gray {
			gray = 1
		}
		g = append(g, p.Clip.Packed(), colored, gray, 0)
	}
	r.glyph.data = g

	r.frame++
	r.pace.Begin()
	defer r.trim()
	defer r.dropImages()
	defer r.drop(l.Drop)
	C.gp_begin(C.int(w), C.int(h))
	for _, p := range []*pipeline{&r.quad, &r.shadow, &r.glyph} {
		if len(p.data) > 0 {
			C.gp_upload(p.vbo, unsafe.Pointer(&p.data[0]), C.int(len(p.data)*4))
		}
	}
	if r.atlasTex != 0 {
		C.gp_bind_atlas(r.glyph.prog, r.atlasTex)
	}
	subpixel := r.atlasSubpixel
	stack := []target{{w: w, h: h}}
	for _, b := range l.Batches {
		cur := stack[len(stack)-1]
		switch b.Kind {
		case render.KindLayerBegin:
			ly := l.Layers[b.Start]
			lw, lh := int(ly.Rect.W), int(ly.Rect.H)
			var t *rtarget
			if !cur.skip && lw > 0 && lh > 0 && ly.Opacity > 0 {
				t = r.get(lw, lh)
			}
			if t == nil {
				stack = append(stack, target{skip: true})
				continue
			}
			C.gp_bind(t.fbo, C.int(lw), C.int(lh), 1)
			nt := target{fbo: t.fbo, w: lw, h: lh, ox: ly.Rect.X, oy: ly.Rect.Y, rt: t,
				xf: ly.Transform != [6]float32{}, ly: &l.Layers[b.Start]}
			if n := len(stack) - ly.Behind; ly.Behind > 0 && n >= 0 && !stack[n].skip {
				r.under(nt, &ly, stack[:n+1])
			}
			if r.atlasTex != 0 {
				// A new target's texture was bound making it, on the
				// atlas's unit: glyphs would sample it.
				C.gp_bind_atlas(r.glyph.prog, r.atlasTex)
			}
			stack = append(stack, nt)
			continue
		case render.KindLayerEnd:
			stack = stack[:len(stack)-1]
			if cur.skip {
				continue
			}
			parent := stack[len(stack)-1]
			ly := l.Layers[b.Start]
			if ly.Filter != nil {
				if t := r.filter(cur, ly.Filter); t != nil {
					cur.rt.busy = false
					cur.rt, cur.fbo = t, t.fbo
				}
			}
			if len(ly.Mask) > 0 {
				C.gp_bind(cur.fbo, C.int(cur.w), C.int(cur.h), 0)
				C.gp_blend_mask(1)
				for _, m := range ly.Mask {
					r.drawSource(cur, m)
				}
				C.gp_blend_mask(0)
			}
			src, used := cur.rt, [2]float32{ly.Rect.W, ly.Rect.H}
			var tmp *rtarget
			if ly.Blur > 0 && !r.noBlur {
				if tmp = r.blurLayer(cur, ly.Blur, cbool(ly.Mirror)); tmp != nil {
					src = tmp
					used = [2]float32{float32(tmp.uw), float32(tmp.uh)}
				}
			}
			shadow, shadowUsed := cur.rt, used
			if shadowed := ly.Shadow.Color.A > 0; !shadowed {
				shadow = nil
			} else if ly.Shadow.Sigma > 0 && !r.noBlur {
				if tmp = r.blurLayer(cur, ly.Shadow.Sigma, 0); tmp != nil {
					shadow, shadowUsed = tmp, [2]float32{float32(tmp.uw), float32(tmp.uh)}
				}
			}
			bk := r.behind(parent, &ly)
			C.gp_bind(parent.fbo, C.int(parent.w), C.int(parent.h), 0)
			clip, xf := render.NoClip, (*[9]float32)(nil)
			if ly.Transform != [6]float32{} {
				x8 := ly.Xform()
				xf = &x8
				if !ly.Clip.Rect.Empty() {
					clip = ly.Clip
				}
			}
			switch {
			case ly.Plus:
				C.gp_blend_plus()
			case ly.In:
				C.gp_blend_mask(1)
			}
			if shadow != nil {
				at := ly.Rect
				at.X, at.Y = at.X+ly.Shadow.X, at.Y+ly.Shadow.Y
				r.drawImageXform(parent, shadow, at, at, shadowUsed, render.Radii{}, clip, ly.Opacity, 1, 1, ly.Shadow.Colors(), xf, nil)
			}
			r.drawImageXform(parent, src, ly.Rect, ly.Rect, used, render.Radii{}, clip,
				ly.Opacity, ly.Saturation, ly.Brightness, ly.Colors, xf, bk)
			if bk != nil {
				bk.rt.busy = false
			}
			if ly.Plus || ly.In {
				C.gp_blend_mask(0)
			}
			if tmp != nil {
				tmp.busy = false
			}
			if ly.Keep != 0 {
				r.keep(ly.Keep, cur.rt, ly.Rect)
			} else {
				cur.rt.busy = false
			}
			if r.atlasTex != 0 {
				C.gp_bind_atlas(r.glyph.prog, r.atlasTex)
			}
			continue
		case render.KindKept:
			if k, ok := r.kept[l.Kepts[b.Start].ID]; ok && !cur.skip {
				d := l.Kepts[b.Start]
				r.drawImage(cur, k.rt, d.Rect, render.Rect{X: d.Rect.X, Y: d.Rect.Y, W: d.Rect.W, H: d.Rect.H},
					[2]float32{k.rect.W, k.rect.H}, render.Radii{}, d.Clip, d.Opacity)
				if r.atlasTex != 0 {
					C.gp_bind_atlas(r.glyph.prog, r.atlasTex)
				}
			}
			continue
		case render.KindBackdrop:
			switch bd := l.Backdrops[b.Start]; {
			case cur.skip:
			case bd.Punch:
				r.punch(stack, bd)
				if r.atlasTex != 0 {
					C.gp_bind_atlas(r.glyph.prog, r.atlasTex)
				}
			case !r.noBlur:
				r.backdrop(cur, bd)
			}
			continue
		case render.KindImage:
			if !cur.skip {
				r.drawSource(cur, l.Images[b.Start])
				if r.atlasTex != 0 {
					C.gp_bind_atlas(r.glyph.prog, r.atlasTex)
				}
			}
			continue
		case render.KindCustom:
			if !cur.skip {
				r.custom(cur, l.Customs[b.Start])
				if r.atlasTex != 0 {
					C.gp_bind_atlas(r.glyph.prog, r.atlasTex)
				}
			}
			continue
		}
		if cur.skip {
			continue
		}
		var p *pipeline
		switch b.Kind {
		case render.KindQuad:
			p = &r.quad
		case render.KindShadow:
			p = &r.shadow
		case render.KindGlyph:
			p = &r.glyph
		}
		draw := func() {
			C.gp_draw(p.prog, p.vao, p.vbo, p.viewport, p.origin, C.int(cur.w), C.int(cur.h), C.float(cur.ox), C.float(cur.oy),
				C.int(b.Start), C.int(b.End-b.Start), C.int(p.stride))
		}
		if b.Kind != render.KindGlyph {
			draw()
			continue
		}
		if !subpixel {
			C.glUseProgram(p.prog)
			C.glUniform1i(r.channelLoc, -1)
			draw()
			continue
		}
		// Subpixel glyphs need a coverage value per color channel, but
		// blending has one source alpha. Without dual-source blending
		// (not in GLES 3), draw once per channel with writes masked to it
		// and that channel's coverage as alpha; then once more for the
		// framebuffer's alpha.
		for ch := C.int(0); ch < 4; ch++ {
			C.glUseProgram(p.prog)
			C.glUniform1i(r.channelLoc, ch)
			C.gp_channel(ch)
			draw()
		}
		C.gp_channel(-1)
	}
}

// ReadPixels reads back a rectangle of the window's framebuffer (top-left
// origin, in a buffer bufH pixels high) after Draw, as premultiplied RGBA
// rows top to bottom.
func (r *Renderer) ReadPixels(x, y, w, h, bufH int) []byte {
	if w <= 0 || h <= 0 {
		return nil
	}
	return readRect(0, x, bufH-y-h, w, h)
}

// readPixels is ReadPixels of framebuffer fbo's bottom left.
func readPixels(fbo C.GLuint, w, h, bufH int) []byte { return readRect(fbo, 0, bufH-h, w, h) }

func readRect(fbo C.GLuint, x, y, w, h int) []byte {
	C.glBindFramebuffer(C.GL_FRAMEBUFFER, fbo)
	C.glPixelStorei(C.GL_PACK_ALIGNMENT, 1)
	buf := make([]byte, w*h*4)
	C.glReadPixels(C.GLint(x), C.GLint(y), C.GLsizei(w), C.GLsizei(h), C.GL_RGBA, C.GL_UNSIGNED_BYTE, unsafe.Pointer(&buf[0]))
	flipRows(buf, w, h) // (GL's go bottom to top)
	return buf
}

func flipRows(buf []byte, w, h int) {
	row := w * 4
	tmp := make([]byte, row)
	for i, j := 0, h-1; i < j; i, j = i+1, j-1 {
		a, b := buf[i*row:(i+1)*row], buf[j*row:(j+1)*row]
		copy(tmp, a)
		copy(a, b)
		copy(b, tmp)
	}
}
