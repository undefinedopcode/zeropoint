package web

import (
	"context"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"golang.org/x/net/html/atom"
)

// Selecting text with the pointer (a drag; a double click selects a word,
// a triple click the block), copying it, finding text in the page, and
// the page's context menu.

// selState is the selection being made, and the clicks counted.
type selState struct {
	anchor   layout.TextRange // what the press selected (a place, a word…)
	dragging bool
	clicks   int
	// goalX is where Up and Down keep the caret (across lines shorter
	// than it), while goalSet.
	goalX   float32
	goalSet bool
}

// selectPress starts a selection at (x, y).
func (z *Zero) selectPress(x, y float32) {
	s := &z.sel
	s.clicks = max(z.presses.n, 1)
	if z.page == nil {
		return
	}
	p, ok := z.page.TextAt(x, y, z.scrollY)
	if !ok {
		z.setSelection(layout.TextRange{})
		return
	}
	r := layout.TextRange{From: p, To: p}
	switch {
	case s.clicks == 2:
		if c, ok := z.page.CharAt(x, y, z.scrollY); ok {
			p = c
		}
		r = z.page.WordAt(p)
	case s.clicks >= 3:
		r = z.page.BlockAt(p)
	}
	s.anchor, s.dragging = r, true
	z.setSelection(r)
}

// selectDrag extends the selection to (x, y), scrolling when it's past
// the view's top or bottom.
func (z *Zero) selectDrag(x, y float32) {
	s := &z.sel
	if !s.dragging || z.page == nil {
		return
	}
	switch {
	case y < 0:
		z.scrollTo(z.scrollY + max(y, -40))
	case y > z.laid.h:
		z.scrollTo(z.scrollY + min(y-z.laid.h, 40))
	}
	p, ok := z.page.TextAt(x, max(0, min(y, z.laid.h-1)), z.scrollY)
	if !ok {
		return
	}
	if s.clicks == 2 {
		if c, ok := z.page.CharAt(x, max(0, min(y, z.laid.h-1)), z.scrollY); ok {
			p = c
		}
	}
	a := s.anchor
	var r layout.TextRange
	switch {
	case p.Before(a.From):
		r = layout.TextRange{From: p, To: a.To}
		if s.clicks == 2 {
			r.From = z.page.WordAt(p).From
		}
	default:
		r = layout.TextRange{From: a.From, To: p}
		if s.clicks == 2 {
			r.To = z.page.WordAt(p).To
		}
	}
	z.setSelection(r)
}

// setSelection selects r (empty: nothing).
func (z *Zero) setSelection(r layout.TextRange) {
	if z.page == nil || z.page.Selected == r {
		return
	}
	z.page.Selected = r
	z.restyled()
	z.userSelectedText(r)
}

// dropSelection has nothing selected, nor a caret anywhere.
func (z *Zero) dropSelection() {
	if z.page != nil {
		z.page.Selected = layout.TextRange{}
		z.restyled()
		z.userSelectedText(layout.TextRange{})
	}
}

// SelectedText is the text selected in the page ("" for none).
func (z *Zero) SelectedText() string {
	if z.page == nil || z.page.Selected.Empty() {
		return ""
	}
	sel := z.page.Selected.Ordered()
	sc, so, ok1 := z.page.DOMPointOf(sel.From)
	ec, eo, ok2 := z.page.DOMPointOf(sel.To)
	if ok1 && ok2 {
		if t := rangeText(&dom.Range{SC: sc, SO: so, EC: ec, EO: eo}); t != "" {
			return t
		}
	}
	return z.page.Text(sel)
}

// SelectAll selects all the page's text.
func (z *Zero) SelectAll() {
	z.wholePDF()
	if e := z.scriptsOn(); e != nil && z.cur != nil && !e.selectStart(z.cur.dom.Body()) {
		return
	}
	if z.page != nil {
		z.setSelection(z.page.All())
	}
}

// copySelection copies the selected text, if any.
func (z *Zero) copySelection() bool {
	t := z.SelectedText()
	if t == "" {
		return false
	}
	z.copyText(t)
	return true
}

// copyText puts t on the clipboard (the toolkit does, for WebCopied).
func (z *Zero) copyText(t string) { z.copied(zp.WebCopied{Text: t}) }

