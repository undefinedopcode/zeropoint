// ANGLE's EGL, loaded with dlopen(RTLD_LOCAL) beside the system's.
// (egl.c holds the state: cgo compiles each file's preamble apart.)
#include <stdlib.h>
#include <EGL/egl.h>

const char *zp_open(const char *egl, const char *gles);
void *zp_gpa(const char *name);
EGLDisplay zp_display(int vulkan);
EGLConfig zp_config(EGLDisplay d, int alpha, int depth, int stencil, int samples);
EGLContext zp_context(EGLDisplay d, EGLConfig c, int major);
EGLSurface zp_pbuffer(EGLDisplay d, EGLConfig c, int w, int h);
EGLBoolean zp_make_current(EGLDisplay d, EGLSurface s, EGLContext c);
EGLBoolean zp_destroy_surface(EGLDisplay d, EGLSurface s);
EGLBoolean zp_destroy_context(EGLDisplay d, EGLContext c);
EGLint zp_error(void);
