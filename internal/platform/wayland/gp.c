// gp.c: see gp.h.
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/eventfd.h>
#include <sys/mman.h>
#include <unistd.h>

#include <EGL/egl.h>
#include <EGL/eglext.h>
#include <wayland-client.h>
#include <wayland-egl.h>
#include <xkbcommon/xkbcommon.h>

#include "gp.h"
#include "proto_cursor-shape-v1.h"
#include "proto_idle-inhibit-unstable-v1.h"
#include "proto_pointer-constraints-unstable-v1.h"
#include "proto_relative-pointer-unstable-v1.h"
#include "proto_fractional-scale-v1.h"
#include "proto_primary-selection-unstable-v1.h"
#include "proto_text-input-unstable-v3.h"
#include "proto_viewporter.h"
#include "proto_xdg-decoration-unstable-v1.h"
#include "proto_xdg-activation-v1.h"
#include "proto_appmenu.h"
#include "proto_ext-background-effect-v1.h"
#include "proto_ext-idle-notify-v1.h"
#include "proto_xdg-shell.h"
#include "proto_xdg-output-unstable-v1.h"
#include "proto_xdg-session-management-v1.h"

#define MIN(a, b) ((a) < (b) ? (a) : (b))

// gp_output is a monitor (wl_output): its current mode in pixels, its
// scale and transform, and (from xdg-output, where the compositor has it)
// its size in logical pixels, which fractional scales need.
#define GP_MAX_OUTPUTS 16
typedef struct gp_output {
	struct wl_output *o;
	struct zxdg_output_v1 *xo;
	uint32_t name;
	int px_w, px_h, scale, transform;
	int lw, lh; // logical (xdg-output); 0: not known
	int x, y;
	char label[64]; // "DP-1"
} gp_output;

struct gp_window {
	gp_display *d;
	struct wl_output *on; // the output the surface last entered
	uintptr_t id;
	struct wl_surface *surface;
	struct xdg_surface *xdg_surface;
	struct xdg_toplevel *toplevel;
	struct xdg_toplevel_session_v1 *kept; // what the compositor keeps of it (gp_session_open)
	char *place;                          // its name there
	struct zxdg_toplevel_decoration_v1 *decoration;
	struct zwp_idle_inhibitor_v1 *inhibitor;
	// The compositor's blur behind the surface (gp_window_set_glass),
	// made when first asked for.
	struct ext_background_effect_surface_v1 *bg_effect;
	struct org_kde_kwin_appmenu *appmenu;
	struct wp_viewport *viewport;
	struct wp_fractional_scale_v1 *fractional;
	struct wl_callback *frame_cb;
	struct wl_egl_window *egl_window;
	EGLSurface egl_surface;
	int swap_interval_set;

	// Pending configure state, emitted on xdg_surface.configure.
	int pending_w, pending_h;
	uint32_t pending_states;
	int deco_mode;

	// Last state set by gp_window_prepare, to skip redundant requests.
	int buf_w, buf_h, surf_w, surf_h, int_scale;
	int gx, gy, gw, gh, ix, iy, iw, ih;

	int cursor_shape;
	// The pointer as a picture (cursor_pic its id, 0: a shape).
	unsigned cursor_pic;
	struct wl_surface *cursor_surface;
	struct wp_viewport *cursor_vp;
	struct wl_buffer *cursor_buf;
	int cursor_hx, cursor_hy;
	struct gp_window *next;

	// Popups: the xdg_popup and where the compositor put it, relative to
	// the parent's window geometry.
	struct xdg_popup *popup;
	int popup_x, popup_y;
	uint32_t reposition_token;
};

// A type of what's on the clipboard, and its bytes.
#define CLIP_MAX 16
typedef struct {
	char *mime, *data;
	int len;
} clip_item;

struct gp_display {
	gp_output outputs[GP_MAX_OUTPUTS];
	int noutputs;
	struct zxdg_output_manager_v1 *xdg_output_manager;
	struct xdg_session_manager_v1 *session_manager;
	struct xdg_session_v1 *session;
	char *session_id;
	struct wl_display *display;
	struct wl_registry *registry;
	struct wl_compositor *compositor;
	uint32_t compositor_version;
	struct xdg_wm_base *wm_base;
	uint32_t wm_version;
	struct wl_seat *seat;
	struct wl_pointer *pointer;
	struct wl_keyboard *keyboard;
	struct zxdg_decoration_manager_v1 *deco_manager;
	struct wp_viewporter *viewporter;
	struct wp_fractional_scale_manager_v1 *fractional_manager;
	struct wp_cursor_shape_manager_v1 *cursor_manager;
	struct xdg_activation_v1 *activation;
	struct ext_idle_notifier_v1 *idle_notifier;
	uint32_t idle_version;
	struct idle_watch *idle; // the watches, a list
	struct org_kde_kwin_appmenu_manager *appmenu_manager; // KDE: where a window's menu is
	struct ext_background_effect_manager_v1 *bg_manager;   // behind-window blur
	uint32_t bg_caps;                                     // its capabilities (blur: 1)
	int kwin;                                             // the compositor offers KWin's own globals
	struct wp_cursor_shape_device_v1 *cursor_device;
	// The pointer locked to a window (gp_window_lock_pointer).
	struct zwp_pointer_constraints_v1 *constraints;
	struct zwp_relative_pointer_manager_v1 *relative_manager;
	struct zwp_locked_pointer_v1 *locked;
	struct zwp_relative_pointer_v1 *relative;
	gp_window *lock_window;
	struct zwp_idle_inhibit_manager_v1 *inhibit_manager;
	struct wl_data_device_manager *data_manager;
	struct wl_data_device *data_device;
	struct wl_data_offer *selection_offer; // the clipboard, when another client owns it
	struct wl_data_offer *dnd_offer;
	gp_window *dnd_window; // the window a drag is over
	uint32_t dnd_serial;   // its enter's
	int dnd_refused;       // it's been said it wouldn't be taken
	int dnd_kind;          // GP_DND_FILES or GP_DND_TEXT: what it offers that we take
	struct wl_data_source *source; // the clipboard, when we own it
	// A drag out of a window (gp_start_drag): what it offers, as a URI
	// list (files) and as text.
	struct wl_data_source *drag_source;
	gp_window *drag_window;
	struct wl_shm *shm;
	// The drag's picture (gp_set_drag_icon): its surface, given at the
	// start, and the buffer shown on it once it's drawn.
	struct wl_surface *drag_icon;
	struct wp_viewport *drag_icon_vp;
	struct wl_buffer *drag_icon_buf;
	char *drag_uris, *drag_text;
	int drag_uris_len, drag_text_len;
	// The primary selection (middle-click paste), when the compositor has it.
	struct zwp_primary_selection_device_manager_v1 *primary_manager;
	struct zwp_primary_selection_device_v1 *primary_device;
	struct zwp_primary_selection_offer_v1 *primary_offer;
	struct zwp_primary_selection_source_v1 *primary_source;
	char *primary_text;
	int primary_len;
	// text-input-v3: the input method connection, and the state gathered
	// until its done event.
	struct zwp_text_input_manager_v3 *ti_manager;
	struct zwp_text_input_v3 *text_input;
	gp_window *ti_window; // the surface the text input entered
	int ti_enabled;
	uint32_t ti_serial; // commit requests sent
	char *ti_preedit, *ti_commit;
	int ti_pre_begin, ti_pre_end;
	uint32_t ti_del_before, ti_del_after;
	clip_item clips[CLIP_MAX]; // what source gives, by type
	int nclips;

	struct xkb_context *xkb;
	struct xkb_keymap *keymap;
	struct xkb_state *xkb_state;

	EGLDisplay egl;
	EGLConfig egl_config;
	EGLContext egl_context;

	int wake_fd;
	gp_window *windows;
	gp_window *pointer_focus;
	gp_window *keyboard_focus;
	uint32_t pointer_serial; // from wl_pointer.enter, for cursors
	// Axis events gathered until wl_pointer.frame (seat v5+).
	int seat_version;
	int axis_pending, axis_source, axis_stop;
	double axis_dx, axis_dy;
	uint32_t axis_time;
	uint32_t input_serial;   // latest button or key press, for move/resize/menu
	uint32_t select_serial;  // that, or the keyboard entering: for setting the clipboard

	gp_event *queue;
	int qhead, qlen, qcap;
};

// ------------------------------------------------------------ event queue --

static gp_event *push(gp_display *d, int type, gp_window *w) {
	if (d->qhead > 0 && d->qhead == d->qlen) {
		d->qhead = d->qlen = 0;
	}
	if (d->qlen == d->qcap) {
		d->qcap = d->qcap ? d->qcap * 2 : 64;
		d->queue = realloc(d->queue, d->qcap * sizeof(gp_event));
	}
	gp_event *ev = &d->queue[d->qlen++];
	memset(ev, 0, sizeof(*ev));
	ev->type = type;
	ev->window = w ? w->id : 0;
	return ev;
}

int gp_next_event(gp_display *d, gp_event *ev) {
	if (d->qhead >= d->qlen) {
		d->qhead = d->qlen = 0;
		return 0;
	}
	*ev = d->queue[d->qhead++];
	return 1;
}

// ----------------------------------------------------------------- shell --

static void wm_ping(void *data, struct xdg_wm_base *wm, uint32_t serial) { xdg_wm_base_pong(wm, serial); }
static const struct xdg_wm_base_listener wm_listener = {.ping = wm_ping};

static void xdg_surface_configure(void *data, struct xdg_surface *s, uint32_t serial) {
	gp_window *w = data;
	if (w->popup) {
		gp_event *ev = push(w->d, GP_EV_POPUP_CONFIGURE, w);
		ev->i0 = w->popup_x, ev->i1 = w->popup_y;
		ev->d0 = w->pending_w, ev->d1 = w->pending_h;
		ev->u0 = serial;
		return;
	}
	gp_event *ev = push(w->d, GP_EV_CONFIGURE, w);
	ev->i0 = w->pending_w;
	ev->i1 = w->pending_h;
	ev->u0 = serial;
	ev->u1 = w->pending_states;
	ev->u2 = w->deco_mode;
}
static const struct xdg_surface_listener xdg_surface_listener = {.configure = xdg_surface_configure};

static void toplevel_configure(void *data, struct xdg_toplevel *t, int32_t width, int32_t height,
                               struct wl_array *states) {
	gp_window *w = data;
	w->pending_w = width;
	w->pending_h = height;
	w->pending_states = 0;
	uint32_t *s;
	wl_array_for_each(s, states) {
		switch (*s) {
		case XDG_TOPLEVEL_STATE_MAXIMIZED: w->pending_states |= GP_STATE_MAXIMIZED; break;
		case XDG_TOPLEVEL_STATE_FULLSCREEN: w->pending_states |= GP_STATE_FULLSCREEN; break;
		case XDG_TOPLEVEL_STATE_RESIZING: w->pending_states |= GP_STATE_RESIZING; break;
		case XDG_TOPLEVEL_STATE_ACTIVATED: w->pending_states |= GP_STATE_ACTIVATED; break;
		case XDG_TOPLEVEL_STATE_TILED_LEFT: w->pending_states |= GP_STATE_TILED_LEFT; break;
		case XDG_TOPLEVEL_STATE_TILED_RIGHT: w->pending_states |= GP_STATE_TILED_RIGHT; break;
		case XDG_TOPLEVEL_STATE_TILED_TOP: w->pending_states |= GP_STATE_TILED_TOP; break;
		case XDG_TOPLEVEL_STATE_TILED_BOTTOM: w->pending_states |= GP_STATE_TILED_BOTTOM; break;
		case XDG_TOPLEVEL_STATE_SUSPENDED: w->pending_states |= GP_STATE_SUSPENDED; break;
		}
	}
}
static void toplevel_close(void *data, struct xdg_toplevel *t) {
	gp_window *w = data;
	push(w->d, GP_EV_CLOSE, w);
}
static void toplevel_bounds(void *data, struct xdg_toplevel *t, int32_t w, int32_t h) {}
static void toplevel_caps(void *data, struct xdg_toplevel *t, struct wl_array *caps) {}
static const struct xdg_toplevel_listener toplevel_listener = {
    .configure = toplevel_configure,
    .close = toplevel_close,
    .configure_bounds = toplevel_bounds,
    .wm_capabilities = toplevel_caps,
};

static void deco_configure(void *data, struct zxdg_toplevel_decoration_v1 *deco, uint32_t mode) {
	gp_window *w = data;
	w->deco_mode = mode == ZXDG_TOPLEVEL_DECORATION_V1_MODE_SERVER_SIDE ? GP_DECO_SERVER : GP_DECO_CLIENT;
}
static const struct zxdg_toplevel_decoration_v1_listener deco_listener = {.configure = deco_configure};

static void fractional_preferred(void *data, struct wp_fractional_scale_v1 *f, uint32_t scale) {
	gp_window *w = data;
	gp_event *ev = push(w->d, GP_EV_SCALE, w);
	ev->d0 = scale / 120.0;
	ev->i0 = 1;
}
static const struct wp_fractional_scale_v1_listener fractional_listener = {.preferred_scale = fractional_preferred};

