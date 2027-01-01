// gp.h: a small C shim over libwayland-client, xkbcommon and EGL.
//
// Protocol callbacks run in C and append gp_event records to a queue that
// Go drains after each gp_wait, so the cgo boundary is a handful of plain
// calls instead of exported Go callbacks.
#ifndef ZEROPOINT_GP_H
#define ZEROPOINT_GP_H

#include <stdint.h>

typedef struct gp_display gp_display;
typedef struct gp_window gp_window;

enum {
	GP_EV_CONFIGURE = 1, // i0,i1 = size (0 = client chooses); u0 = serial; u1 = state flags; u2 = decoration mode
	GP_EV_CLOSE,
	GP_EV_FRAME,
	GP_EV_SCALE,          // d0 = scale; i0 = 1 when fractional
	GP_EV_POINTER_ENTER,  // d0,d1 = position
	GP_EV_POINTER_LEAVE,
	GP_EV_POINTER_MOTION, // d0,d1 = position
	GP_EV_POINTER_BUTTON, // u0 = linux button code; i0 = pressed
	GP_EV_POINTER_AXIS,   // d0,d1 = x,y distance; u0 = GP_AXIS_SOURCE_*; i0 = stop flags (1 vertical, 2 horizontal); u1 = time (ms)
	GP_EV_KEY,            // u0 = keysym; i0 = pressed; i1 = key repeats; u1 = keycode; u2 = unshifted keysym; text = utf8
	GP_EV_KEYBOARD_ENTER,
	GP_EV_KEYBOARD_LEAVE,
	GP_EV_MODIFIERS,      // u0 = modifier flags
	GP_EV_REPEAT_INFO,    // i0 = rate (keys/s), i1 = delay (ms)
	GP_EV_POPUP_CONFIGURE, // i0,i1 = position relative to the parent's geometry; d0,d1 = size; u0 = serial
	GP_EV_POPUP_DONE,      // the compositor dismissed the popup
	GP_EV_TEXT_INPUT_ENTER, // the input method may now serve this window
	GP_EV_TEXT_INPUT_LEAVE,
	GP_EV_IME,            // s0 = preedit (i0,i1 = its cursor, bytes; -1 hides), s1 = commit text;
	                      // u0,u1 = bytes to delete before/after the caret. s0 and s1 are
	                      // malloc'd (or NULL) and the receiver frees them.
	GP_EV_DND,            // u0 = GP_DND_*; i0 = GP_DND_FILES/TEXT (0: nothing we take);
	                      // d0,d1 = position; s0 = the dropped data on GP_DND_DROP, or the files' URIs on ENTER
	                      // (malloc'd, or NULL; the receiver frees it)
	GP_EV_DRAGOUT,        // a drag out of the window ended: i0 = dropped (and taken)
	GP_EV_IDLE,           // an idle watch (gp_idle_watch): u0 = its id; i0 = 1 idle, 0 back
	GP_EV_POINTER_RELATIVE, // while locked: d0,d1 = moved by; d2,d3 = that, not accelerated
	GP_EV_POINTER_UNLOCKED, // the compositor ended a lock (gp_window_lock_pointer)
};

enum { GP_DND_ENTER = 1, GP_DND_MOTION, GP_DND_LEAVE, GP_DND_DROP };
enum { GP_DND_FILES = 1, GP_DND_TEXT = 2 };

enum { GP_SIDE_BELOW, GP_SIDE_ABOVE, GP_SIDE_RIGHT, GP_SIDE_LEFT };

enum {
	GP_AXIS_SOURCE_UNKNOWN,
	GP_AXIS_SOURCE_WHEEL,
	GP_AXIS_SOURCE_FINGER,
	GP_AXIS_SOURCE_CONTINUOUS,
};

enum {
	GP_STATE_MAXIMIZED = 1 << 0,
	GP_STATE_FULLSCREEN = 1 << 1,
	GP_STATE_RESIZING = 1 << 2,
	GP_STATE_ACTIVATED = 1 << 3,
	GP_STATE_TILED_LEFT = 1 << 4,
	GP_STATE_TILED_RIGHT = 1 << 5,
	GP_STATE_TILED_TOP = 1 << 6,
	GP_STATE_TILED_BOTTOM = 1 << 7,
	GP_STATE_SUSPENDED = 1 << 8,
};