func (z *Zero) copied(c zp.WebCopied) {
	z.mu.Lock()
	z.effects = append(z.effects, c)
	z.mu.Unlock()
	z.restyled()
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// ------------------------------------------------------------- find --

// Find marks where query is in the page (ignoring case) and scrolls to
// the first match at or after what's in view; it reports how many there
// are. An empty query clears the marks.
func (z *Zero) Find(query string) int {
	z.findQ = query
	if query != "" {
		z.wholePDF()
	}
	z.findMarks()
	if z.page == nil || len(z.page.Marks) == 0 {
		return 0
	}
	z.page.Current = 0
	for i, m := range z.page.Marks {
		if y, ok := z.page.PosTop(m.From); ok && y >= z.scrollY {
			z.page.Current = i
			break
		}
	}
	z.revealMark()
	return len(z.page.Marks)
}

// FindNext moves to the next match (or, back, the one before), round
// from the end; it reports which it is (from 0) and how many there are.
func (z *Zero) FindNext(back bool) (current, count int) {
	if z.page == nil || len(z.page.Marks) == 0 {
		return -1, 0
	}
	n := len(z.page.Marks)
	if back {
		z.page.Current = (z.page.Current - 1 + n) % n
	} else {
		z.page.Current = (z.page.Current + 1) % n
	}
	z.revealMark()
	return z.page.Current, n
}

// findMarks marks the query's matches in the page laid out now.
func (z *Zero) findMarks() {
	if z.page == nil {
		return
	}
	z.page.Marks, z.page.Current = nil, -1
	if z.findQ != "" {
		z.page.Marks = z.page.Find(z.findQ)
	}
	z.restyled()
}

// revealMark scrolls the current match into view, and selects it.
func (z *Zero) revealMark() {
	pg := z.page
	if pg.Current < 0 || pg.Current >= len(pg.Marks) {
		return
	}
	if y, ok := pg.PosTop(pg.Marks[pg.Current].From); ok && (y < z.scrollY || y > z.scrollY+z.laid.h-40) {
		z.scrollTo(y - z.laid.h/3)
	}
	z.restyled()
}

// ----------------------------------------------------- context menu --

// Menu item IDs (each made the page's own by the form's instance).
const (
	menuOpenLink    = "open-link"
	menuOpenNew     = "open-link-new"
	menuCopyLink    = "copy-link"
	menuCopy        = "copy"
	menuSelectAll   = "select-all"
	menuBack        = "back"
	menuForward     = "forward"
	menuReload      = "reload"
	menuCopyAddress = "copy-address"
	menuPiP         = "picture-in-picture"
	menuSaveLink    = "save-link"
	menuOpenImage   = "open-image"
	menuSaveImage   = "save-image"
	menuCopyImage   = "copy-image"
	menuImageURL    = "copy-image-address"
	menuInspect     = "inspect"
	menuApp         = "app-" // (and which of the app's items)
)

// MenuOn is what a page's context menu was opened on: a link's address, a
// picture's, and the selected text, each "" if there's none.
type MenuOn struct {
	Link, Image, Selection string
}

// MenuItem is an app's item in a page's context menu.
type MenuItem struct {
	Label string
	Do    func()
}

// imageAt is the address of the picture at a point of the view, or "".
func (z *Zero) imageAt(x, y float32) string {
	if z.page == nil || z.cur == nil {
		return ""
	}
	n, _ := z.hitAt(x, y)
	if n = element(n); n == nil || !n.Is(atom.Img) {
		return ""
	}
	src, _ := layout.ImageSource(n, z.cur.styler.Env())
	if src == "" {
		return ""
	}
	return z.resolve(src)
}

// copyImage puts the picture at u on the clipboard.
func (z *Zero) copyImage(u string) {
	at, err := url.Parse(u)
	if err != nil {
		return
	}
	req := &Request{URL: at, Referrer: z.refURL(), Dest: "image", Mode: "no-cors"}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r, err := fetchVia(ctx, z.fetch, req)
		if err != nil {
			return
		}
		defer r.Body.Close()
		data, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		if err != nil {
			return
		}
		img, _, err := decodeImage(data)
		if err != nil || img == nil {
			return
		}
		z.mu.Lock()
		z.effects = append(z.effects, zp.WebCopied{Image: img})
		z.notify()
		z.mu.Unlock()
	}()
}

