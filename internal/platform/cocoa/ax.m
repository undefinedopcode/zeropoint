// ax.m: a window's elements for VoiceOver, Voice Control and the other
// accessibility clients (see ax.h). Manual reference counting, as cp.m.
//
// zeropoint draws everything itself, so AppKit knows nothing of its
// buttons and fields: each window's CPView answers for them with
// NSAccessibilityElements made from zeropoint's description, kept by ID
// so a client holding one sees it change. The description comes once
// something has asked (cp_window_ax_wanted), after each frame that
// changed it; a client's requests (press, focus, set a value) go back to
// zeropoint as CP_EV_A11Y events, which act as the keyboard would.

#import <Cocoa/Cocoa.h>
#include <stdlib.h>
#include <string.h>
#include "cp.h"
#include "ax.h"

cp_event *cp_push(int type, uintptr_t window);

@class CPAXRoot;

@interface CPAXElement : NSAccessibilityElement {
@public
	CPAXRoot *root; // not retained: it outlives its elements' use
	uint32_t axid;
	int role;
	uint32_t state, actions;
	NSRect rect; // in the view, top left
	NSString *label, *desc, *value, *kind;
	double num, min, max;
	int has_num, level;
	NSRange sel;
	NSMutableArray *kids;
	CPAXElement *parent; // not retained; nil: the view
}
@end

@interface CPAXRoot : NSObject {
@public
	NSView *view; // not retained: it owns this
	uintptr_t win;
	int wanted;
	NSMutableDictionary<NSNumber *, CPAXElement *> *elems;
	NSMutableArray *roots, *order; // the top elements; all, in preorder
	uint32_t focus;
	uint32_t *shape; // the last description's IDs and parents' IDs, to see it change
	int shape_n;
}
@end

static NSString *str(const char *s) {
	return s && *s ? [NSString stringWithUTF8String:s] : nil;
}

static void ax_send(CPAXElement *e, int action, double num, NSString *s) {
	if (!e->root) return; // its window is gone
	cp_event *ev = cp_push(CP_EV_A11Y, e->root->win);
	ev->u0 = e->axid, ev->i0 = action, ev->d0 = num;
	if (s) ev->s0 = strdup(s.UTF8String);
}

static int is_text(int role) {
	return role == AX_TEXT_FIELD || role == AX_TEXT_AREA || role == AX_COMBO_BOX || role == AX_TERMINAL;
}

@implementation CPAXElement

- (void)dealloc {
	[label release];
	[desc release];
	[value release];
	[kind release];
	[kids release];
	[super dealloc];
}

- (BOOL)isAccessibilityElement { return YES; }

- (NSAccessibilityRole)accessibilityRole {
	switch (role) {
	case AX_BUTTON: return NSAccessibilityButtonRole;
	case AX_LINK: return NSAccessibilityLinkRole;
	case AX_CHECKBOX: case AX_SWITCH: return NSAccessibilityCheckBoxRole;
	case AX_RADIO: case AX_TAB: return NSAccessibilityRadioButtonRole;
	case AX_RADIO_GROUP: return NSAccessibilityRadioGroupRole;
	case AX_TEXT_FIELD: return NSAccessibilityTextFieldRole;
	case AX_TEXT_AREA: case AX_TERMINAL: return NSAccessibilityTextAreaRole;
	case AX_TEXT: return NSAccessibilityStaticTextRole;
	case AX_IMAGE: return NSAccessibilityImageRole;
	case AX_SLIDER: return NSAccessibilitySliderRole;
	case AX_PROGRESS: return NSAccessibilityProgressIndicatorRole;
	case AX_LIST: case AX_ITEMS: return NSAccessibilityListRole;
	case AX_CELL: case AX_COLUMN_HEADER: case AX_ROW_HEADER: return NSAccessibilityCellRole;
	case AX_WEB_AREA: return @"AXWebArea";
	case AX_TABLE: return NSAccessibilityTableRole;
	case AX_ROW: case AX_TREE_ITEM: return NSAccessibilityRowRole;
	case AX_TAB_LIST: return NSAccessibilityTabGroupRole;
	case AX_MENU: return NSAccessibilityMenuRole;
	case AX_MENU_ITEM: return NSAccessibilityMenuItemRole;
	case AX_POPUP_BUTTON: return NSAccessibilityPopUpButtonRole;
	case AX_COMBO_BOX: return NSAccessibilityComboBoxRole;
	case AX_SCROLL_AREA: return NSAccessibilityScrollAreaRole;
	case AX_TOOLBAR: return NSAccessibilityToolbarRole;
	case AX_HEADING: return @"AXHeading";
	case AX_TREE: return NSAccessibilityOutlineRole;
	case AX_SPLITTER: return NSAccessibilitySplitterRole;
	case AX_STEPPER: return NSAccessibilityIncrementorRole;
	case AX_DISCLOSURE: return NSAccessibilityDisclosureTriangleRole;
	case AX_LEVEL: return NSAccessibilityLevelIndicatorRole;
	}
	return NSAccessibilityGroupRole; // a group, list item, dialog, web area, status
}