enum {
	GP_MOD_SHIFT = 1 << 0,
	GP_MOD_CTRL = 1 << 1,
	GP_MOD_ALT = 1 << 2,
	GP_MOD_SUPER = 1 << 3,
	GP_LOCK_CAPS = 1 << 0, // (with the modifiers, in u1)
	GP_LOCK_NUM = 1 << 1,
	GP_LOCK_ALTGR = 1 << 2,
};

enum {
	GP_DECO_NONE = 0, // no decoration protocol: the client draws its own
	GP_DECO_CLIENT = 1,
	GP_DECO_SERVER = 2,
};

typedef struct {
	int type;
	uintptr_t window; // the id given to gp_window_create, 0 for seat-wide events
	int32_t i0, i1, i2;
	uint32_t u0, u1, u2;
	double d0, d1, d2, d3;
	char text[32];
	char *s0, *s1;
} gp_event;

// Display.
gp_display *gp_open(char *err, int errlen);
void gp_close(gp_display *d);
int gp_wait(gp_display *d, int timeout_ms); // dispatches; returns -1 on a lost connection
int gp_next_event(gp_display *d, gp_event *ev);
void gp_wake(gp_display *d); // safe from any thread
int gp_has_fractional_scale(gp_display *d);
// gp_is_kwin: the compositor offers KWin's own globals (it's KWin).
int gp_is_kwin(gp_display *d);
int gp_has_decorations(gp_display *d);

// Clipboard (the regular selection). gp_get_clipboard returns a malloc'd
// UTF-8 string (NULL if there is no text on the clipboard); it blocks for
// up to a second while another client sends it.
// primary selects the primary selection (middle-click paste) instead.
void gp_set_clipboard(gp_display *d, int primary, const char *text, int len);
char *gp_get_clipboard(gp_display *d, int primary, int *len);
int gp_start_drag(gp_window *w, const char *uris, int ulen, const char *text, int tlen);
void gp_answer_drop(gp_display *d, int ok);
int gp_set_drag_icon(gp_display *d, const unsigned char *pix, int w, int h, int hx, int hy, double scale);
void gp_set_clipboard_data(gp_display *d, const char *mime, const char *data, int len);
// Several types at once: begin, add each (one of "text/plain" is offered
// under all of text's names), commit.
void gp_clipboard_begin(gp_display *d);
void gp_clipboard_add(gp_display *d, const char *mime, const char *data, int len);
void gp_clipboard_commit(gp_display *d);
// gp_clipboard_types is the clipboard's types, a line each (malloc'd;
// NULL: none); gp_clipboard_get its data of one of them.
char *gp_clipboard_types(gp_display *d);
char *gp_clipboard_get(gp_display *d, const char *mime, int *len);
int gp_has_primary_selection(gp_display *d);

// Text input (IME). gp_text_input_set enables the input method for a
// window's focused field and describes it: the text around the caret
// (UTF-8, at most 4000 bytes), the caret and selection anchor as byte
// offsets into it, whether the input method caused the last change, the
// content hint and purpose (text-input-v3 values), and the caret's
// rectangle in surface coordinates. It does nothing unless the text input
// has entered w; the caller repeats it on GP_EV_TEXT_INPUT_ENTER.
void gp_text_input_set(gp_window *w, int enabled, const char *text, int cursor, int anchor, int cause,
                       int hint, int purpose, int x, int y, int cw, int ch);
int gp_has_text_input(gp_display *d);

// Sessions (xdg-session-management-v1): the compositor keeps where the
// app's windows are, by name. gp_session_open goes on with the session id
// (NULL: a new one), and returns 0 where the compositor can't;
// gp_session_id is what to go on with next time (NULL: not known yet).
int gp_session_open(gp_display *d, const char *id);
const char *gp_session_id(gp_display *d);

// gp_output_at is monitor i's place and size in logical pixels, and its
// name; it returns 0 past the last.
int gp_output_at(gp_display *d, int i, int *x, int *y, int *w, int *h, const char **name);