static void surface_enter(void *data, struct wl_surface *s, struct wl_output *o) {
	gp_window *w = data;
	w->on = o;
}
static void surface_leave(void *data, struct wl_surface *s, struct wl_output *o) {
	gp_window *w = data;
	if (w->on == o) {
		w->on = NULL;
	}
}
static void surface_buffer_scale(void *data, struct wl_surface *s, int32_t factor) {
	gp_window *w = data;
	if (w->fractional) {
		return; // the fractional scale wins
	}
	gp_event *ev = push(w->d, GP_EV_SCALE, w);
	ev->d0 = factor;
}
static void surface_buffer_transform(void *data, struct wl_surface *s, uint32_t t) {}
static const struct wl_surface_listener surface_listener = {
    .enter = surface_enter,
    .leave = surface_leave,
    .preferred_buffer_scale = surface_buffer_scale,
    .preferred_buffer_transform = surface_buffer_transform,
};

static void frame_done(void *data, struct wl_callback *cb, uint32_t time) {
	gp_window *w = data;
	wl_callback_destroy(cb);
	w->frame_cb = NULL;
	push(w->d, GP_EV_FRAME, w);
}
static const struct wl_callback_listener frame_listener = {.done = frame_done};

// --------------------------------------------------------------- pointer --

static gp_window *window_of(gp_display *d, struct wl_surface *s) {
	for (gp_window *w = d->windows; w; w = w->next) {
		if (w->surface == s) {
			return w;
		}
	}
	return NULL;
}

static void apply_cursor(gp_display *d) {
	if (d->pointer && d->pointer_focus && d->lock_window == d->pointer_focus) {
		wl_pointer_set_cursor(d->pointer, d->pointer_serial, NULL, 0, 0); // hidden
		return;
	}
	gp_window *w = d->pointer_focus;
	if (d->pointer && w && w->cursor_pic) {
		wl_pointer_set_cursor(d->pointer, d->pointer_serial, w->cursor_surface, w->cursor_hx, w->cursor_hy);
		return;
	}
	if (d->pointer && w && !w->cursor_shape) {
		wl_pointer_set_cursor(d->pointer, d->pointer_serial, NULL, 0, 0);
		return;
	}
	if (d->cursor_device && d->pointer_focus) {
		wp_cursor_shape_device_v1_set_shape(d->cursor_device, d->pointer_serial, d->pointer_focus->cursor_shape);
	}
}

static void unlock_pointer(gp_display *d) {
	if (d->relative) zwp_relative_pointer_v1_destroy(d->relative);
	if (d->locked) zwp_locked_pointer_v1_destroy(d->locked);
	d->relative = NULL;
	d->locked = NULL;
	if (d->lock_window) {
		d->lock_window = NULL;
		apply_cursor(d);
	}
}
static void lock_locked(void *data, struct zwp_locked_pointer_v1 *l) {}
static void lock_unlocked(void *data, struct zwp_locked_pointer_v1 *l) {
	gp_display *d = data;
	gp_window *w = d->lock_window;
	unlock_pointer(d);
	if (w) push(d, GP_EV_POINTER_UNLOCKED, w);
}
static const struct zwp_locked_pointer_v1_listener lock_listener = {.locked = lock_locked, .unlocked = lock_unlocked};
static void relative_motion(void *data, struct zwp_relative_pointer_v1 *r, uint32_t hi, uint32_t lo, wl_fixed_t dx,
                            wl_fixed_t dy, wl_fixed_t rx, wl_fixed_t ry) {
	gp_display *d = data;
	if (!d->lock_window) {
		return;
	}
	gp_event *ev = push(d, GP_EV_POINTER_RELATIVE, d->lock_window);
	ev->d0 = wl_fixed_to_double(dx), ev->d1 = wl_fixed_to_double(dy);
	ev->d2 = wl_fixed_to_double(rx), ev->d3 = wl_fixed_to_double(ry);
}
static const struct zwp_relative_pointer_v1_listener relative_listener = {.relative_motion = relative_motion};

int gp_window_lock_pointer(gp_window *w, int on) {
	gp_display *d = w->d;
	if (!on) {
		if (d->lock_window == w) unlock_pointer(d);
		return 1;
	}
	if (!d->constraints || !d->relative_manager || !d->pointer) {
		return 0;
	}
	if (d->lock_window == w) {
		return 1;
	}
	unlock_pointer(d);
	d->locked = zwp_pointer_constraints_v1_lock_pointer(d->constraints, w->surface, d->pointer, NULL,
	                                                    ZWP_POINTER_CONSTRAINTS_V1_LIFETIME_ONESHOT);
	zwp_locked_pointer_v1_add_listener(d->locked, &lock_listener, d);
	d->relative = zwp_relative_pointer_manager_v1_get_relative_pointer(d->relative_manager, d->pointer);
	zwp_relative_pointer_v1_add_listener(d->relative, &relative_listener, d);
	d->lock_window = w;
	apply_cursor(d);
	return 1;
}

int gp_window_inhibit_idle(gp_window *w, int on) {
	if (!w->d->inhibit_manager) {
		return 0;
	}
	if (on && !w->inhibitor) {
		w->inhibitor = zwp_idle_inhibit_manager_v1_create_inhibitor(w->d->inhibit_manager, w->surface);
	} else if (!on && w->inhibitor) {
		zwp_idle_inhibitor_v1_destroy(w->inhibitor);
		w->inhibitor = NULL;
	}
	return 1;
}

static void pointer_enter(void *data, struct wl_pointer *p, uint32_t serial, struct wl_surface *s, wl_fixed_t x,
                          wl_fixed_t y) {
	gp_display *d = data;
	d->pointer_focus = window_of(d, s);
	d->pointer_serial = serial;
	if (!d->pointer_focus) {
		return;
	}
	apply_cursor(d);
	gp_event *ev = push(d, GP_EV_POINTER_ENTER, d->pointer_focus);
	ev->d0 = wl_fixed_to_double(x);
	ev->d1 = wl_fixed_to_double(y);
}
static void pointer_leave(void *data, struct wl_pointer *p, uint32_t serial, struct wl_surface *s) {
	gp_display *d = data;
	if (d->pointer_focus) {
		push(d, GP_EV_POINTER_LEAVE, d->pointer_focus);
	}
	d->pointer_focus = NULL;
}
static void pointer_motion(void *data, struct wl_pointer *p, uint32_t time, wl_fixed_t x, wl_fixed_t y) {
	gp_display *d = data;
	if (!d->pointer_focus) {
		return;
	}
	gp_event *ev = push(d, GP_EV_POINTER_MOTION, d->pointer_focus);
	ev->d0 = wl_fixed_to_double(x);
	ev->d1 = wl_fixed_to_double(y);
}
static void pointer_button(void *data, struct wl_pointer *p, uint32_t serial, uint32_t time, uint32_t button,
                           uint32_t state) {
	gp_display *d = data;
	if (!d->pointer_focus) {
		return;
	}
	if (state == WL_POINTER_BUTTON_STATE_PRESSED) {
		d->input_serial = d->select_serial = serial;
	}
	gp_event *ev = push(d, GP_EV_POINTER_BUTTON, d->pointer_focus);
	ev->u0 = button;
	ev->i0 = state == WL_POINTER_BUTTON_STATE_PRESSED;
}
static void flush_axis(gp_display *d) {
	if (!d->axis_pending) return;
	if (d->pointer_focus) {
		gp_event *ev = push(d, GP_EV_POINTER_AXIS, d->pointer_focus);
		ev->d0 = d->axis_dx, ev->d1 = d->axis_dy;
		ev->u0 = d->axis_source;
		ev->i0 = d->axis_stop;
		ev->u1 = d->axis_time;
	}
	d->axis_pending = 0, d->axis_stop = 0, d->axis_dx = 0, d->axis_dy = 0;
	d->axis_source = GP_AXIS_SOURCE_UNKNOWN;
}
static void pointer_axis(void *data, struct wl_pointer *p, uint32_t time, uint32_t axis, wl_fixed_t value) {
	gp_display *d = data;
	if (axis == WL_POINTER_AXIS_HORIZONTAL_SCROLL)
		d->axis_dx += wl_fixed_to_double(value);
	else
		d->axis_dy += wl_fixed_to_double(value);
	d->axis_time = time;
	d->axis_pending = 1;
	if (d->seat_version < 5) flush_axis(d); // no frame events to wait for
}
static void pointer_frame(void *data, struct wl_pointer *p) { flush_axis(data); }
static void pointer_axis_source(void *data, struct wl_pointer *p, uint32_t source) {
	gp_display *d = data;
	switch (source) {
	case WL_POINTER_AXIS_SOURCE_WHEEL: d->axis_source = GP_AXIS_SOURCE_WHEEL; break;
	case WL_POINTER_AXIS_SOURCE_FINGER: d->axis_source = GP_AXIS_SOURCE_FINGER; break;
	case WL_POINTER_AXIS_SOURCE_CONTINUOUS: d->axis_source = GP_AXIS_SOURCE_CONTINUOUS; break;
	default: d->axis_source = GP_AXIS_SOURCE_WHEEL; break; // wheel tilt
	}
}
static void pointer_axis_stop(void *data, struct wl_pointer *p, uint32_t time, uint32_t axis) {
	gp_display *d = data;
	d->axis_stop |= axis == WL_POINTER_AXIS_HORIZONTAL_SCROLL ? 2 : 1;
	d->axis_time = time;
	d->axis_pending = 1;
}
static void pointer_axis_discrete(void *data, struct wl_pointer *p, uint32_t axis, int32_t discrete) {}
static void pointer_axis_value120(void *data, struct wl_pointer *p, uint32_t axis, int32_t v) {}
static void pointer_axis_dir(void *data, struct wl_pointer *p, uint32_t axis, uint32_t dir) {}
static const struct wl_pointer_listener pointer_listener = {
    .enter = pointer_enter,
    .leave = pointer_leave,
    .motion = pointer_motion,
    .button = pointer_button,
    .axis = pointer_axis,
    .frame = pointer_frame,
    .axis_source = pointer_axis_source,
    .axis_stop = pointer_axis_stop,
    .axis_discrete = pointer_axis_discrete,
    .axis_value120 = pointer_axis_value120,
    .axis_relative_direction = pointer_axis_dir,
};

// -------------------------------------------------------------- keyboard --

