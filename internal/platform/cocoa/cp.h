// cp.h: a small C shim over AppKit and NSOpenGLContext (or Metal's layers), for zeropoint's
// Cocoa backend.
//
// AppKit calls back into the shim's views and delegates while Go is in
// cp_wait; they append cp_event records to a queue that Go drains after
// it, as the Wayland backend's gp_events are, so the cgo boundary is a
// handful of plain calls.
#ifndef ZEROPOINT_CP_H
#define ZEROPOINT_CP_H

#include <stdint.h>
#include "ax.h"

enum {
	CP_EV_CONFIGURE = 1,  // i0,i1 = content size (logical); u0 = serial; u1 = state flags;
	                      // u2 = the title bar: 0 the system's, 1 zeropoint's, 2 zeropoint's
	                      // with the system's buttons in it (cp_window_set_titlebar)
	CP_EV_CLOSE,          // i0 = 1: the app is quitting
	CP_EV_FRAME,
	CP_EV_SCALE,          // d0 = scale
	CP_EV_POINTER_ENTER,  // d0,d1 = position
	CP_EV_POINTER_LEAVE,
	CP_EV_POINTER_MOTION, // d0,d1 = position
	CP_EV_POINTER_BUTTON, // u0 = linux button code; i0 = pressed
	CP_EV_POINTER_AXIS,   // d0,d1 = x,y distance; u0 = source (platform.ScrollSource); i0 = stop; u1 = time (ms)
	CP_EV_KEY,            // u0 = keysym; u2 = unshifted keysym; u1 = evdev code; i0 = pressed; i1 = repeat; text = utf8;
	                      // mods = the modifiers with it (CP_MOD_*, CP_CAPS)
	CP_EV_FOCUS,          // i0 = focused
	CP_EV_POPUP_DONE,     // the popup is dismissed (a press outside it, or another app came forward)
	CP_EV_TEXT_INPUT,     // i0 = the input method serves the window (it's key)
	CP_EV_MENU,           // u0 = the chosen item's tag
	CP_EV_DROP,           // u0 = phase (platform.DropPhase); i0 = kind (platform.DropKind); d0,d1 = position;
	                      // s0 = on the drop, the text, or the files as a text/uri-list (malloc'd)
	CP_EV_IME,            // s0 = preedit (i0 = its cursor, bytes), s1 = commit; u0,u1 = bytes to
	                      // delete before/after the caret. s0 and s1 are malloc'd: the reader frees them.
	CP_EV_DRAGOUT,        // a drag out of the window ended: i0 = dropped (and taken)
	CP_EV_A11Y,           // an accessibility client's request (ax.h): u0 = the element's ID, i0 = the action
	                      // (AX_A_*); d0 = a number, s0 = text (malloc'd) to set
	CP_EV_POINTER_RELATIVE, // while locked (cp_window_lock_pointer): d0,d1 = moved by
	CP_EV_POPMENU,        // a pop-up menu (cp_window_popup_menu) closed: i0 = the chosen item's tag, or -1
};

// State flags, as platform's.
enum {
	CP_STATE_MAXIMIZED = 1 << 0,
	CP_STATE_FULLSCREEN = 1 << 1,
	CP_STATE_RESIZING = 1 << 2,
	CP_STATE_ACTIVATED = 1 << 3,
};

// Modifier flags, as platform's.
enum {
	CP_MOD_SHIFT = 1 << 0,
	CP_MOD_CTRL = 1 << 1,
	CP_MOD_ALT = 1 << 2,
	CP_MOD_SUPER = 1 << 3,
	CP_CAPS = 1 << 8, // (a key event's only)
};

typedef struct {
	int type;
	uintptr_t window; // the id given to cp_window_create
	int32_t i0, i1;
	uint32_t u0, u1, u2;
	double d0, d1;
	char text[32];
	char *s0, *s1;
	uint32_t mods;
} cp_event;

