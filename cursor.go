package zeropoint

import (
	"sync"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// CSSCursor is the pointer shape a CSS cursor keyword names (not auto).
func CSSCursor(name string) (Cursor, bool) {
	c, ok := cssCursors[name]
	return c, ok
}

var cssCursors = map[string]Cursor{
	"default": CursorDefault, "none": CursorNone, "context-menu": CursorContextMenu, "help": CursorHelp,
	"pointer": CursorPointer, "progress": CursorProgress, "wait": CursorWait, "cell": CursorCell,
	"crosshair": CursorCrosshair, "text": CursorText, "vertical-text": CursorVerticalText, "alias": CursorAlias,
	"copy": CursorCopy, "move": CursorMove, "no-drop": CursorNoDrop, "not-allowed": CursorNotAllowed,
	"grab": CursorGrab, "grabbing": CursorGrabbing, "all-scroll": CursorAllScroll,
	"col-resize": CursorResizeCol, "row-resize": CursorResizeRow, "ew-resize": CursorResizeEW, "ns-resize": CursorResizeNS,
	"nwse-resize": CursorResizeNWSE, "nesw-resize": CursorResizeNESW,
	"n-resize": CursorResizeN, "s-resize": CursorResizeS, "e-resize": CursorResizeE, "w-resize": CursorResizeW,
	"ne-resize": CursorResizeNE, "nw-resize": CursorResizeNW, "se-resize": CursorResizeSE, "sw-resize": CursorResizeSW,
	"zoom-in": CursorZoomIn, "zoom-out": CursorZoomOut,
}

// cursorPics are the latest pictures PictureCursor gave a Cursor (from
// firstPicture on), in a ring: an older one is shown as the arrow.
var cursorPics struct {
	sync.Mutex
	ring [64]cursorPic
	n    uint32
}

type cursorPic struct {
	img              *ImageData
	pic              platform.CursorPicture
	w, h, hotX, hotY int
}

const firstPicture = 1 << 16

// PictureCursor is a pointer that's img, w×h logical pixels big, with the
// pointer's place hotX, hotY from its top left. The last 64 made are kept;
// asking for the same one again is the same Cursor.
func PictureCursor(img *ImageData, w, h, hotX, hotY int) Cursor {
	iw, ih, pix := img.Pixels()
	if iw <= 0 || ih <= 0 || w <= 0 || h <= 0 {
		return CursorDefault
	}
	p := &cursorPics
	p.Lock()
	defer p.Unlock()
	for _, c := range p.ring {
		if c.img == img && c.w == w && c.h == h && c.hotX == hotX && c.hotY == hotY && len(pix) > 0 && &c.pic.Pix[0] == &pix[0] {
			return Cursor(c.pic.ID)
		}
	}
	id := firstPicture + p.n
	p.ring[p.n%uint32(len(p.ring))] = cursorPic{img, platform.CursorPicture{ID: id, Pix: pix, W: iw, H: ih,
		ShownW: w, ShownH: h, HotX: max(0, min(hotX, w-1)), HotY: max(0, min(hotY, h-1))}, w, h, hotX, hotY}
	p.n++
	return Cursor(id)
}

// showCursor has a window's (or popup's) pointer be c.
func showCursor(to interface{ SetCursor(platform.Cursor) }, c Cursor) {
	if c < firstPicture {
		to.SetCursor(cursors[c])
		return
	}
	cursorPics.Lock()
	pic := cursorPics.ring[uint32(c-firstPicture)%uint32(len(cursorPics.ring))].pic
	cursorPics.Unlock()
	if s, ok := to.(platform.CursorPicturer); ok && pic.ID == uint32(c) {
		s.SetCursorPicture(pic)
		return
	}
	to.SetCursor(platform.CursorDefault)
}