// landmark is the subrole of a part of a page, by its ARIA role.
static NSString *landmark(NSString *kind) {
	if ([kind isEqualToString:@"form"]) return @"AXLandmarkForm";
	for (NSString *k in @[@"banner", @"complementary", @"contentinfo", @"main", @"navigation", @"region", @"search"])
		if ([kind isEqualToString:k]) return [@"AXLandmark" stringByAppendingString:k.capitalizedString];
	return @"AXLandmarkRegion";
}

- (NSAccessibilitySubrole)accessibilitySubrole {
	switch (role) {
	case AX_SWITCH: return NSAccessibilitySwitchSubrole;
	case AX_TAB: return NSAccessibilityTabButtonSubrole;
	case AX_TEXT_FIELD: return state & AX_S_PROTECTED ? NSAccessibilitySecureTextFieldSubrole : nil;
	case AX_TREE_ITEM: return NSAccessibilityOutlineRowSubrole;
	case AX_DIALOG: return @"AXApplicationDialog";
	case AX_ALERT: return @"AXApplicationAlert";
	case AX_STATUS: return @"AXApplicationStatus";
	case AX_LIST_ITEM: return @"AXListItem";
	case AX_ITEMS: return NSAccessibilityContentListSubrole;
	case AX_ARTICLE: return @"AXDocumentArticle";
	case AX_LANDMARK: return landmark(kind);
	}
	return nil;
}

- (NSString *)accessibilityRoleDescription {
	switch (role) {
	case AX_HEADING: return @"heading";
	case AX_TERMINAL: return @"terminal";
	case AX_DIALOG: return @"dialog";
	case AX_ALERT: return @"alert";
	case AX_STATUS: return @"status";
	case AX_LIST_ITEM: return @"item";
	case AX_WEB_AREA: return @"web content";
	case AX_ARTICLE: return @"article";
	case AX_QUOTE: return @"block quote";
	case AX_LANDMARK:
		if ([kind isEqualToString:@"contentinfo"]) return @"content information";
		return kind ?: @"region";
	}
	return NSAccessibilityRoleDescription(self.accessibilityRole, self.accessibilitySubrole);
}

// Text says it as its value; tabs and menu items as their title.
- (NSString *)accessibilityLabel { return role == AX_TEXT || role == AX_TAB || role == AX_MENU_ITEM ? nil : label; }
- (NSString *)accessibilityTitle { return role == AX_TAB || role == AX_MENU_ITEM ? label : nil; }
- (NSString *)accessibilityHelp { return desc; }

- (id)accessibilityValue {
	switch (role) {
	case AX_CHECKBOX: case AX_SWITCH: case AX_RADIO: case AX_TAB:
		if (state & AX_S_MIXED) return @2;
		return @((state & (AX_S_CHECKED | AX_S_SELECTED)) ? 1 : 0);
	case AX_DISCLOSURE:
		return @((state & AX_S_EXPANDED) ? 1 : 0);
	case AX_TEXT:
		return label ?: @"";
	case AX_HEADING:
		return @(level ?: 1);
	case AX_TEXT_FIELD: case AX_TEXT_AREA: case AX_COMBO_BOX: case AX_TERMINAL:
		return state & AX_S_PROTECTED ? @"" : (value ?: @"");
	case AX_POPUP_BUTTON: case AX_STATUS:
		return value;
	}
	if (has_num) return @(num);
	return value;
}

- (id)accessibilityMinValue { return has_num ? @(min) : nil; }
- (id)accessibilityMaxValue { return has_num ? @(max) : nil; }