static void keyboard_keymap(void *data, struct wl_keyboard *k, uint32_t format, int32_t fd, uint32_t size) {
	gp_display *d = data;
	if (format != WL_KEYBOARD_KEYMAP_FORMAT_XKB_V1) {
		close(fd);
		return;
	}
	char *map = mmap(NULL, size, PROT_READ, MAP_PRIVATE, fd, 0);
	close(fd);
	if (map == MAP_FAILED) {
		return;
	}
	struct xkb_keymap *keymap =
	    xkb_keymap_new_from_string(d->xkb, map, XKB_KEYMAP_FORMAT_TEXT_V1, XKB_KEYMAP_COMPILE_NO_FLAGS);
	munmap(map, size);
	if (!keymap) {
		return;
	}
	struct xkb_state *state = xkb_state_new(keymap);
	if (!state) {
		xkb_keymap_unref(keymap);
		return;
	}
	if (d->xkb_state) {
		xkb_state_unref(d->xkb_state);
	}
	if (d->keymap) {
		xkb_keymap_unref(d->keymap);
	}
	d->keymap = keymap;
	d->xkb_state = state;
}
static void keyboard_enter(void *data, struct wl_keyboard *k, uint32_t serial, struct wl_surface *s,
                           struct wl_array *keys) {
	gp_display *d = data;
	d->keyboard_focus = window_of(d, s);
	if (d->keyboard_focus) {
		d->select_serial = serial;
		push(d, GP_EV_KEYBOARD_ENTER, d->keyboard_focus);
	}
}
static void keyboard_leave(void *data, struct wl_keyboard *k, uint32_t serial, struct wl_surface *s) {
	gp_display *d = data;
	if (d->keyboard_focus) {
		push(d, GP_EV_KEYBOARD_LEAVE, d->keyboard_focus);
	}
	d->keyboard_focus = NULL;
}
static void keyboard_key(void *data, struct wl_keyboard *k, uint32_t serial, uint32_t time, uint32_t key,
                         uint32_t state) {
	gp_display *d = data;
	if (!d->keyboard_focus || !d->xkb_state) {
		return;
	}
	int pressed = state == WL_KEYBOARD_KEY_STATE_PRESSED;
	if (pressed) {
		d->input_serial = d->select_serial = serial;
	}
	xkb_keycode_t code = key + 8;
	gp_event *ev = push(d, GP_EV_KEY, d->keyboard_focus);
	ev->u0 = xkb_state_key_get_one_sym(d->xkb_state, code);
	ev->u1 = code;
	ev->i2 = xkb_keysym_to_utf32(ev->u0);
	// The key's symbol with no modifiers (its first level), for terminals'
	// keyboard protocols.
	const xkb_keysym_t *syms;
	xkb_layout_index_t layout = xkb_state_key_get_layout(d->xkb_state, code);
	if (layout != XKB_LAYOUT_INVALID && xkb_keymap_key_get_syms_by_level(d->keymap, code, layout, 0, &syms) > 0) {
		ev->u2 = syms[0];
	}
	ev->i0 = pressed;
	ev->i1 = xkb_keymap_key_repeats(d->keymap, code);
	if (pressed) {
		xkb_state_key_get_utf8(d->xkb_state, code, ev->text, sizeof(ev->text));
	}
}
static void keyboard_modifiers(void *data, struct wl_keyboard *k, uint32_t serial, uint32_t depressed,
                               uint32_t latched, uint32_t locked, uint32_t group) {
	gp_display *d = data;
	if (!d->xkb_state) {
		return;
	}
	xkb_state_update_mask(d->xkb_state, depressed, latched, locked, 0, 0, group);
	uint32_t mods = 0;
	if (xkb_state_mod_name_is_active(d->xkb_state, XKB_MOD_NAME_SHIFT, XKB_STATE_MODS_EFFECTIVE) > 0)
		mods |= GP_MOD_SHIFT;
	if (xkb_state_mod_name_is_active(d->xkb_state, XKB_MOD_NAME_CTRL, XKB_STATE_MODS_EFFECTIVE) > 0)
		mods |= GP_MOD_CTRL;
	if (xkb_state_mod_name_is_active(d->xkb_state, XKB_MOD_NAME_ALT, XKB_STATE_MODS_EFFECTIVE) > 0)
		mods |= GP_MOD_ALT;
	if (xkb_state_mod_name_is_active(d->xkb_state, XKB_MOD_NAME_LOGO, XKB_STATE_MODS_EFFECTIVE) > 0)
		mods |= GP_MOD_SUPER;
	uint32_t locks = 0;
	if (xkb_state_mod_name_is_active(d->xkb_state, XKB_MOD_NAME_CAPS, XKB_STATE_MODS_EFFECTIVE) > 0)
		locks |= GP_LOCK_CAPS;
	if (xkb_state_mod_name_is_active(d->xkb_state, XKB_MOD_NAME_NUM, XKB_STATE_MODS_EFFECTIVE) > 0)
		locks |= GP_LOCK_NUM;
	if (xkb_state_mod_name_is_active(d->xkb_state, "Mod5", XKB_STATE_MODS_EFFECTIVE) > 0)
		locks |= GP_LOCK_ALTGR;
	gp_event *ev = push(d, GP_EV_MODIFIERS, NULL);
	ev->u0 = mods;
	ev->u1 = locks;
}
static void keyboard_repeat(void *data, struct wl_keyboard *k, int32_t rate, int32_t delay) {
	gp_display *d = data;
	gp_event *ev = push(d, GP_EV_REPEAT_INFO, NULL);
	ev->i0 = rate;
	ev->i1 = delay;
}
static const struct wl_keyboard_listener keyboard_listener = {
    .keymap = keyboard_keymap,
    .enter = keyboard_enter,
    .leave = keyboard_leave,
    .key = keyboard_key,
    .modifiers = keyboard_modifiers,
    .repeat_info = keyboard_repeat,
};

// ------------------------------------------------------------------ seat --

static void seat_capabilities(void *data, struct wl_seat *seat, uint32_t caps) {
	gp_display *d = data;
	int has_pointer = caps & WL_SEAT_CAPABILITY_POINTER;
	int has_keyboard = caps & WL_SEAT_CAPABILITY_KEYBOARD;
	if (has_pointer && !d->pointer) {
		d->pointer = wl_seat_get_pointer(seat);
		wl_pointer_add_listener(d->pointer, &pointer_listener, d);
		if (d->cursor_manager) {
			d->cursor_device = wp_cursor_shape_manager_v1_get_pointer(d->cursor_manager, d->pointer);
		}
	} else if (!has_pointer && d->pointer) {
		if (d->cursor_device) {
			wp_cursor_shape_device_v1_destroy(d->cursor_device);
			d->cursor_device = NULL;
		}
		gp_window *locked = d->lock_window;
		d->pointer_focus = NULL;
		unlock_pointer(d);
		if (locked) push(d, GP_EV_POINTER_UNLOCKED, locked);
		wl_pointer_release(d->pointer);
		d->pointer = NULL;
		d->pointer_focus = NULL;
	}
	if (has_keyboard && !d->keyboard) {
		d->keyboard = wl_seat_get_keyboard(seat);
		wl_keyboard_add_listener(d->keyboard, &keyboard_listener, d);
	} else if (!has_keyboard && d->keyboard) {
		wl_keyboard_release(d->keyboard);
		d->keyboard = NULL;
		d->keyboard_focus = NULL;
	}
}
static void seat_name(void *data, struct wl_seat *seat, const char *name) {}
static const struct wl_seat_listener seat_listener = {.capabilities = seat_capabilities, .name = seat_name};

// ------------------------------------------------------------- clipboard --

typedef struct {
	int utf8, plain, uris;
	char *types; // all, a line each
} offer_info;

static void free_info(offer_info *info) {
	if (info) free(info->types);
	free(info);
}
static void add_line(char **to, const char *s) {
	size_t had = *to ? strlen(*to) : 0, n = strlen(s);
	if (had + n > 1 << 16) return; // (a great many types)
	*to = realloc(*to, had + n + 2);
	memcpy(*to + had, s, n);
	(*to)[had + n] = '\n';
	(*to)[had + n + 1] = 0;
}

static char *read_all(gp_display *d, int fd, int *len, int wait);

static const char *text_mimes[] = {"text/plain;charset=utf-8", "UTF8_STRING", "text/plain", "TEXT", "STRING"};

static void offer_offer(void *data, struct wl_data_offer *o, const char *mime) {
	offer_info *info = data;
	add_line(&info->types, mime);
	if (strcmp(mime, "text/plain;charset=utf-8") == 0 || strcmp(mime, "UTF8_STRING") == 0) {
		info->utf8 = 1;
	} else if (strcmp(mime, "text/plain") == 0 || strcmp(mime, "TEXT") == 0 || strcmp(mime, "STRING") == 0) {
		info->plain = 1;
	} else if (strcmp(mime, "text/uri-list") == 0) {
		info->uris = 1;
	}
}
static void offer_actions(void *data, struct wl_data_offer *o, uint32_t actions) {}
static void offer_action(void *data, struct wl_data_offer *o, uint32_t action) {}
static const struct wl_data_offer_listener offer_listener = {
    .offer = offer_offer, .source_actions = offer_actions, .action = offer_action};

static void destroy_offer(struct wl_data_offer *o) {
	if (o) {
		free_info(wl_data_offer_get_user_data(o));
		wl_data_offer_destroy(o);
	}
}

static void device_data_offer(void *data, struct wl_data_device *dev, struct wl_data_offer *o) {
	wl_data_offer_add_listener(o, &offer_listener, calloc(1, sizeof(offer_info)));
}
// Drag and drop, receiving: files (text/uri-list) or text, copied.
static const char *dnd_mime(int kind, offer_info *info) {
	if (kind == GP_DND_FILES) return "text/uri-list";
	return info->utf8 ? "text/plain;charset=utf-8" : "text/plain";
}
static gp_event *push_dnd(gp_display *d, int what, double x, double y) {
	if (!d->dnd_window) return NULL;
	gp_event *ev = push(d, GP_EV_DND, d->dnd_window);
	ev->u0 = what, ev->i0 = d->dnd_kind, ev->d0 = x, ev->d1 = y;
	return ev;
}
static void device_enter(void *data, struct wl_data_device *dev, uint32_t serial, struct wl_surface *s,
                         wl_fixed_t x, wl_fixed_t y, struct wl_data_offer *o) {
	gp_display *d = data;
	if (d->dnd_offer != o) destroy_offer(d->dnd_offer);
	d->dnd_offer = o;
	d->dnd_window = window_of(d, s);
	d->dnd_serial = serial, d->dnd_refused = 0;
	d->dnd_kind = 0;
	offer_info *info = o ? wl_data_offer_get_user_data(o) : NULL;
	if (info && info->uris) {
		d->dnd_kind = GP_DND_FILES;
	} else if (info && (info->utf8 || info->plain)) {
		d->dnd_kind = GP_DND_TEXT;
	}
	if (!o || !d->dnd_window) return;
	if (d->dnd_kind) {
		wl_data_offer_accept(o, serial, dnd_mime(d->dnd_kind, info));
		if (wl_data_offer_get_version(o) >= 3) {
			wl_data_offer_set_actions(o, WL_DATA_DEVICE_MANAGER_DND_ACTION_COPY, WL_DATA_DEVICE_MANAGER_DND_ACTION_COPY);
		}
	} else {
		wl_data_offer_accept(o, serial, NULL);
	}
	// Which files they are, if their owner says so promptly: a page is told
	// what types they are before they're dropped.
	char *uris = NULL;
	int fds[2], len = 0;
	if (d->dnd_kind == GP_DND_FILES && d->drag_source) {
		uris = calloc(1, d->drag_uris_len + 1);
		if (d->drag_uris_len > 0) memcpy(uris, d->drag_uris, d->drag_uris_len);
	} else if (d->dnd_kind == GP_DND_FILES && pipe2(fds, O_CLOEXEC) == 0) {
		wl_data_offer_receive(o, dnd_mime(d->dnd_kind, info), fds[1]);
		close(fds[1]);
		uris = read_all(d, fds[0], &len, 150);
	}
	gp_event *ev = push_dnd(d, GP_DND_ENTER, wl_fixed_to_double(x), wl_fixed_to_double(y));
	ev->s0 = uris; // the receiver frees it
}
// gp_answer_drop says whether what's dragged over us would be taken where
// it is.
void gp_answer_drop(gp_display *d, int ok) {
	struct wl_data_offer *o = d->dnd_offer;
	if (!o || !d->dnd_window || !d->dnd_kind || d->dnd_refused == !ok) return;
	d->dnd_refused = !ok;
	wl_data_offer_accept(o, d->dnd_serial, ok ? dnd_mime(d->dnd_kind, wl_data_offer_get_user_data(o)) : NULL);
	if (wl_data_offer_get_version(o) >= 3) {
		int a = ok ? WL_DATA_DEVICE_MANAGER_DND_ACTION_COPY : WL_DATA_DEVICE_MANAGER_DND_ACTION_NONE;
		wl_data_offer_set_actions(o, a, a);
	}
}
static void device_leave(void *data, struct wl_data_device *dev) {
	gp_display *d = data;
	push_dnd(d, GP_DND_LEAVE, 0, 0);
	destroy_offer(d->dnd_offer);
	d->dnd_offer = NULL;
	d->dnd_window = NULL;
}
static void device_motion(void *data, struct wl_data_device *dev, uint32_t time, wl_fixed_t x, wl_fixed_t y) {
	gp_display *d = data;
	push_dnd(d, GP_DND_MOTION, wl_fixed_to_double(x), wl_fixed_to_double(y));
}
static void device_drop(void *data, struct wl_data_device *dev) {
	gp_display *d = data;
	struct wl_data_offer *o = d->dnd_offer;
	if (!o || !d->dnd_window || !d->dnd_kind) return;
	offer_info *info = wl_data_offer_get_user_data(o);
	int fds[2];
	char *text = NULL;
	int len = 0;
	if (d->drag_source) {
		// Our own drag (a seat has one at a time), dropped on us: its
		// data is here. Asking for it would wait on ourselves to send it.
		const char *src = d->dnd_kind == GP_DND_FILES ? d->drag_uris : d->drag_text;
		len = d->dnd_kind == GP_DND_FILES ? d->drag_uris_len : d->drag_text_len;
		text = malloc(len + 1);
		if (len > 0) memcpy(text, src, len);
		text[len] = 0;
	} else if (pipe2(fds, O_CLOEXEC) == 0) {
		wl_data_offer_receive(o, dnd_mime(d->dnd_kind, info), fds[1]);
		close(fds[1]);
		text = read_all(d, fds[0], &len, 1000);
	}
	// (Refused just now, as it was dropped, it can't be said to be done.)
	if (wl_data_offer_get_version(o) >= 3 && !d->dnd_refused) wl_data_offer_finish(o);
	gp_event *ev = push(d, GP_EV_DND, d->dnd_window);
	ev->u0 = GP_DND_DROP, ev->i0 = d->dnd_kind, ev->s0 = text; // the receiver frees it
	destroy_offer(o);
	d->dnd_offer = NULL;
	d->dnd_window = NULL; // a leave may follow: nothing to say then
}
static void device_selection(void *data, struct wl_data_device *dev, struct wl_data_offer *o) {
	gp_display *d = data;
	if (d->selection_offer != o) {
		destroy_offer(d->selection_offer);
	}
	d->selection_offer = o;
}
static const struct wl_data_device_listener device_listener = {
    .data_offer = device_data_offer, .enter = device_enter, .leave = device_leave,
    .motion = device_motion, .drop = device_drop, .selection = device_selection};

static void write_all(int fd, const char *text, int len) {
	int off = 0;
	while (off < len) {
		ssize_t n = write(fd, text + off, len - off);
		if (n < 0 && errno == EINTR) continue;
		if (n <= 0) break;
		off += n;
	}
	close(fd);
}

