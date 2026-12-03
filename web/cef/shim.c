//go:build cef

#include "shim.h"

#include <stddef.h>
#include <stdlib.h>
#include <string.h>

#include "include/capi/cef_command_line_capi.h"
#include "include/capi/cef_display_handler_capi.h"
#include "include/capi/cef_frame_capi.h"
#include "include/capi/cef_life_span_handler_capi.h"
#include "include/capi/cef_load_handler_capi.h"
#include "include/capi/cef_render_handler_capi.h"
#include "include/cef_api_hash.h"

#include "_cgo_export.h"

// Handler objects live for the process: reference counting is a no-op.
static void CEF_CALLBACK noop_add_ref(cef_base_ref_counted_t *self) {}
static int CEF_CALLBACK noop_release(cef_base_ref_counted_t *self) { return 0; }
static int CEF_CALLBACK noop_has_one(cef_base_ref_counted_t *self) { return 1; }
static int CEF_CALLBACK noop_has_any(cef_base_ref_counted_t *self) { return 1; }

static void init_base(cef_base_ref_counted_t *b, size_t size) {
	b->size = size;
	b->add_ref = noop_add_ref;
	b->release = noop_release;
	b->has_one_ref = noop_has_one;
	b->has_at_least_one_ref = noop_has_any;
}

// release drops a reference CEF passed us that we don't keep.
static void release(void *obj) {
	cef_base_ref_counted_t *b = (cef_base_ref_counted_t *)obj;
	if (b && b->release) b->release(b);
}

static void set_str(cef_string_t *s, const char *utf8) {
	if (utf8) cef_string_utf8_to_utf16(utf8, strlen(utf8), s);
}

// utf8 is a CEF string as a malloc'd UTF-8 string (free it).
static char *utf8(const cef_string_t *s) {
	if (!s || !s->str) return strdup("");
	cef_string_utf8_t out = {0};
	cef_string_utf16_to_utf8(s->str, s->length, &out);
	char *r = strndup(out.str ? out.str : "", out.length);
	cef_string_utf8_clear(&out);
	return r;
}

// ---------------------------------------------------------------- app --

static char *extra_flags;

static void CEF_CALLBACK app_cmdline(cef_app_t *self, const cef_string_t *process_type, cef_command_line_t *cl) {
	if (process_type && process_type->length) return; // subprocesses get theirs from the browser
	if (!extra_flags) return;
	char *dup = strdup(extra_flags), *save = NULL;
	for (char *tok = strtok_r(dup, " ", &save); tok; tok = strtok_r(NULL, " ", &save)) {
		if (strncmp(tok, "--", 2) != 0) continue;
		char *name = tok + 2, *eq = strchr(name, '=');
		cef_string_t n = {0}, v = {0};
		if (eq) {
			*eq = 0;
			set_str(&n, name);
			set_str(&v, eq + 1);
			cl->append_switch_with_value(cl, &n, &v);
		} else {
			set_str(&n, name);
			cl->append_switch(cl, &n);
		}
		cef_string_utf16_clear(&n);
		cef_string_utf16_clear(&v);
	}
	free(dup);
	release(cl);
}

static void CEF_CALLBACK bph_schedule(cef_browser_process_handler_t *self, int64_t delay_ms) {
	zcefSchedule(delay_ms);
}

static cef_browser_process_handler_t bph;
static cef_app_t app;

static cef_browser_process_handler_t *CEF_CALLBACK app_bph(cef_app_t *self) { return &bph; }

static void init_app(void) {
	static int done;
	if (done) return;
	done = 1;
	init_base(&bph.base, sizeof(bph));
	bph.on_schedule_message_pump_work = bph_schedule;
	init_base(&app.base, sizeof(app));
	app.on_before_command_line_processing = app_cmdline;
	app.get_browser_process_handler = app_bph;
}

int zcef_execute(int argc, char **argv) {
	cef_api_hash(CEF_API_VERSION, 0);
	init_app();
	cef_main_args_t args = {argc, argv};
	return cef_execute_process(&args, &app, NULL);
}

int zcef_init(int argc, char **argv, const char *root_cache, const char *subprocess,
              const char *resources, const char *locales, const char *flags) {
	cef_api_hash(CEF_API_VERSION, 0);
	init_app();
	extra_flags = flags && *flags ? strdup(flags) : NULL;
	cef_main_args_t args = {argc, argv};
	cef_settings_t s;
	memset(&s, 0, sizeof(s));
	s.size = sizeof(s);
	s.no_sandbox = 1;
	s.external_message_pump = 1;
	s.windowless_rendering_enabled = 1;
	s.log_severity = LOGSEVERITY_WARNING;
	set_str(&s.root_cache_path, root_cache);
	set_str(&s.cache_path, root_cache);
	set_str(&s.browser_subprocess_path, subprocess);
	set_str(&s.resources_dir_path, resources);
	set_str(&s.locales_dir_path, locales);
	return cef_initialize(&args, &s, &app, NULL);
}

