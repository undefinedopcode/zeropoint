//go:build linux

// ANGLE's EGL, loaded with dlopen(RTLD_LOCAL) beside the system's.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <stdlib.h>
#include <EGL/egl.h>
#include <EGL/eglext.h>

// ANGLE's EGL tokens (eglext_angle.h).
#define ZP_EGL_PLATFORM_ANGLE_ANGLE 0x3202
#define ZP_EGL_PLATFORM_ANGLE_TYPE_ANGLE 0x3203
#define ZP_EGL_PLATFORM_ANGLE_TYPE_OPENGLES_ANGLE 0x320E
#define ZP_EGL_PLATFORM_ANGLE_TYPE_VULKAN_ANGLE 0x3450
#define ZP_EGL_PLATFORM_SURFACELESS_MESA 0x31DD
#define ZP_EGL_CONTEXT_WEBGL_COMPATIBILITY_ANGLE 0x33AC
#define ZP_EGL_ROBUST_RESOURCE_INITIALIZATION_ANGLE 0x3453

static void *zp_egl_lib, *zp_gles_lib;
static EGLDisplay (*zp_eglGetPlatformDisplay)(EGLenum, void *, const EGLAttrib *);
static EGLBoolean (*zp_eglInitialize)(EGLDisplay, EGLint *, EGLint *);
static EGLBoolean (*zp_eglTerminate)(EGLDisplay);
static const char *(*zp_eglQueryString)(EGLDisplay, EGLint);
static EGLBoolean (*zp_eglChooseConfig)(EGLDisplay, const EGLint *, EGLConfig *, EGLint, EGLint *);
static EGLContext (*zp_eglCreateContext)(EGLDisplay, EGLConfig, EGLContext, const EGLint *);
static EGLBoolean (*zp_eglDestroyContext)(EGLDisplay, EGLContext);
static EGLSurface (*zp_eglCreatePbufferSurface)(EGLDisplay, EGLConfig, const EGLint *);
static EGLBoolean (*zp_eglDestroySurface)(EGLDisplay, EGLSurface);
static EGLBoolean (*zp_eglMakeCurrent)(EGLDisplay, EGLSurface, EGLSurface, EGLContext);
static EGLint (*zp_eglGetError)(void);
static void *(*zp_eglGetProcAddress)(const char *);

// zp_open loads the two libraries (libGLESv2 first, which libEGL then
// finds by name) and EGL's entry points; it gives an error, or NULL.
const char *zp_open(const char *egl, const char *gles) {
	zp_gles_lib = dlopen(gles, RTLD_NOW | RTLD_LOCAL);
	if (!zp_gles_lib) return dlerror();
	zp_egl_lib = dlopen(egl, RTLD_NOW | RTLD_LOCAL);
	if (!zp_egl_lib) return dlerror();
#define L(n) if (!(zp_##n = dlsym(zp_egl_lib, #n))) return "no " #n;
	L(eglGetPlatformDisplay) L(eglInitialize) L(eglTerminate) L(eglQueryString) L(eglChooseConfig)
	L(eglCreateContext) L(eglDestroyContext) L(eglCreatePbufferSurface) L(eglDestroySurface)
	L(eglMakeCurrent) L(eglGetError) L(eglGetProcAddress)
#undef L
	return 0;
}

// zp_gpa finds a GLES entry point: by eglGetProcAddress, else in
// libGLESv2.
void *zp_gpa(const char *name) {
	void *p = zp_eglGetProcAddress(name);
	return p ? p : dlsym(zp_gles_lib, name);
}

EGLDisplay zp_display(int vulkan) {
	EGLAttrib a[] = {ZP_EGL_PLATFORM_ANGLE_TYPE_ANGLE,
		vulkan ? ZP_EGL_PLATFORM_ANGLE_TYPE_VULKAN_ANGLE : ZP_EGL_PLATFORM_ANGLE_TYPE_OPENGLES_ANGLE, EGL_NONE};
	// Over GLES, on Mesa's surfaceless platform; over Vulkan, ANGLE's own.
	EGLenum platform = vulkan ? ZP_EGL_PLATFORM_ANGLE_ANGLE : ZP_EGL_PLATFORM_SURFACELESS_MESA;
	EGLDisplay d = zp_eglGetPlatformDisplay(platform, (void *)EGL_DEFAULT_DISPLAY, a);
	if (d == EGL_NO_DISPLAY || !zp_eglInitialize(d, NULL, NULL)) return EGL_NO_DISPLAY;
	return d;
}

EGLConfig zp_config(EGLDisplay d, int alpha, int depth, int stencil, int samples) {
	EGLint a[] = {EGL_RED_SIZE, 8, EGL_GREEN_SIZE, 8, EGL_BLUE_SIZE, 8, EGL_ALPHA_SIZE, alpha ? 8 : 0,
		EGL_DEPTH_SIZE, depth ? 24 : 0, EGL_STENCIL_SIZE, stencil ? 8 : 0,
		EGL_SAMPLE_BUFFERS, samples ? 1 : 0, EGL_SAMPLES, samples,
		EGL_SURFACE_TYPE, EGL_PBUFFER_BIT, EGL_RENDERABLE_TYPE, EGL_OPENGL_ES3_BIT, EGL_NONE};
	EGLConfig c = 0;
	EGLint n = 0;
	if (!zp_eglChooseConfig(d, a, &c, 1, &n) || n == 0) return 0;
	return c;
}

// zp_context is a WebGL compatibility context: GLES 2 for WebGL 1, 3 for
// WebGL 2, its new resources zeroed.
EGLContext zp_context(EGLDisplay d, EGLConfig c, int major) {
	EGLint a[] = {EGL_CONTEXT_MAJOR_VERSION, major, EGL_CONTEXT_MINOR_VERSION, 0,
		ZP_EGL_CONTEXT_WEBGL_COMPATIBILITY_ANGLE, EGL_TRUE,
		ZP_EGL_ROBUST_RESOURCE_INITIALIZATION_ANGLE, EGL_TRUE,
		EGL_NONE};
	return zp_eglCreateContext(d, c, EGL_NO_CONTEXT, a);
}

EGLSurface zp_pbuffer(EGLDisplay d, EGLConfig c, int w, int h) {
	EGLint a[] = {EGL_WIDTH, w, EGL_HEIGHT, h, EGL_NONE};
	return zp_eglCreatePbufferSurface(d, c, a);
}

EGLBoolean zp_make_current(EGLDisplay d, EGLSurface s, EGLContext c) { return zp_eglMakeCurrent(d, s, s, c); }
EGLBoolean zp_destroy_surface(EGLDisplay d, EGLSurface s) { return zp_eglDestroySurface(d, s); }
EGLBoolean zp_destroy_context(EGLDisplay d, EGLContext c) { return zp_eglDestroyContext(d, c); }
EGLint zp_error(void) { return zp_eglGetError(); }