// is_text says whether mime is one of text's names.
static int is_text(const char *mime) {
	for (size_t i = 0; i < sizeof(text_mimes) / sizeof(text_mimes[0]); i++) {
		if (strcmp(mime, text_mimes[i]) == 0) return 1;
	}
	return 0;
}
static clip_item *find_clip(gp_display *d, const char *mime) {
	for (int i = 0; i < d->nclips; i++) {
		if (strcmp(d->clips[i].mime, mime) == 0 || (is_text(mime) && is_text(d->clips[i].mime))) return &d->clips[i];
	}
	return NULL;
}
static void source_target(void *data, struct wl_data_source *s, const char *mime) {}
static void source_send(void *data, struct wl_data_source *s, const char *mime, int32_t fd) {
	clip_item *it = find_clip(data, mime);
	if (it) {
		write_all(fd, it->data, it->len);
	} else {
		close(fd);
	}
}
static void clear_source(gp_display *d) {
	if (d->source) wl_data_source_destroy(d->source);
	d->source = NULL;
	for (int i = 0; i < d->nclips; i++) free(d->clips[i].mime), free(d->clips[i].data);
	d->nclips = 0;
}
static void source_cancelled(void *data, struct wl_data_source *s) {
	gp_display *d = data;
	if (d->source == s) {
		clear_source(d);
	} else {
		wl_data_source_destroy(s);
	}
}
static void source_dnd_drop(void *data, struct wl_data_source *s) {}
static void source_dnd_finished(void *data, struct wl_data_source *s) {}
static void source_action(void *data, struct wl_data_source *s, uint32_t a) {}
static const struct wl_data_source_listener source_listener = {
    .target = source_target, .send = source_send, .cancelled = source_cancelled,
    .dnd_drop_performed = source_dnd_drop, .dnd_finished = source_dnd_finished, .action = source_action};

// A drag out: the files as a URI list, and as text (or the text); its
// end is a GP_EV_DRAGOUT (i0: dropped, and taken).
static void clear_drag(gp_display *d) {
	if (d->drag_icon_vp) wp_viewport_destroy(d->drag_icon_vp);
	if (d->drag_icon) wl_surface_destroy(d->drag_icon);
	if (d->drag_icon_buf) wl_buffer_destroy(d->drag_icon_buf);
	d->drag_icon_vp = NULL, d->drag_icon = NULL, d->drag_icon_buf = NULL;
	if (d->drag_source) wl_data_source_destroy(d->drag_source);
	d->drag_source = NULL;
	d->drag_window = NULL;
	free(d->drag_uris);
	free(d->drag_text);
	d->drag_uris = d->drag_text = NULL;
	d->drag_uris_len = d->drag_text_len = 0;
}
static void drag_send(void *data, struct wl_data_source *s, const char *mime, int32_t fd) {
	gp_display *d = data;
	if (s != d->drag_source) {
		close(fd);
	} else if (strcmp(mime, "text/uri-list") == 0) {
		write_all(fd, d->drag_uris, d->drag_uris_len);
	} else {
		write_all(fd, d->drag_text, d->drag_text_len);
	}
}
static void drag_over(gp_display *d, struct wl_data_source *s, int done) {
	if (s != d->drag_source) {
		wl_data_source_destroy(s);
		return;
	}
	if (d->drag_window) {
		gp_event *ev = push(d, GP_EV_DRAGOUT, d->drag_window);
		ev->i0 = done;
	}
	clear_drag(d);
}
static void drag_target(void *data, struct wl_data_source *s, const char *mime) {}
static void drag_cancelled(void *data, struct wl_data_source *s) { drag_over(data, s, 0); }
static void drag_dropped(void *data, struct wl_data_source *s) {}
static void drag_finished(void *data, struct wl_data_source *s) { drag_over(data, s, 1); }
static void drag_action(void *data, struct wl_data_source *s, uint32_t a) {}
static const struct wl_data_source_listener drag_listener = {
    .target = drag_target, .send = drag_send, .cancelled = drag_cancelled,
    .dnd_drop_performed = drag_dropped, .dnd_finished = drag_finished, .action = drag_action};

int gp_start_drag(gp_window *w, const char *uris, int ulen, const char *text, int tlen) {
	gp_display *d = w->d;
	if (!d->data_device || !d->input_serial) return 0;
	clear_drag(d);
	d->drag_source = wl_data_device_manager_create_data_source(d->data_manager);
	wl_data_source_add_listener(d->drag_source, &drag_listener, d);
	if (ulen > 0) {
		d->drag_uris = malloc(ulen);
		memcpy(d->drag_uris, uris, ulen);
		d->drag_uris_len = ulen;
		wl_data_source_offer(d->drag_source, "text/uri-list");
	}
	d->drag_text = malloc(tlen > 0 ? tlen : 1);
	memcpy(d->drag_text, text, tlen);
	d->drag_text_len = tlen;
	for (size_t i = 0; i < sizeof(text_mimes) / sizeof(text_mimes[0]); i++) {
		wl_data_source_offer(d->drag_source, text_mimes[i]);
	}
	if (wl_data_source_get_version(d->drag_source) >= 3) {
		wl_data_source_set_actions(d->drag_source, WL_DATA_DEVICE_MANAGER_DND_ACTION_COPY);
	}
	d->drag_window = w;
	// From the press held now, with a surface for its picture: drawn by
	// the next frame (gp_set_drag_icon); till then, the pointer alone.
	if (d->shm) d->drag_icon = wl_compositor_create_surface(d->compositor);
	wl_data_device_start_drag(d->data_device, d->drag_source, w->surface, d->drag_icon, d->input_serial);
	wl_display_flush(d->display);
	return 1;
}

// shm_picture is a buffer of pix (RGBA, premultiplied, top row first), or
// NULL.
static struct wl_buffer *shm_picture(gp_display *d, const unsigned char *pix, int w, int h) {
	int stride = w * 4, size = stride * h;
	int fd = memfd_create("zeropoint-picture", MFD_CLOEXEC);
	if (fd < 0) return NULL;
	if (ftruncate(fd, size) < 0) {
		close(fd);
		return NULL;
	}
	unsigned char *m = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
	if (m == MAP_FAILED) {
		close(fd);
		return NULL;
	}
	for (int i = 0; i < w * h; i++) { // ARGB8888, as bytes B, G, R, A
		m[i * 4 + 0] = pix[i * 4 + 2];
		m[i * 4 + 1] = pix[i * 4 + 1];
		m[i * 4 + 2] = pix[i * 4 + 0];
		m[i * 4 + 3] = pix[i * 4 + 3];
	}
	munmap(m, size);
	struct wl_shm_pool *pool = wl_shm_create_pool(d->shm, fd, size);
	struct wl_buffer *b = wl_shm_pool_create_buffer(pool, 0, w, h, stride, WL_SHM_FORMAT_ARGB8888);
	wl_shm_pool_destroy(pool);
	close(fd);
	return b;
}

// gp_set_drag_icon shows pix (RGBA, premultiplied, top row first), w×h
// physical pixels at scale, as the drag's picture, the pointer at hx, hy
// in it.
int gp_set_drag_icon(gp_display *d, const unsigned char *pix, int w, int h, int hx, int hy, double scale) {
	if (!d->drag_icon || d->drag_icon_buf || w <= 0 || h <= 0) return 0;
	if (!(d->drag_icon_buf = shm_picture(d, pix, w, h))) return 0;
	if (scale < 1) scale = 1;
	int lw = (int)(w / scale + 0.5), lh = (int)(h / scale + 0.5);
	int lx = (int)(hx / scale + 0.5), ly = (int)(hy / scale + 0.5);
	struct wl_surface *s = d->drag_icon;
	if (d->viewporter) {
		d->drag_icon_vp = wp_viewporter_get_viewport(d->viewporter, s);
		wp_viewport_set_destination(d->drag_icon_vp, lw, lh);
	} else {
		wl_surface_set_buffer_scale(s, (int)scale);
	}
	if (wl_surface_get_version(s) >= 5) {
		wl_surface_offset(s, -lx, -ly);
		wl_surface_attach(s, d->drag_icon_buf, 0, 0);
	} else {
		wl_surface_attach(s, d->drag_icon_buf, -lx, -ly);
	}
	wl_surface_damage(s, 0, 0, lw, lh);
	wl_surface_commit(s);
	wl_display_flush(d->display);
	return 1;
}

static void setup_data_device(gp_display *d) {
	if (d->data_manager && d->seat && !d->data_device) {
		d->data_device = wl_data_device_manager_get_data_device(d->data_manager, d->seat);
		wl_data_device_add_listener(d->data_device, &device_listener, d);
	}
}

// ------------------------------------------------------- primary selection --

static void poffer_offer(void *data, struct zwp_primary_selection_offer_v1 *o, const char *mime) {
	offer_offer(data, NULL, mime);
}
static const struct zwp_primary_selection_offer_v1_listener poffer_listener = {.offer = poffer_offer};

static void destroy_poffer(struct zwp_primary_selection_offer_v1 *o) {
	if (o) {
		free_info(zwp_primary_selection_offer_v1_get_user_data(o));
		zwp_primary_selection_offer_v1_destroy(o);
	}
}
static void pdevice_data_offer(void *data, struct zwp_primary_selection_device_v1 *dev,
                               struct zwp_primary_selection_offer_v1 *o) {
	zwp_primary_selection_offer_v1_add_listener(o, &poffer_listener, calloc(1, sizeof(offer_info)));
}
static void pdevice_selection(void *data, struct zwp_primary_selection_device_v1 *dev,
                              struct zwp_primary_selection_offer_v1 *o) {
	gp_display *d = data;
	if (d->primary_offer != o) {
		destroy_poffer(d->primary_offer);
	}
	d->primary_offer = o;
}
static const struct zwp_primary_selection_device_v1_listener pdevice_listener = {
    .data_offer = pdevice_data_offer, .selection = pdevice_selection};

static void clear_psource(gp_display *d) {
	if (d->primary_source) zwp_primary_selection_source_v1_destroy(d->primary_source);
	d->primary_source = NULL;
	free(d->primary_text);
	d->primary_text = NULL;
	d->primary_len = 0;
}
static void psource_send(void *data, struct zwp_primary_selection_source_v1 *s, const char *mime, int32_t fd) {
	gp_display *d = data;
	write_all(fd, d->primary_text, d->primary_len);
}
static void psource_cancelled(void *data, struct zwp_primary_selection_source_v1 *s) {
	gp_display *d = data;
	if (d->primary_source == s) {
		clear_psource(d);
	} else {
		zwp_primary_selection_source_v1_destroy(s);
	}
}
static const struct zwp_primary_selection_source_v1_listener psource_listener = {
    .send = psource_send, .cancelled = psource_cancelled};

static void setup_primary_device(gp_display *d) {
	if (d->primary_manager && d->seat && !d->primary_device) {
		d->primary_device = zwp_primary_selection_device_manager_v1_get_device(d->primary_manager, d->seat);
		zwp_primary_selection_device_v1_add_listener(d->primary_device, &pdevice_listener, d);
	}
}

// --------------------------------------------------------- set / get text --

void gp_set_clipboard(gp_display *d, int primary, const char *text, int len) {
	if (primary) {
		if (!d->primary_device) return;
		clear_psource(d);
		d->primary_text = malloc(len > 0 ? len : 1);
		memcpy(d->primary_text, text, len);
		d->primary_len = len;
		d->primary_source = zwp_primary_selection_device_manager_v1_create_source(d->primary_manager);
		zwp_primary_selection_source_v1_add_listener(d->primary_source, &psource_listener, d);
		for (size_t i = 0; i < sizeof(text_mimes) / sizeof(text_mimes[0]); i++) {
			zwp_primary_selection_source_v1_offer(d->primary_source, text_mimes[i]);
		}
		zwp_primary_selection_device_v1_set_selection(d->primary_device, d->primary_source, d->select_serial);
		wl_display_flush(d->display);
		return;
	}
	gp_set_clipboard_data(d, "text/plain", text, len);
}

// gp_set_clipboard_data puts len bytes of type mime (an image/png, say)
// on the clipboard.
void gp_set_clipboard_data(gp_display *d, const char *mime, const char *data, int len) {
	gp_clipboard_begin(d);
	gp_clipboard_add(d, mime, data, len);
	gp_clipboard_commit(d);
}

void gp_clipboard_begin(gp_display *d) {
	if (d->data_device) clear_source(d);
}
void gp_clipboard_add(gp_display *d, const char *mime, const char *data, int len) {
	if (!d->data_device || d->nclips == CLIP_MAX) return;
	clip_item *it = &d->clips[d->nclips++];
	it->mime = strdup(mime);
	it->data = malloc(len > 0 ? len : 1);
	if (len > 0) memcpy(it->data, data, len);
	it->len = len;
}
void gp_clipboard_commit(gp_display *d) {
	if (!d->data_device) return;
	d->source = wl_data_device_manager_create_data_source(d->data_manager);
	wl_data_source_add_listener(d->source, &source_listener, d);
	for (int i = 0; i < d->nclips; i++) {
		if (is_text(d->clips[i].mime)) {
			for (size_t j = 0; j < sizeof(text_mimes) / sizeof(text_mimes[0]); j++) wl_data_source_offer(d->source, text_mimes[j]);
		} else {
			wl_data_source_offer(d->source, d->clips[i].mime);
		}
	}
	wl_data_device_set_selection(d->data_device, d->source, d->select_serial);
	wl_display_flush(d->display);
}