- (BOOL)isAccessibilityEnabled { return !(state & AX_S_DISABLED); }
- (BOOL)isAccessibilityFocused { return (state & AX_S_FOCUSED) != 0; }
- (BOOL)isAccessibilitySelected { return (state & AX_S_SELECTED) != 0; }
- (BOOL)isAccessibilityExpanded { return (state & AX_S_EXPANDED) != 0; }
- (BOOL)isAccessibilityModal { return (state & AX_S_MODAL) != 0; }
- (NSInteger)accessibilityDisclosureLevel { return level > 0 ? level - 1 : 0; }
- (BOOL)isAccessibilityDisclosed { return (state & AX_S_EXPANDED) != 0; }

- (NSAccessibilityOrientation)accessibilityOrientation {
	return state & AX_S_VERTICAL ? NSAccessibilityOrientationVertical : NSAccessibilityOrientationHorizontal;
}

- (NSRect)accessibilityFrame {
	if (!root) return NSZeroRect;
	NSView *v = root->view;
	if (!v.window) return NSZeroRect;
	return [v.window convertRectToScreen:[v convertRect:rect toView:nil]];
}

- (id)accessibilityParent { return parent ? (id)parent : root ? (id)root->view : nil; }
- (NSArray *)accessibilityChildren { return kids; }

- (NSArray *)accessibilitySelectedChildren {
	NSMutableArray *out = [NSMutableArray array];
	for (CPAXElement *k in kids)
		if (k->state & AX_S_SELECTED) [out addObject:k];
	return out;
}

- (NSArray *)accessibilityTabs { return role == AX_TAB_LIST ? kids : nil; }
- (NSArray *)accessibilityRows { return role == AX_TABLE || role == AX_TREE || role == AX_LIST ? kids : nil; }
- (NSArray *)accessibilitySelectedRows { return [self accessibilitySelectedChildren]; }

// Text.

- (NSInteger)accessibilityNumberOfCharacters { return value.length; }
- (NSRange)accessibilitySelectedTextRange { return sel; }
- (NSString *)accessibilitySelectedText {
	if (!value || NSMaxRange(sel) > value.length) return @"";
	return [value substringWithRange:sel];
}
- (NSRange)accessibilityVisibleCharacterRange { return NSMakeRange(0, value.length); }
- (NSString *)accessibilityStringForRange:(NSRange)r {
	if (!value || NSMaxRange(r) > value.length) return nil;
	return [value substringWithRange:r];
}
- (NSInteger)accessibilityLineForIndex:(NSInteger)i {
	NSInteger line = 0;
	for (NSInteger k = 0; k < i && k < (NSInteger)value.length; k++)
		if ([value characterAtIndex:k] == '\n') line++;
	return line;
}
- (NSInteger)accessibilityInsertionPointLineNumber { return [self accessibilityLineForIndex:sel.location]; }
- (NSRange)accessibilityRangeForLine:(NSInteger)line {
	NSUInteger start = 0, n = value.length;
	for (NSInteger l = 0; l < line; l++) {
		NSRange nl = [value rangeOfString:@"\n" options:0 range:NSMakeRange(start, n - start)];
		if (nl.location == NSNotFound) return NSMakeRange(NSNotFound, 0);
		start = NSMaxRange(nl);
	}
	NSRange nl = [value rangeOfString:@"\n" options:0 range:NSMakeRange(start, n - start)];
	NSUInteger end = nl.location == NSNotFound ? n : NSMaxRange(nl);
	return NSMakeRange(start, end - start);
}
- (NSRect)accessibilityFrameForRange:(NSRange)r { return self.accessibilityFrame; }

// Requests.

// act sends action, if the element takes it.
static BOOL act(CPAXElement *e, int action) {
	if (!(e->actions & (1 << action))) return NO;
	ax_send(e, action, 0, nil);
	return YES;
}

- (BOOL)accessibilityPerformPress { return act(self, AX_A_PRESS); }
- (BOOL)accessibilityPerformIncrement { return act(self, AX_A_INCREMENT); }
- (BOOL)accessibilityPerformDecrement { return act(self, AX_A_DECREMENT); }
- (BOOL)accessibilityPerformShowMenu { return act(self, AX_A_SHOW_MENU); }
- (void)setAccessibilityFocused:(BOOL)on {
	if (on) ax_send(self, AX_A_FOCUS, 0, nil);
}
- (void)setAccessibilitySelected:(BOOL)on {
	if (on && !(state & AX_S_SELECTED)) ax_send(self, AX_A_PRESS, 0, nil);
}
- (void)setAccessibilityExpanded:(BOOL)on {
	if (!on != !(state & AX_S_EXPANDED)) ax_send(self, AX_A_PRESS, 0, nil);
}
- (void)setAccessibilityDisclosed:(BOOL)on { [self setAccessibilityExpanded:on]; }
- (void)setAccessibilityValue:(id)v {
	if ([v isKindOfClass:[NSNumber class]]) ax_send(self, AX_A_SET_VALUE, [v doubleValue], nil);
	else if ([v isKindOfClass:[NSString class]]) ax_send(self, AX_A_SET_VALUE, 0, v);
}