// saveURL downloads what's at u.
func (z *Zero) saveURL(u, name string) {
	if at, err := url.Parse(u); err == nil && z.downloadFn != nil {
		z.downloadLink(at, name)
	}
}

// ContextMenu is the page's menu where the pointer last was: for a link,
// the selection, or the page (zp.WebMenu).
func (z *Zero) doContextMenu(t *zp.Theme) *zp.El {
	if z.menuTaken {
		return nil
	}
	id := func(s string) string { return z.menuPrefix() + s }
	link := z.linkAt(z.px, z.py)
	z.menuLink = link
	var items []*zp.El
	if link != "" {
		items = append(items, zp.MenuItem(t, id(menuOpenLink), "Open Link", ""),
			zp.MenuItem(t, id(menuOpenNew), "Open Link in New Tab", ""))
		if u, err := url.Parse(link); err == nil && z.downloadFn != nil && (u.Scheme == "http" || u.Scheme == "https") {
			items = append(items, zp.MenuItem(t, id(menuSaveLink), "Download Link", ""))
		}
		items = append(items, zp.MenuItem(t, id(menuCopyLink), "Copy Link", ""))
	}
	if z.menuImage = z.imageAt(z.px, z.py); z.menuImage != "" {
		if len(items) > 0 {
			items = append(items, zp.MenuSeparator(t))
		}
		web := strings.HasPrefix(z.menuImage, "http")
		if web {
			items = append(items, zp.MenuItem(t, id(menuOpenImage), "Open Image in New Tab", ""))
		}
		if z.downloadFn != nil {
			items = append(items, zp.MenuItem(t, id(menuSaveImage), "Download Image", ""))
		}
		items = append(items, zp.MenuItem(t, id(menuCopyImage), "Copy Image", ""))
		if web {
			items = append(items, zp.MenuItem(t, id(menuImageURL), "Copy Image Address", ""))
		}
	}
	z.menuVideo = nil
	if _, v, in := z.pipMenuVideo(); v != nil {
		z.menuVideo = v
		if len(items) > 0 {
			items = append(items, zp.MenuSeparator(t))
		}
		label := "Picture in Picture"
		if in {
			label = "Back from Picture in Picture"
		}
		items = append(items, zp.MenuItem(t, id(menuPiP), label, ""))
	}
	sel := z.SelectedText()
	if sel != "" {
		if len(items) > 0 {
			items = append(items, zp.MenuSeparator(t))
		}
		items = append(items, zp.MenuItem(t, id(menuCopy), "Copy", "Ctrl+C"))
	}
	z.menuApps = nil
	if z.menuItems != nil {
		z.menuApps = z.menuItems(MenuOn{Link: link, Image: z.menuImage, Selection: sel})
		for i, it := range z.menuApps {
			items = append(items, zp.MenuItem(t, id(menuApp+strconv.Itoa(i)), it.Label, ""))
		}
	}
	if len(items) > 0 {
		items = append(items, zp.MenuSeparator(t))
	}
	z.mu.Lock()
	back, fwd := z.hist.CanBack(), z.hist.CanForward()
	z.mu.Unlock()
	if back {
		items = append(items, zp.MenuItem(t, id(menuBack), "Back", "Alt+Left"))
	}
	if fwd {
		items = append(items, zp.MenuItem(t, id(menuForward), "Forward", "Alt+Right"))
	}
	items = append(items, z.pageMenuItems(t)...)
	if z.ins.hook.Load() != nil {
		z.ins.menu = z.inspectAt(z.px, z.py)
		items = append(items, zp.MenuSeparator(t), zp.MenuItem(t, id(menuInspect), "Inspect", ""))
	}
	return zp.Menu(t, items...)
}

// pageMenuItems are the items any page's menu has.
func (z *Zero) pageMenuItems(t *zp.Theme) []*zp.El {
	p := z.menuPrefix()
	return []*zp.El{zp.MenuItem(t, p+menuReload, "Reload", ""),
		zp.MenuItem(t, p+menuSelectAll, "Select All", "Ctrl+A"),
		zp.MenuItem(t, p+menuCopyAddress, "Copy Page Address", "")}
}