typedef struct cp_window cp_window;

// The app: call cp_open first, on the main thread.
int cp_open(char *err, int errlen);
int cp_wait(double timeout); // runs the event loop until events are queued or timeout (seconds; < 0 forever)
int cp_next_event(cp_event *ev);
void cp_wake(void); // safe from any thread
uint32_t cp_mods(void);
void cp_set_clipboard(const char *text);
void cp_clipboard_clear(void);
void cp_clipboard_add(const char *type, const void *data, int len); // (after a clear)
char *cp_clipboard_types(void); // malloc'd, a line each, or NULL
void *cp_clipboard_data(const char *type, int *len); // malloc'd, or NULL
char *cp_clipboard(void); // malloc'd, or NULL

// Windows.
cp_window *cp_window_create(uintptr_t id, int w, int h, char *err, int errlen);
void cp_window_destroy(cp_window *w);
void cp_window_set_title(cp_window *w, const char *title);
// cp_screen_info gives the window's screen in points (its frame, and the
// visible part's offset from its top left and size: without the menu bar
// and Dock) and how many screens there are; 0 if it has none.
int cp_screen_info(cp_window *w, int *out); // out: w, h, availX, availY, availW, availH, count
void cp_window_set_min_size(cp_window *w, int width, int height);
void cp_window_start_move(cp_window *w);
void cp_window_set_maximized(cp_window *w, int on);
void cp_window_set_fullscreen(cp_window *w, int on);
// cp_window_lock_pointer keeps the pointer where it is, hidden, its
// moves coming as CP_EV_POINTER_RELATIVE, or lets it go.
void cp_window_lock_pointer(cp_window *w, int on);
// cp_window_answer_drop says whether what's dragged over w would be taken
// where it is.
void cp_window_answer_drop(cp_window *w, int ok);
// cp_window_keep_awake keeps the display from sleeping, or not.
void cp_window_keep_awake(cp_window *w, int on);
void cp_window_minimize(cp_window *w);
void cp_window_request_attention(cp_window *w);
void cp_window_activate(cp_window *w);
// cp_window_start_drag drags files (n paths) or, with none, text out of
// the window, from the last press; it reports whether it started.
int cp_window_start_drag(cp_window *w, int n, const char **paths, const char *text);
void cp_window_set_cursor(cp_window *w, int cursor);
// The pointer over w is a picture, as gp_window_set_cursor_picture's.
void cp_window_set_cursor_picture(cp_window *w, unsigned id, const unsigned char *pix, int pw, int ph, int lw, int lh,
                                  int hx, int hy);
// Whether zeropoint draws the title bar (its content under a hidden,
// transparent one; the system still drawing the border, shadow and
// corners), or the system does. The content keeps its size. A window
// is configured (CP_EV_CONFIGURE) once this has said which.
void cp_window_set_titlebar(cp_window *w, int own); // own: as CP_EV_CONFIGURE's u2
// The system's buttons in zeropoint's title bar (own 2): their size, and
// where they go (their top-left, in the content's top-left coordinates),
// or hidden.
void cp_window_controls_size(cp_window *w, int *width, int *height);
void cp_window_place_controls(cp_window *w, int x, int y, int show);
void cp_window_set_toolbar(cp_window *w, int on);
// The focused text field, for the input method (enabled 0: none): text
// around the caret, the caret and anchor as byte offsets into it, the
// caret's rectangle (logical, the view's top-left coordinates), and
// whether the last change came from the input method.
void cp_window_set_text_input(cp_window *w, int enabled, const char *text, int cursor, int anchor,
                              int cx, int cy, int cw, int ch, int from_ime);
