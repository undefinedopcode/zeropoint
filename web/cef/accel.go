//go:build cef

package cef

/*
#cgo pkg-config: egl glesv2
#include <stdint.h>
#include <stdlib.h>
#include <unistd.h>
#include <EGL/egl.h>
#include <EGL/eglext.h>
#include <GLES3/gl3.h>
#include <GLES2/gl2ext.h>
#include <drm/drm_fourcc.h>

// A shared-texture frame: a dmabuf imported as an EGLImage, bound to a GL
// texture and drawn over the viewport. Runs inside a Painter.Custom, with
// the window's EGL context current.
typedef struct {
	GLuint tex, prog, vao;
	EGLImageKHR img;
	int ok;
} zacc;

static PFNEGLCREATEIMAGEKHRPROC create_image;
static PFNEGLDESTROYIMAGEKHRPROC destroy_image;
static PFNGLEGLIMAGETARGETTEXTURE2DOESPROC target_tex;

static const char *vs =
	"#version 300 es\n"
	"out vec2 uv;\n"
	"void main() {\n"
	"  vec2 p = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));\n"
	"  uv = vec2(p.x, 1.0 - p.y);\n"
	"  gl_Position = vec4(p * 2.0 - 1.0, 0.0, 1.0);\n"
	"}\n";
static const char *fs =
	"#version 300 es\n"
	"precision mediump float;\n"
	"uniform sampler2D t;\n"
	"in vec2 uv;\n"
	"out vec4 o;\n"
	"void main() { o = texture(t, uv); }\n";

static GLuint shader(GLenum kind, const char *src) {
	GLuint s = glCreateShader(kind);
	glShaderSource(s, 1, &src, NULL);
	glCompileShader(s);
	return s;
}

// zacc_import imports a dmabuf (fd, owned: closed here) as the frame.
static int zacc_import(zacc *a, int fd, int w, int h, uint32_t stride, uint64_t offset, uint64_t modifier, int bgra) {
	EGLDisplay d = eglGetCurrentDisplay();
	if (!create_image) {
		create_image = (PFNEGLCREATEIMAGEKHRPROC)eglGetProcAddress("eglCreateImageKHR");
		destroy_image = (PFNEGLDESTROYIMAGEKHRPROC)eglGetProcAddress("eglDestroyImageKHR");
		target_tex = (PFNGLEGLIMAGETARGETTEXTURE2DOESPROC)eglGetProcAddress("glEGLImageTargetTexture2DOES");
	}
	if (!create_image || !target_tex || d == EGL_NO_DISPLAY) { close(fd); return -1; }
	if (!a->prog) {
		a->prog = glCreateProgram();
		glAttachShader(a->prog, shader(GL_VERTEX_SHADER, vs));
		glAttachShader(a->prog, shader(GL_FRAGMENT_SHADER, fs));
		glLinkProgram(a->prog);
		glGenVertexArrays(1, &a->vao);
		glGenTextures(1, &a->tex);
	}
	if (a->img) { destroy_image(d, a->img); a->img = NULL; }
	EGLint attrs[] = {
		EGL_WIDTH, w, EGL_HEIGHT, h,
		EGL_LINUX_DRM_FOURCC_EXT, bgra ? DRM_FORMAT_ARGB8888 : DRM_FORMAT_ABGR8888,
		EGL_DMA_BUF_PLANE0_FD_EXT, fd,
		EGL_DMA_BUF_PLANE0_OFFSET_EXT, (EGLint)offset,
		EGL_DMA_BUF_PLANE0_PITCH_EXT, (EGLint)stride,
		EGL_DMA_BUF_PLANE0_MODIFIER_LO_EXT, (EGLint)(modifier & 0xffffffff),
		EGL_DMA_BUF_PLANE0_MODIFIER_HI_EXT, (EGLint)(modifier >> 32),
		EGL_NONE,
	};
	if (modifier == DRM_FORMAT_MOD_INVALID) attrs[12] = EGL_NONE; // no modifier
	a->img = create_image(d, EGL_NO_CONTEXT, EGL_LINUX_DMA_BUF_EXT, NULL, attrs);
	close(fd); // the image holds the buffer
	if (!a->img) return (int)eglGetError();
	glBindTexture(GL_TEXTURE_2D, a->tex);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_LINEAR);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
	target_tex(GL_TEXTURE_2D, a->img);
	a->ok = 1;
	return 0;
}

static void zacc_draw(zacc *a) {
	if (!a->ok) return;
	glDisable(GL_BLEND);
	glUseProgram(a->prog);
	glActiveTexture(GL_TEXTURE0);
	glBindTexture(GL_TEXTURE_2D, a->tex);
	glUniform1i(glGetUniformLocation(a->prog, "t"), 0);
	glBindVertexArray(a->vao);
	glDrawArrays(GL_TRIANGLES, 0, 3);
	glBindVertexArray(0);
}
*/
import "C"

import (
	"log"
	"os"
	"syscall"

	zp "github.com/undefinedopcode/zeropoint"
)

// accelFrame is the latest shared-texture frame, waiting to be imported
// on the GL thread.
type accelFrame struct {
	have     bool // frames come as textures
	fd       int  // a dup of the frame's dmabuf, -1 when imported
	w, h     int
	stride   uint32
	offset   uint64
	modifier uint64
	bgra     bool
	gl       *C.zacc
	failed   bool
}

// paint draws the latest frame, if frames come as textures; it reports
// whether they do.
func (a *accelFrame) paint(p *zp.Painter, w, h float32) bool {
	if !a.have {
		return false
	}
	if a.gl == nil {
		a.gl = (*C.zacc)(C.calloc(1, C.size_t(C.sizeof_zacc)))
	}
	p.Custom(0, 0, w, h, func(t zp.GLTarget) {
		if a.fd >= 0 {
			bgra := C.int(0)
			if a.bgra {
				bgra = 1
			}
			if e := C.zacc_import(a.gl, C.int(a.fd), C.int(a.w), C.int(a.h), C.uint32_t(a.stride), C.uint64_t(a.offset), C.uint64_t(a.modifier), bgra); e != 0 && !a.failed {
				a.failed = true
				log.Printf("cef: importing a dmabuf failed (EGL error %#x)", int(e))
			}
			a.fd = -1
		}
		C.zacc_draw(a.gl)
	})
	return true
}

//export zcefAccelPaint
func zcefAccelPaint(id C.uintptr_t, planes C.int, fd C.int, stride C.uint32_t, offset, modifier C.uint64_t, format C.int, w, h C.int) {
	b := lookup(id)
	if b == nil {
		return
	}
	if b.frames.Add(1) == 1 && os.Getenv("ZP_CEF_DEBUG") != "" {
		log.Printf("cef: first frame %dx%d as a dmabuf: %d planes, format %d, modifier %#x", int(w), int(h), int(planes), int(format), uint64(modifier))
	}
	nfd, err := syscall.Dup(int(fd))
	if err != nil {
		return
	}
	a := &b.accel
	if a.have && a.fd >= 0 {
		syscall.Close(a.fd) // a frame never drawn
	}
	a.have = true
	a.fd, a.w, a.h = nfd, int(w), int(h)
	a.stride, a.offset, a.modifier = uint32(stride), uint64(offset), uint64(modifier)
	a.bgra = format == 1
	b.notify()
}
