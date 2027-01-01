// cp.m: zeropoint's Cocoa shim (see cp.h). Manual reference counting.

#ifndef GL_SILENCE_DEPRECATION
#define GL_SILENCE_DEPRECATION
#endif
#import <Cocoa/Cocoa.h>
#import <OpenGL/gl3.h>
#import <Metal/Metal.h>
#import <QuartzCore/CAMetalLayer.h>
#include <stdlib.h>
#include <string.h>
#include "cp.h"

// ------------------------------------------------------------ the queue --

static cp_event *queue;
static int queue_len, queue_cap, queue_head;

// Callbacks that come outside an event (an input method answering after
// the key, out of process) still wake cp_wait: once until it sees it.
static int wake_posted;
void cp_wake(void);

static cp_event *push(int type, uintptr_t window) {
	if (!wake_posted) {
		wake_posted = 1;
		cp_wake();
	}
	if (queue_len == queue_cap) {
		queue_cap = queue_cap ? queue_cap * 2 : 64;
		queue = realloc(queue, queue_cap * sizeof *queue);
	}
	cp_event *ev = &queue[queue_len++];
	memset(ev, 0, sizeof *ev);
	ev->type = type, ev->window = window;
	return ev;
}

cp_event *cp_push(int type, uintptr_t window) { return push(type, window); }

int cp_next_event(cp_event *ev) {
	if (queue_head == queue_len) {
		queue_head = queue_len = 0;
		return 0;
	}
	*ev = queue[queue_head++];
	return 1;
}

// ----------------------------------------------------------------- keys --

// Mac virtual key codes (Carbon's kVK_*) to evdev codes and, for keys that
// type no text, X keysyms.
typedef struct {
	uint16_t evdev;
	uint32_t keysym;
} keymap;

static const keymap keys[128] = {
	[0x00] = {30}, [0x01] = {31}, [0x02] = {32}, [0x03] = {33}, [0x04] = {35}, [0x05] = {34},
	[0x06] = {44}, [0x07] = {45}, [0x08] = {46}, [0x09] = {47}, [0x0A] = {86}, [0x0B] = {48},
	[0x0C] = {16}, [0x0D] = {17}, [0x0E] = {18}, [0x0F] = {19}, [0x10] = {21}, [0x11] = {20},
	[0x12] = {2}, [0x13] = {3}, [0x14] = {4}, [0x15] = {5}, [0x16] = {7}, [0x17] = {6},
	[0x18] = {13}, [0x19] = {10}, [0x1A] = {8}, [0x1B] = {12}, [0x1C] = {9}, [0x1D] = {11},
	[0x1E] = {27}, [0x1F] = {24}, [0x20] = {22}, [0x21] = {26}, [0x22] = {23}, [0x23] = {25},
	[0x24] = {28, 0xff0d},  // Return
	[0x25] = {38}, [0x26] = {36}, [0x27] = {40}, [0x28] = {37}, [0x29] = {39}, [0x2A] = {43},
	[0x2B] = {51}, [0x2C] = {53}, [0x2D] = {49}, [0x2E] = {50}, [0x2F] = {52},
	[0x30] = {15, 0xff09},  // Tab
	[0x31] = {57},          // Space
	[0x32] = {41},          // `
	[0x33] = {14, 0xff08},  // Delete (backspace)
	[0x35] = {1, 0xff1b},   // Escape
	[0x36] = {126, 0xffec}, // right Command: Super_R
	[0x37] = {125, 0xffeb}, // Command: Super_L
	[0x38] = {42, 0xffe1},  // Shift_L
	[0x39] = {58, 0xffe5},  // Caps_Lock
	[0x3A] = {56, 0xffe9},  // Option: Alt_L
	[0x3B] = {29, 0xffe3},  // Control_L
	[0x3C] = {54, 0xffe2},  // Shift_R
	[0x3D] = {100, 0xffea}, // Alt_R
	[0x3E] = {97, 0xffe4},  // Control_R
	[0x40] = {187, 0xffce}, // F17
	[0x41] = {83, 0xffae},  // KP_Decimal
	[0x43] = {55, 0xffaa},  // KP_Multiply
	[0x45] = {78, 0xffab},  // KP_Add
	[0x47] = {69, 0xff7f},  // Clear: Num_Lock
	[0x4B] = {98, 0xffaf},  // KP_Divide
	[0x4C] = {96, 0xff8d},  // KP_Enter
	[0x4E] = {74, 0xffad},  // KP_Subtract
	[0x4F] = {188, 0xffcf}, // F18
	[0x50] = {189, 0xffd0}, // F19
	[0x51] = {117, 0xffbd}, // KP_Equal
	[0x52] = {82, 0xffb0}, [0x53] = {79, 0xffb1}, [0x54] = {80, 0xffb2}, [0x55] = {81, 0xffb3},
	[0x56] = {75, 0xffb4}, [0x57] = {76, 0xffb5}, [0x58] = {77, 0xffb6}, [0x59] = {71, 0xffb7},
	[0x5A] = {190, 0xffd1}, // F20
	[0x5B] = {72, 0xffb8}, [0x5C] = {73, 0xffb9},
	[0x60] = {63, 0xffc2}, // F5
	[0x61] = {64, 0xffc3}, // F6
	[0x62] = {65, 0xffc4}, // F7
	[0x63] = {61, 0xffc0}, // F3
	[0x64] = {66, 0xffc5}, // F8
	[0x65] = {67, 0xffc6}, // F9
	[0x67] = {87, 0xffc8}, // F11
	[0x69] = {183, 0xffca}, // F13
	[0x6A] = {186, 0xffcd}, // F16
	[0x6B] = {184, 0xffcb}, // F14
	[0x6D] = {68, 0xffc7}, // F10
	[0x6E] = {127, 0xff67}, // the context-menu key: Menu
	[0x6F] = {88, 0xffc9}, // F12
	[0x71] = {185, 0xffcc}, // F15
	[0x72] = {110, 0xff63}, // Help: Insert
	[0x73] = {102, 0xff50}, // Home
	[0x74] = {104, 0xff55}, // Page_Up
	[0x75] = {111, 0xffff}, // forward Delete
	[0x76] = {62, 0xffc1}, // F4
	[0x77] = {107, 0xff57}, // End
	[0x78] = {60, 0xffbf}, // F2
	[0x79] = {109, 0xff56}, // Page_Down
	[0x7A] = {59, 0xffbe}, // F1
	[0x7B] = {105, 0xff51}, // Left
	[0x7C] = {106, 0xff53}, // Right
	[0x7D] = {108, 0xff54}, // Down
	[0x7E] = {103, 0xff52}, // Up
};

// keysym_of is the X keysym for a character: Latin-1 as itself, the rest
// as Unicode keysyms.
static uint32_t keysym_of(NSString *s) {
	if (s.length == 0) return 0;
	uint32_t c = [s characterAtIndex:0];
	if (CFStringIsSurrogateHighCharacter(c) && s.length > 1)
		c = CFStringGetLongCharacterForSurrogatePair(c, [s characterAtIndex:1]);
	if (c >= 0xF700 && c <= 0xF8FF) return 0; // AppKit's function keys
	if (c == 0x7f || c < 0x20) return 0;
	if (c < 0x100) return c;
	return 0x01000000 | c;
}

static uint32_t mods_of(NSEventModifierFlags f) {
	uint32_t m = 0;
	if (f & NSEventModifierFlagShift) m |= CP_MOD_SHIFT;
	if (f & NSEventModifierFlagControl) m |= CP_MOD_CTRL;
	if (f & NSEventModifierFlagOption) m |= CP_MOD_ALT;
	if (f & NSEventModifierFlagCommand) m |= CP_MOD_SUPER;
	return m;
}

uint32_t cp_mods(void) { return mods_of([NSEvent modifierFlags]); }

// ------------------------------------------------------------- windows --

struct cp_window {
	uintptr_t id;
	int drop_no; // what's dragged over it wouldn't be taken where it is
	NSWindow *win;
	id view;
	int shown;
	uint32_t serial;
	int buf_w, buf_h;
	NSCursor *cursor;
	unsigned cursor_pic; // the picture it is (0: none)
	// A popup: its parent (a window or popup), and where its geometry's
	// top left goes, in global top-left coordinates.
	cp_window *parent;
	int gx, gy;
	// The input method's view of the focused text field: its text around
	// the caret, the selection (UTF-16, as AppKit counts), the caret's
	// rectangle, and the composition in progress.
	int ime_on;
	NSMutableString *text;
	NSRange sel;
	NSRect caret;
	NSString *marked;
	NSRange marked_sel;
	NSMenu *bar; // its menu bar, or nil for the app's own
	int own_titlebar; // as CP_EV_CONFIGURE's u2
	int ctl_x, ctl_y, ctl_show, ctl_set; // where the system's buttons go (own 2)
	int ctl_moved; NSRect ctl_box, ctl_btn[3]; // AppKit's layout, before they were moved
	// In a full-screen transition, changing the toolbar throws (AppKit
	// counts its toolbar's transitions): the change waits for its end.
	int fs_moving;
	int locked; // the pointer is (cp_window_lock_pointer)
	id awake;   // the activity keeping the display on, or nil
	int toolbar_later; // 0 none, else on + 1
	int deco_known; // asked for: until then, no configure
	// Glass (cp_window_set_glass): the system blurs what's behind the
	// window under effect views (fx), below the GL view; both are in
	// glass_box, the window's content from the first glass on.
	int glass;
	NSView *glass_box;
	NSMutableArray<NSVisualEffectView *> *fx;
	void *ax; // its elements, for accessibility clients (ax.m); a window's, not a popup's
};

static void fs_moved(cp_window *w);

void *ax_new(void *view, uintptr_t win);
void ax_free(void *r);
int ax_wanted(void *r);
void ax_set(void *r, const cp_ax_node *ns, int n, uint32_t focus);
NSArray *ax_children(void *r);
id ax_hit(void *r, NSPoint p);
id ax_focused(void *r);

static NSMenu *app_bar; // the menu bar of windows without one: the app menu

// One context draws every window and popup, switching drawables, as
// zeropoint's renderer keeps its GL objects (VAOs among them, which
// contexts don't share) in one.
static NSOpenGLContext *gl;
static id gl_view;
// use_metal: windows draw with Metal, into their views' CAMetalLayers,
// not with the GL context (ZP_RENDERER=gl, or no Metal device: GL).
static int use_metal;

int cp_metal(void) { return use_metal; }

// primary_h is the primary screen's height: Cocoa's screen coordinates
// grow upward from its bottom; zeropoint's grow downward from its top.
static CGFloat primary_h(void) { return NSScreen.screens.count ? NSScreen.screens[0].frame.size.height : 0; }