void zcef_do_work(void) { cef_do_message_loop_work(); }
void zcef_shutdown(void) { cef_shutdown(); }

// ------------------------------------------------------------- client --

struct zcef_ctx {
	cef_client_t client;
	cef_render_handler_t render;
	cef_display_handler_t display;
	cef_load_handler_t load;
	cef_life_span_handler_t life;
	uintptr_t gid;
	cef_browser_t *browser;
};

#define CTX(self, field) ((zcef_ctx *)((char *)(self) - offsetof(zcef_ctx, field)))

static void CEF_CALLBACK r_view_rect(cef_render_handler_t *self, cef_browser_t *b, cef_rect_t *rect) {
	int w = 0, h = 0;
	zcefViewRect(CTX(self, render)->gid, &w, &h);
	rect->x = rect->y = 0;
	rect->width = w > 0 ? w : 1;
	rect->height = h > 0 ? h : 1;
	release(b);
}

static int CEF_CALLBACK r_screen_info(cef_render_handler_t *self, cef_browser_t *b, cef_screen_info_t *si) {
	float scale = zcefScale(CTX(self, render)->gid);
	si->device_scale_factor = scale > 0 ? scale : 1;
	release(b);
	return 1;
}

static void CEF_CALLBACK r_paint(cef_render_handler_t *self, cef_browser_t *b, cef_paint_element_type_t type,
                                 size_t n, const cef_rect_t *rects, const void *buf, int w, int h) {
	if (type == PET_VIEW) zcefPaint(CTX(self, render)->gid, (int)n, (cef_rect_t *)rects, (void *)buf, w, h);
	release(b);
}

static void CEF_CALLBACK r_accel(cef_render_handler_t *self, cef_browser_t *b, cef_paint_element_type_t type,
                                 size_t n, const cef_rect_t *rects, const cef_accelerated_paint_info_t *info) {
	if (type == PET_VIEW && info && info->plane_count > 0) {
		zcefAccelPaint(CTX(self, render)->gid, info->plane_count, info->planes[0].fd, info->planes[0].stride,
		               info->planes[0].offset, info->modifier, (int)info->format,
		               info->extra.coded_size.width, info->extra.coded_size.height);
	}
	release(b);
}

static void CEF_CALLBACK d_title(cef_display_handler_t *self, cef_browser_t *b, const cef_string_t *t) {
	char *s = utf8(t);
	zcefTitle(CTX(self, display)->gid, s);
	free(s);
	release(b);
}

static void CEF_CALLBACK d_address(cef_display_handler_t *self, cef_browser_t *b, cef_frame_t *f, const cef_string_t *u) {
	if (f->is_main(f)) {
		char *s = utf8(u);
		zcefAddress(CTX(self, display)->gid, s);
		free(s);
	}
	release(f);
	release(b);
}

static int CEF_CALLBACK d_cursor(cef_display_handler_t *self, cef_browser_t *b, cef_cursor_handle_t c,
                                 cef_cursor_type_t type, const cef_cursor_info_t *info) {
	zcefCursor(CTX(self, display)->gid, (int)type);
	release(b);
	return 1;
}

static void CEF_CALLBACK l_state(cef_load_handler_t *self, cef_browser_t *b, int loading, int back, int fwd) {
	zcefLoading(CTX(self, load)->gid, loading, back, fwd);
	release(b);
}

static void CEF_CALLBACK l_error(cef_load_handler_t *self, cef_browser_t *b, cef_frame_t *f, cef_errorcode_t code,
                                 const cef_string_t *text, const cef_string_t *url) {
	if (f->is_main(f) && code != ERR_ABORTED) {
		char *t = utf8(text), *u = utf8(url);
		zcefLoadError(CTX(self, load)->gid, t, u);
		free(t);
		free(u);
	}
	release(f);
	release(b);
}

static int CEF_CALLBACK ls_popup(cef_life_span_handler_t *self, cef_browser_t *b, cef_frame_t *f, int popup_id,
                                 const cef_string_t *url, const cef_string_t *name,
                                 cef_window_open_disposition_t disp, int gesture, const cef_popup_features_t *feat,
                                 cef_window_info_t *wi, cef_client_t **client, cef_browser_settings_t *settings,
                                 cef_dictionary_value_t **extra, int *no_js) {
	char *u = utf8(url);
	zcefPopup(CTX(self, life)->gid, u);
	free(u);
	release(f);
	release(b);
	return 1; // no popup windows: the app decides
}

static cef_render_handler_t *CEF_CALLBACK c_render(cef_client_t *self) { return &CTX(self, client)->render; }
static cef_display_handler_t *CEF_CALLBACK c_display(cef_client_t *self) { return &CTX(self, client)->display; }
static cef_load_handler_t *CEF_CALLBACK c_load(cef_client_t *self) { return &CTX(self, client)->load; }
static cef_life_span_handler_t *CEF_CALLBACK c_life(cef_client_t *self) { return &CTX(self, client)->life; }

