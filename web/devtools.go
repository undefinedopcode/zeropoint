package web

// Devtools for a web view, opening from the right of the page (the page's
// view narrows to make room): a console, with the page's lines as they
// come (its frames' too), filters by level and text, and a prompt that
// runs JavaScript in the page; its requests (devnet.go); and saving it
// all as a trace file (tracefile.go). The app keeps a DevTools, passes it
// events, and lays the page out with View.

import (
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// DevTools is a web view's devtools: open or not, and the console's
// state. The app keeps one per view.
type DevTools struct {
	ID    string // its elements' IDs start with it
	Open  bool
	Ratio float32 // the page's share of the width while open
	// Shown are the kinds of line shown, by DevToolsKinds' keys (all, at
	// first).
	Shown  map[string]bool
	Filter zp.FilterState
	// Copy, if the app sets it, puts text on the clipboard (the Copy
	// button copies the lines shown).
	Copy func(text string)
	// Save, if the app sets it, saves a trace of z's page where the user
	// says (Zero.SaveTrace, or Zero.HAR), secrets with what lets others
	// be them left in.
	Save func(z *Zero, har, secrets bool)
	Tab  string // the panel shown: one of the Dev constants

	net      devNet
	els      devElements
	perf     devPerf
	store    devStore
	asked    atomic.Bool // the page's menu asked to inspect
	hooked   *Zero
	saveMenu bool
	watched  *Zero // it's been asked to keep bodies
	seen     [5]uint64

	prompt   string
	history  []string
	histAt   int
	focusIn  bool // the prompt has the focus
	cleared  uint64
	focusReq bool
}

// DevToolsKinds are the console's kinds of line, and the levels in each.
var DevToolsKinds = []struct{ Key, Label, Levels string }{
	{"errors", "Errors", "error"},
	{"warnings", "Warnings", "warn"},
	{"info", "Info", "log info debug alert confirm prompt"},
	{"network", "Network", "net"},
	{"trace", "Trace", "trace"},
}

// The devtools' panels (DevTools.Tab).
const (
	DevElements    = "elements"
	DevPerformance = "performance"
	DevConsole     = "console"
	DevNetwork     = "network"
	DevStorage     = "storage"
)

// NewDevTools is a closed DevTools whose elements' IDs start with id.
func NewDevTools(id string) *DevTools {
	d := &DevTools{ID: id, Ratio: 0.55, Shown: map[string]bool{}, Tab: DevConsole, net: newDevNet(id), els: newDevElements(id), store: newDevStore(id)}
	d.Filter.ID = id + ".filter"
	for _, k := range DevToolsKinds {
		d.Shown[k.Key] = k.Key != "trace"
	}
	return d
}

// Toggle opens or closes it (opening puts the focus in the prompt).
func (d *DevTools) Toggle() {
	d.Open = !d.Open
	d.focusReq = d.Open
}

// KeyF12 is F12, devtools' usual key (with Ctrl+Shift+I). Apps bind
// the toggle themselves, in their own shortcuts.
const KeyF12 = zp.Key(0xffc9)

// Event updates d from an event, running the prompt in z's page; it
// reports whether the event was devtools'. It needs the FocusMoved
// events too (Up and Down in the prompt go through what was run).
func (d *DevTools) Event(z *Zero, ev zp.Event) bool {
	id := d.ID
	if d.Filter.Event(ev) {
		return true
	}
	if d.netEvent(z, ev) || d.elementsEvent(z, ev) || d.perfEvent(z, ev) || d.storeEvent(z, ev) {
		return true
	}
	switch e := ev.(type) {
	case zp.Selected:
		if e.ID == id+".tab" {
			d.Tab = e.Value
			d.focusReq = d.Tab == DevConsole
			return true
		}
	case zp.Dismiss:
		if e.ID == id+".save.menu" {
			d.saveMenu = false
			return true
		}
	case zp.KeyPress:
		if !d.Open || !d.focusIn || e.Mods != 0 {
			return false
		}
		switch e.Key {
		case zp.KeyUp:
			if d.histAt > 0 {
				d.histAt--
				d.prompt = d.history[d.histAt]
			}
			return true
		case zp.KeyDown:
			if d.histAt < len(d.history) {
				d.histAt++
				d.prompt = ""
				if d.histAt < len(d.history) {
					d.prompt = d.history[d.histAt]
				}
			}
			return true
		case zp.KeyEscape:
			d.Open = false
			return true
		}
	case zp.FocusMoved:
		d.focusIn = e.ID == id+".prompt"
	case zp.TextChanged:
		if e.ID == id+".prompt" {
			d.prompt = e.Text
			return true
		}
	case zp.Submit:
		if e.ID != id+".prompt" {
			return false
		}
		src := strings.TrimSpace(e.Text)
		d.prompt = ""
		if src == "" {
			return true
		}
		if n := len(d.history); n == 0 || d.history[n-1] != src {
			d.history = append(d.history, src)
			if len(d.history) > 100 {
				d.history = d.history[1:]
			}
		}
		d.histAt = len(d.history)
		if z != nil {
			z.ConsoleEval(src)
		}
		return true
	case zp.SplitChanged:
		if e.ID == id+".split" {
			d.Ratio = e.Ratio
			return true
		}
	case zp.Toggled:
		if k, ok := strings.CutPrefix(e.ID, id+".kind."); ok {
			d.Shown[k] = e.On
			return true
		}
	case zp.Click:
		switch e.ID {
		case id + ".save.menu":
			d.saveMenu = !d.saveMenu
			return true
		case id + ".save", id + ".save.secrets", id + ".save.har":
			d.saveMenu = false
			if d.Save != nil && z != nil {
				d.Save(z, e.ID == id+".save.har", e.ID == id+".save.secrets")
			}
			return true
		case id + ".stop":
			if z != nil {
				z.StopScript()
			}
			return true
		case id + ".clear":
			if z != nil {
				d.cleared = z.ConsoleSeq()
			}
			return true
		case id + ".copy":
			if d.Copy != nil && z != nil {
				d.Copy(d.text(z))
			}
			return true
		case id + ".close":
			d.Open = false
			return true
		}
	}
	return false
}

// lines are the console's lines shown: after the last clear, of the
// kinds shown, matching the filter.
func (d *DevTools) lines(z *Zero) []ConsoleEntry {
	if z == nil {
		return nil
	}
	shown := map[string]bool{"nav": true, "input": true, "result": true}
	for _, k := range DevToolsKinds {
		if d.Shown[k.Key] {
			for _, lv := range strings.Fields(k.Levels) {
				shown[lv] = true
			}
		}
	}
	var out []ConsoleEntry
	for _, l := range z.ConsoleSince(d.cleared) {
		if !shown[l.Level] {
			continue
		}
		if d.Filter.Active() && !d.Filter.Matches(l.Text, l.Source, l.Frame) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// text is the lines shown, as plain text (for Copy).
func (d *DevTools) text(z *Zero) string {
	var sb strings.Builder
	for _, l := range d.lines(z) {
		sb.WriteString(l.Time.Format("15:04:05.000") + " " + l.Level + " " + l.Text)
		if l.Source != "" {
			sb.WriteString("  (" + l.Source + ")")
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// devtoolsShown is how many lines the console draws at most (the last).
const devtoolsShown = 400

// View is page with the devtools beside it, if they're open: the panel
// on the right, resizable by the divider between them.
func (d *DevTools) View(t *zp.Theme, z *Zero, page *zp.El) *zp.El {
	d.watch(z)
	if !d.Open {
		return page
	}
	return zp.Split(t, d.ID+".split", false, d.Ratio, page, d.Panel(t, z)).Grow(1)
}

// watch has z keep what its requests send and get while it's open.
func (d *DevTools) watch(z *Zero) {
	if z != nil && d.hooked != z {
		f := func() { d.asked.Store(true) }
		z.ins.hook.Store(&f)
		d.hooked = z
	}
	if d.asked.Swap(false) {
		d.Open, d.Tab = true, DevElements
	}
	if z != nil && d.Open {
		if d.Tab == DevElements {
			z.inspect(true) // (and on till it's closed: $0 is the one picked)
		} else {
			z.inspectMark(false)
			z.ins.picking.Store(false)
		}
	}
	want := z
	if !d.Open {
		want = nil
	}
	if want == d.watched {
		return
	}
	if d.watched != nil {
		d.watched.RecordBodies(false)
		d.watched.inspect(false)
	}
	if want != nil {
		want.RecordBodies(true)
	}
	d.watched = want
}

// Changed says whether there's more to show than when it was last drawn:
// for an app to ask now and then, and draw it again.
func (d *DevTools) Changed(z *Zero) bool {
	if d.asked.Load() {
		return true
	}
	if !d.Open || z == nil {
		return false
	}
	if d.Tab == DevElements {
		z.inspectStale()
	}
	return d.seen != d.now(z)
}

// now is what's changed as there's more to show.
func (d *DevTools) now(z *Zero) [5]uint64 {
	if d.Open && d.Tab == DevStorage {
		z.storeLook(d.store.area, false) // (what it finds, the next asking sees)
	}
	return [5]uint64{z.ConsoleSeq(), z.RequestsSeq(), z.inspectSeq(), z.perfSeq(), z.storeSeq()}
}

// Panel is the devtools panel alone (for apps that place it themselves).
func (d *DevTools) Panel(t *zp.Theme, z *Zero) *zp.El {
	id := d.ID
	d.watch(z)
	if z != nil {
		d.seen = d.now(z)
	}
	// (the panels' names scroll when it's narrow: the buttons stay)
	tabs := zp.Segmented(t, id+".tab", []zp.Option{{Value: DevElements, Label: "Elements"}, {Value: DevConsole, Label: "Console"},
		{Value: DevNetwork, Label: "Network"}, {Value: DevPerformance, Label: "Performance"}, {Value: DevStorage, Label: "Storage"}}, d.Tab).Shrink(0)
	top := zp.Row(zp.Scroll(zp.Row(tabs)).ScrollAxes(true, false).EdgeFade(24, t.Window).Grow(1).Basis(zp.Px(0)).MinW(zp.Px(0))).
		Gap(6).Align(zp.Center).Padding(4, 8).Shrink(0)
	if d.Save != nil && z != nil {
		top.Kids(zp.SplitButton(t, id+".save", zp.Text("Save trace"), d.saveMenu, zp.Menu(t,
			zp.MenuItem(t, id+".save", "Save trace…", ""),
			zp.MenuItem(t, id+".save.secrets", "Save trace with cookies and tokens…", ""),
			zp.MenuItem(t, id+".save.har", "Save the requests alone (HAR)…", ""))).
			Tooltip("Save the console, the requests and the page in one file").Shrink(0))
	}
	top.Kids(zp.IconButton(t, id+".close", zp.IconClose).Tooltip("Close devtools (F12)").Shrink(0))
	body := []*zp.El{}
	switch d.Tab {
	case DevNetwork:
		body = append(body, d.netPanel(t, z))
	case DevPerformance:
		body = append(body, d.perfPanel(t, z))
	case DevStorage:
		body = append(body, d.storePanel(t, z))
	case DevElements:
		body = append(body, d.elementsPanel(t, z))
	default:
		body = d.consolePanel(t, z)
	}
	return zp.Col(append([]*zp.El{top}, body...)...).Bg(t.Window).MinW(zp.Px(0)).ID(id + ".panel")
}

func (d *DevTools) consolePanel(t *zp.Theme, z *Zero) []*zp.El {
	id := d.ID
	bar := zp.Row().Gap(6).Align(zp.Center).Padding(4, 8).Shrink(0).Wrap()
	for _, k := range DevToolsKinds {
		bar.Kids(zp.Chip(t, zp.ChipSpec{ID: id + ".kind." + k.Key, Label: k.Label, Toggle: true, On: d.Shown[k.Key]}).ID(id + ".kind." + k.Key))
	}
	bar.Kids(zp.FilterField(t, &d.Filter, "Filter"), zp.Spacer())
	if z != nil && z.Threaded() {
		bar.Kids(zp.Button(t, id+".stop", "Stop script").Tooltip("Stop the script the page is running"))
	}
	bar.Kids(zp.Button(t, id+".clear", "Clear").Tooltip("Clear the console"))
	if d.Copy != nil {
		bar.Kids(zp.IconButton(t, id+".copy", zp.IconCopy).Tooltip("Copy the lines shown"))
	}

	ls := d.lines(z)
	if len(ls) > devtoolsShown {
		ls = ls[len(ls)-devtoolsShown:]
	}
	rows := make([]*zp.El, 0, len(ls)+1)
	for _, l := range ls {
		rows = append(rows, consoleRow(t, l))
	}
	if len(ls) == 0 {
		rows = append(rows, zp.Text("Nothing logged.").Fg(t.TextDim).Padding(8))
	}
	// (its lines' text selects, across lines too: Ctrl+C copies it)
	list := zp.Scroll(rows...).FollowEnd().Grow(1).SelectableText().ID(id + ".lines")

	field := zp.TextInput(t, id+".prompt", d.prompt).Placeholder("Run JavaScript in the page").Mono().Grow(1)
	if d.focusReq {
		field.AutoFocus()
		d.focusReq = false
	}
	prompt := zp.Row(zp.Text("›").Fg(t.Accent).Bold().Mono().Shrink(0), field).
		Gap(6).Align(zp.Center).Padding(4, 8).Shrink(0).Border(1, t.Border)
	return []*zp.El{bar, list, prompt}
}

// Console line colours: warnings' (the theme has no such colour).
var (
	devWarnFg = zp.Hex("#e0b050")
	devWarnBg = zp.Hex("#e0b050").WithAlpha(0.10)
)

// consoleRow is one console line. Its texts are RichTexts, which select.
func consoleRow(t *zp.Theme, l ConsoleEntry) *zp.El {
	fg, bg, mark := t.Text, zp.Color{}, " "
	words := func(s string) *zp.El { return zp.RichText(t, "", zp.Span{Text: s}).Cursor(zp.CursorText) }
	key := strconv.FormatUint(l.Seq, 10) // (a selection stays with its lines as others come and go)
	switch l.Level {
	case "error":
		fg, bg, mark = t.Danger, t.Danger.WithAlpha(0.10), "✕"
	case "warn":
		fg, bg, mark = devWarnFg, devWarnBg, "⚠"
	case "net", "debug", "trace":
		fg = t.TextDim
	case "input":
		fg, mark = t.Accent, "›"
	case "result":
		fg, mark = t.TextDim, "←"
	case "nav":
		return zp.Row(words(l.Text).Fg(t.TextDim).Size(t.FontSize-2).Ellipsis()).
			Padding(3, 8).Border(1, t.Border).Shrink(0).Key(key)
	}
	text := tidyStack(l.Text)
	if l.Frame != "" {
		text = "[" + shortSource(l.Frame) + "] " + text
	}
	row := zp.Row(
		zp.Text(mark).Fg(fg).Mono().Shrink(0).W(zp.Px(12)),
		words(text).Fg(fg).Mono().Wrap().Grow(1).MinW(zp.Px(0)),
	).Gap(6).Padding(2, 8).Shrink(0).Key(key)
	if l.Source != "" {
		// (it gives way to the message: a name can be one long word)
		src := words(l.Source).Fg(t.TextDim).Size(t.FontSize - 2).Ellipsis().Shrink(1).MinW(zp.Px(0)).MaxW(zp.Pct(35))
		if l.SourceURL != "" {
			src.Tooltip(l.SourceURL)
		}
		row.Kids(src)
	}
	if bg.A > 0 {
		row.Bg(bg)
	}
	return row.Tooltip(l.Time.Format(time.TimeOnly))
}

// tidyStack is a line's text without trailing blank lines.
func tidyStack(s string) string {
	return strings.TrimRight(s, " \n\t")
}