static uint32_t window_state(cp_window *w) {
	uint32_t s = 0;
	if (w->win.isKeyWindow) s |= CP_STATE_ACTIVATED;
	if (w->win.styleMask & NSWindowStyleMaskFullScreen) s |= CP_STATE_FULLSCREEN;
	else if (w->win.isZoomed) s |= CP_STATE_MAXIMIZED;
	if (w->win.inLiveResize) s |= CP_STATE_RESIZING;
	return s;
}

static void configure(cp_window *w) {
	if (w->parent || !w->deco_known) return; // popups are placed, not configured
	NSRect r = [w->win contentRectForFrameRect:w->win.frame];
	cp_event *ev = push(CP_EV_CONFIGURE, w->id);
	ev->i0 = (int)r.size.width, ev->i1 = (int)r.size.height;
	ev->u0 = ++w->serial;
	ev->u1 = window_state(w);
	ev->u2 = w->own_titlebar;
}

// The cursor AppKit has under a name of its own (help, a diagonal arrow:
// not in its headers), or other.
static NSCursor *named_cursor(NSString *name, NSCursor *other) {
	SEL s = NSSelectorFromString(name);
	if (![NSCursor respondsToSelector:s]) return other;
	id c = [NSCursor performSelector:s];
	return [c isKindOfClass:[NSCursor class]] ? c : other;
}

static NSCursor *no_cursor(void) {
	static NSCursor *none;
	if (!none) {
		NSImage *img = [[[NSImage alloc] initWithSize:NSMakeSize(1, 1)] autorelease];
		none = [[NSCursor alloc] initWithImage:img hotSpot:NSZeroPoint];
	}
	return none;
}

// cursor_of is platform.go's Cursor c.
static NSCursor *cursor_of(int c) {
	NSCursor *arrow = [NSCursor arrowCursor];
	switch (c) {
	case 1: return [NSCursor pointingHandCursor];
	case 2: return [NSCursor IBeamCursor];
	case 3: case 27: return named_cursor(@"_moveCursor", [NSCursor openHandCursor]);
	case 25: return [NSCursor openHandCursor];
	case 26: return [NSCursor closedHandCursor];
	case 4: case 5: case 13: case 31: return [NSCursor resizeUpDownCursor];
	case 6: case 7: case 12: case 30: return [NSCursor resizeLeftRightCursor];
	case 9: case 10: case 32: return named_cursor(@"_windowResizeNorthWestSouthEastCursor", arrow);
	case 8: case 11: case 33: return named_cursor(@"_windowResizeNorthEastSouthWestCursor", arrow);
	case 14: return [NSCursor contextualMenuCursor];
	case 15: return named_cursor(@"_helpCursor", arrow);
	case 16: case 17: return named_cursor(@"busyButClickableCursor", arrow);
	case 18: case 19: return [NSCursor crosshairCursor];
	case 20: return [NSCursor IBeamCursorForVerticalLayout];
	case 21: return [NSCursor dragLinkCursor];
	case 22: return [NSCursor dragCopyCursor];
	case 23: case 24: return [NSCursor operationNotAllowedCursor];
	case 28: return named_cursor(@"zoomInCursor", named_cursor(@"_zoomInCursor", arrow));
	case 29: return named_cursor(@"zoomOutCursor", named_cursor(@"_zoomOutCursor", arrow));
	case 34: return no_cursor();
	default: return arrow;
	}
}

@class CPView;

static int dismiss_popups(NSWindow *win);

@interface CPView : NSView <NSWindowDelegate, NSTextInputClient, NSDraggingSource> {
@public
	cp_window *w;
	NSTrackingArea *tracking;
	NSEvent *lastDown;
	// The key being interpreted, and whether the input method took it.
	NSEvent *cur;
	int handled, command;
}
@end

// dismiss_popups says the popups over win (and theirs) are dismissed; it
// reports whether there were any.
static int dismiss_popups(NSWindow *win) {
	int any = 0;
	for (NSWindow *c in win.childWindows) {
		if (![c.contentView isKindOfClass:NSClassFromString(@"CPView")]) continue;
		dismiss_popups(c);
		cp_window *pw = ((CPView *)c.contentView)->w;
		push(CP_EV_POPUP_DONE, pw->id);
		any = 1;
	}
	return any;
}


@implementation CPView

// Accessibility: the view is a group of zeropoint's elements (ax.m).
- (BOOL)isAccessibilityElement { return w && w->ax; }
- (NSAccessibilityRole)accessibilityRole { return NSAccessibilityGroupRole; }
- (NSArray *)accessibilityChildren { return w && w->ax ? ax_children(w->ax) : [super accessibilityChildren]; }
- (id)accessibilityHitTest:(NSPoint)p {
	id e = w && w->ax ? ax_hit(w->ax, p) : nil;
	return e ?: [super accessibilityHitTest:p];
}
- (id)accessibilityFocusedUIElement {
	id e = w && w->ax ? ax_focused(w->ax) : nil;
	return e ?: [super accessibilityFocusedUIElement];
}

- (BOOL)isFlipped { return YES; }
- (CALayer *)makeBackingLayer {
	if (!use_metal) return [super makeBackingLayer];
	CAMetalLayer *l = [CAMetalLayer layer];
	l.pixelFormat = MTLPixelFormatBGRA8Unorm;
	l.framebufferOnly = NO;
	l.maximumDrawableCount = 2;
	// The colors zeropoint draws are sRGB's: matched to the display.
	CGColorSpaceRef cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
	l.colorspace = cs;
	CGColorSpaceRelease(cs);
	l.opaque = w == NULL || (w->parent == NULL && !w->glass);
	l.needsDisplayOnBoundsChange = NO;
	return l;
}
- (BOOL)wantsUpdateLayer { return use_metal; }
- (void)updateLayer {} // drawn by the renderer, not AppKit
- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)e { return YES; }
- (BOOL)isOpaque { return w->parent == NULL && !w->glass; }
// zeropoint decides what moves the window (its title bar, StartMove),
// not the window server.
- (BOOL)mouseDownCanMoveWindow { return NO; }

- (void)updateTrackingAreas {
	if (tracking) {
		[self removeTrackingArea:tracking];
		[tracking release];
	}
	tracking = [[NSTrackingArea alloc] initWithRect:NSZeroRect
	                                        options:NSTrackingMouseEnteredAndExited | NSTrackingMouseMoved |
	                                                NSTrackingActiveAlways | NSTrackingInVisibleRect |
	                                                NSTrackingCursorUpdate
	                                          owner:self
	                                       userInfo:nil];
	[self addTrackingArea:tracking];
	[super updateTrackingAreas];
}

- (NSPoint)at:(NSEvent *)e { return [self convertPoint:e.locationInWindow fromView:nil]; }

- (void)pointer:(int)type event:(NSEvent *)e {
	if (w->locked && type == CP_EV_POINTER_MOTION) {
		if (e.type == NSEventTypeMouseMoved || e.type == NSEventTypeLeftMouseDragged ||
		    e.type == NSEventTypeRightMouseDragged || e.type == NSEventTypeOtherMouseDragged) {
			cp_event *ev = push(CP_EV_POINTER_RELATIVE, w->id);
			ev->d0 = e.deltaX, ev->d1 = e.deltaY;
		}
		return;
	}
	NSPoint p = [self at:e];
	cp_event *ev = push(type, w->id);
	ev->d0 = p.x, ev->d1 = p.y;
}

- (void)button:(uint32_t)code pressed:(int)pressed event:(NSEvent *)e {
	// A press outside its popups (in the window under them) dismisses
	// them, and the press goes no further, as Wayland's popup grabs do.
	if (pressed && !w->parent && dismiss_popups(w->win)) return;
	[self pointer:CP_EV_POINTER_MOTION event:e];
	cp_event *ev = push(CP_EV_POINTER_BUTTON, w->id);
	ev->u0 = code, ev->i0 = pressed;
	if (pressed) {
		[lastDown release];
		lastDown = [e retain];
	}
}

- (void)mouseEntered:(NSEvent *)e {
	[self pointer:CP_EV_POINTER_ENTER event:e];
	[w->cursor set];
}
- (void)mouseExited:(NSEvent *)e { push(CP_EV_POINTER_LEAVE, w->id); }
- (void)cursorUpdate:(NSEvent *)e { [w->cursor set]; }
- (void)mouseMoved:(NSEvent *)e { [self pointer:CP_EV_POINTER_MOTION event:e]; }
- (void)mouseDragged:(NSEvent *)e { [self pointer:CP_EV_POINTER_MOTION event:e]; }
- (void)rightMouseDragged:(NSEvent *)e { [self pointer:CP_EV_POINTER_MOTION event:e]; }
- (void)otherMouseDragged:(NSEvent *)e { [self pointer:CP_EV_POINTER_MOTION event:e]; }
- (void)mouseDown:(NSEvent *)e { [self button:0x110 pressed:1 event:e]; }
- (void)mouseUp:(NSEvent *)e { [self button:0x110 pressed:0 event:e]; }
- (void)rightMouseDown:(NSEvent *)e { [self button:0x111 pressed:1 event:e]; }
- (void)rightMouseUp:(NSEvent *)e { [self button:0x111 pressed:0 event:e]; }
- (void)otherMouseDown:(NSEvent *)e {
	if (e.buttonNumber >= 2 && e.buttonNumber <= 4) [self button:0x110 + (int)e.buttonNumber pressed:1 event:e];
}
- (void)otherMouseUp:(NSEvent *)e {
	if (e.buttonNumber >= 2 && e.buttonNumber <= 4) [self button:0x110 + (int)e.buttonNumber pressed:0 event:e];
}

- (void)scrollWheel:(NSEvent *)e {
	// The system's own momentum: zeropoint flings for itself after the
	// fingers lift.
	if (e.momentumPhase != NSEventPhaseNone) return;
	cp_event *ev = push(CP_EV_POINTER_AXIS, w->id);
	double dx = e.scrollingDeltaX, dy = e.scrollingDeltaY;
	if (e.hasPreciseScrollingDeltas) {
		ev->u0 = 2; // a touchpad
		ev->i0 = (e.phase & (NSEventPhaseEnded | NSEventPhaseCancelled)) != 0;
	} else {
		ev->u0 = 1; // a wheel, in lines: as Wayland's 15 px a notch
		dx *= 15, dy *= 15;
	}
	ev->d0 = -dx, ev->d1 = -dy;
	ev->u1 = (uint32_t)(e.timestamp * 1000);
}

- (void)key:(NSEvent *)e pressed:(int)pressed { [self key:e pressed:pressed text:nil]; }