zcef_ctx *zcef_create(uintptr_t gid, const char *url, int shared_texture, int frame_rate) {
	zcef_ctx *c = calloc(1, sizeof(*c));
	c->gid = gid;
	init_base(&c->client.base, sizeof(c->client));
	c->client.get_render_handler = c_render;
	c->client.get_display_handler = c_display;
	c->client.get_load_handler = c_load;
	c->client.get_life_span_handler = c_life;
	init_base(&c->render.base, sizeof(c->render));
	c->render.get_view_rect = r_view_rect;
	c->render.get_screen_info = r_screen_info;
	c->render.on_paint = r_paint;
	c->render.on_accelerated_paint = r_accel;
	init_base(&c->display.base, sizeof(c->display));
	c->display.on_title_change = d_title;
	c->display.on_address_change = d_address;
	c->display.on_cursor_change = d_cursor;
	init_base(&c->load.base, sizeof(c->load));
	c->load.on_loading_state_change = l_state;
	c->load.on_load_error = l_error;
	init_base(&c->life.base, sizeof(c->life));
	c->life.on_before_popup = ls_popup;

	cef_window_info_t wi;
	memset(&wi, 0, sizeof(wi));
	wi.size = sizeof(wi);
	wi.windowless_rendering_enabled = 1;
	wi.shared_texture_enabled = shared_texture;
	wi.runtime_style = CEF_RUNTIME_STYLE_ALLOY;
	cef_browser_settings_t bs;
	memset(&bs, 0, sizeof(bs));
	bs.size = sizeof(bs);
	bs.windowless_frame_rate = frame_rate;
	bs.background_color = 0xffffffff;
	cef_string_t u = {0};
	set_str(&u, url);
	c->browser = cef_browser_host_create_browser_sync(&wi, &c->client, &u, &bs, NULL, NULL);
	cef_string_utf16_clear(&u);
	if (!c->browser) {
		free(c);
		return NULL;
	}
	return c;
}

static cef_browser_host_t *host(zcef_ctx *c) { return c && c->browser ? c->browser->get_host(c->browser) : NULL; }

void zcef_close(zcef_ctx *c) {
	cef_browser_host_t *h = host(c);
	if (h) {
		h->close_browser(h, 1);
		release(h);
	}
}

void zcef_load(zcef_ctx *c, const char *url) {
	if (!c) return;
	cef_frame_t *f = c->browser->get_main_frame(c->browser);
	if (!f) return;
	cef_string_t u = {0};
	set_str(&u, url);
	f->load_url(f, &u);
	cef_string_utf16_clear(&u);
	release(f);
}

void zcef_back(zcef_ctx *c) { if (c) c->browser->go_back(c->browser); }
void zcef_forward(zcef_ctx *c) { if (c) c->browser->go_forward(c->browser); }
void zcef_reload(zcef_ctx *c) { if (c) c->browser->reload(c->browser); }
void zcef_stop(zcef_ctx *c) { if (c) c->browser->stop_load(c->browser); }

void zcef_resized(zcef_ctx *c) {
	cef_browser_host_t *h = host(c);
	if (!h) return;
	h->notify_screen_info_changed(h);
	h->was_resized(h);
	release(h);
}

void zcef_mouse_move(zcef_ctx *c, int x, int y, uint32_t mods, int leave) {
	cef_browser_host_t *h = host(c);
	if (!h) return;
	cef_mouse_event_t e = {x, y, mods};
	h->send_mouse_move_event(h, &e, leave);
	release(h);
}

void zcef_mouse_click(zcef_ctx *c, int x, int y, uint32_t mods, int button, int up, int count) {
	cef_browser_host_t *h = host(c);
	if (!h) return;
	cef_mouse_event_t e = {x, y, mods};
	h->send_mouse_click_event(h, &e, (cef_mouse_button_type_t)button, up, count);
	release(h);
}

void zcef_wheel(zcef_ctx *c, int x, int y, uint32_t mods, int dx, int dy) {
	cef_browser_host_t *h = host(c);
	if (!h) return;
	cef_mouse_event_t e = {x, y, mods};
	h->send_mouse_wheel_event(h, &e, dx, dy);
	release(h);
}

void zcef_key(zcef_ctx *c, int type, uint32_t mods, int vk, int native, uint16_t ch) {
	cef_browser_host_t *h = host(c);
	if (!h) return;
	cef_key_event_t e;
	memset(&e, 0, sizeof(e));
	e.size = sizeof(e);
	e.type = (cef_key_event_type_t)type;
	e.modifiers = mods;
	e.windows_key_code = vk;
	e.native_key_code = native;
	e.character = ch;
	e.unmodified_character = ch;
	h->send_key_event(h, &e);
	release(h);
}

void zcef_focus(zcef_ctx *c, int focused) {
	cef_browser_host_t *h = host(c);
	if (!h) return;
	h->set_focus(h, focused);
	release(h);
}