static char *copy_text(const char *text, int len, int *out_len) {
	char *out = malloc(len + 1);
	memcpy(out, text, len);
	out[len] = 0;
	*out_len = len;
	return out;
}

// read_all reads fd to the end (giving up if the sender stalls for a
// second) and closes it.
// read_all is what another client writes to fd, given up on once it's
// written nothing for wait ms.
static char *read_all(gp_display *d, int fd, int *len, int wait) {
	wl_display_flush(d->display);
	int cap = 4096, n = 0;
	char *out = malloc(cap);
	for (;;) {
		struct pollfd p = {.fd = fd, .events = POLLIN};
		int r = poll(&p, 1, wait);
		if (r < 0 && errno == EINTR) continue;
		if (r <= 0) break; // the other client is stuck: give up
		if (n + 4096 > cap) {
			cap *= 2;
			out = realloc(out, cap);
		}
		ssize_t got = read(fd, out + n, cap - n - 1);
		if (got < 0 && errno == EINTR) continue;
		if (got <= 0) break;
		n += got;
	}
	close(fd);
	out[n] = 0;
	*len = n;
	return out;
}

char *gp_get_clipboard(gp_display *d, int primary, int *len) {
	*len = 0;
	// Ours: no need to ask the compositor.
	if (primary && d->primary_source) return copy_text(d->primary_text, d->primary_len, len);
	if (!primary && d->source) {
		clip_item *it = find_clip(d, "text/plain");
		return it ? copy_text(it->data, it->len, len) : NULL;
	}
	offer_info *info = NULL;
	if (primary && d->primary_offer) {
		info = zwp_primary_selection_offer_v1_get_user_data(d->primary_offer);
	} else if (!primary && d->selection_offer) {
		info = wl_data_offer_get_user_data(d->selection_offer);
	}
	if (!info) {
		return NULL;
	}
	const char *mime = info->utf8 ? "text/plain;charset=utf-8" : info->plain ? "text/plain" : NULL;
	if (!mime) {
		return NULL;
	}
	int fds[2];
	if (pipe2(fds, O_CLOEXEC) < 0) {
		return NULL;
	}
	if (primary) {
		zwp_primary_selection_offer_v1_receive(d->primary_offer, mime, fds[1]);
	} else {
		wl_data_offer_receive(d->selection_offer, mime, fds[1]);
	}
	close(fds[1]);
	return read_all(d, fds[0], len, 1000);
}

char *gp_clipboard_types(gp_display *d) {
	char *out = NULL;
	if (d->source) {
		for (int i = 0; i < d->nclips; i++) add_line(&out, d->clips[i].mime);
	} else if (d->selection_offer) {
		offer_info *info = wl_data_offer_get_user_data(d->selection_offer);
		if (info && info->types) out = strdup(info->types);
	}
	return out;
}

char *gp_clipboard_get(gp_display *d, const char *mime, int *len) {
	*len = 0;
	if (d->source) {
		clip_item *it = find_clip(d, mime);
		return it ? copy_text(it->data, it->len, len) : NULL;
	}
	int fds[2];
	if (!d->selection_offer || pipe2(fds, O_CLOEXEC) < 0) return NULL;
	wl_data_offer_receive(d->selection_offer, mime, fds[1]);
	close(fds[1]);
	return read_all(d, fds[0], len, 2000); // (a picture may be made as it's asked for)
}

int gp_has_primary_selection(gp_display *d) { return d->primary_device != NULL; }

// ------------------------------------------------------------ text input --
//
// text-input-v3 connects focused text fields to the input method (IME):
// the client says where the field is and what's around the caret; the
// input method sends composition (preedit) text, committed text and
// deletions, applied together on done.

static void ti_enter(void *data, struct zwp_text_input_v3 *ti, struct wl_surface *s) {
	gp_display *d = data;
	d->ti_window = window_of(d, s);
	d->ti_enabled = 0; // the client enables it again for the new surface
	if (d->ti_window) push(d, GP_EV_TEXT_INPUT_ENTER, d->ti_window);
}
static void ti_leave(void *data, struct zwp_text_input_v3 *ti, struct wl_surface *s) {
	gp_display *d = data;
	if (d->ti_enabled) {
		zwp_text_input_v3_disable(ti);
		zwp_text_input_v3_commit(ti);
		d->ti_serial++;
	}
	if (d->ti_window) push(d, GP_EV_TEXT_INPUT_LEAVE, d->ti_window);
	d->ti_window = NULL;
	d->ti_enabled = 0;
}
static void ti_preedit(void *data, struct zwp_text_input_v3 *ti, const char *text, int32_t begin, int32_t end) {
	gp_display *d = data;
	free(d->ti_preedit);
	d->ti_preedit = text ? strdup(text) : NULL;
	d->ti_pre_begin = begin, d->ti_pre_end = end;
}
static void ti_commit_string(void *data, struct zwp_text_input_v3 *ti, const char *text) {
	gp_display *d = data;
	free(d->ti_commit);
	d->ti_commit = text ? strdup(text) : NULL;
}
static void ti_delete(void *data, struct zwp_text_input_v3 *ti, uint32_t before, uint32_t after) {
	gp_display *d = data;
	d->ti_del_before = before, d->ti_del_after = after;
}
static void ti_done(void *data, struct zwp_text_input_v3 *ti, uint32_t serial) {
	gp_display *d = data;
	if (d->ti_window) {
		gp_event *ev = push(d, GP_EV_IME, d->ti_window);
		ev->s0 = d->ti_preedit, ev->s1 = d->ti_commit; // the receiver frees them
		ev->i0 = d->ti_pre_begin, ev->i1 = d->ti_pre_end;
		ev->u0 = d->ti_del_before, ev->u1 = d->ti_del_after;
	} else {
		free(d->ti_preedit);
		free(d->ti_commit);
	}
	d->ti_preedit = d->ti_commit = NULL;
	d->ti_pre_begin = d->ti_pre_end = 0;
	d->ti_del_before = d->ti_del_after = 0;
}
static const struct zwp_text_input_v3_listener ti_listener = {
    .enter = ti_enter, .leave = ti_leave, .preedit_string = ti_preedit,
    .commit_string = ti_commit_string, .delete_surrounding_text = ti_delete, .done = ti_done};

static void setup_text_input(gp_display *d) {
	if (d->ti_manager && d->seat && !d->text_input) {
		d->text_input = zwp_text_input_manager_v3_get_text_input(d->ti_manager, d->seat);
		zwp_text_input_v3_add_listener(d->text_input, &ti_listener, d);
	}
}

void gp_text_input_set(gp_window *w, int enabled, const char *text, int cursor, int anchor, int cause,
                       int hint, int purpose, int x, int y, int cw, int ch) {
	gp_display *d = w->d;
	struct zwp_text_input_v3 *ti = d->text_input;
	if (!ti || d->ti_window != w) return;
	if (!enabled) {
		if (d->ti_enabled) {
			zwp_text_input_v3_disable(ti);
			zwp_text_input_v3_commit(ti);
			d->ti_serial++;
			d->ti_enabled = 0;
			wl_display_flush(d->display);
		}
		return;
	}
	if (!d->ti_enabled) {
		zwp_text_input_v3_enable(ti);
		d->ti_enabled = 1;
	}
	zwp_text_input_v3_set_surrounding_text(ti, text, cursor, anchor);
	zwp_text_input_v3_set_text_change_cause(ti, cause ? ZWP_TEXT_INPUT_V3_CHANGE_CAUSE_INPUT_METHOD
	                                                  : ZWP_TEXT_INPUT_V3_CHANGE_CAUSE_OTHER);
	zwp_text_input_v3_set_content_type(ti, hint, purpose);
	zwp_text_input_v3_set_cursor_rectangle(ti, x, y, cw, ch);
	zwp_text_input_v3_commit(ti);
	d->ti_serial++;
	wl_display_flush(d->display);
}

int gp_has_text_input(gp_display *d) { return d->text_input != NULL; }

// -------------------------------------------------------------- registry --

static void bg_capabilities(void *data, struct ext_background_effect_manager_v1 *m, uint32_t flags) {
	gp_display *d = data;
	d->bg_caps = flags;
}
static const struct ext_background_effect_manager_v1_listener bg_listener = {bg_capabilities};

// ---------------------------------------------------------------- outputs --

static gp_output *output_of(gp_display *d, struct wl_output *o) {
	for (int i = 0; i < d->noutputs; i++) {
		if (d->outputs[i].o == o) return &d->outputs[i];
	}
	return NULL;
}
static void output_geometry(void *data, struct wl_output *o, int32_t x, int32_t y, int32_t pw, int32_t ph,
                            int32_t subpixel, const char *make, const char *model, int32_t transform) {
	gp_output *out = output_of(data, o);
	if (!out) return;
	out->transform = transform;
	if (!out->xo) {
		out->x = x;
		out->y = y;
	}
}
static void output_mode(void *data, struct wl_output *o, uint32_t flags, int32_t w, int32_t h, int32_t refresh) {
	gp_output *out = output_of(data, o);
	if (out && (flags & WL_OUTPUT_MODE_CURRENT)) {
		out->px_w = w;
		out->px_h = h;
	}
}
static void output_done(void *data, struct wl_output *o) {}
static void output_scale(void *data, struct wl_output *o, int32_t factor) {
	gp_output *out = output_of(data, o);
	if (out && factor > 0) out->scale = factor;
}
static const struct wl_output_listener output_listener = {
    .geometry = output_geometry, .mode = output_mode, .done = output_done, .scale = output_scale};

static void xdg_output_position(void *data, struct zxdg_output_v1 *xo, int32_t x, int32_t y) {
	gp_display *d = data;
	for (int i = 0; i < d->noutputs; i++) {
		if (d->outputs[i].xo == xo) {
			d->outputs[i].x = x;
			d->outputs[i].y = y;
		}
	}
}
static void xdg_output_size(void *data, struct zxdg_output_v1 *xo, int32_t w, int32_t h) {
	gp_display *d = data;
	for (int i = 0; i < d->noutputs; i++) {
		if (d->outputs[i].xo == xo) {
			d->outputs[i].lw = w;
			d->outputs[i].lh = h;
		}
	}
}
static void xdg_output_done(void *data, struct zxdg_output_v1 *xo) {}
static void xdg_output_name(void *data, struct zxdg_output_v1 *xo, const char *name) {
	gp_display *d = data;
	for (int i = 0; i < d->noutputs; i++) {
		if (d->outputs[i].xo == xo) snprintf(d->outputs[i].label, sizeof(d->outputs[i].label), "%s", name);
	}
}
static void xdg_output_description(void *data, struct zxdg_output_v1 *xo, const char *desc) {}
static const struct zxdg_output_v1_listener xdg_output_listener = {
    .logical_position = xdg_output_position, .logical_size = xdg_output_size, .done = xdg_output_done,
    .name = xdg_output_name, .description = xdg_output_description};

static void output_watch_logical(gp_display *d, gp_output *out) {
	if (!d->xdg_output_manager || out->xo) return;
	out->xo = zxdg_output_manager_v1_get_xdg_output(d->xdg_output_manager, out->o);
	zxdg_output_v1_add_listener(out->xo, &xdg_output_listener, d);
}

static int output_size(gp_output *out, int *sw, int *sh) {
	if (out->lw > 0 && out->lh > 0) {
		*sw = out->lw;
		*sh = out->lh;
		return 1;
	}
	if (out->px_w <= 0 || out->px_h <= 0) return 0;
	int s = out->scale > 0 ? out->scale : 1;
	int turned = out->transform & 1; // (90 or 270: the mode's sideways)
	*sw = (turned ? out->px_h : out->px_w) / s;
	*sh = (turned ? out->px_w : out->px_h) / s;
	return 1;
}

int gp_output_at(gp_display *d, int i, int *x, int *y, int *w, int *h, const char **name) {
	if (i >= d->noutputs) return 0;
	gp_output *out = &d->outputs[i];
	*x = out->x;
	*y = out->y;
	*w = *h = 0;
	output_size(out, w, h);
	*name = out->label;
	return 1;
}

// gp_window_screen gives the size, in logical pixels, of the monitor w is
// on (or the first, before it's entered one), and how many there are. It
// reports 0 when there's none known yet.
int gp_window_screen(gp_window *w, int *sw, int *sh, int *count) {
	gp_display *d = w->d;
	*count = d->noutputs;
	gp_output *out = w->on ? output_of(d, w->on) : NULL;
	if (!out && d->noutputs > 0) out = &d->outputs[0];
	if (!out) return 0;
	return output_size(out, sw, sh);
}