// Windows. Sizes are logical (surface) pixels.
// With a session open and place given, the compositor puts the window back
// where the one of that name was.
gp_window *gp_window_create(gp_display *d, uintptr_t id, int w, int h, const char *place, char *err, int errlen);
// gp_window_leave has the compositor keep where w, about to be destroyed,
// is as place's.
void gp_window_leave(gp_window *w, const char *place);
void gp_window_destroy(gp_window *w);
void gp_window_set_title(gp_window *w, const char *title);
int gp_window_screen(gp_window *w, int *sw, int *sh, int *count);
void gp_window_set_app_id(gp_window *w, const char *app_id);
void gp_window_set_min_size(gp_window *w, int width, int height);
void gp_window_request_decoration(gp_window *w, int mode);
void gp_window_move(gp_window *w);
void gp_window_resize(gp_window *w, int edges); // xdg_toplevel resize_edge values
void gp_window_set_maximized(gp_window *w, int on);
void gp_window_set_fullscreen(gp_window *w, int on);
void gp_window_set_minimized(gp_window *w);
void gp_window_set_cursor(gp_window *w, int shape); // wp_cursor_shape_device_v1 shape values; 0: hidden
// The pointer over w is a picture (RGBA, premultiplied, top row first), w×h
// pixels shown lw×lh logical ones big, its place at (hx, hy) of those; the
// same id is the same picture. Until gp_window_set_cursor's next.
void gp_window_set_cursor_picture(gp_window *w, unsigned id, const unsigned char *pix, int pw, int ph, int lw, int lh,
                                  int hx, int hy);
// gp_window_lock_pointer keeps the pointer where it is, hidden, its
// moves coming as GP_EV_POINTER_RELATIVE (pointer-constraints-v1 and
// relative-pointer-v1), or lets it go; 0: the compositor can't.
int gp_window_lock_pointer(gp_window *w, int on);
// gp_window_inhibit_idle keeps the screen from dimming or locking while
// the window's visible (idle-inhibit-v1); 0: the compositor can't.
int gp_window_inhibit_idle(gp_window *w, int on);
void gp_window_show_menu(gp_window *w, int x, int y);
// gp_window_request_attention asks the compositor to mark the window as
// wanting attention; gp_window_activate_token focuses it with a token a
// launcher gave ($XDG_ACTIVATION_TOKEN). Both do nothing without
// xdg-activation.
void gp_window_request_attention(gp_window *w);
void gp_window_activate_token(gp_window *w, const char *token);

// Idle watches (ext-idle-notify-v1): GP_EV_IDLE when the user's left the
// keyboard and pointer alone for timeout_ms, and when they're back.
// gp_idle_watch returns 0 where the compositor hasn't the protocol.
int gp_idle_watch(gp_display *d, uint32_t id, uint32_t timeout_ms);
void gp_idle_unwatch(gp_display *d, uint32_t id);
// gp_window_set_appmenu tells a KDE compositor where the window's menu
// is on DBus (an empty service: it has none); it returns 0 when the
// compositor has no use for it.
int gp_window_set_appmenu(gp_window *w, const char *service, const char *path);

// Rendering. gp_window_make_current binds the window's EGL surface; the
// configure ack, geometry, viewport and frame request set by
// gp_window_prepare are committed by gp_window_swap.
int gp_window_make_current(gp_window *w);
void gp_window_prepare(gp_window *w, uint32_t ack_serial, int surf_w, int surf_h, int buf_w, int buf_h,
                       int int_scale, int gx, int gy, int gw, int gh, int ix, int iy, int iw, int ih);
int gp_window_swap(gp_window *w);

// Glass: whether the compositor blurs behind surfaces now
// (ext-background-effect-v1, its blur capability), and the region it
// blurs behind the window, n rectangles of x, y, w, h in surface
// coordinates (none: no blur), applied at the next commit.
int gp_glass_supported(gp_window *w);
void gp_window_set_glass(gp_window *w, const int *rects, int n);

// Popups (xdg_popup): a surface placed by the compositor beside anchor (a
// rectangle relative to the parent's window geometry), width x height in
// geometry size, on side (GP_SIDE_*) at gap pixels, flipping or sliding
// to stay on screen. grab takes the pointer and keyboard grab menus use.
// A popup is a gp_window: prepare, swap, cursors and destroy work on it.
gp_window *gp_popup_create(gp_window *parent, uintptr_t id, int ax, int ay, int aw, int ah, int width, int height,
                           int side, int gap, int grab, char *err, int errlen);
int gp_popup_reposition(gp_window *w, int ax, int ay, int aw, int ah, int width, int height, int side, int gap);

#endif