// key: e as a key event; text, when given, is what it typed (composed by
// the input method: a dead key's accent and this key).
- (void)key:(NSEvent *)e pressed:(int)pressed text:(NSString *)typed {
	unsigned short kc = e.keyCode;
	keymap k = kc < 128 ? keys[kc] : (keymap){0};
	// A modifier's (flagsChanged) has no characters or repeat: asked, AppKit
	// throws.
	int typing = e.type == NSEventTypeKeyDown || e.type == NSEventTypeKeyUp;
	cp_event *ev = push(CP_EV_KEY, w->id);
	ev->u1 = k.evdev;
	ev->i0 = pressed;
	ev->i1 = pressed && typing && e.isARepeat;
	uint32_t sym = k.keysym;
	uint32_t unshifted = k.keysym;
	if (!sym && typing) {
		sym = keysym_of(e.charactersIgnoringModifiers);
		if (@available(macOS 10.15, *)) unshifted = keysym_of([e charactersByApplyingModifiers:0]);
		else unshifted = sym;
		if (!unshifted) unshifted = sym;
	}
	ev->u0 = sym, ev->u2 = unshifted;
	NSEventModifierFlags f = e.modifierFlags;
	ev->mods = mods_of(f) | (f & NSEventModifierFlagCapsLock ? CP_CAPS : 0);
	if (typed) {
		const char *u = typed.UTF8String;
		if (u && strlen(u) < sizeof ev->text) strcpy(ev->text, u);
		if (keysym_of(typed)) ev->u0 = keysym_of(typed);
	} else if (pressed && typing && !(f & (NSEventModifierFlagControl | NSEventModifierFlagCommand))) {
		NSString *t = e.characters;
		if (keysym_of(t) && t.length) {
			const char *u = t.UTF8String;
			if (u && strlen(u) < sizeof ev->text) strcpy(ev->text, u);
		}
	}
}

// Keys go through the input method (dead keys, compositions, the accent
// menu) unless Command or Control is held: those are shortcuts. Keys it
// passes on as commands (arrows, Return, Backspace), or doesn't take,
// are key events. A held key repeats as itself outside text fields (the
// terminal's), rather than open the accent menu.
- (void)keyDown:(NSEvent *)e {
	NSEventModifierFlags f = e.modifierFlags;
	if ((f & (NSEventModifierFlagControl | NSEventModifierFlagCommand)) ||
	    (e.isARepeat && !w->ime_on && !w->marked.length)) {
		[self key:e pressed:1];
		return;
	}
	// The input method may answer later (out of process): what it took
	// is its, answered or not. A key it hands back as a command, or
	// doesn't take, goes as itself.
	cur = e, handled = 0, command = 0;
	BOOL took = [self.inputContext handleEvent:e];
	cur = nil;
	if (!handled && (!took || command)) [self key:e pressed:1];
}

// ------------------------------------------------------ NSTextInputClient --

static NSString *plain(id s) { return [s isKindOfClass:NSAttributedString.class] ? [s string] : s; }

static int utf8len(NSString *s) { return (int)[s lengthOfBytesUsingEncoding:NSUTF8StringEncoding]; }

// ime_push sends an update from the input method: rep (a range of the
// text, or NSNotFound) replaced, commit inserted, preedit shown with its
// cursor pcur characters in. The text kept here follows, for the input
// method's questions until zeropoint describes the field again.
static void ime_push(cp_window *w, NSRange rep, NSString *commit, NSString *preedit, NSUInteger pcur) {
	cp_event *ev = push(CP_EV_IME, w->id);
	NSMutableString *t = w->text;
	if (rep.location != NSNotFound && t) {
		NSUInteger lo = MIN(rep.location, t.length), hi = MIN(NSMaxRange(rep), t.length);
		NSUInteger ss = w->sel.location, se = NSMaxRange(w->sel);
		if (lo < ss) ev->u0 = utf8len([t substringWithRange:NSMakeRange(lo, ss - lo)]);
		if (hi > se) ev->u1 = utf8len([t substringWithRange:NSMakeRange(se, hi - se)]);
		NSUInteger a = MIN(lo, ss), b = MAX(hi, se);
		[t deleteCharactersInRange:NSMakeRange(a, b - a)];
		w->sel = NSMakeRange(a, 0);
	}
	if (commit.length) {
		ev->s1 = strdup(commit.UTF8String);
		if (t) {
			[t replaceCharactersInRange:w->sel withString:commit];
			w->sel = NSMakeRange(w->sel.location + commit.length, 0);
		}
	}
	if (!preedit) preedit = @"";
	ev->s0 = strdup(preedit.UTF8String);
	ev->i0 = utf8len([preedit substringToIndex:MIN(pcur, preedit.length)]);
}

- (BOOL)hasMarkedText { return w->marked.length > 0; }

- (NSRange)markedRange {
	return w->marked.length ? NSMakeRange(w->sel.location, w->marked.length) : NSMakeRange(NSNotFound, 0);
}

- (NSRange)selectedRange {
	if (w->marked.length) return NSMakeRange(w->sel.location + w->marked_sel.location, w->marked_sel.length);
	return w->sel;
}

- (void)setMarkedText:(id)string selectedRange:(NSRange)sr replacementRange:(NSRange)rep {
	NSString *s = plain(string);
	[w->marked release];
	w->marked = s.length ? [s copy] : nil;
	w->marked_sel = sr;
	handled = 1;
	if (w->ime_on) ime_push(w, rep, nil, s, sr.location);
}

- (void)unmarkText {
	NSString *m = w->marked;
	w->marked = nil;
	if (m.length && w->ime_on) ime_push(w, NSMakeRange(NSNotFound, 0), m, nil, 0);
	[m release];
}

- (NSArray<NSAttributedStringKey> *)validAttributesForMarkedText { return @[]; }

// doc is the field as the input method sees it: the composition in it,
// in place of the selection.
static NSString *doc(cp_window *w) {
	if (!w->text) return w->marked ? w->marked : @"";
	if (!w->marked.length) return w->text;
	return [w->text stringByReplacingCharactersInRange:w->sel withString:w->marked];
}

- (NSAttributedString *)attributedSubstringForProposedRange:(NSRange)r actualRange:(NSRangePointer)actual {
	NSString *t = doc(w);
	if (r.location >= t.length) return nil;
	r.length = MIN(r.length, t.length - r.location);
	if (actual) *actual = r;
	return [[[NSAttributedString alloc] initWithString:[t substringWithRange:r]] autorelease];
}

// Text typed: into the field through the input method, or, outside one,
// as the key's text. A function key's private-use character isn't text:
// the key goes as itself.
- (void)insertText:(id)string replacementRange:(NSRange)rep {
	NSString *s = plain(string);
	int composed = w->marked.length > 0;
	[w->marked release];
	w->marked = nil;
	if (s.length == 1 && !composed) {
		unichar c = [s characterAtIndex:0];
		if (c < 0x20 || c == 0x7f || (c >= 0xF700 && c <= 0xF8FF)) {
			command = 1;
			return;
		}
	}
	handled = 1;
	// (A key that's typed as it is stays a key, with its text: what has
	// the focus may want to know of it.)
	if (w->ime_on && (!cur || composed || rep.location != NSNotFound || !s.length ||
	                  utf8len(s) >= (int)sizeof ((cp_event *)0)->text)) // (more than a key holds)
		ime_push(w, rep, s, nil, 0);
	else if (cur && s.length) [self key:cur pressed:1 text:s];
}

- (void)doCommandBySelector:(SEL)sel { command = 1; } // the key goes as itself

- (NSUInteger)characterIndexForPoint:(NSPoint)p { return NSNotFound; }

// Where candidate windows go: under the caret.
- (NSRect)firstRectForCharacterRange:(NSRange)r actualRange:(NSRangePointer)actual {
	if (actual) *actual = r;
	NSRect c = w->ime_on ? w->caret : NSMakeRect(0, 0, 1, 1);
	return [w->win convertRectToScreen:[self convertRect:c toView:nil]];
}
- (void)keyUp:(NSEvent *)e { [self key:e pressed:0]; }

// A modifier going down or up: which, from its device flag.
- (void)flagsChanged:(NSEvent *)e {
	unsigned short kc = e.keyCode;
	NSUInteger dev = 0;
	switch (kc) {
	case 0x38: dev = 0x0002; break; // NX_DEVICELSHIFTKEYMASK
	case 0x3C: dev = 0x0004; break;
	case 0x3B: dev = 0x0001; break;
	case 0x3E: dev = 0x2000; break;
	case 0x3A: dev = 0x0020; break;
	case 0x3D: dev = 0x0040; break;
	case 0x37: dev = 0x0008; break;
	case 0x36: dev = 0x0010; break;
	case 0x39: dev = NSEventModifierFlagCapsLock; break;
	default: return;
	}
	[self key:e pressed:(e.modifierFlags & dev) != 0];
}

// Keys with Command come here first: let keyDown have them (the menu's
// own, Quit, went before).
- (BOOL)performKeyEquivalent:(NSEvent *)e { return NO; }

// ------------------------------------------------- dragging in, dropping --

// What a drag offers that a window takes: files (1) or text (2), as
// platform.DropKind.
static int drop_kind(NSPasteboard *pb) {
	if ([pb canReadObjectForClasses:@[ NSURL.class ] options:@{NSPasteboardURLReadingFileURLsOnlyKey : @YES}]) return 1;
	if ([pb canReadObjectForClasses:@[ NSString.class ] options:nil]) return 2;
	return 0;
}

static NSString *drop_uris(NSPasteboard *pb) {
	NSArray<NSURL *> *urls = [pb readObjectsForClasses:@[ NSURL.class ]
	                                           options:@{NSPasteboardURLReadingFileURLsOnlyKey : @YES}];
	NSMutableString *list = [NSMutableString string];
	for (NSURL *u in urls) [list appendFormat:@"%@\r\n", u.absoluteURL.absoluteString];
	return list;
}

- (cp_event *)drag:(id<NSDraggingInfo>)d phase:(int)phase {
	cp_event *ev = push(CP_EV_DROP, w->id);
	NSPoint p = [self convertPoint:d.draggingLocation fromView:nil];
	ev->u0 = phase, ev->i0 = drop_kind(d.draggingPasteboard);
	ev->d0 = p.x, ev->d1 = p.y;
	return ev;
}

- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)d {
	if (!drop_kind(d.draggingPasteboard)) return NSDragOperationNone;
	w->drop_no = 0;
	cp_event *ev = [self drag:d phase:1];
	if (ev->i0 == 1) ev->s0 = strdup(drop_uris(d.draggingPasteboard).UTF8String);
	return NSDragOperationCopy;
}

- (NSDragOperation)draggingUpdated:(id<NSDraggingInfo>)d {
	if (!drop_kind(d.draggingPasteboard)) return NSDragOperationNone;
	[self drag:d phase:2];
	return w->drop_no ? NSDragOperationNone : NSDragOperationCopy;
}

- (void)draggingExited:(id<NSDraggingInfo>)d { [self drag:d phase:3]; }