// menuPrefix makes the menu's IDs this page's.
func (z *Zero) menuPrefix() string {
	z.menuOnce.Do(func() { // (the window's thread may ask, or the page's)
		z.menuID = "\x00zero-menu\x00" + strconv.FormatUint(formInstances.Add(1), 10) + "\x00"
	})
	return z.menuID
}

// menuChosen acts on a context menu item; it reports whether c was one.
func (z *Zero) menuChosen(c zp.Click) bool {
	p := z.menuPrefix()
	if len(c.ID) <= len(p) || c.ID[:len(p)] != p {
		return false
	}
	if i, err := strconv.Atoi(strings.TrimPrefix(c.ID[len(p):], menuApp)); err == nil && i >= 0 && i < len(z.menuApps) {
		z.menuApps[i].Do()
		return true
	}
	switch c.ID[len(p):] {
	case menuInspect:
		if f := z.ins.hook.Load(); f != nil && z.ins.menu.n != nil {
			at := z.ins.menu
			z.ins.on.Store(true)
			z.inspectNode(at)
			z.ins.menu = inspected{}
			(*f)()
		}
	case menuOpenLink:
		if z.menuLink != "" {
			z.follow(z.menuLink, false)
		}
	case menuOpenNew:
		if z.menuLink != "" {
			z.behind = true
			z.follow(z.menuLink, true)
			z.behind = false
		}
	case menuSaveLink:
		name := ""
		if n, ok := z.linkDownload(z.menuLink); ok {
			name = n
		}
		z.saveURL(z.menuLink, name)
	case menuOpenImage:
		z.mu.Lock()
		z.effects = append(z.effects, zp.WebOpenRequested{URL: z.menuImage, NewWindow: true, Background: true})
		z.notify()
		z.mu.Unlock()
	case menuSaveImage:
		z.saveURL(z.menuImage, "")
	case menuCopyImage:
		z.copyImage(z.menuImage)
	case menuImageURL:
		z.copyText(z.menuImage)
	case menuCopyLink:
		if z.menuLink != "" {
			z.copyText(z.menuLink)
		}
	case menuPiP:
		if e := z.scriptsOn(); e != nil && z.menuVideo != nil {
			e.pipToggle(z.menuVideo)
		}
	case menuCopy:
		z.copySelection()
	case menuSelectAll:
		z.SelectAll()
	case menuBack:
		z.Back()
	case menuForward:
		z.Forward()
	case menuReload:
		z.traceNote("reload, from the context menu")
		z.Reload()
	case menuCopyAddress:
		z.mu.Lock()
		u := z.hist.Asked()
		z.mu.Unlock()
		if u != "" {
			z.copyText(u)
		}
	}
	return true
}

// ------------------------------------------------------- status pill --

// paintStatus shows the link under the pointer at the view's bottom
// left, as browsers do.
// statusDodges says whether the link's status, painted where it last
// was, moves out from under a pointer at (x, y).
func (z *Zero) statusDodges(x, y float32) bool {
	return x < z.statusDodge[0] && y > z.statusDodge[1]
}

func (z *Zero) paintStatus(p *zp.Painter) {
	z.mu.Lock()
	link, t := z.hover, z.uiTheme
	z.mu.Unlock()
	if link == "" {
		return
	}
	w, h := p.Size()
	bg, fg, border := zp.RGB(246, 246, 246), zp.RGB(40, 40, 40), zp.RGB(200, 200, 200)
	size := float32(12)
	if t != nil {
		bg, fg, border, size = t.Surface, t.Text, t.Border, t.FontSize-1
	}
	st := zp.TextStyle{Color: fg, Size: size}
	if t != nil {
		st.Font = t.Font
	}
	tw, th := p.MeasureText(link, st)
	pw := min(tw+16, w*0.6)
	ph := th + 6
	y := h - ph - 2
	x := float32(2)
	z.statusDodge = [2]float32{pw + 20, y - 20}
	if z.statusDodges(z.px, z.py) {
		x = w - pw - 2 // out from under the pointer
	}
	p.Box(x, y, pw, ph, zp.BoxStyle{Fill: bg, Border: border, BorderWidth: 1, Radius: [4]float32{5, 5, 5, 5}})
	p.Clip(x+8, y, pw-16, ph, 0, func() { p.Text(x+8, y+3, link, st) })
}