// Glass: whether the system blurs behind windows (not with Reduce
// Transparency on), and the n regions it blurs behind the window, each
// 9 floats: x, y, w, h in view points, corner radii tl tr br bl, and
// zeropoint's Material.
int cp_glass_supported(void);
void cp_window_set_glass(cp_window *w, const float *g, int n);
int cp_window_prepare(cp_window *w, int buf_w, int buf_h, int surf_w, int surf_h, int geo_x, int geo_y);
void cp_window_present(cp_window *w);
// Where a window's geometry is (top left, in global coordinates that grow
// down from the primary screen's top), and its screen's usable area.
void cp_window_geometry(cp_window *w, int *x, int *y);
// cp_monitor_at is monitor i's frame (or, with usable, the part of it
// windows may use): x, y, w, h from the first's top left; 0 past the last.
int cp_monitor_at(int i, int usable, int *out, char *name, int namelen);
// cp_window_frame is the window's, title bar and all, in the same terms;
// cp_window_put moves its top left.
void cp_window_frame(cp_window *w, int *out);
void cp_window_put(cp_window *w, int x, int y);
void cp_window_screen(cp_window *w, int *x, int *y, int *width, int *height);

// A window's menu bar, shown while it's the key window, after the app
// menu: n menus, they and their items in preorder, each followed by its
// children. Choosing an item sends
// CP_EV_MENU with its tag. Shortcuts show but don't act: the window gets
// their keys.
enum { CP_MENU_DISABLED = 1, CP_MENU_CHECKABLE = 2, CP_MENU_CHECKED = 4, CP_MENU_RADIO = 8, CP_MENU_SEPARATOR = 16,
       // Shown in the app menu, not where they are: About, Settings.
       CP_MENU_ABOUT = 32, CP_MENU_SETTINGS = 64,
       CP_MENU_HEADER = 128 }; // a section's title (pop-up menus)
typedef struct {
	const char *label, *key; // key: the key equivalent's character ("" for none)
	uint32_t mods;           // CP_MOD_* (CTRL is Command)
	int tag, flags, children;
	const char *detail;        // pop-up menus: shown dimmed after the label (NULL: none)
	const unsigned char *icon; // pop-up menus: an alpha mask icon_size square, 16 points (NULL: none)
	int icon_size;
	float icon_rgba[4];        // the icon's colour (alpha 0: the text's)
} cp_menu_item;
void cp_window_set_menu(cp_window *w, cp_menu_item *items, int n);

// Status items (by the app's number for each).
void cp_status_text(int sid, const char *text, const char *tip);
void cp_status_icon(int sid, const unsigned char *mask, int n);
void cp_status_menu(int sid, cp_menu_item *items, int n, int activatable);
void cp_status_remove(int sid);

// Hot keys: keycode a virtual key (kVK_*), mods CP_MOD_*; 0 if taken.
int cp_hotkey_register(int id, int keycode, uint32_t mods);
void cp_hotkey_unregister(int id);
// A pop-up menu of n items (as a menu bar's menu's), shown once the call
// has returned (the app draws meanwhile, from cpLive): at x, y in the
// view, or below the rectangle x, y, aw, ah (below), or over it with the
// item tagged sel_tag level with it (sel_tag >= 0), at least aw wide.
// Its end is CP_EV_POPMENU.
void cp_window_popup_menu(cp_window *w, cp_menu_item *items, int n, double x, double y, double aw, double ah,
                          int below, int sel_tag);

// Popups: placed (their geometry's top left, globally) by the caller.
cp_window *cp_popup_create(cp_window *parent, uintptr_t id);
void cp_popup_place(cp_window *w, int gx, int gy);

// Accessibility (ax.m): whether a client has asked about w's elements,
// and their description, n of them (focus: the focused one's ID, or 0).
int cp_window_ax_wanted(cp_window *w);
void cp_window_set_ax(cp_window *w, const cp_ax_node *nodes, int n, uint32_t focus);

// cp_metal: windows draw with Metal (cp_window_layer), not GL.
int cp_metal(void);
// cp_window_layer is w's CAMetalLayer (NULL drawing with GL).
void *cp_window_layer(cp_window *w);

#endif