// The drop: its text, or its files as a URI list (file URLs,
// percent-encoded, a line each), as Wayland's drops come.
- (BOOL)performDragOperation:(id<NSDraggingInfo>)d {
	NSPasteboard *pb = d.draggingPasteboard;
	int kind = drop_kind(pb);
	if (!kind) return NO;
	NSString *data = kind == 1 ? drop_uris(pb) : [pb stringForType:NSPasteboardTypeString];
	cp_event *ev = [self drag:d phase:4];
	ev->s0 = strdup(data ? data.UTF8String : "");
	return YES;
}

- (BOOL)windowShouldClose:(NSWindow *)sender {
	push(CP_EV_CLOSE, w->id);
	return NO;
}
static void place_controls(cp_window *w);
// While the window's resized AppKit keeps the event loop in its own:
// the app draws from inside it, to follow the pointer.
extern void cpLive(void);
- (void)windowDidResize:(NSNotification *)n {
	configure(w);
	place_controls(w);
	if (w->win.inLiveResize) cpLive();
}
- (void)windowDidEndLiveResize:(NSNotification *)n { configure(w); place_controls(w); }
- (void)windowDidBecomeKey:(NSNotification *)n {
	configure(w);
	place_controls(w);
	NSApp.mainMenu = w->bar ? w->bar : app_bar;
	push(CP_EV_FOCUS, w->id)->i0 = 1;
	push(CP_EV_TEXT_INPUT, w->id)->i0 = 1;
}
- (void)windowDidResignKey:(NSNotification *)n {
	configure(w);
	place_controls(w);
	push(CP_EV_FOCUS, w->id)->i0 = 0;
	push(CP_EV_TEXT_INPUT, w->id)->i0 = 0;
}
// A drag out (cp_window_start_drag): a copy, to other apps or this one;
// its end is CP_EV_DRAGOUT.
- (NSDragOperation)draggingSession:(NSDraggingSession *)s
    sourceOperationMaskForDraggingContext:(NSDraggingContext)c {
	return NSDragOperationCopy;
}
- (void)draggingSession:(NSDraggingSession *)s endedAtPoint:(NSPoint)p operation:(NSDragOperation)op {
	push(CP_EV_DRAGOUT, w->id)->i0 = op != NSDragOperationNone;
}

- (void)windowWillEnterFullScreen:(NSNotification *)n { w->fs_moving = 1; }
- (void)windowWillExitFullScreen:(NSNotification *)n { w->fs_moving = 1; }
- (void)windowDidEnterFullScreen:(NSNotification *)n { fs_moved(w); configure(w); }
- (void)windowDidExitFullScreen:(NSNotification *)n { fs_moved(w); configure(w); place_controls(w); }
- (void)windowDidFailToEnterFullScreen:(NSWindow *)win { fs_moved(w); }
- (void)windowDidFailToExitFullScreen:(NSWindow *)win { fs_moved(w); }
- (void)windowDidChangeBackingProperties:(NSNotification *)n {
	push(CP_EV_SCALE, w->id)->d0 = w->win.backingScaleFactor;
}

- (void)dealloc {
	[tracking release];
	[lastDown release];
	[super dealloc];
}

@end

// ----------------------------------------------------------------- app --

@interface CPDelegate : NSObject <NSApplicationDelegate>
@end

static NSMutableArray *windows; // the CPViews, to ask each to close on Quit

extern void cpQuitWindowless(void);
extern void cpReopen(void);

@implementation CPDelegate
// Quit asks every window to close, as their close buttons do: the app
// decides.
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)app {
	int any = 0;
	for (CPView *v in windows)
		if (!v->w->parent) push(CP_EV_CLOSE, v->w->id)->i0 = 1, any = 1;
	if (!any) cpQuitWindowless(); // (an app kept running in its status item)
	return NSTerminateCancel;
}
// The Dock icon clicked with no window showing.
- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)visible {
	if (!visible) cpReopen();
	return YES;
}
// Another app came forward: popups are dismissed, as on Wayland.
- (void)applicationDidResignActive:(NSNotification *)n {
	for (CPView *v in windows)
		if (v->w->parent) push(CP_EV_POPUP_DONE, v->w->id);
}
@end

static const short WAKE = 0x7a70;

// app_menu_item is the app menu (the app's name, bold, first in the
// menu bar): Hide, Hide Others, Show All, Quit.
static NSMenuItem *app_menu_item_with(NSMenuItem *about, NSMenuItem *settings) {
	// The bundle's name, or outside one the binary's.
	NSBundle *b = NSBundle.mainBundle;
	NSString *name = [b objectForInfoDictionaryKey:@"CFBundleDisplayName"];
	if (!name.length) name = [b objectForInfoDictionaryKey:@"CFBundleName"];
	if (!name.length) name = [[NSProcessInfo processInfo] processName];
	NSMenuItem *appItem = [[[NSMenuItem alloc] init] autorelease];
	NSMenu *m = [[[NSMenu alloc] initWithTitle:name] autorelease];
	m.autoenablesItems = NO;
	if (about) {
		[m addItem:about];
		[m addItem:[NSMenuItem separatorItem]];
	}
	if (settings) {
		[m addItem:settings];
		[m addItem:[NSMenuItem separatorItem]];
	}
	NSMenuItem *services = [m addItemWithTitle:@"Services" action:NULL keyEquivalent:@""];
	services.submenu = [[[NSMenu alloc] initWithTitle:@"Services"] autorelease];
	NSApp.servicesMenu = services.submenu;
	[m addItem:[NSMenuItem separatorItem]];
	[m addItemWithTitle:[@"Hide " stringByAppendingString:name] action:@selector(hide:) keyEquivalent:@"h"];
	NSMenuItem *others = [m addItemWithTitle:@"Hide Others" action:@selector(hideOtherApplications:) keyEquivalent:@"h"];
	others.keyEquivalentModifierMask = NSEventModifierFlagCommand | NSEventModifierFlagOption;
	[m addItemWithTitle:@"Show All" action:@selector(unhideAllApplications:) keyEquivalent:@""];
	[m addItem:[NSMenuItem separatorItem]];
	[m addItemWithTitle:[@"Quit " stringByAppendingString:name] action:@selector(terminate:) keyEquivalent:@"q"];
	appItem.submenu = m;
	return appItem;
}

static NSMenuItem *app_menu_item(void) { return app_menu_item_with(nil, nil); }

// tidy drops the separators that moving items to the app menu left at a
// menu's ends or next to each other.
static void tidy(NSMenu *m) {
	for (NSInteger k = m.numberOfItems - 1; k >= 0; k--) {
		if (![m itemAtIndex:k].isSeparatorItem) continue;
		if (k == 0 || k == m.numberOfItems - 1 || [m itemAtIndex:k - 1].isSeparatorItem) [m removeItemAtIndex:k];
	}
	if (m.numberOfItems && [m itemAtIndex:0].isSeparatorItem) [m removeItemAtIndex:0];
}

// An app's menus show their shortcuts but leave the keys to the window,
// where zeropoint handles them (on every platform alike); only the app
// menu's own (Hide, Quit) act from the menu bar, which answers for its
// menus' key equivalents.
@interface CPBar : NSMenu
@end
@implementation CPBar
- (BOOL)performKeyEquivalent:(NSEvent *)e {
	return self.numberOfItems && [[self itemAtIndex:0].submenu performKeyEquivalent:e];
}
@end

// Choosing an item: CP_EV_MENU for its window (the represented object).
@interface CPMenuTarget : NSObject
@end
@implementation CPMenuTarget
- (void)chosen:(NSMenuItem *)it {
	push(CP_EV_MENU, (uintptr_t)[it.representedObject unsignedLongLongValue])->u0 = (uint32_t)it.tag;
}
@end
static CPMenuTarget *menu_target;

static NSEventModifierFlags ns_mods(uint32_t m) {
	NSEventModifierFlags f = 0;
	if (m & CP_MOD_CTRL) f |= NSEventModifierFlagCommand;
	if (m & CP_MOD_SUPER) f |= NSEventModifierFlagControl;
	if (m & CP_MOD_ALT) f |= NSEventModifierFlagOption;
	if (m & CP_MOD_SHIFT) f |= NSEventModifierFlagShift;
	return f;
}

// mask_image is an alpha mask (n pixels square) as a 16-point image: in
// rgba, or (with alpha 0) a template the menu tints as its text.
static NSImage *mask_image_pt(const unsigned char *a, int n, const float *rgba, double pt);
static NSImage *mask_image(const unsigned char *a, int n, const float *rgba) { return mask_image_pt(a, n, rgba, 16); }