// ---------------------------------------------------------- find bar --

// The engine's own find bar (Ctrl+F): a field, the count, previous and
// next, and close, at the view's top right, made of the toolkit's
// controls as the page's form fields are.

const (
	findField = "find"
	findPrev  = "find-prev"
	findNext  = "find-next"
	findClose = "find-close"
)

// openFind shows the find bar, its field taking the focus.
func (z *Zero) openFind() {
	if z.form == nil {
		return
	}
	z.finding = true
	z.form.gen++
	z.form.focusReq = z.menuPrefix() + findField
	z.restyled()
}

// closeFind hides the find bar and its marks, the view taking the focus.
func (z *Zero) closeFind() {
	if !z.finding {
		return
	}
	z.finding = false
	z.Find("")
	if z.form != nil {
		z.form.gen++
		z.form.focusReq = zp.WebFocusView
	}
	z.restyled()
}

// findBar is the find bar's control, where it goes in the page.
func (z *Zero) findBar(t *zp.Theme) (zp.WebControl, bool) {
	if !z.finding || z.page == nil {
		return zp.WebControl{}, false
	}
	id := func(s string) string { return z.menuPrefix() + s }
	count := ""
	if z.findQ != "" {
		switch n := len(z.page.Marks); {
		case n == 0:
			count = "No matches"
		default:
			count = strconv.Itoa(z.page.Current+1) + " of " + strconv.Itoa(n)
		}
	}
	bar := zp.Row(
		zp.TextInput(t, id(findField), z.findQ).Placeholder("Find in page").Grow(1).W(zp.Px(0)),
		zp.Text(count).Fg(t.TextDim).Size(t.FontSize-1).W(zp.Px(78)).NoWrap(),
		zp.IconButton(t, id(findPrev), zp.IconChevronUp).Tooltip("Previous"),
		zp.IconButton(t, id(findNext), zp.IconChevronDown).Tooltip("Next"),
		zp.IconButton(t, id(findClose), zp.IconClose).Tooltip("Close"),
	).Gap(4).Align(zp.Center).Padding(6).Bg(t.Surface).Border(1, t.Border).Radius(8).
		Shadow(zp.Shadow{Y: 2, Blur: 10, Color: zp.Hex("#000000").WithAlpha(0.25)})
	return zp.WebControl{Key: findBarKey, El: bar, H: 44}, true
}

// findBarKey is what the find bar is called among the controls.
const findBarKey = "\x00find-bar"

// findBarAt is where the find bar goes, and its width: at the top of the
// view, the page zoomed k times (it isn't).
func (z *Zero) findBarAt(k float32) (x, y, w float32) {
	w = min(400, z.laid.w-16)
	return z.laid.w*k - w - 8, z.scrollY*k + 8, w
}

// findEvent handles the find bar's events; it reports whether e was one.
func (z *Zero) findEvent(e zp.Event) bool {
	p := z.menuPrefix()
	switch e := e.(type) {
	case zp.TextChanged:
		if e.ID == p+findField {
			z.Find(e.Text)
			z.form.gen++
			return true
		}
	case zp.Submit:
		if e.ID == p+findField {
			z.FindNext(false)
			z.form.gen++
			return true
		}
	case zp.Click:
		switch e.ID {
		case p + findPrev:
			z.FindNext(true)
		case p + findNext:
			z.FindNext(false)
		case p + findClose:
			z.closeFind()
		default:
			return false
		}
		z.form.gen++
		return true
	}
	return false
}

// ShowFind opens the find bar (as Ctrl+F does), finding query in it.
func (z *Zero) ShowFind(query string) {
	z.openFind()
	if z.form != nil && query != "" {
		z.Find(query)
	}
}

// Marks are the matches Find found, in the page laid out now.
func (z *Zero) Marks() int {
	if z.page == nil {
		return 0
	}
	return len(z.page.Marks)
}
