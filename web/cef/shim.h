//go:build cef

// A thin C layer over CEF's C API for package cef: handler structs that
// call back into Go, and plain functions Go calls. Spike quality: handler
// objects live as long as the process (their reference counts are
// ignored).
#pragma once
#include <stdint.h>
#include "include/capi/cef_app_capi.h"
#include "include/capi/cef_browser_capi.h"
#include "include/capi/cef_client_capi.h"

typedef struct zcef_ctx zcef_ctx;

// zcef_execute runs a CEF subprocess (renderer, GPU…) if this is one:
// it returns its exit code, or -1 in the browser process.
int zcef_execute(int argc, char **argv);

// zcef_init initializes CEF in the browser process, for windowless
// rendering with an external message pump. flags are extra
// command-line switches, space-separated (may be "").
int zcef_init(int argc, char **argv, const char *root_cache, const char *subprocess,
              const char *resources, const char *locales, const char *flags);
void zcef_do_work(void);
void zcef_shutdown(void);

// zcef_create makes a windowless browser showing url; gid is the Go
// side's handle, passed to the callbacks.
zcef_ctx *zcef_create(uintptr_t gid, const char *url, int shared_texture, int frame_rate);
void zcef_close(zcef_ctx *c);

void zcef_load(zcef_ctx *c, const char *url);
void zcef_back(zcef_ctx *c);
void zcef_forward(zcef_ctx *c);
void zcef_reload(zcef_ctx *c);
void zcef_stop(zcef_ctx *c);

void zcef_resized(zcef_ctx *c);
void zcef_mouse_move(zcef_ctx *c, int x, int y, uint32_t mods, int leave);
void zcef_mouse_click(zcef_ctx *c, int x, int y, uint32_t mods, int button, int up, int count);
void zcef_wheel(zcef_ctx *c, int x, int y, uint32_t mods, int dx, int dy);
void zcef_key(zcef_ctx *c, int type, uint32_t mods, int vk, int native, uint16_t ch);
void zcef_focus(zcef_ctx *c, int focused);