static void registry_global(void *data, struct wl_registry *r, uint32_t name, const char *iface, uint32_t version) {
	gp_display *d = data;
	if (strcmp(iface, wl_output_interface.name) == 0 && d->noutputs < GP_MAX_OUTPUTS && version >= 2) {
		gp_output *out = &d->outputs[d->noutputs++];
		memset(out, 0, sizeof *out);
		out->name = name;
		out->scale = 1;
		out->o = wl_registry_bind(r, name, &wl_output_interface, 2);
		wl_output_add_listener(out->o, &output_listener, d);
		output_watch_logical(d, out);
		return;
	}
	if (strcmp(iface, zxdg_output_manager_v1_interface.name) == 0) {
		d->xdg_output_manager = wl_registry_bind(r, name, &zxdg_output_manager_v1_interface, MIN(version, 3));
		for (int i = 0; i < d->noutputs; i++) output_watch_logical(d, &d->outputs[i]);
		return;
	}
	if (strncmp(iface, "org_kde_kwin_", 13) == 0 || strcmp(iface, "kde_output_device_v2") == 0) d->kwin = 1;
	if (strcmp(iface, wl_compositor_interface.name) == 0) {
		d->compositor_version = MIN(version, 6);
		d->compositor = wl_registry_bind(r, name, &wl_compositor_interface, d->compositor_version);
	} else if (strcmp(iface, xdg_wm_base_interface.name) == 0) {
		d->wm_version = MIN(version, 6);
		d->wm_base = wl_registry_bind(r, name, &xdg_wm_base_interface, d->wm_version);
		xdg_wm_base_add_listener(d->wm_base, &wm_listener, d);
	} else if (strcmp(iface, wl_seat_interface.name) == 0 && !d->seat) {
		d->seat_version = MIN(version, 5);
		d->seat = wl_registry_bind(r, name, &wl_seat_interface, d->seat_version);
		wl_seat_add_listener(d->seat, &seat_listener, d);
	} else if (strcmp(iface, zxdg_decoration_manager_v1_interface.name) == 0) {
		d->deco_manager = wl_registry_bind(r, name, &zxdg_decoration_manager_v1_interface, 1);
	} else if (strcmp(iface, wl_shm_interface.name) == 0) {
		d->shm = wl_registry_bind(r, name, &wl_shm_interface, 1);
	} else if (strcmp(iface, wp_viewporter_interface.name) == 0) {
		d->viewporter = wl_registry_bind(r, name, &wp_viewporter_interface, 1);
	} else if (strcmp(iface, wp_fractional_scale_manager_v1_interface.name) == 0) {
		d->fractional_manager = wl_registry_bind(r, name, &wp_fractional_scale_manager_v1_interface, 1);
	} else if (strcmp(iface, zwp_text_input_manager_v3_interface.name) == 0) {
		d->ti_manager = wl_registry_bind(r, name, &zwp_text_input_manager_v3_interface, 1);
	} else if (strcmp(iface, zwp_primary_selection_device_manager_v1_interface.name) == 0) {
		d->primary_manager = wl_registry_bind(r, name, &zwp_primary_selection_device_manager_v1_interface, 1);
	} else if (strcmp(iface, wl_data_device_manager_interface.name) == 0) {
		d->data_manager = wl_registry_bind(r, name, &wl_data_device_manager_interface, MIN(version, 3));
	} else if (strcmp(iface, wp_cursor_shape_manager_v1_interface.name) == 0) {
		d->cursor_manager = wl_registry_bind(r, name, &wp_cursor_shape_manager_v1_interface, 1);
	} else if (strcmp(iface, xdg_session_manager_v1_interface.name) == 0) {
		d->session_manager = wl_registry_bind(r, name, &xdg_session_manager_v1_interface, 1);
	} else if (strcmp(iface, xdg_activation_v1_interface.name) == 0) {
		d->activation = wl_registry_bind(r, name, &xdg_activation_v1_interface, 1);
	} else if (strcmp(iface, ext_background_effect_manager_v1_interface.name) == 0) {
		d->bg_manager = wl_registry_bind(r, name, &ext_background_effect_manager_v1_interface, 1);
		ext_background_effect_manager_v1_add_listener(d->bg_manager, &bg_listener, d);
	} else if (strcmp(iface, ext_idle_notifier_v1_interface.name) == 0) {
		d->idle_version = MIN(version, 2);
		d->idle_notifier = wl_registry_bind(r, name, &ext_idle_notifier_v1_interface, d->idle_version);
	} else if (strcmp(iface, zwp_pointer_constraints_v1_interface.name) == 0) {
		d->constraints = wl_registry_bind(r, name, &zwp_pointer_constraints_v1_interface, 1);
	} else if (strcmp(iface, zwp_relative_pointer_manager_v1_interface.name) == 0) {
		d->relative_manager = wl_registry_bind(r, name, &zwp_relative_pointer_manager_v1_interface, 1);
	} else if (strcmp(iface, zwp_idle_inhibit_manager_v1_interface.name) == 0) {
		d->inhibit_manager = wl_registry_bind(r, name, &zwp_idle_inhibit_manager_v1_interface, 1);
	} else if (strcmp(iface, org_kde_kwin_appmenu_manager_interface.name) == 0) {
		d->appmenu_manager = wl_registry_bind(r, name, &org_kde_kwin_appmenu_manager_interface, 1);
	}
}
static void registry_remove(void *data, struct wl_registry *r, uint32_t name) {
	gp_display *d = data;
	for (int i = 0; i < d->noutputs; i++) {
		if (d->outputs[i].name != name) continue;
		gp_output gone = d->outputs[i];
		if (gone.xo) zxdg_output_v1_destroy(gone.xo);
		wl_output_destroy(gone.o); // (windows on it: their next enter says where they are)
		d->outputs[i] = d->outputs[--d->noutputs];
		return;
	}
}
static const struct wl_registry_listener registry_listener = {.global = registry_global,
                                                              .global_remove = registry_remove};

// ------------------------------------------------------------------- EGL --

static int egl_init(gp_display *d, char *err, int errlen) {
	PFNEGLGETPLATFORMDISPLAYEXTPROC get_platform_display =
	    (PFNEGLGETPLATFORMDISPLAYEXTPROC)eglGetProcAddress("eglGetPlatformDisplayEXT");
	if (get_platform_display) {
		d->egl = get_platform_display(EGL_PLATFORM_WAYLAND_KHR, d->display, NULL);
	} else {
		d->egl = eglGetDisplay((EGLNativeDisplayType)d->display);
	}
	if (d->egl == EGL_NO_DISPLAY || !eglInitialize(d->egl, NULL, NULL)) {
		snprintf(err, errlen, "egl: cannot initialize display");
		return 0;
	}
	if (!eglBindAPI(EGL_OPENGL_ES_API)) {
		snprintf(err, errlen, "egl: OpenGL ES unavailable");
		return 0;
	}
	EGLint attrs[] = {EGL_SURFACE_TYPE, EGL_WINDOW_BIT, EGL_RENDERABLE_TYPE, EGL_OPENGL_ES3_BIT,
	                  EGL_RED_SIZE, 8, EGL_GREEN_SIZE, 8, EGL_BLUE_SIZE, 8, EGL_ALPHA_SIZE, 8, EGL_NONE};
	EGLint n = 0;
	if (!eglChooseConfig(d->egl, attrs, &d->egl_config, 1, &n) || n < 1) {
		snprintf(err, errlen, "egl: no RGBA8888 OpenGL ES 3 config");
		return 0;
	}
	EGLint ctx_attrs[] = {EGL_CONTEXT_MAJOR_VERSION, 3, EGL_CONTEXT_MINOR_VERSION, 0, EGL_NONE};
	d->egl_context = eglCreateContext(d->egl, d->egl_config, EGL_NO_CONTEXT, ctx_attrs);
	if (d->egl_context == EGL_NO_CONTEXT) {
		snprintf(err, errlen, "egl: cannot create OpenGL ES 3 context (0x%x)", eglGetError());
		return 0;
	}
	return 1;
}

// --------------------------------------------------------------- display --

gp_display *gp_open(char *err, int errlen) {
	gp_display *d = calloc(1, sizeof(*d));
	d->wake_fd = -1;
	d->display = wl_display_connect(NULL);
	if (!d->display) {
		snprintf(err, errlen, "cannot connect to a Wayland display (is WAYLAND_DISPLAY set?)");
		free(d);
		return NULL;
	}
	d->xkb = xkb_context_new(XKB_CONTEXT_NO_FLAGS);
	d->registry = wl_display_get_registry(d->display);
	wl_registry_add_listener(d->registry, &registry_listener, d);
	wl_display_roundtrip(d->display); // globals
	wl_display_roundtrip(d->display); // seat capabilities, keymap
	setup_data_device(d);
	setup_primary_device(d);
	setup_text_input(d);
	// The seat may have been announced before the cursor shape manager.
	if (d->pointer && d->cursor_manager && !d->cursor_device) {
		d->cursor_device = wp_cursor_shape_manager_v1_get_pointer(d->cursor_manager, d->pointer);
	}
	if (!d->compositor || !d->wm_base) {
		snprintf(err, errlen, "compositor lacks wl_compositor or xdg_wm_base");
		gp_close(d);
		return NULL;
	}
	if (!egl_init(d, err, errlen)) {
		gp_close(d);
		return NULL;
	}
	d->wake_fd = eventfd(0, EFD_CLOEXEC | EFD_NONBLOCK);
	return d;
}

void gp_close(gp_display *d) {
	while (d->windows) {
		gp_window_destroy(d->windows);
	}
	if (d->session) xdg_session_v1_destroy(d->session);
	if (d->session_manager) xdg_session_manager_v1_destroy(d->session_manager);
	free(d->session_id);
	if (d->egl != EGL_NO_DISPLAY && d->egl) {
		eglMakeCurrent(d->egl, EGL_NO_SURFACE, EGL_NO_SURFACE, EGL_NO_CONTEXT);
		if (d->egl_context) {
			eglDestroyContext(d->egl, d->egl_context);
		}
		eglTerminate(d->egl);
	}
	clear_source(d);
	destroy_offer(d->selection_offer);
	destroy_offer(d->dnd_offer);
	if (d->text_input) zwp_text_input_v3_destroy(d->text_input);
	if (d->ti_manager) zwp_text_input_manager_v3_destroy(d->ti_manager);
	free(d->ti_preedit);
	free(d->ti_commit);
	clear_psource(d);
	destroy_poffer(d->primary_offer);
	if (d->primary_device) zwp_primary_selection_device_v1_destroy(d->primary_device);
	if (d->primary_manager) zwp_primary_selection_device_manager_v1_destroy(d->primary_manager);
	if (d->data_device) wl_data_device_release(d->data_device);
	if (d->data_manager) wl_data_device_manager_destroy(d->data_manager);
	if (d->cursor_device) wp_cursor_shape_device_v1_destroy(d->cursor_device);
	if (d->cursor_manager) wp_cursor_shape_manager_v1_destroy(d->cursor_manager);
	unlock_pointer(d);
	if (d->constraints) zwp_pointer_constraints_v1_destroy(d->constraints);
	if (d->relative_manager) zwp_relative_pointer_manager_v1_destroy(d->relative_manager);
	if (d->inhibit_manager) zwp_idle_inhibit_manager_v1_destroy(d->inhibit_manager);
	if (d->activation) xdg_activation_v1_destroy(d->activation);
	if (d->appmenu_manager) org_kde_kwin_appmenu_manager_destroy(d->appmenu_manager);
	if (d->bg_manager) ext_background_effect_manager_v1_destroy(d->bg_manager);
	if (d->fractional_manager) wp_fractional_scale_manager_v1_destroy(d->fractional_manager);
	if (d->viewporter) wp_viewporter_destroy(d->viewporter);
	if (d->shm) wl_shm_destroy(d->shm);
	if (d->deco_manager) zxdg_decoration_manager_v1_destroy(d->deco_manager);
	if (d->pointer) wl_pointer_release(d->pointer);
	if (d->keyboard) wl_keyboard_release(d->keyboard);
	if (d->seat) wl_seat_destroy(d->seat);
	if (d->wm_base) xdg_wm_base_destroy(d->wm_base);
	if (d->compositor) wl_compositor_destroy(d->compositor);
	if (d->registry) wl_registry_destroy(d->registry);
	if (d->xkb_state) xkb_state_unref(d->xkb_state);
	if (d->keymap) xkb_keymap_unref(d->keymap);
	if (d->xkb) xkb_context_unref(d->xkb);
	if (d->display) {
		wl_display_flush(d->display);
		wl_display_disconnect(d->display);
	}
	if (d->wake_fd >= 0) close(d->wake_fd);
	free(d->queue);
	free(d);
}

int gp_has_fractional_scale(gp_display *d) { return d->fractional_manager && d->viewporter; }
int gp_has_decorations(gp_display *d) { return d->deco_manager != NULL; }
int gp_is_kwin(gp_display *d) { return d->kwin; }

void gp_wake(gp_display *d) {
	uint64_t one = 1;
	ssize_t n = write(d->wake_fd, &one, sizeof(one));
	(void)n;
}

