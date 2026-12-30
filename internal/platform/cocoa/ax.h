// ax.h: a window's elements, as VoiceOver and the other accessibility
// clients see them (ax.m): zeropoint describes them (cp_window_set_ax),
// and their requests come back as CP_EV_A11Y events.
#ifndef ZEROPOINT_AX_H
#define ZEROPOINT_AX_H

#include <stdint.h>

// Roles, states and actions: platform's A11y values.
enum {
	AX_NONE = 0,
	AX_HIDDEN = 1,
	AX_GROUP = 2,
	AX_BUTTON = 3,
	AX_LINK = 4,
	AX_CHECKBOX = 5,
	AX_SWITCH = 6,
	AX_RADIO = 7,
	AX_RADIO_GROUP = 8,
	AX_TEXT_FIELD = 9,
	AX_TEXT_AREA = 10,
	AX_TEXT = 11,
	AX_IMAGE = 12,
	AX_SLIDER = 13,
	AX_PROGRESS = 14,
	AX_LIST = 15,
	AX_LIST_ITEM = 16,
	AX_TABLE = 17,
	AX_ROW = 18,
	AX_TAB_LIST = 19,
	AX_TAB = 20,
	AX_MENU = 21,
	AX_MENU_ITEM = 22,
	AX_POPUP_BUTTON = 23,
	AX_COMBO_BOX = 24,
	AX_SCROLL_AREA = 25,
	AX_TOOLBAR = 26,
	AX_DIALOG = 27,
	AX_ALERT = 28,
	AX_HEADING = 29,
	AX_TREE = 30,
	AX_TREE_ITEM = 31,
	AX_TERMINAL = 32,
	AX_WEB_AREA = 33,
	AX_SPLITTER = 34,
	AX_STEPPER = 35,
	AX_DISCLOSURE = 36,
	AX_SEPARATOR = 37,
	AX_LEVEL = 38,
	AX_STATUS = 39,
	AX_LANDMARK = 40,
	AX_PARAGRAPH = 41,
	AX_QUOTE = 42,
	AX_CAPTION = 43,
	AX_ARTICLE = 44,
	AX_ITEMS = 45,
	AX_CELL = 46,
	AX_COLUMN_HEADER = 47,
	AX_ROW_HEADER = 48,
};
enum {
	AX_S_FOCUSABLE = 1 << 0,
	AX_S_FOCUSED = 1 << 1,
	AX_S_DISABLED = 1 << 2,
	AX_S_CHECKED = 1 << 3,
	AX_S_MIXED = 1 << 4,
	AX_S_SELECTED = 1 << 5,
	AX_S_EXPANDABLE = 1 << 6,
	AX_S_EXPANDED = 1 << 7,
	AX_S_EDITABLE = 1 << 8,
	AX_S_MULTILINE = 1 << 9,
	AX_S_PROTECTED = 1 << 10,
	AX_S_READ_ONLY = 1 << 11,
	AX_S_HAS_POPUP = 1 << 12,
	AX_S_MODAL = 1 << 13,
	AX_S_VERTICAL = 1 << 14,
};
enum {
	AX_A_PRESS = 0,
	AX_A_FOCUS = 1,
	AX_A_INCREMENT = 2,
	AX_A_DECREMENT = 3,
	AX_A_SHOW_MENU = 4,
	AX_A_SET_VALUE = 5,
	AX_A_SCROLL_TO = 6,
	AX_A_REFRESH = 7,
};

// One element, as platform.A11yNode: in preorder, parent an index (-1:
// the window's own); x, y, w, h in the view's top-left points.
typedef struct {
	uint32_t id;
	int32_t parent, role;
	uint32_t state, actions;
	float x, y, w, h;
	const char *label, *desc, *value, *kind;
	double num, min, max;
	int32_t has_num, sel_start, sel_len, level;
} cp_ax_node;

#endif