static NSImage *mask_image_pt(const unsigned char *a, int n, const float *rgba, double pt) {
	NSBitmapImageRep *rep = [[[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
	                                                                 pixelsWide:n
	                                                                 pixelsHigh:n
	                                                              bitsPerSample:8
	                                                            samplesPerPixel:4
	                                                                   hasAlpha:YES
	                                                                   isPlanar:NO
	                                                             colorSpaceName:NSDeviceRGBColorSpace
	                                                                bytesPerRow:n * 4
	                                                               bitsPerPixel:32] autorelease];
	unsigned char *p = rep.bitmapData;
	int tmpl = rgba[3] <= 0;
	for (int i = 0; i < n * n; i++) { // premultiplied
		float al = tmpl ? a[i] : a[i] * rgba[3];
		for (int c = 0; c < 3; c++) p[i * 4 + c] = tmpl ? 0 : (unsigned char)(rgba[c] * al + 0.5f);
		p[i * 4 + 3] = (unsigned char)(al + 0.5f);
	}
	rep.size = NSMakeSize(pt, pt);
	NSImage *img = [[[NSImage alloc] initWithSize:NSMakeSize(pt, pt)] autorelease];
	[img addRepresentation:rep];
	img.template = tmpl;
	return img;
}

// add_items adds n items from items[*i] on (each with its children) to m.
// The items with roles found while adding a bar's: for its app menu.
static NSMenuItem *role_about, *role_settings;

static void add_items(NSMenu *m, cp_window *w, cp_menu_item *items, int *i, int n) {
	for (int k = 0; k < n; k++) {
		cp_menu_item *it = &items[(*i)++];
		if (it->flags & CP_MENU_SEPARATOR) {
			[m addItem:[NSMenuItem separatorItem]];
			continue;
		}
		NSString *title = [NSString stringWithUTF8String:it->label];
		if (it->flags & CP_MENU_HEADER) {
			if (@available(macOS 14, *)) {
				NSMenuItem *h = [NSMenuItem sectionHeaderWithTitle:title];
				h.tag = -1; // (never a chosen item's)
				[m addItem:h];
				continue;
			}
		}
		NSMenuItem *mi = [[[NSMenuItem alloc] initWithTitle:title action:NULL keyEquivalent:@""] autorelease];
		mi.enabled = !(it->flags & CP_MENU_DISABLED);
		if (it->detail && it->detail[0]) { // the label, then the detail dimmed
			NSFont *f = [NSFont menuFontOfSize:0];
			NSMutableAttributedString *a = [[[NSMutableAttributedString alloc]
			    initWithString:title
			        attributes:@{NSFontAttributeName : f}] autorelease];
			[a appendAttributedString:[[[NSAttributedString alloc]
			                              initWithString:[@"  " stringByAppendingString:@(it->detail)]
			                                  attributes:@{
				                                  NSFontAttributeName : f,
				                                  NSForegroundColorAttributeName : NSColor.secondaryLabelColor
			                                  }] autorelease]];
			mi.attributedTitle = a;
		}
		if (it->icon && it->icon_size > 0) mi.image = mask_image(it->icon, it->icon_size, it->icon_rgba);
		if (it->children) {
			NSMenu *sub = [[[NSMenu alloc] initWithTitle:title] autorelease];
			sub.autoenablesItems = NO;
			add_items(sub, w, items, i, it->children);
			tidy(sub);
			mi.submenu = sub;
		} else {
			mi.target = menu_target;
			mi.action = @selector(chosen:);
			mi.tag = it->tag;
			mi.representedObject = @((unsigned long long)(w ? w->id : 0));
			if (it->key[0]) {
				mi.keyEquivalent = [NSString stringWithUTF8String:it->key];
				mi.keyEquivalentModifierMask = ns_mods(it->mods);
			}
			if (it->flags & CP_MENU_CHECKABLE) {
				mi.state = it->flags & CP_MENU_CHECKED ? NSControlStateValueOn : NSControlStateValueOff;
				if (it->flags & CP_MENU_RADIO) {
					if (@available(macOS 11, *))
						mi.onStateImage = [NSImage imageWithSystemSymbolName:@"circle.fill" accessibilityDescription:nil];
				}
			}
			if (it->flags & CP_MENU_ABOUT) {
				role_about = mi;
				continue;
			}
			if (it->flags & CP_MENU_SETTINGS) {
				role_settings = mi;
				continue;
			}
		}
		[m addItem:mi];
	}
}

void cp_window_set_menu(cp_window *w, cp_menu_item *items, int n) {
	@autoreleasepool {
		if (!menu_target) menu_target = [[CPMenuTarget alloc] init];
		NSMenu *bar = nil;
		if (n > 0) {
			bar = [[CPBar alloc] init];
			role_about = role_settings = nil;
			NSMutableArray *menus = [NSMutableArray array];
			int i = 0;
			for (int t = 0; t < n; t++) {
				cp_menu_item *top = &items[i++];
				NSString *title = [NSString stringWithUTF8String:top->label];
				NSMenu *m = [[[NSMenu alloc] initWithTitle:title] autorelease];
				m.autoenablesItems = NO;
				add_items(m, w, items, &i, top->children);
				tidy(m);
				if (!m.numberOfItems && top->children) continue; // all moved to the app menu
				NSMenuItem *mi = [[[NSMenuItem alloc] initWithTitle:title action:NULL keyEquivalent:@""] autorelease];
				mi.submenu = m;
				mi.enabled = !(top->flags & CP_MENU_DISABLED);
				[menus addObject:mi];
			}
			[bar addItem:app_menu_item_with(role_about, role_settings)];
			for (NSMenuItem *mi in menus) [bar addItem:mi];
			role_about = role_settings = nil;
		}
		NSMenu *old = w->bar;
		w->bar = bar;
		if (w->win.isKeyWindow) NSApp.mainMenu = bar ? bar : app_bar;
		[old release];
	}
}

// ------------------------------------------------------- pop-up menus --

// A pop-up menu's choice, and the app drawing while it's open: AppKit
// tracks the menu in a loop of its own, where a timer calls cpLive, as a
// live resize does.
static NSInteger popup_chosen;
@interface CPPopTarget : NSObject
@end
@implementation CPPopTarget
- (void)chosen:(NSMenuItem *)it { popup_chosen = it.tag; }
- (void)tick:(NSTimer *)t { cpLive(); }
@end
static CPPopTarget *pop_target;

static void retarget(NSMenu *m) {
	for (NSMenuItem *mi in m.itemArray) {
		if (mi.submenu) retarget(mi.submenu);
		else if (mi.action == @selector(chosen:)) mi.target = pop_target;
	}
}

void cp_window_popup_menu(cp_window *w, cp_menu_item *items, int n, double x, double y, double aw, double ah,
                          int below, int sel_tag) {
	@autoreleasepool {
		if (!menu_target) menu_target = [[CPMenuTarget alloc] init];
		if (!pop_target) pop_target = [[CPPopTarget alloc] init];
		NSMenu *m = [[NSMenu alloc] initWithTitle:@""];
		m.autoenablesItems = NO;
		int i = 0;
		add_items(m, w, items, &i, n);
		tidy(m);
		retarget(m);
		NSMenuItem *pos = nil;
		NSPoint at = NSMakePoint(x, y);
		if (sel_tag >= 0) { // over the control, the chosen item's title on its own
			for (NSMenuItem *mi in m.itemArray)
				if (!mi.isSeparatorItem && mi.tag == sel_tag) pos = mi;
			m.minimumWidth = aw;
			at = NSMakePoint(x - 9, y + (ah - 22) / 2);
		} else if (below) {
			at = NSMakePoint(x, y + ah + 4);
		}
		NSView *v = [w->view retain];
		uintptr_t id = w->id;
		// From the run loop, not the main queue: AppKit dispatch_syncs to
		// the main queue while the menu's up (dismissing it, for one), so
		// a block on that queue running the menu would deadlock.
		CFRunLoopPerformBlock(CFRunLoopGetMain(), kCFRunLoopDefaultMode, ^{
			popup_chosen = -1;
			NSTimer *t = [NSTimer timerWithTimeInterval:1 / 60.0 target:pop_target selector:@selector(tick:)
			                                   userInfo:nil repeats:YES];
			[[NSRunLoop currentRunLoop] addTimer:t forMode:NSEventTrackingRunLoopMode];
			if (v.window) [m popUpMenuPositioningItem:pos atLocation:at inView:v];
			[t invalidate];
			push(CP_EV_POPMENU, id)->i0 = (int)popup_chosen;
			[m release];
			[v release];
		});
		CFRunLoopWakeUp(CFRunLoopGetMain());
	}
}

int cp_open(char *err, int errlen) {
	@autoreleasepool {
		if (![NSThread isMainThread]) {
			snprintf(err, errlen, "AppKit must run on the main thread");
			return 0;
		}
		const char *want = getenv("ZP_RENDERER");
		if (!want || strcmp(want, "gl") != 0) {
			id<MTLDevice> dev = MTLCreateSystemDefaultDevice();
			use_metal = dev != nil;
			[dev release];
		}
		NSOpenGLPixelFormatAttribute attrs[] = {
			NSOpenGLPFAOpenGLProfile, NSOpenGLProfileVersion4_1Core,
			NSOpenGLPFAColorSize, 24, NSOpenGLPFAAlphaSize, 8,
			NSOpenGLPFADoubleBuffer, 0,
		};
		NSOpenGLPixelFormat *pf = [[NSOpenGLPixelFormat alloc] initWithAttributes:attrs];
		if (!pf) {
			snprintf(err, errlen, "no OpenGL 4.1 core pixel format");
			return 0;
		}
		gl = use_metal ? nil : [[NSOpenGLContext alloc] initWithFormat:pf shareContext:nil];
		[pf release];
		if (!gl && !use_metal) {
			snprintf(err, errlen, "no OpenGL context");
			return 0;
		}

		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		[NSApp setDelegate:[[CPDelegate alloc] init]];
		windows = [[NSMutableArray alloc] init];

		app_bar = [[CPBar alloc] init];
		[app_bar addItem:app_menu_item()];
		NSApp.mainMenu = app_bar;

		[NSApp finishLaunching];
		[NSApp activateIgnoringOtherApps:YES];
	}
	return 1;
}

int cp_wait(double timeout) {
	@autoreleasepool {
		NSDate *until = timeout < 0 ? [NSDate distantFuture] : [NSDate dateWithTimeIntervalSinceNow:timeout];
		if (queue_len > queue_head) until = [NSDate distantPast];
		for (;;) {
			NSEvent *e = [NSApp nextEventMatchingMask:NSEventMaskAny untilDate:until inMode:NSDefaultRunLoopMode dequeue:YES];
			if (!e) break;
			if (e.type == NSEventTypeApplicationDefined && e.subtype == WAKE) {
				wake_posted = 0;
				until = [NSDate distantPast];
				continue;
			}
			// As [NSApp run] would, an exception in handling an event is
			// reported, not the end of the app.
			@try {
				[NSApp sendEvent:e];
				// AppKit drops key-ups with Command held; the window wants them.
				if (e.type == NSEventTypeKeyUp && (e.modifierFlags & NSEventModifierFlagCommand)) [NSApp.keyWindow sendEvent:e];
			} @catch (NSException *x) {
				[NSApp reportException:x];
			}
			[NSApp updateWindows];
			until = [NSDate distantPast];
		}
	}
	return 0;
}

void cp_wake(void) {
	@autoreleasepool {
		NSEvent *e = [NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint modifierFlags:0
		                               timestamp:0 windowNumber:0 context:nil subtype:WAKE data1:0 data2:0];
		[NSApp postEvent:e atStart:NO];
	}
}

void cp_set_clipboard(const char *text) {
	@autoreleasepool {
		NSPasteboard *pb = [NSPasteboard generalPasteboard];
		[pb clearContents];
		[pb setString:[NSString stringWithUTF8String:text] forType:NSPasteboardTypeString];
	}
}

void cp_clipboard_clear(void) {
	@autoreleasepool {
		[[NSPasteboard generalPasteboard] clearContents];
	}
}

void cp_clipboard_add(const char *type, const void *data, int len) {
	@autoreleasepool {
		NSData *b = len > 0 ? [NSData dataWithBytes:data length:len] : [NSData data];
		[[NSPasteboard generalPasteboard] setData:b forType:[NSString stringWithUTF8String:type]];
	}
}

char *cp_clipboard_types(void) {
	@autoreleasepool {
		NSArray *types = [[NSPasteboard generalPasteboard] types];
		return types ? strdup([types componentsJoinedByString:@"\n"].UTF8String) : NULL;
	}
}

void *cp_clipboard_data(const char *type, int *len) {
	@autoreleasepool {
		NSPasteboard *pb = [NSPasteboard generalPasteboard];
		NSString *t = [NSString stringWithUTF8String:type];
		NSData *b = [pb dataForType:t];
		if (!b && [t isEqualToString:NSPasteboardTypePNG]) {
			// (screenshots and many apps give a TIFF)
			NSData *tiff = [pb dataForType:NSPasteboardTypeTIFF];
			NSBitmapImageRep *rep = tiff ? [NSBitmapImageRep imageRepWithData:tiff] : nil;
			b = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
		}
		if (!b) return NULL;
		void *out = malloc(b.length + 1);
		memcpy(out, b.bytes, b.length);
		*len = (int)b.length;
		return out;
	}
}

char *cp_clipboard(void) {
	@autoreleasepool {
		NSString *s = [[NSPasteboard generalPasteboard] stringForType:NSPasteboardTypeString];
		return s ? strdup(s.UTF8String) : NULL;
	}
}

static cp_window *new_window(uintptr_t id, NSRect r, NSWindowStyleMask style, cp_window *parent) {
	cp_window *w = calloc(1, sizeof *w);
	w->id = id;
	w->parent = parent;
	w->cursor = [[NSCursor arrowCursor] retain];
	w->win = [[NSWindow alloc] initWithContentRect:r styleMask:style backing:NSBackingStoreBuffered defer:NO];
	w->win.releasedWhenClosed = NO;
	w->win.acceptsMouseMovedEvents = YES;
	w->win.tabbingMode = NSWindowTabbingModeDisallowed;
	CPView *v = [[CPView alloc] initWithFrame:NSMakeRect(0, 0, r.size.width, r.size.height)];
	v->w = w;
	if (use_metal) {
		v.wantsLayer = YES;
		v.layerContentsRedrawPolicy = NSViewLayerContentsRedrawNever;
	} else {
		v.wantsBestResolutionOpenGLSurface = YES;
	}
	w->view = v;
	w->win.contentView = v;
	if (!parent) [v registerForDraggedTypes:@[ NSPasteboardTypeFileURL, NSPasteboardTypeString ]];
	if (!parent) w->ax = ax_new(v, id);
	w->win.delegate = v;
	[windows addObject:v];
	return w;
}

cp_window *cp_window_create(uintptr_t id, int width, int height, char *err, int errlen) {
	@autoreleasepool {
		cp_window *w = new_window(id, NSMakeRect(0, 0, width, height),
		                          NSWindowStyleMaskTitled | NSWindowStyleMaskClosable |
		                              NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable,
		                          NULL);
		[w->win center];
		push(CP_EV_SCALE, id)->d0 = w->win.backingScaleFactor;
		configure(w);
		return w;
	}
}

// A popup: a borderless, see-through window over its parent (moving with
// it), drawn margin and all (zeropoint draws its shadow), never the key
// window: keys stay with the window, as zeropoint handles them there.
cp_window *cp_popup_create(cp_window *parent, uintptr_t id) {
	@autoreleasepool {
		cp_window *w = new_window(id, NSMakeRect(0, 0, 1, 1), NSWindowStyleMaskBorderless, parent);
		w->win.opaque = NO;
		w->win.backgroundColor = NSColor.clearColor;
		w->win.hasShadow = NO;
		w->win.level = NSPopUpMenuWindowLevel;
		// What it shows is its window's to describe (ax.m), as a menu.
		w->win.accessibilityElement = NO;
		return w;
	}
}

void cp_popup_place(cp_window *w, int gx, int gy) {
	w->gx = gx, w->gy = gy;
}

void cp_window_geometry(cp_window *w, int *x, int *y) {
	if (w->parent) {
		*x = w->gx, *y = w->gy;
		return;
	}
	NSView *v = w->view;
	NSRect r = [w->win convertRectToScreen:[v convertRect:v.bounds toView:nil]];
	*x = (int)r.origin.x;
	*y = (int)(primary_h() - (r.origin.y + r.size.height));
}

static void from_top(NSRect r, int *out) {
	out[0] = (int)r.origin.x;
	out[1] = (int)(primary_h() - NSMaxY(r));
	out[2] = (int)r.size.width;
	out[3] = (int)r.size.height;
}

int cp_monitor_at(int i, int usable, int *out, char *name, int namelen) {
	@autoreleasepool {
		if (i >= (int)NSScreen.screens.count) return 0;
		NSScreen *s = NSScreen.screens[i];
		from_top(usable ? s.visibleFrame : s.frame, out);
		snprintf(name, namelen, "%s", s.localizedName.UTF8String);
		return 1;
	}
}

void cp_window_frame(cp_window *w, int *out) { from_top(w->win.frame, out); }

void cp_window_put(cp_window *w, int x, int y) { [w->win setFrameTopLeftPoint:NSMakePoint(x, primary_h() - y)]; }

void cp_window_screen(cp_window *w, int *x, int *y, int *width, int *height) {
	cp_window *top = w;
	while (top->parent) top = top->parent;
	NSScreen *s = top->win.screen ? top->win.screen : NSScreen.mainScreen;
	NSRect r = s.visibleFrame;
	*x = (int)r.origin.x, *width = (int)r.size.width, *height = (int)r.size.height;
	*y = (int)(primary_h() - (r.origin.y + r.size.height));
}

void cp_window_destroy(cp_window *w) {
	@autoreleasepool {
		cp_window_lock_pointer(w, 0);
		cp_window_keep_awake(w, 0);
		if (gl_view == w->view) {
			[NSOpenGLContext clearCurrentContext];
			[gl clearDrawable];
			gl_view = nil;
		}
		if (w->parent && w->parent->win) [w->parent->win removeChildWindow:w->win];
		w->win.delegate = nil;
		ax_free(w->ax); // its elements go dead: clients may still hold them
		w->ax = NULL;
		[w->win close];
		[w->win release];
		[windows removeObject:w->view];
		[w->view release];
		[w->cursor release];
		[w->text release];
		[w->marked release];
		[w->fx release];
		[w->glass_box release];
		if (w->bar && NSApp.mainMenu == w->bar) NSApp.mainMenu = app_bar;
		[w->bar release];
		free(w);
	}
}

void cp_window_set_title(cp_window *w, const char *title) {
	@autoreleasepool {
		w->win.title = [NSString stringWithUTF8String:title];
		// which lays the title bar out again, putting the buttons back
		place_controls(w);
	}
}

int cp_screen_info(cp_window *w, int *out) {
	@autoreleasepool {
		NSScreen *s = w->win.screen ?: NSScreen.mainScreen;
		if (!s) return 0;
		NSRect f = s.frame, v = s.visibleFrame;
		out[0] = (int)f.size.width;
		out[1] = (int)f.size.height;
		out[2] = (int)(v.origin.x - f.origin.x);
		out[3] = (int)(NSMaxY(f) - NSMaxY(v)); // (from the top: the menu bar)
		out[4] = (int)v.size.width;
		out[5] = (int)v.size.height;
		out[6] = (int)NSScreen.screens.count;
		return 1;
	}
}

void cp_window_set_min_size(cp_window *w, int width, int height) { w->win.contentMinSize = NSMakeSize(width, height); }

// textImage is text drawn as a drag shows it: a line, cut short.
static NSImage *textImage(NSString *text) {
	NSString *line = [[text componentsSeparatedByCharactersInSet:NSCharacterSet.newlineCharacterSet] firstObject];
	if (line.length > 60) line = [[line substringToIndex:60] stringByAppendingString:@"…"];
	NSDictionary *attrs = @{
		NSFontAttributeName : [NSFont systemFontOfSize:13],
		NSForegroundColorAttributeName : NSColor.labelColor
	};
	NSSize size = [line sizeWithAttributes:attrs];
	size.width = ceil(size.width) + 12, size.height = ceil(size.height) + 6;
	return [NSImage imageWithSize:size
	                      flipped:NO
	               drawingHandler:^BOOL(NSRect r) {
		               [[NSColor.windowBackgroundColor colorWithAlphaComponent:0.85] setFill];
		               [[NSBezierPath bezierPathWithRoundedRect:r xRadius:6 yRadius:6] fill];
		               [line drawAtPoint:NSMakePoint(6, 3) withAttributes:attrs];
		               return YES;
	               }];
}

int cp_window_start_drag(cp_window *w, int n, const char **paths, const char *text) {
	CPView *v = w->view;
	NSEvent *e = v->lastDown;
	if (!e) return 0;
	NSPoint at = [v convertPoint:e.locationInWindow fromView:nil];
	NSMutableArray *items = [NSMutableArray array];
	for (int i = 0; i < n; i++) { // each file as Finder shows it: its icon
		NSURL *u = [NSURL fileURLWithPath:@(paths[i])];
		NSDraggingItem *it = [[[NSDraggingItem alloc] initWithPasteboardWriter:u] autorelease];
		NSImage *icon = [NSWorkspace.sharedWorkspace iconForFile:u.path];
		[it setDraggingFrame:NSMakeRect(at.x - 24 + 6 * i, at.y - 24 + 6 * i, 48, 48) contents:icon];
		[items addObject:it];
	}
	if (n == 0) {
		NSString *str = @(text);
		NSDraggingItem *it = [[[NSDraggingItem alloc] initWithPasteboardWriter:str] autorelease];
		NSImage *img = textImage(str);
		[it setDraggingFrame:NSMakeRect(at.x - 8, at.y - img.size.height / 2, img.size.width, img.size.height)
		            contents:img];
		[items addObject:it];
	}
	NSDraggingSession *s = [v beginDraggingSessionWithItems:items event:e source:v];
	s.animatesToStartingPositionsOnCancelOrFail = YES;
	return 1;
}

void cp_window_start_move(cp_window *w) {
	CPView *v = w->view;
	if (v->lastDown) [w->win performWindowDragWithEvent:v->lastDown];
}

void cp_window_set_maximized(cp_window *w, int on) {
	if (!w->win.isZoomed != !on) [w->win zoom:nil];
}

void cp_window_set_fullscreen(cp_window *w, int on) {
	if (!(w->win.styleMask & NSWindowStyleMaskFullScreen) != !on) [w->win toggleFullScreen:nil];
}

void cp_window_lock_pointer(cp_window *w, int on) {
	if (w->locked == !!on) return;
	w->locked = !!on;
	CGAssociateMouseAndMouseCursorPosition(!on);
	if (on) [NSCursor hide];
	else [NSCursor unhide];
}

void cp_window_answer_drop(cp_window *w, int ok) { w->drop_no = !ok; }

void cp_window_keep_awake(cp_window *w, int on) {
	if (on && !w->awake) {
		w->awake = [[[NSProcessInfo processInfo] beginActivityWithOptions:NSActivityIdleDisplaySleepDisabled
		                                                           reason:@"Keeping the screen on"] retain];
	} else if (!on && w->awake) {
		[[NSProcessInfo processInfo] endActivity:w->awake];
		[w->awake release];
		w->awake = nil;
	}
}

void cp_window_minimize(cp_window *w) { [w->win miniaturize:nil]; }

void cp_window_request_attention(cp_window *w) { [NSApp requestUserAttention:NSInformationalRequest]; }

void cp_window_activate(cp_window *w) {
	// (macOS 14's activate is cooperative: from a status item's menu,
	// another app's frontmost and doesn't yield, so it does nothing.)
	[NSApp activateIgnoringOtherApps:YES];
	if (w->win.miniaturized) [w->win deminiaturize:nil];
	[w->win makeKeyAndOrderFront:nil];
}

static void use_cursor(cp_window *w, NSCursor *c) {
	if (c == w->cursor) return;
	[w->cursor release];
	w->cursor = [c retain];
	NSPoint p = [w->view convertPoint:[w->win mouseLocationOutsideOfEventStream] fromView:nil];
	if (NSPointInRect(p, [w->view bounds])) [c set];
}

void cp_window_set_cursor(cp_window *w, int cursor) {
	w->cursor_pic = 0;
	use_cursor(w, cursor_of(cursor));
}

void cp_window_set_cursor_picture(cp_window *w, unsigned id, const unsigned char *pix, int pw, int ph, int lw, int lh,
                                  int hx, int hy) {
	if (w->cursor_pic == id) return;
	NSBitmapImageRep *rep = [[[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
	                                                                 pixelsWide:pw
	                                                                 pixelsHigh:ph
	                                                              bitsPerSample:8
	                                                            samplesPerPixel:4
	                                                                   hasAlpha:YES
	                                                                   isPlanar:NO
	                                                             colorSpaceName:NSDeviceRGBColorSpace
	                                                                bytesPerRow:pw * 4
	                                                               bitsPerPixel:32] autorelease];
	if (!rep) return;
	memcpy(rep.bitmapData, pix, (size_t)pw * ph * 4);
	rep.size = NSMakeSize(lw, lh);
	NSImage *img = [[[NSImage alloc] initWithSize:NSMakeSize(lw, lh)] autorelease];
	[img addRepresentation:rep];
	w->cursor_pic = id;
	use_cursor(w, [[[NSCursor alloc] initWithImage:img hotSpot:NSMakePoint(hx, hy)] autorelease]);
}

// cp_window_prepare readies the shared context to draw w: a surface of
// surf logical pixels into a buffer of buf pixels; for a popup, its
// geometry at (geo_x, geo_y) in the surface goes where it was placed.
// ------------------------------------------------------------- glass --

// CPGlassBox holds a window's effect views and, over them, its GL view,
// in the GL view's (flipped) coordinates.
@interface CPGlassBox : NSView
@end
@implementation CPGlassBox
- (BOOL)isFlipped { return YES; }
@end

int cp_glass_supported(void) {
	return !NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceTransparency;
}

// glass_material is zeropoint's Material as the system's.
static NSVisualEffectMaterial glass_material(int m) {
	switch (m) {
	case 2: return NSVisualEffectMaterialUnderWindowBackground;
	case 3: return NSVisualEffectMaterialTitlebar;
	case 4: return NSVisualEffectMaterialHeaderView;
	case 5: return NSVisualEffectMaterialMenu;
	case 6: return NSVisualEffectMaterialPopover;
	case 7: return NSVisualEffectMaterialHUDWindow;
	case 8: return NSVisualEffectMaterialWindowBackground;
	default: return NSVisualEffectMaterialSidebar;
	}
}

// glass_mask is a w x h rounded rectangle, corners tl tr br bl, for an
// effect view's maskImage (nil: square).
static NSImage *glass_mask(CGFloat w, CGFloat h, const float *r) {
	if (r[0] <= 0 && r[1] <= 0 && r[2] <= 0 && r[3] <= 0) return nil;
	CGFloat tl = r[0], tr = r[1], br = r[2], bl = r[3];
	return [NSImage imageWithSize:NSMakeSize(w, h) flipped:YES drawingHandler:^BOOL(NSRect b) {
		NSBezierPath *p = [NSBezierPath bezierPath];
		[p moveToPoint:NSMakePoint(tl, 0)];
		[p appendBezierPathWithArcFromPoint:NSMakePoint(w, 0) toPoint:NSMakePoint(w, h) radius:tr];
		[p appendBezierPathWithArcFromPoint:NSMakePoint(w, h) toPoint:NSMakePoint(0, h) radius:br];
		[p appendBezierPathWithArcFromPoint:NSMakePoint(0, h) toPoint:NSMakePoint(0, 0) radius:bl];
		[p appendBezierPathWithArcFromPoint:NSMakePoint(0, 0) toPoint:NSMakePoint(w, 0) radius:tl];
		[p closePath];
		[NSColor.blackColor set];
		[p fill];
		return YES;
	}];
}

void cp_window_set_glass(cp_window *w, const float *g, int n) {
	@autoreleasepool {
		if (w->parent) return;
		if (n > 0 && !w->glass_box) {
			// The GL view moves into a box that's the window's content,
			// keeping the keyboard if it had it.
			NSView *v = w->view;
			int first = w->win.firstResponder == v;
			CPGlassBox *box = [[CPGlassBox alloc] initWithFrame:v.frame];
			v.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
			w->win.contentView = box;
			[box addSubview:v];
			if (first) [w->win makeFirstResponder:v];
			w->glass_box = box;
			w->fx = [NSMutableArray new];
		}
		if (!w->glass_box) return;
		w->glass = n > 0;
		w->win.opaque = !w->glass;
		w->win.backgroundColor = w->glass ? NSColor.clearColor : NSColor.windowBackgroundColor;
		for (int i = 0; i < n; i++, g += 9) {
			NSVisualEffectView *fx;
			if (i < (int)w->fx.count) {
				fx = w->fx[i];
			} else {
				fx = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
				fx.blendingMode = NSVisualEffectBlendingModeBehindWindow;
				[w->fx addObject:fx];
				[fx release];
			}
			if (!fx.superview) [w->glass_box addSubview:fx positioned:NSWindowBelow relativeTo:w->view];
			NSVisualEffectMaterial m = glass_material((int)g[8]);
			fx.material = m;
			// Menus and popovers look active whatever the window is.
			fx.state = m == NSVisualEffectMaterialMenu || m == NSVisualEffectMaterialPopover || m == NSVisualEffectMaterialHUDWindow
			               ? NSVisualEffectStateActive
			               : NSVisualEffectStateFollowsWindowActiveState;
			fx.frame = NSMakeRect(g[0], g[1], g[2], g[3]);
			fx.maskImage = glass_mask(g[2], g[3], g + 4);
		}
		for (int i = n; i < (int)w->fx.count; i++) [w->fx[i] removeFromSuperview];
		[w->win invalidateShadow];
	}
}

int cp_window_prepare(cp_window *w, int buf_w, int buf_h, int surf_w, int surf_h, int geo_x, int geo_y) {
	if (w->parent) {
		NSRect f = NSMakeRect(w->gx - geo_x, primary_h() - (w->gy - geo_y + surf_h), surf_w, surf_h);
		if (!NSEqualRects(w->win.frame, f)) [w->win setFrame:f display:NO];
		if (!w->shown) {
			w->shown = 1;
			[w->parent->win addChildWindow:w->win ordered:NSWindowAbove];
			[w->win orderFront:nil];
		}
	} else if (!w->shown) {
		// On screen for the first frame: the context needs a visible
		// drawable.
		w->shown = 1;
		[w->win makeKeyAndOrderFront:nil];
	}
	if (use_metal) {
		CAMetalLayer *l = (CAMetalLayer *)((NSView *)w->view).layer;
		CGFloat scale = surf_w > 0 ? (CGFloat)buf_w / surf_w : 1;
		if (l.contentsScale != scale) l.contentsScale = scale;
		BOOL opaque = w->parent == NULL && !w->glass;
		if (l.opaque != opaque) l.opaque = opaque;
		// Only the window waits for the display (as GL's swap interval).
		l.displaySyncEnabled = w->parent == NULL;
		// A live resize's frames show with the window's new size.
		l.presentsWithTransaction = w->win.inLiveResize;
		return 1;
	}
	if (gl_view != w->view) {
		gl.view = w->view;
		gl_view = w->view;
		w->buf_w = w->buf_h = 0;
	}
	if (buf_w != w->buf_w || buf_h != w->buf_h) {
		[gl update];
		w->buf_w = buf_w, w->buf_h = buf_h;
	}
	GLint opaque = w->parent == NULL && !w->glass, swap = w->parent == NULL;
	[gl setValues:&opaque forParameter:NSOpenGLContextParameterSurfaceOpacity];
	// Only the window waits for the display: a popup drawn after it in the
	// same frame mustn't wait again.
	[gl setValues:&swap forParameter:NSOpenGLContextParameterSwapInterval];
	[gl makeCurrentContext];
	return 1;
}

int cp_window_ax_wanted(cp_window *w) { return ax_wanted(w->ax); }

void cp_window_set_ax(cp_window *w, const cp_ax_node *nodes, int n, uint32_t focus) {
	if (w->ax) ax_set(w->ax, nodes, n, focus);
}

void *cp_window_layer(cp_window *w) { return use_metal ? (void *)((NSView *)w->view).layer : NULL; }

void cp_window_present(cp_window *w) {
	if (!use_metal) [gl flushBuffer];
	if (!w->parent) push(CP_EV_FRAME, w->id);
}

// utf16 is how many UTF-16 units the first n bytes of s are.
static NSUInteger utf16(const char *s, int n) {
	NSString *t = [[NSString alloc] initWithBytes:s length:n encoding:NSUTF8StringEncoding];
	NSUInteger l = t.length;
	[t release];
	return l;
}

void cp_window_set_text_input(cp_window *w, int enabled, const char *text, int cursor, int anchor,
                              int cx, int cy, int cw, int ch, int from_ime) {
	@autoreleasepool {
		NSTextInputContext *ic = [w->view inputContext];
		if (!enabled) {
			w->ime_on = 0;
			[w->text release];
			w->text = nil;
			w->sel = NSMakeRange(0, 0);
			if (w->marked) {
				[w->marked release];
				w->marked = nil;
				[ic discardMarkedText];
			}
			return;
		}
		NSString *t = [NSString stringWithUTF8String:text];
		NSUInteger c = utf16(text, cursor), a = utf16(text, anchor);
		NSRange sel = NSMakeRange(MIN(c, a), c > a ? c - a : a - c);
		// The field changed under a composition (a click elsewhere in it,
		// another field): it's abandoned.
		int moved = !w->ime_on || ![w->text isEqualToString:t] || !NSEqualRanges(sel, w->sel);
		if (moved && !from_ime && w->marked) {
			[w->marked release];
			w->marked = nil;
			[ic discardMarkedText];
			ime_push(w, NSMakeRange(NSNotFound, 0), nil, nil, 0);
		}
		w->ime_on = 1;
		[w->text release];
		w->text = [t mutableCopy];
		w->sel = sel;
		w->caret = NSMakeRect(cx, cy, cw, ch);
		[ic invalidateCharacterCoordinates];
	}
}

static NSButton *window_button(cp_window *w, int i) {
	return [w->win standardWindowButton:NSWindowCloseButton + i];
}

// place_controls moves the system's buttons where zeropoint left room
// for them: AppKit lays the title bar out again on resizes, full screen
// and focus changes, so after each. The title bar's container is made as
// high as the room plus its margin above and below, so the buttons sit in
// it as AppKit has them (and their hover area with them).
static void place_controls(cp_window *w) {
	if (w->own_titlebar != 2 || !w->ctl_set || (w->win.styleMask & NSWindowStyleMaskFullScreen)) return;
	NSButton *b0 = window_button(w, 0);
	NSView *bar = b0.superview, *box = bar.superview;
	if (!box || !box.superview) return;
	if (!w->ctl_moved) {
		w->ctl_moved = 1;
		w->ctl_box = box.frame;
		for (int i = 0; i < 3; i++) w->ctl_btn[i] = window_button(w, i).frame;
	}
	CGFloat bh = NSHeight(b0.frame), gap = NSMinX(w->ctl_btn[1]) - NSMinX(w->ctl_btn[0]);
	CGFloat h = 2 * w->ctl_y + bh, top = NSHeight(box.superview.bounds);
	box.frame = NSMakeRect(0, top - h, NSWidth(box.superview.bounds), h);
	bar.frame = box.bounds;
	for (int i = 0; i < 3; i++) {
		NSButton *b = window_button(w, i);
		[b setFrameOrigin:NSMakePoint(w->ctl_x + i * gap, bar.isFlipped ? w->ctl_y : h - w->ctl_y - bh)];
		b.hidden = !w->ctl_show;
	}
}

// unplace_controls gives AppKit its layout back.
static void unplace_controls(cp_window *w) {
	if (!w->ctl_moved) return;
	w->ctl_moved = 0;
	NSView *bar = window_button(w, 0).superview, *box = bar.superview;
	if (box.superview) { // at the top, however the window's size changed since
		NSRect sb = box.superview.bounds;
		CGFloat h = NSHeight(w->ctl_box);
		box.frame = NSMakeRect(0, NSHeight(sb) - h, NSWidth(sb), h);
	}
	bar.frame = box.bounds;
	for (int i = 0; i < 3; i++) window_button(w, i).frame = w->ctl_btn[i];
}

void cp_window_set_titlebar(cp_window *w, int own) {
	if (w->parent || (w->deco_known && w->own_titlebar == own)) return;
	w->deco_known = 1;
	@autoreleasepool {
		NSWindow *win = w->win;
		NSSize content = [win contentRectForFrameRect:win.frame].size;
		int resize = !w->own_titlebar != !own;
		if (own != 2) unplace_controls(w);
		w->own_titlebar = own;
		if (own) win.styleMask |= NSWindowStyleMaskFullSizeContentView;
		else win.styleMask &= ~NSWindowStyleMaskFullSizeContentView;
		win.titlebarAppearsTransparent = own != 0;
		win.titleVisibility = own ? NSWindowTitleHidden : NSWindowTitleVisible;
		for (int i = 0; i < 3; i++) window_button(w, i).hidden = own == 1;
		if (resize && !(win.styleMask & NSWindowStyleMaskFullScreen) && !win.isZoomed) [win setContentSize:content];
		place_controls(w);
		configure(w);
	}
}

void cp_window_controls_size(cp_window *w, int *width, int *height) {
	@autoreleasepool {
		NSRect a = w->ctl_moved ? w->ctl_btn[0] : window_button(w, 0).frame;
		NSRect c = w->ctl_moved ? w->ctl_btn[2] : window_button(w, 2).frame;
		*width = (int)ceil(NSMaxX(c) - NSMinX(a));
		*height = (int)ceil(NSHeight(a));
	}
}

// cp_window_set_toolbar gives the window an empty toolbar, or takes it
// away: macOS 26 rounds a window with a toolbar's corners more, so one
// whose toolbar zeropoint draws has them too. The buttons are put again
// where zeropoint has them, AppKit having laid the title bar out anew.
void cp_window_set_toolbar(cp_window *w, int on) {
	@autoreleasepool {
		NSWindow *win = w->win;
		if (w->fs_moving) {
			w->toolbar_later = on + 1;
			return;
		}
		w->toolbar_later = 0;
		if (w->parent || on == (win.toolbar != nil)) return;
		unplace_controls(w);
		if (on) {
			NSToolbar *tb = [[NSToolbar alloc] initWithIdentifier:@"zeropoint"];
			tb.allowsUserCustomization = NO;
			win.toolbar = tb;
			[tb release];
			win.toolbarStyle = NSWindowToolbarStyleUnified;
		} else {
			win.toolbar = nil;
		}
		place_controls(w);
	}
}

// fs_moved ends a full-screen transition: a toolbar change that waited
// for it is made.
static void fs_moved(cp_window *w) {
	w->fs_moving = 0;
	if (w->toolbar_later) cp_window_set_toolbar(w, w->toolbar_later - 1);
}

void cp_window_place_controls(cp_window *w, int x, int y, int show) {
	w->ctl_x = x; w->ctl_y = y; w->ctl_show = show; w->ctl_set = 1;
	@autoreleasepool { place_controls(w); }
}

// ------------------------------------------------------- status items --

// An app's items in the menu bar's right side: text beside an icon, a
// tooltip, and a menu (or, with none, a click is an activation).
extern void cpStatusChosen(int sid, int tag);
extern void cpStatusActivated(int sid);

@interface CPStatusTarget : NSObject
@end
@implementation CPStatusTarget
- (void)chosen:(NSMenuItem *)it {
	cpStatusChosen([it.representedObject intValue], (int)it.tag);
}
- (void)clicked:(NSStatusBarButton *)b {
	cpStatusActivated((int)b.tag);
}
@end
static CPStatusTarget *status_target;
static NSMutableDictionary<NSNumber *, NSStatusItem *> *status_items;

static NSStatusItem *status_item(int sid) {
	if (!status_target) status_target = [[CPStatusTarget alloc] init];
	if (!status_items) status_items = [[NSMutableDictionary alloc] init];
	NSStatusItem *si = status_items[@(sid)];
	if (!si) {
		si = [NSStatusBar.systemStatusBar statusItemWithLength:NSVariableStatusItemLength];
		si.button.tag = sid;
		si.button.imagePosition = NSImageLeft;
		status_items[@(sid)] = si;
	}
	return si;
}

static void status_retarget(NSMenu *m, int sid) {
	for (NSMenuItem *mi in m.itemArray) {
		if (mi.submenu) {
			status_retarget(mi.submenu, sid);
		} else if (mi.action == @selector(chosen:)) {
			mi.target = status_target;
			mi.representedObject = @(sid);
		}
	}
}

void cp_status_text(int sid, const char *text, const char *tip) {
	@autoreleasepool {
		NSStatusItem *si = status_item(sid);
		NSString *t = @(text);
		// Digits of one width, so a timer's text doesn't jiggle.
		NSFont *f = [NSFont monospacedDigitSystemFontOfSize:0 weight:NSFontWeightRegular];
		si.button.attributedTitle = [[[NSAttributedString alloc] initWithString:t
		                                                             attributes:@{NSFontAttributeName : f}] autorelease];
		si.button.imagePosition = t.length ? NSImageLeft : NSImageOnly;
		si.button.toolTip = tip[0] ? @(tip) : nil;
	}
}

void cp_status_icon(int sid, const unsigned char *mask, int n) {
	@autoreleasepool {
		NSStatusItem *si = status_item(sid);
		float tmpl[4] = {0, 0, 0, 0};
		si.button.image = mask && n > 0 ? mask_image_pt(mask, n, tmpl, 18) : nil;
	}
}

void cp_status_menu(int sid, cp_menu_item *items, int n, int activatable) {
	@autoreleasepool {
		if (!menu_target) menu_target = [[CPMenuTarget alloc] init];
		NSStatusItem *si = status_item(sid);
		if (n > 0) {
			NSMenu *m = [[[NSMenu alloc] initWithTitle:@""] autorelease];
			m.autoenablesItems = NO;
			int i = 0;
			add_items(m, NULL, items, &i, n);
			tidy(m);
			status_retarget(m, sid);
			si.menu = m;
			si.button.target = nil;
			si.button.action = NULL;
		} else {
			si.menu = nil;
			si.button.target = activatable ? status_target : nil;
			si.button.action = activatable ? @selector(clicked:) : NULL;
		}
	}
}

void cp_status_remove(int sid) {
	@autoreleasepool {
		NSStatusItem *si = status_items[@(sid)];
		if (!si) return;
		[NSStatusBar.systemStatusBar removeStatusItem:si];
		[status_items removeObjectForKey:@(sid)];
	}
}

// ---------------------------------------------------------- hot keys --

// Global shortcuts: Carbon's hot keys, which need no accessibility
// permission (an event monitor would).
#include <Carbon/Carbon.h>
extern void cpHotKey(int id);
static EventHandlerRef hotkey_handler;
static NSMutableDictionary<NSNumber *, NSValue *> *hotkeys;

static OSStatus hotkey_event(EventHandlerCallRef next, EventRef e, void *data) {
	EventHotKeyID hk;
	if (GetEventParameter(e, kEventParamDirectObject, typeEventHotKeyID, NULL, sizeof hk, NULL, &hk) == noErr &&
	    hk.signature == 'zpgs')
		cpHotKey((int)hk.id);
	return noErr;
}

int cp_hotkey_register(int id, int keycode, uint32_t mods) {
	@autoreleasepool {
		if (!hotkey_handler) {
			EventTypeSpec t = {kEventClassKeyboard, kEventHotKeyPressed};
			InstallApplicationEventHandler(&hotkey_event, 1, &t, NULL, &hotkey_handler);
			hotkeys = [[NSMutableDictionary alloc] init];
		}
		UInt32 m = 0;
		if (mods & CP_MOD_CTRL) m |= cmdKey;
		if (mods & CP_MOD_SUPER) m |= controlKey;
		if (mods & CP_MOD_ALT) m |= optionKey;
		if (mods & CP_MOD_SHIFT) m |= shiftKey;
		EventHotKeyID hid = {'zpgs', (UInt32)id};
		EventHotKeyRef ref = NULL;
		if (RegisterEventHotKey((UInt32)keycode, m, hid, GetApplicationEventTarget(), 0, &ref) != noErr) return 0;
		hotkeys[@(id)] = [NSValue valueWithPointer:ref];
		return 1;
	}
}

void cp_hotkey_unregister(int id) {
	@autoreleasepool {
		NSValue *v = hotkeys[@(id)];
		if (!v) return;
		UnregisterEventHotKey((EventHotKeyRef)v.pointerValue);
		[hotkeys removeObjectForKey:@(id)];
	}
}