int gp_wait(gp_display *d, int timeout_ms) {
	int dispatched = 0;
	while (wl_display_prepare_read(d->display) != 0) {
		int n = wl_display_dispatch_pending(d->display);
		if (n < 0) {
			return -1;
		}
		dispatched += n;
	}
	if (wl_display_flush(d->display) < 0 && errno != EAGAIN) {
		wl_display_cancel_read(d->display);
		return -1;
	}
	if (dispatched > 0 || d->qhead < d->qlen) {
		timeout_ms = 0; // there is work already: just collect what's readable
	}
	struct pollfd fds[2] = {
	    {.fd = wl_display_get_fd(d->display), .events = POLLIN},
	    {.fd = d->wake_fd, .events = POLLIN},
	};
	int r;
	do {
		r = poll(fds, 2, timeout_ms);
	} while (r < 0 && errno == EINTR);
	if (r > 0 && (fds[0].revents & POLLIN)) {
		if (wl_display_read_events(d->display) < 0) {
			return -1;
		}
	} else {
		wl_display_cancel_read(d->display);
	}
	if (r > 0 && (fds[0].revents & (POLLERR | POLLHUP))) {
		return -1;
	}
	if (r > 0 && (fds[1].revents & POLLIN)) {
		uint64_t v;
		ssize_t n = read(d->wake_fd, &v, sizeof(v));
		(void)n;
	}
	return wl_display_dispatch_pending(d->display) < 0 ? -1 : 0;
}

// ---------------------------------------------------------------- window --

// A session another program took over is no use: its objects go.
static void session_drop(gp_display *d) {
	for (gp_window *w = d->windows; w; w = w->next) {
		if (w->kept) xdg_toplevel_session_v1_destroy(w->kept);
		w->kept = NULL;
	}
	if (d->session) xdg_session_v1_destroy(d->session);
	d->session = NULL;
}
static void session_created(void *data, struct xdg_session_v1 *s, const char *id) {
	gp_display *d = data;
	free(d->session_id);
	d->session_id = strdup(id);
}
static void session_restored(void *data, struct xdg_session_v1 *s) {}
static void session_replaced(void *data, struct xdg_session_v1 *s) { session_drop(data); }
static const struct xdg_session_v1_listener session_listener = {
    .created = session_created, .restored = session_restored, .replaced = session_replaced};

static void kept_restored(void *data, struct xdg_toplevel_session_v1 *k) {}
static const struct xdg_toplevel_session_v1_listener kept_listener = {.restored = kept_restored};

int gp_session_open(gp_display *d, const char *id) {
	if (!d->session_manager) return 0;
	if (d->session) return 1;
	if (id && !*id) id = NULL;
	d->session = xdg_session_manager_v1_get_session(d->session_manager, XDG_SESSION_MANAGER_V1_REASON_LAUNCH, id);
	xdg_session_v1_add_listener(d->session, &session_listener, d);
	free(d->session_id);
	d->session_id = id ? strdup(id) : NULL;
	return 1;
}

const char *gp_session_id(gp_display *d) { return d->session_id; }

void gp_window_leave(gp_window *w, const char *place) {
	gp_display *d = w->d;
	if (!w->kept || !d->session) return;
	if (w->pending_states & GP_STATE_SUSPENDED) {
		// Minimized, likely: it would come back so. What was kept of it
		// before stands.
		xdg_toplevel_session_v1_destroy(w->kept);
		w->kept = NULL;
		return;
	}
	if (strcmp(place, w->place) != 0) {
		xdg_toplevel_session_v1_destroy(w->kept);
		xdg_session_v1_remove_toplevel(d->session, place); // (a name known already can't be added)
		w->kept = xdg_session_v1_add_toplevel(d->session, w->toplevel, place);
		xdg_toplevel_session_v1_add_listener(w->kept, &kept_listener, w);
		free(w->place);
		w->place = strdup(place);
	}
	// What's kept is where it is when it goes: where it would be restored
	// to, not the whole screen.
	if (w->pending_states & GP_STATE_FULLSCREEN) xdg_toplevel_unset_fullscreen(w->toplevel);
	if (w->pending_states & GP_STATE_MAXIMIZED) xdg_toplevel_unset_maximized(w->toplevel);
}

gp_window *gp_window_create(gp_display *d, uintptr_t id, int width, int height, const char *place, char *err, int errlen) {
	gp_window *w = calloc(1, sizeof(*w));
	w->d = d;
	w->id = id;
	w->cursor_shape = WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_DEFAULT;
	w->deco_mode = GP_DECO_NONE;
	w->surface = wl_compositor_create_surface(d->compositor);
	wl_surface_add_listener(w->surface, &surface_listener, w);
	w->xdg_surface = xdg_wm_base_get_xdg_surface(d->wm_base, w->surface);
	xdg_surface_add_listener(w->xdg_surface, &xdg_surface_listener, w);
	w->toplevel = xdg_surface_get_toplevel(w->xdg_surface);
	xdg_toplevel_add_listener(w->toplevel, &toplevel_listener, w);
	if (d->session && place && *place) {
		w->place = strdup(place);
		w->kept = xdg_session_v1_restore_toplevel(d->session, w->toplevel, place);
		xdg_toplevel_session_v1_add_listener(w->kept, &kept_listener, w);
	}
	if (d->deco_manager) {
		w->decoration = zxdg_decoration_manager_v1_get_toplevel_decoration(d->deco_manager, w->toplevel);
		zxdg_toplevel_decoration_v1_add_listener(w->decoration, &deco_listener, w);
		w->deco_mode = GP_DECO_CLIENT;
	}
	if (gp_has_fractional_scale(d)) {
		w->viewport = wp_viewporter_get_viewport(d->viewporter, w->surface);
		w->fractional = wp_fractional_scale_manager_v1_get_fractional_scale(d->fractional_manager, w->surface);
		wp_fractional_scale_v1_add_listener(w->fractional, &fractional_listener, w);
	}
	w->egl_window = wl_egl_window_create(w->surface, width > 0 ? width : 1, height > 0 ? height : 1);
	w->buf_w = width;
	w->buf_h = height;
	w->egl_surface = eglCreateWindowSurface(d->egl, d->egl_config, (EGLNativeWindowType)w->egl_window, NULL);
	if (w->egl_surface == EGL_NO_SURFACE) {
		snprintf(err, errlen, "egl: cannot create window surface (0x%x)", eglGetError());
		gp_window_destroy(w);
		return NULL;
	}
	w->next = d->windows;
	d->windows = w;
	wl_surface_commit(w->surface); // the initial commit asks for a configure
	return w;
}

void gp_window_destroy(gp_window *w) {
	gp_display *d = w->d;
	for (gp_window **p = &d->windows; *p; p = &(*p)->next) {
		if (*p == w) {
			*p = w->next;
			break;
		}
	}
	if (d->pointer_focus == w) d->pointer_focus = NULL;
	if (d->lock_window == w) unlock_pointer(d);
	gp_window_inhibit_idle(w, 0);
	if (d->keyboard_focus == w) d->keyboard_focus = NULL;
	if (d->dnd_window == w) d->dnd_window = NULL;
	if (d->drag_window == w) d->drag_window = NULL;
	if (w->egl_surface) {
		if (eglGetCurrentSurface(EGL_DRAW) == w->egl_surface) {
			eglMakeCurrent(d->egl, EGL_NO_SURFACE, EGL_NO_SURFACE, EGL_NO_CONTEXT);
		}
		eglDestroySurface(d->egl, w->egl_surface);
	}
	if (w->cursor_vp) wp_viewport_destroy(w->cursor_vp);
	if (w->cursor_surface) wl_surface_destroy(w->cursor_surface);
	if (w->cursor_buf) wl_buffer_destroy(w->cursor_buf);
	if (w->egl_window) wl_egl_window_destroy(w->egl_window);
	if (w->frame_cb) wl_callback_destroy(w->frame_cb);
	if (w->fractional) wp_fractional_scale_v1_destroy(w->fractional);
	if (w->viewport) wp_viewport_destroy(w->viewport);
	if (w->bg_effect) ext_background_effect_surface_v1_destroy(w->bg_effect);
	if (w->decoration) zxdg_toplevel_decoration_v1_destroy(w->decoration);
	if (w->appmenu) org_kde_kwin_appmenu_release(w->appmenu);
	if (w->toplevel) xdg_toplevel_destroy(w->toplevel);
	if (w->kept) xdg_toplevel_session_v1_destroy(w->kept); // (after it: that's when it's kept)
	free(w->place);
	if (w->popup) xdg_popup_destroy(w->popup);
	if (w->xdg_surface) xdg_surface_destroy(w->xdg_surface);
	if (w->surface) wl_surface_destroy(w->surface);
	free(w);
	wl_display_flush(d->display);
}

void gp_window_set_title(gp_window *w, const char *title) { xdg_toplevel_set_title(w->toplevel, title); }
void gp_window_set_app_id(gp_window *w, const char *app_id) { xdg_toplevel_set_app_id(w->toplevel, app_id); }

// --------------------------------------------------------------- activation --
//
// xdg-activation: a token from a launcher ($XDG_ACTIVATION_TOKEN) focuses
// a new window; a token we make ourselves, without the serial of an input
// event, asks for attention instead (the taskbar entry is marked), as
// compositors don't let a client take focus on its own.

typedef struct {
	gp_display *d;
	uintptr_t id; // the window's: it may be gone by the time the token comes
} activation_req;

static void token_done(void *data, struct xdg_activation_token_v1 *t, const char *token) {
	activation_req *req = data;
	for (gp_window *w = req->d->windows; w; w = w->next) {
		if (w->id == req->id) {
			xdg_activation_v1_activate(req->d->activation, token, w->surface);
			break;
		}
	}
	xdg_activation_token_v1_destroy(t);
	free(req);
}
static const struct xdg_activation_token_v1_listener token_listener = {.done = token_done};

void gp_window_request_attention(gp_window *w) {
	gp_display *d = w->d;
	if (!d->activation) return;
	struct xdg_activation_token_v1 *t = xdg_activation_v1_get_activation_token(d->activation);
	activation_req *req = malloc(sizeof(*req));
	req->d = d, req->id = w->id;
	xdg_activation_token_v1_add_listener(t, &token_listener, req);
	xdg_activation_token_v1_set_surface(t, w->surface);
	xdg_activation_token_v1_commit(t);
	wl_display_flush(d->display);
}

int gp_window_set_appmenu(gp_window *w, const char *service, const char *path) {
	gp_display *d = w->d;
	if (!d->appmenu_manager) return 0;
	if (!service || !*service) {
		if (w->appmenu) org_kde_kwin_appmenu_release(w->appmenu);
		w->appmenu = NULL;
	} else {
		if (!w->appmenu) w->appmenu = org_kde_kwin_appmenu_manager_create(d->appmenu_manager, w->surface);
		org_kde_kwin_appmenu_set_address(w->appmenu, service, path);
	}
	wl_display_flush(d->display);
	return 1;
}

// ------------------------------------------------------------ idle --

struct idle_watch {
	gp_display *d;
	uint32_t id;
	struct ext_idle_notification_v1 *n;
	struct idle_watch *next;
};

static void idle_idled(void *data, struct ext_idle_notification_v1 *n) {
	struct idle_watch *iw = data;
	gp_event *ev = push(iw->d, GP_EV_IDLE, NULL);
	ev->u0 = iw->id, ev->i0 = 1;
}
static void idle_resumed(void *data, struct ext_idle_notification_v1 *n) {
	struct idle_watch *iw = data;
	gp_event *ev = push(iw->d, GP_EV_IDLE, NULL);
	ev->u0 = iw->id, ev->i0 = 0;
}
static const struct ext_idle_notification_v1_listener idle_listener = {.idled = idle_idled, .resumed = idle_resumed};

int gp_idle_watch(gp_display *d, uint32_t id, uint32_t timeout_ms) {
	if (!d->idle_notifier || !d->seat) return 0;
	struct idle_watch *iw = calloc(1, sizeof(*iw));
	iw->d = d, iw->id = id;
	// Version 2's input idle: the keyboard and pointer alone, not a video
	// playing (which inhibits idle) keeping the user "here".
	iw->n = d->idle_version >= 2
	            ? ext_idle_notifier_v1_get_input_idle_notification(d->idle_notifier, timeout_ms, d->seat)
	            : ext_idle_notifier_v1_get_idle_notification(d->idle_notifier, timeout_ms, d->seat);
	ext_idle_notification_v1_add_listener(iw->n, &idle_listener, iw);
	iw->next = d->idle;
	d->idle = iw;
	wl_display_flush(d->display);
	return 1;
}

void gp_idle_unwatch(gp_display *d, uint32_t id) {
	for (struct idle_watch **p = &d->idle; *p; p = &(*p)->next) {
		if ((*p)->id != id) continue;
		struct idle_watch *iw = *p;
		*p = iw->next;
		ext_idle_notification_v1_destroy(iw->n);
		free(iw);
		wl_display_flush(d->display);
		return;
	}
}