- (BOOL)isAccessibilitySelectorAllowed:(SEL)s {
	if (s == @selector(accessibilityPerformPress)) return (actions & (1 << AX_A_PRESS)) != 0;
	if (s == @selector(accessibilityPerformIncrement) || s == @selector(accessibilityPerformDecrement))
		return (actions & (1 << AX_A_INCREMENT)) != 0;
	if (s == @selector(accessibilityPerformShowMenu)) return (actions & (1 << AX_A_SHOW_MENU)) != 0;
	if (s == @selector(setAccessibilityFocused:)) return (state & AX_S_FOCUSABLE) != 0;
	if (s == @selector(setAccessibilityValue:)) return (actions & (1 << AX_A_SET_VALUE)) != 0 && !(state & AX_S_READ_ONLY);
	if (s == @selector(setAccessibilitySelected:) || s == @selector(isAccessibilitySelected))
		return role == AX_LIST_ITEM || role == AX_TREE_ITEM || role == AX_ROW || role == AX_TAB;
	if (s == @selector(setAccessibilityExpanded:) || s == @selector(setAccessibilityDisclosed:) ||
	    s == @selector(isAccessibilityExpanded) || s == @selector(isAccessibilityDisclosed) ||
	    s == @selector(accessibilityDisclosureLevel))
		return (state & AX_S_EXPANDABLE) != 0;
	if (s == @selector(accessibilityMinValue) || s == @selector(accessibilityMaxValue)) return has_num;
	if (s == @selector(accessibilityNumberOfCharacters) || s == @selector(accessibilitySelectedTextRange) ||
	    s == @selector(accessibilitySelectedText) || s == @selector(accessibilityVisibleCharacterRange) ||
	    s == @selector(accessibilityStringForRange:) || s == @selector(accessibilityLineForIndex:) ||
	    s == @selector(accessibilityInsertionPointLineNumber) || s == @selector(accessibilityRangeForLine:) ||
	    s == @selector(accessibilityFrameForRange:))
		return is_text(role);
	if (s == @selector(accessibilityTabs)) return role == AX_TAB_LIST;
	if (s == @selector(accessibilityRows) || s == @selector(accessibilitySelectedRows))
		return role == AX_TABLE || role == AX_TREE || role == AX_LIST;
	if (s == @selector(accessibilityOrientation)) return role == AX_SLIDER || role == AX_SPLITTER;
	if (s == @selector(isAccessibilityModal)) return role == AX_DIALOG || role == AX_ALERT;
	return [super isAccessibilitySelectorAllowed:s];
}

@end

@implementation CPAXRoot

- (void)dealloc {
	for (CPAXElement *e in elems.objectEnumerator) e->root = nil;
	[elems release];
	[roots release];
	[order release];
	free(shape);
	[super dealloc];
}

// want notes that a client asked: the first time, zeropoint is told to
// describe the window.
- (void)want {
	if (wanted) return;
	wanted = 1;
	cp_push(CP_EV_A11Y, win)->i0 = AX_A_REFRESH;
}

- (NSArray *)children {
	[self want];
	return roots ?: @[];
}

- (id)focused {
	[self want];
	return focus ? elems[@(focus)] : nil;
}

// hitTest is the frontmost, innermost element at p (screen
// coordinates): the last in preorder that holds it.
- (id)hitTest:(NSPoint)p {
	[self want];
	for (CPAXElement *e in order.reverseObjectEnumerator)
		if (NSPointInRect(p, e.accessibilityFrame)) return e;
	return nil;
}

static void set_str(NSString **s, const char *c, int *changed) {
	NSString *n = str(c);
	if (n == *s || [n isEqualToString:*s]) return;
	if (changed) *changed = 1;
	[*s release];
	*s = [n retain];
}