void gp_window_activate_token(gp_window *w, const char *token) {
	if (w->d->activation && token && *token) {
		xdg_activation_v1_activate(w->d->activation, token, w->surface);
	}
}
void gp_window_set_min_size(gp_window *w, int width, int height) {
	xdg_toplevel_set_min_size(w->toplevel, width, height);
}

void gp_window_request_decoration(gp_window *w, int mode) {
	if (!w->decoration) {
		return;
	}
	zxdg_toplevel_decoration_v1_set_mode(w->decoration, mode == GP_DECO_SERVER
	                                                        ? ZXDG_TOPLEVEL_DECORATION_V1_MODE_SERVER_SIDE
	                                                        : ZXDG_TOPLEVEL_DECORATION_V1_MODE_CLIENT_SIDE);
}

void gp_window_move(gp_window *w) {
	if (w->d->seat) xdg_toplevel_move(w->toplevel, w->d->seat, w->d->input_serial);
}
void gp_window_resize(gp_window *w, int edges) {
	if (w->d->seat) xdg_toplevel_resize(w->toplevel, w->d->seat, w->d->input_serial, edges);
}
void gp_window_set_maximized(gp_window *w, int on) {
	if (on) {
		xdg_toplevel_set_maximized(w->toplevel);
	} else {
		xdg_toplevel_unset_maximized(w->toplevel);
	}
}
void gp_window_set_fullscreen(gp_window *w, int on) {
	if (on) {
		xdg_toplevel_set_fullscreen(w->toplevel, NULL);
	} else {
		xdg_toplevel_unset_fullscreen(w->toplevel);
	}
}
void gp_window_set_minimized(gp_window *w) { xdg_toplevel_set_minimized(w->toplevel); }
void gp_window_show_menu(gp_window *w, int x, int y) {
	if (w->d->seat) xdg_toplevel_show_window_menu(w->toplevel, w->d->seat, w->d->input_serial, x, y);
}

void gp_window_set_cursor(gp_window *w, int shape) {
	if (w->cursor_shape == shape) {
		return;
	}
	w->cursor_shape = shape;
	w->cursor_pic = 0;
	if (w->d->pointer_focus == w) {
		apply_cursor(w->d);
	}
}

void gp_window_set_cursor_picture(gp_window *w, unsigned id, const unsigned char *pix, int pw, int ph, int lw, int lh,
                                  int hx, int hy) {
	gp_display *d = w->d;
	if (w->cursor_pic == id) return;
	struct wl_buffer *b = d->shm && pw > 0 && ph > 0 ? shm_picture(d, pix, pw, ph) : NULL;
	if (!b) {
		gp_window_set_cursor(w, WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_DEFAULT);
		return;
	}
	if (!w->cursor_surface) {
		w->cursor_surface = wl_compositor_create_surface(d->compositor);
		if (d->viewporter) w->cursor_vp = wp_viewporter_get_viewport(d->viewporter, w->cursor_surface);
	}
	if (w->cursor_vp) wp_viewport_set_destination(w->cursor_vp, lw, lh);
	wl_surface_attach(w->cursor_surface, b, 0, 0);
	wl_surface_damage(w->cursor_surface, 0, 0, INT32_MAX, INT32_MAX);
	if (d->pointer_focus == w) { // (its role first)
		wl_pointer_set_cursor(d->pointer, d->pointer_serial, w->cursor_surface, hx, hy);
	}
	wl_surface_commit(w->cursor_surface);
	if (w->cursor_buf) wl_buffer_destroy(w->cursor_buf);
	w->cursor_buf = b;
	w->cursor_pic = id;
	w->cursor_shape = -1;
	w->cursor_hx = hx, w->cursor_hy = hy;
	if (d->pointer_focus == w) apply_cursor(d);
}

int gp_window_make_current(gp_window *w) {
	if (!eglMakeCurrent(w->d->egl, w->egl_surface, w->egl_surface, w->d->egl_context)) {
		return 0;
	}
	if (!w->swap_interval_set) {
		// Frames are paced by wl_surface.frame callbacks; a blocking swap
		// would stall the event loop (and resizes) on hidden windows.
		eglSwapInterval(w->d->egl, 0);
		w->swap_interval_set = 1;
	}
	return 1;
}

int gp_glass_supported(gp_window *w) {
	return w->d->bg_manager && (w->d->bg_caps & EXT_BACKGROUND_EFFECT_MANAGER_V1_CAPABILITY_BLUR);
}

void gp_window_set_glass(gp_window *w, const int *rects, int n) {
	if (!w->d->bg_manager) return;
	if (!w->bg_effect) {
		if (n == 0) return;
		w->bg_effect = ext_background_effect_manager_v1_get_background_effect(w->d->bg_manager, w->surface);
	}
	if (n == 0) {
		ext_background_effect_surface_v1_set_blur_region(w->bg_effect, NULL);
		return;
	}
	struct wl_region *r = wl_compositor_create_region(w->d->compositor);
	for (int i = 0; i < n; i++) wl_region_add(r, rects[4 * i], rects[4 * i + 1], rects[4 * i + 2], rects[4 * i + 3]);
	ext_background_effect_surface_v1_set_blur_region(w->bg_effect, r);
	wl_region_destroy(r);
}

void gp_window_prepare(gp_window *w, uint32_t ack_serial, int surf_w, int surf_h, int buf_w, int buf_h,
                       int int_scale, int gx, int gy, int gw, int gh, int ix, int iy, int iw, int ih) {
	if (ack_serial) {
		xdg_surface_ack_configure(w->xdg_surface, ack_serial);
	}
	if (gx != w->gx || gy != w->gy || gw != w->gw || gh != w->gh) {
		xdg_surface_set_window_geometry(w->xdg_surface, gx, gy, gw, gh);
		w->gx = gx, w->gy = gy, w->gw = gw, w->gh = gh;
	}
	if (ix != w->ix || iy != w->iy || iw != w->iw || ih != w->ih) {
		struct wl_region *r = wl_compositor_create_region(w->d->compositor);
		wl_region_add(r, ix, iy, iw, ih);
		wl_surface_set_input_region(w->surface, r);
		wl_region_destroy(r);
		w->ix = ix, w->iy = iy, w->iw = iw, w->ih = ih;
	}
	if (w->viewport) {
		if (surf_w != w->surf_w || surf_h != w->surf_h) {
			wp_viewport_set_destination(w->viewport, surf_w, surf_h);
		}
	} else if (int_scale != w->int_scale && w->d->compositor_version >= 3) {
		wl_surface_set_buffer_scale(w->surface, int_scale);
	}
	w->surf_w = surf_w, w->surf_h = surf_h, w->int_scale = int_scale;
	if (buf_w != w->buf_w || buf_h != w->buf_h) {
		wl_egl_window_resize(w->egl_window, buf_w, buf_h, 0, 0);
		w->buf_w = buf_w, w->buf_h = buf_h;
	}
	if (!w->frame_cb) {
		w->frame_cb = wl_surface_frame(w->surface);
		wl_callback_add_listener(w->frame_cb, &frame_listener, w);
	}
}

int gp_window_swap(gp_window *w) { return eglSwapBuffers(w->d->egl, w->egl_surface) == EGL_TRUE; }

// ---------------------------------------------------------------- popups --

static void popup_configure(void *data, struct xdg_popup *p, int32_t x, int32_t y, int32_t width, int32_t height) {
	gp_window *w = data;
	w->popup_x = x, w->popup_y = y;
	w->pending_w = width, w->pending_h = height;
}
static void popup_done(void *data, struct xdg_popup *p) {
	gp_window *w = data;
	push(w->d, GP_EV_POPUP_DONE, w);
}
static void popup_repositioned(void *data, struct xdg_popup *p, uint32_t token) {}
static const struct xdg_popup_listener popup_listener = {
    .configure = popup_configure, .popup_done = popup_done, .repositioned = popup_repositioned};

// positioner describes where a popup of geometry size width x height goes
// beside anchor (relative to the parent's window geometry), leaving room
// to flip to the other side or slide along it when it doesn't fit.
static struct xdg_positioner *positioner(gp_display *d, int ax, int ay, int aw, int ah, int width, int height,
                                         int side, int gap) {
	struct xdg_positioner *pos = xdg_wm_base_create_positioner(d->wm_base);
	xdg_positioner_set_size(pos, width > 0 ? width : 1, height > 0 ? height : 1);
	xdg_positioner_set_anchor_rect(pos, ax, ay, aw > 0 ? aw : 1, ah > 0 ? ah : 1);
	switch (side) {
	case GP_SIDE_ABOVE:
		xdg_positioner_set_anchor(pos, XDG_POSITIONER_ANCHOR_TOP_LEFT);
		xdg_positioner_set_gravity(pos, XDG_POSITIONER_GRAVITY_TOP_RIGHT);
		xdg_positioner_set_offset(pos, 0, -gap);
		break;
	case GP_SIDE_RIGHT:
		xdg_positioner_set_anchor(pos, XDG_POSITIONER_ANCHOR_TOP_RIGHT);
		xdg_positioner_set_gravity(pos, XDG_POSITIONER_GRAVITY_BOTTOM_RIGHT);
		xdg_positioner_set_offset(pos, gap, 0);
		break;
	case GP_SIDE_LEFT:
		xdg_positioner_set_anchor(pos, XDG_POSITIONER_ANCHOR_TOP_LEFT);
		xdg_positioner_set_gravity(pos, XDG_POSITIONER_GRAVITY_BOTTOM_LEFT);
		xdg_positioner_set_offset(pos, -gap, 0);
		break;
	default:
		xdg_positioner_set_anchor(pos, XDG_POSITIONER_ANCHOR_BOTTOM_LEFT);
		xdg_positioner_set_gravity(pos, XDG_POSITIONER_GRAVITY_BOTTOM_RIGHT);
		xdg_positioner_set_offset(pos, 0, gap);
		break;
	}
	xdg_positioner_set_constraint_adjustment(pos, XDG_POSITIONER_CONSTRAINT_ADJUSTMENT_FLIP_X |
	                                                  XDG_POSITIONER_CONSTRAINT_ADJUSTMENT_FLIP_Y |
	                                                  XDG_POSITIONER_CONSTRAINT_ADJUSTMENT_SLIDE_X |
	                                                  XDG_POSITIONER_CONSTRAINT_ADJUSTMENT_SLIDE_Y);
	if (d->wm_version >= 3) xdg_positioner_set_reactive(pos);
	return pos;
}

gp_window *gp_popup_create(gp_window *parent, uintptr_t id, int ax, int ay, int aw, int ah, int width, int height,
                           int side, int gap, int grab, char *err, int errlen) {
	gp_display *d = parent->d;
	gp_window *w = calloc(1, sizeof(*w));
	w->d = d;
	w->id = id;
	w->cursor_shape = WP_CURSOR_SHAPE_DEVICE_V1_SHAPE_DEFAULT;
	w->deco_mode = GP_DECO_NONE;
	w->surface = wl_compositor_create_surface(d->compositor);
	wl_surface_add_listener(w->surface, &surface_listener, w);
	w->xdg_surface = xdg_wm_base_get_xdg_surface(d->wm_base, w->surface);
	xdg_surface_add_listener(w->xdg_surface, &xdg_surface_listener, w);
	struct xdg_positioner *pos = positioner(d, ax, ay, aw, ah, width, height, side, gap);
	w->popup = xdg_surface_get_popup(w->xdg_surface, parent->xdg_surface, pos);
	xdg_positioner_destroy(pos);
	xdg_popup_add_listener(w->popup, &popup_listener, w);
	if (grab && d->seat && d->input_serial) {
		// The compositor dismisses a grabbing popup (popup_done) when the
		// user clicks another application, and gives it keyboard focus.
		xdg_popup_grab(w->popup, d->seat, d->input_serial);
	}
	if (d->viewporter) {
		w->viewport = wp_viewporter_get_viewport(d->viewporter, w->surface);
	}
	w->egl_window = wl_egl_window_create(w->surface, 1, 1);
	w->buf_w = w->buf_h = 1;
	w->egl_surface = eglCreateWindowSurface(d->egl, d->egl_config, (EGLNativeWindowType)w->egl_window, NULL);
	if (w->egl_surface == EGL_NO_SURFACE) {
		snprintf(err, errlen, "egl: cannot create popup surface (0x%x)", eglGetError());
		gp_window_destroy(w);
		return NULL;
	}
	w->next = d->windows;
	d->windows = w;
	wl_surface_commit(w->surface);
	wl_display_flush(d->display);
	return w;
}

// gp_popup_reposition moves or resizes a popup; it returns 0 if the
// compositor can't (xdg_wm_base before version 3), when the caller should
// make a new popup instead.
int gp_popup_reposition(gp_window *w, int ax, int ay, int aw, int ah, int width, int height, int side, int gap) {
	gp_display *d = w->d;
	if (d->wm_version < 3) return 0;
	struct xdg_positioner *pos = positioner(d, ax, ay, aw, ah, width, height, side, gap);
	xdg_popup_reposition(w->popup, pos, ++w->reposition_token);
	xdg_positioner_destroy(pos);
	wl_display_flush(d->display);
	return 1;
}