- (void)setNodes:(const cp_ax_node *)ns count:(int)n focus:(uint32_t)f {
	NSMutableDictionary *now = [[NSMutableDictionary alloc] initWithCapacity:n];
	NSMutableArray *rs = [[NSMutableArray alloc] init], *all = [[NSMutableArray alloc] initWithCapacity:n];
	CPAXElement **at = calloc(n ? n : 1, sizeof *at);
	uint32_t *sh = malloc((n ? n : 1) * 2 * sizeof *sh);
	NSMutableArray *values = [NSMutableArray array], *texts = [NSMutableArray array], *said = [NSMutableArray array];
	for (int i = 0; i < n; i++) {
		const cp_ax_node *d = &ns[i];
		NSNumber *key = @(d->id);
		CPAXElement *e = [elems[key] retain];
		int fresh = e == nil;
		if (fresh) {
			e = [[CPAXElement alloc] init];
			e->root = self, e->axid = d->id;
		}
		int valueChanged = 0;
		NSRange s = NSMakeRange(d->sel_start, d->sel_len);
		if (!fresh && (e->state != d->state || e->num != d->num)) valueChanged = 1;
		e->role = d->role, e->state = d->state, e->actions = d->actions;
		e->rect = NSMakeRect(d->x, d->y, d->w, d->h);
		set_str(&e->label, d->label, &valueChanged);
		set_str(&e->desc, d->desc, NULL);
		set_str(&e->kind, d->kind, NULL);
		int textChanged = 0;
		set_str(&e->value, d->value, &textChanged);
		e->num = d->num, e->min = d->min, e->max = d->max;
		e->has_num = d->has_num, e->level = d->level;
		int selChanged = !NSEqualRanges(e->sel, s);
		e->sel = s;
		[e->kids release];
		e->kids = [[NSMutableArray alloc] init];
		CPAXElement *p = d->parent >= 0 && d->parent < i ? at[d->parent] : nil;
		e->parent = p;
		if (p) [p->kids addObject:e];
		else [rs addObject:e];
		at[i] = e;
		[all addObject:e];
		now[key] = e;
		[e release];
		sh[2 * i] = d->id, sh[2 * i + 1] = p ? p->axid : 0;
		if (!fresh) {
			if (valueChanged || textChanged) [values addObject:e];
			if (is_text(e->role) && (selChanged || textChanged) && (e->state & AX_S_FOCUSED)) [texts addObject:e];
			if (e->role == AX_STATUS && textChanged && e->value.length) [said addObject:e->value];
		}
	}
	free(at);
	int reshaped = n != shape_n || memcmp(sh, shape, n * 2 * sizeof *sh) != 0;
	free(shape);
	shape = sh, shape_n = n;
	// Those gone.
	for (NSNumber *key in elems) {
		if (now[key]) continue;
		CPAXElement *e = elems[key];
		NSAccessibilityPostNotification(e, NSAccessibilityUIElementDestroyedNotification);
		e->parent = nil;
	}
	[elems release];
	[roots release];
	[order release];
	elems = now, roots = rs, order = all;
	int refocused = f != focus;
	focus = f;
	if (reshaped) NSAccessibilityPostNotification(view, NSAccessibilityLayoutChangedNotification);
	for (CPAXElement *e in values) NSAccessibilityPostNotification(e, NSAccessibilityValueChangedNotification);
	for (CPAXElement *e in texts) NSAccessibilityPostNotification(e, NSAccessibilitySelectedTextChangedNotification);
	if (refocused) {
		id fe = f ? elems[@(f)] : nil;
		NSAccessibilityPostNotification(fe ?: view, NSAccessibilityFocusedUIElementChangedNotification);
	}
	for (NSString *s in said)
		NSAccessibilityPostNotificationWithUserInfo(NSApp, NSAccessibilityAnnouncementRequestedNotification, @{
			NSAccessibilityAnnouncementKey: s,
			NSAccessibilityPriorityKey: @(NSAccessibilityPriorityMedium),
		});
}

@end

// The C side, for cp.m and Go.

void *ax_new(void *view, uintptr_t win) {
	CPAXRoot *r = [[CPAXRoot alloc] init];
	r->view = view, r->win = win;
	r->elems = [[NSMutableDictionary alloc] init];
	return r;
}

void ax_free(void *r) { [(CPAXRoot *)r release]; }

int ax_wanted(void *r) { return r && ((CPAXRoot *)r)->wanted; }

void ax_set(void *r, const cp_ax_node *ns, int n, uint32_t focus) {
	@autoreleasepool {
		[(CPAXRoot *)r setNodes:ns count:n focus:focus];
	}
}

NSArray *ax_children(void *r) { return [(CPAXRoot *)r children]; }
id ax_hit(void *r, NSPoint p) { return [(CPAXRoot *)r hitTest:p]; }
id ax_focused(void *r) { return [(CPAXRoot *)r focused]; }
