package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/highlight"
	"github.com/undefinedopcode/zeropoint/markdown"
)

// The widget gallery: the toolkit's smaller widgets, a section each.

// posts are changes to the state from other goroutines, run by the event
// loop.
var posts = make(chan func(*state), 8)

// galleryState is the gallery's.
type galleryState struct {
	density string // the segmented control's
	view    string
	loading bool   // the skeletons stand in for the cards
	chose   string // what the context menus last did
	pinned  map[string]bool
	tree    zeropoint.Tree
	opened  string // the tree's last activated file
	host    string // the comboboxes' text
	lang    string
	combo   string // what they last chose
	rating  int    // the rating's stars
	filters map[string]bool
	tags    []string
	tagText string
	acc     string // the accordion's open section
	adv     bool   // the disclosure's open
	path    []zeropoint.Crumb
	keys    bool   // the shortcut cheat sheet's open
	keysQ   string // and searched for
	tour    int    // the coachmark tour's step, or -1
	procs   []demoProc
	table   *zeropoint.Table
	icons   *zeropoint.IconGrid
	tableOn string // what the table last said
	cal     *zeropoint.Calendar
	due     *zeropoint.Calendar
	hour    int
	minute  int
	ctl     map[string]bool // the controls section's check boxes and switches
	ctlPick string          // its radio buttons'
	ctlSel  string          // its select's
	ctlText string
	ctlVol  float64
}

// demoProc is a row of the demo's process table.
type demoProc struct {
	pid       int
	name, usr string
	cpu, mem  float64
}

// demoProcs makes n plausible processes.
func demoProcs(n int) []demoProc {
	names := []string{"zeropoint-demo", "puddle-jumper", "kwin_wayland", "plasmashell", "firefox", "go", "gopls", "tmux", "zsh", "pipewire", "Xwayland", "systemd", "dbus-broker", "ghostty", "rg", "node", "cargo", "postgres", "redis-server", "sshd"}
	users := []string{"april", "april", "april", "root", "postgres"}
	out := make([]demoProc, n)
	seed := uint32(7)
	rnd := func() uint32 { seed = seed*1664525 + 1013904223; return seed >> 8 }
	for i := range out {
		out[i] = demoProc{pid: 1000 + i*3 + int(rnd()%3), name: names[rnd()%uint32(len(names))], usr: users[rnd()%uint32(len(users))],
			cpu: float64(rnd()%1000) / 10, mem: float64(rnd()%40000) / 10}
	}
	return out
}

// sortProcs puts the processes in the table's order, and gives it their keys.
func sortProcs(g *galleryState) {
	tb := g.table
	sort.SliceStable(g.procs, func(a, b int) bool {
		x, y := g.procs[a], g.procs[b]
		var less, more bool
		switch tb.Sort {
		case "name":
			less, more = x.name < y.name, x.name > y.name
		case "user":
			less, more = x.usr < y.usr, x.usr > y.usr
		case "cpu":
			less, more = x.cpu < y.cpu, x.cpu > y.cpu
		case "mem":
			less, more = x.mem < y.mem, x.mem > y.mem
		default:
			less, more = x.pid < y.pid, x.pid > y.pid
		}
		if tb.Desc {
			return more
		}
		return less
	})
	tb.Keys = tb.Keys[:0]
	for _, p := range g.procs {
		tb.Keys = append(tb.Keys, strconv.Itoa(p.pid))
	}
}

// galleryIcons is the icon view: a folder's things.
func galleryIcons(s *state) *zeropoint.El {
	g := &s.gal
	names := []string{"Applications", "Desktop", "Documents", "Downloads", "Music", "Pictures",
		"zeropoint.go", "notes.txt", "a rather long file name indeed.txt", "build.sh", "Public", "Movies",
		"go.mod", "README.md", "Library", "screenshot.png"}
	if g.icons == nil {
		g.icons = &zeropoint.IconGrid{ID: "gal.icons", Keys: names, Multi: true}
	}
	g.icons.Item = func(i int) (*zeropoint.El, string) {
		icon := zeropoint.IconFolder
		if strings.Contains(names[i], ".") {
			icon = zeropoint.IconFile
		}
		return zeropoint.Icon(icon, 44).Fg(t.Accent), names[i]
	}
	return zeropoint.IconView(t, g.icons).H(zeropoint.Px(230)).Radius(t.ControlRadius).Border(1, t.Border).Clip()
}

// galleryTable is the process table.
func galleryTable(s *state) *zeropoint.El {
	g := &s.gal
	if g.table == nil {
		g.procs = demoProcs(20000)
		g.table = &zeropoint.Table{ID: "gal.procs", Multi: true, Sort: "cpu", Desc: true, Columns: []zeropoint.Column{
			{Key: "pid", Title: "PID", Width: 70, Numeric: true, Sortable: true},
			{Key: "name", Title: "Name", Width: 180, Fill: true, Sortable: true},
			{Key: "user", Title: "User", Width: 90, Sortable: true},
			{Key: "cpu", Title: "CPU %", Width: 80, Numeric: true, Sortable: true},
			{Key: "mem", Title: "Memory", Width: 100, Numeric: true, Sortable: true},
		}}
		g.table.Cell = func(r, c int) *zeropoint.El {
			p := g.procs[r]
			switch c {
			case 0:
				return zeropoint.Text(strconv.Itoa(p.pid)).Fg(t.TextDim)
			case 1:
				return zeropoint.Text(p.name)
			case 2:
				return zeropoint.Text(p.usr).Fg(t.TextDim)
			case 3:
				e := zeropoint.Text(fmt.Sprintf("%.1f", p.cpu))
				if p.cpu > 80 {
					e.Fg(t.Danger)
				}
				return e
			}
			return zeropoint.Text(fmt.Sprintf("%.1f MB", p.mem))
		}
		sortProcs(g)
		g.tableOn = "20,000 processes. Click a header to sort; drag a header's edge to size it."
	}
	return zeropoint.Col(
		zeropoint.DataTable(t, g.table).H(zeropoint.Px(320)).W(zeropoint.Pct(100)),
		zeropoint.Text(g.tableOn).Fg(t.TextDim),
	).Gap(8).W(zeropoint.Px(640))
}

var galleryPath = []zeropoint.Crumb{{Key: "home", Label: "april", Icon: zeropoint.IconFolder}, {Key: "src", Label: "src"},
	{Key: "gopu", Label: "gopu"}, {Key: "cmd", Label: "cmd"}, {Key: "demo", Label: "zeropoint-demo"}, {Key: "gallery", Label: "gallery.go", Icon: zeropoint.IconFile}}

var galleryHosts = []string{"april@pallid-owl", "april@quiet-moth", "brisk-drake", "ninjakittylx", "build@ci-runner-01", "build@ci-runner-02"}
var galleryLangs = []string{"Go", "Rust", "Zig", "C", "C++", "Python", "TypeScript", "Odin", "Haskell", "OCaml"}

// matching are the words that contain q (any case), as Options.
func matching(words []string, q string, detail string) []zeropoint.Option {
	var out []zeropoint.Option
	for _, w := range words {
		if q != "" && strings.Contains(strings.ToLower(w), strings.ToLower(q)) && w != q {
			out = append(out, zeropoint.Option{Value: w, Detail: detail})
		}
	}
	return out
}

// demoTree is a project's files; vendor's are loaded when it's opened.
func demoTree() zeropoint.Tree {
	dir := func(id, label string, kids ...zeropoint.TreeItem) zeropoint.TreeItem {
		return zeropoint.TreeItem{ID: id, Label: label, Icon: zeropoint.IconFolder, Kids: kids}
	}
	file := func(id, label, badge string) zeropoint.TreeItem {
		return zeropoint.TreeItem{ID: id, Label: label, Icon: zeropoint.IconFile, Badge: badge}
	}
	return zeropoint.Tree{ID: "gal.tree", Selected: "cmd/demo/main.go", Open: map[string]bool{"cmd": true, "cmd/demo": true, "internal": true}, Items: []zeropoint.TreeItem{
		dir("cmd", "cmd", dir("cmd/demo", "zeropoint-demo", file("cmd/demo/main.go", "main.go", "M"), file("cmd/demo/gallery.go", "gallery.go", "A"))),
		dir("internal", "internal",
			dir("internal/layout", "layout", file("internal/layout/flex.go", "flex.go", ""), file("internal/layout/grid.go", "grid.go", "")),
			dir("internal/render", "render", file("internal/render/gl.go", "gl.go", "")),
		),
		{ID: "vendor", Label: "vendor", Icon: zeropoint.IconFolder, HasKids: true},
		file("tree.go", "tree.go", "A"),
		file("go.mod", "go.mod", ""),
		file("README.md", "README.md", ""),
	}}
}

func newGalleryState() galleryState {
	return galleryState{ctl: map[string]bool{"wrap": true, "bell": true}, ctlPick: "block", ctlSel: "zsh", ctlVol: 60,
		density: "comfy", view: "grid", loading: true, chose: "Nothing yet.", pinned: map[string]bool{},
		tree: demoTree(), opened: "Nothing opened yet.", combo: "Type in either field.",
		filters: map[string]bool{"running": true}, tags: []string{"go", "wayland"}, acc: "general", path: galleryPath, tour: -1,
		cal:  &zeropoint.Calendar{ID: "gal.cal", WeekStart: zeropoint.LocaleWeekStart()},
		due:  &zeropoint.Calendar{ID: "gal.due", WeekStart: zeropoint.LocaleWeekStart(), Min: time.Now()},
		hour: 9, minute: 30}
}

func gallerySection(title, about string, body ...*zeropoint.El) *zeropoint.El {
	return zeropoint.Col(
		zeropoint.Text(title).Bold().Size(t.FontSize+2),
		zeropoint.Text(about).Fg(t.TextDim),
		zeropoint.Col(body...).Gap(12).Margin(6, 0, 0, 0),
	).Gap(4)
}

// gallery is the Widgets page, and its shortcut cheat sheet.
func gallery(s *state) *zeropoint.El {
	return zeropoint.Stack(galleryPage(s),
		zeropoint.Modal(t, "gal.keys", s.gal.keys, zeropoint.ShortcutSheet(t, "gal.keys", galleryKeys, s.gal.keysQ)),
	).Grow(1).MinH(zeropoint.Px(0))
}

// galleryKeys are the demo's shortcuts, for the cheat sheet.
var galleryKeys = append(zeropoint.HelpFor([]zeropoint.Shortcut{zeropoint.SidebarShortcut("shell"),
	{ID: "palette", Key: zeropoint.Key('k'), Mods: zeropoint.ModCtrl}}, func(id string) (string, string) {
	return "Window", map[string]string{"palette": "Command palette", "shell.toggle": "Show or hide the sidebar"}[id]
}),
	zeropoint.ShortcutHelp{Group: "Lists and trees", Label: "Move", Keys: "↑+↓"},
	zeropoint.ShortcutHelp{Group: "Lists and trees", Label: "Open a folder, or go in", Key: zeropoint.KeyRight},
	zeropoint.ShortcutHelp{Group: "Lists and trees", Label: "Close a folder, or go up", Key: zeropoint.KeyLeft},
	zeropoint.ShortcutHelp{Group: "Lists and trees", Label: "Context menu", Key: zeropoint.KeyF10, Mods: zeropoint.ModShift},
	zeropoint.ShortcutHelp{Group: "Fields", Label: "Accept a suggestion", Key: zeropoint.KeyTab},
	zeropoint.ShortcutHelp{Group: "Fields", Label: "Remove the last tag", Key: zeropoint.KeyBackspace},
	zeropoint.ShortcutHelp{Group: "Fields", Label: "Close what's open", Key: zeropoint.KeyEscape},
)

// galleryWhen says what the date fields hold.
func galleryWhen(g *galleryState) string {
	s := "Nothing picked yet."
	if !g.cal.Value.IsZero() {
		s = "Picked " + g.cal.Value.Format("Monday 2 January") + "."
	}
	if !g.due.Value.IsZero() {
		s += fmt.Sprintf(" Due %s at %02d:%02d.", g.due.Value.Format("2 Jan"), g.hour, g.minute)
	}
	return s
}

// initials is a round badge of someone's initials.
func initials(s string, size float32) *zeropoint.El {
	return zeropoint.Row(zeropoint.Text(s).Size(size * 0.42).Bold().Fg(zeropoint.Hex("#ffffff"))).
		W(zeropoint.Px(size)).H(zeropoint.Px(size)).Radius(size / 2).Bg(zeropoint.Hex("#8957e5")).
		Justify(zeropoint.Center).Align(zeropoint.Center).Shrink(0)
}

// galleryHelp is the hover card, cheat sheet and coachmark section.
func galleryHelp(s *state) *zeropoint.El {
	g := &s.gal
	user := zeropoint.Row(initials("AL", 20), zeropoint.Text("@ada").Fg(t.Accent)).
		ID("gal.ada").Gap(6).Align(zeropoint.Center).Padding(4, 8).Radius(6).Bg(t.Raise(t.Surface, 0.03)).
		HoverCard(func() *zeropoint.El {
			return zeropoint.HoverCardPanel(t,
				zeropoint.Row(initials("AL", 40), zeropoint.Col(
					zeropoint.Text("Ada Lovelace").Bold(), zeropoint.Text("@ada · London").Size(12).Fg(t.TextDim)).Gap(2)).Gap(10).Align(zeropoint.Center),
				zeropoint.Text("Wrote the first program, for an engine not yet built.").Fg(t.TextDim).MaxW(zeropoint.Px(260)),
				zeropoint.Row(zeropoint.PrimaryButton(t, "gal.ada.follow", "Follow"), zeropoint.Button(t, "gal.ada.msg", "Message")).Gap(6),
			)
		})
	keys := zeropoint.Button(t, "gal.keys.open", "Keyboard shortcuts")
	tour := zeropoint.Button(t, "gal.tour.start", "Take the tour")
	steps := []zeropoint.CoachSpec{
		{Title: "People", Text: "Rest the pointer on someone for their card; you can move into it to follow them."},
		{Title: "Shortcuts", Text: "Every shortcut, grouped and searchable."},
		{Title: "That's it", Text: "Start the tour again from here.", Side: zeropoint.SideAbove},
	}
	if g.tour >= 0 && g.tour < len(steps) {
		c := steps[g.tour]
		c.ID, c.Step, c.Steps, c.Focus = "gal.tour", g.tour, len(steps), true
		zeropoint.Coachmark(t, []*zeropoint.El{user, keys, tour}[g.tour], c)
	}
	return zeropoint.Row(user, keys, tour).Gap(10).Align(zeropoint.Center)
}

func galleryPage(s *state) *zeropoint.El {
	g := &s.gal
	cards := zeropoint.Row().Gap(12).Wrap()
	for i := range 3 {
		var body *zeropoint.El
		if g.loading {
			body = zeropoint.Col(
				zeropoint.Row(zeropoint.Skeleton(t).W(zeropoint.Px(32)).H(zeropoint.Px(32)).Radius(16),
					zeropoint.Col(zeropoint.Skeleton(t).W(zeropoint.Px(110)).H(zeropoint.Px(12)),
						zeropoint.Skeleton(t).W(zeropoint.Px(70)).H(zeropoint.Px(10))).Gap(6)).Gap(10).Align(zeropoint.Center),
				zeropoint.SkeletonText(t, 3),
			).Gap(14)
		} else {
			m := messages[i]
			body = zeropoint.Col(
				zeropoint.Text(m.subject).Bold(),
				zeropoint.Text(m.from).Fg(t.TextDim).Size(12),
				zeropoint.Text(m.body).MaxLines(3),
			).Gap(6)
		}
		cards.Kids(body.W(zeropoint.Px(240)).H(zeropoint.Px(130)).Padding(14).Radius(10).Bg(t.Surface).Border(1, t.Border).Key(messages[i].id))
	}
	loadLabel := "Load"
	if !g.loading {
		loadLabel = "Unload"
	}
	return zeropoint.Scroll(zeropoint.Col(
		gallerySection("Controls", "The basics, in the look the Look button picks: buttons, fields, check boxes, switches, radio buttons, a select and sliders, across and up.",
			zeropoint.Row(zeropoint.Button(t, "gal.c.cancel", "Cancel"), zeropoint.PrimaryButton(t, "gal.c.ok", "Save"),
				zeropoint.DangerButton(t, "gal.c.del", "Delete"), zeropoint.IconButton(t, "gal.c.add", zeropoint.IconPlus).Tooltip("Add"),
				zeropoint.TextInput(t, "gal.c.text", g.ctlText).Placeholder("Name"),
				zeropoint.Select(t, "gal.c.sel", []zeropoint.Option{{Value: "zsh", Label: "zsh"}, {Value: "bash", Label: "bash"}, {Value: "fish", Label: "fish"}}, g.ctlSel),
			).Gap(8).Align(zeropoint.Center).Wrap(),
			zeropoint.Row(
				zeropoint.Col(zeropoint.Checkbox(t, "gal.c.wrap", "Wrap long lines", g.ctl["wrap"]),
					zeropoint.Checkbox(t, "gal.c.blink", "Blinking cursor", g.ctl["blink"])).Gap(6),
				zeropoint.Col(zeropoint.Switch(t, "gal.c.bell", "Bell", g.ctl["bell"]),
					zeropoint.Switch(t, "gal.c.dim", "Dim when inactive", g.ctl["dim"])).Gap(6),
				zeropoint.RadioGroup(t, "gal.c.pick", []zeropoint.Option{{Value: "block", Label: "Block"}, {Value: "bar", Label: "Bar"}}, g.ctlPick),
				zeropoint.Slider(t, "gal.c.vol", g.ctlVol, 0, 100, 1),
				zeropoint.VSlider(t, "gal.c.vvol", g.ctlVol, 0, 100, 1).H(zeropoint.Px(72)),
			).Gap(28).Align(zeropoint.Center).Wrap(),
		),
		gallerySection("Segmented control", "Equal-width choices; the highlight glides. Arrows move it when focused.",
			zeropoint.Segmented(t, "gal.density", []zeropoint.Option{
				{Value: "compact", Label: "Compact"}, {Value: "comfy", Label: "Comfortable"}, {Value: "roomy", Label: "Roomy"},
			}, g.density),
			zeropoint.Segmented(t, "gal.view", []zeropoint.Option{
				{Value: "list", Icon: zeropoint.IconRows, Detail: "List"},
				{Value: "grid", Icon: zeropoint.IconColumns, Detail: "Grid"},
				{Value: "split", Icon: zeropoint.IconSidebar, Detail: "Split"},
			}, g.view),
		),
		gallerySection("Levels and rating", "How full: green, yellow past a warning level, red past a critical one; in cells, as a meter. The volume slider above drives them. Click a star to rate.",
			zeropoint.Row(
				zeropoint.LevelIndicator(t, g.ctlVol, 100, 70, 90, false).W(zeropoint.Px(180)),
				zeropoint.LevelIndicator(t, g.ctlVol, 100, 70, 90, true).W(zeropoint.Px(180)),
				zeropoint.Rating(t, "gal.rating", g.rating, 5),
			).Gap(20).Align(zeropoint.Center).Wrap(),
		),
		gallerySection("Sizes", "Mini, small, regular, large and extra large, as macOS has them.",
			zeropoint.Row(
				zeropoint.Button(t, "gal.sz.mini", "Mini").Mini(), zeropoint.Button(t, "gal.sz.small", "Small").Small(),
				zeropoint.Button(t, "gal.sz.reg", "Regular"), zeropoint.Button(t, "gal.sz.large", "Large").Large(),
				zeropoint.PrimaryButton(t, "gal.sz.xl", "Extra Large").ExtraLarge(),
			).Gap(10).Align(zeropoint.Center).Wrap(),
		),
		gallerySection("Spinner", "Working, length unknown. With reduced motion it breathes instead of turning.",
			zeropoint.Row(zeropoint.Spinner(t, 14, ""), zeropoint.Spinner(t, 20, ""), zeropoint.Spinner(t, 32, ""),
				zeropoint.Spinner(t, 16, "Connecting to pallid-owl…")).Gap(20).Align(zeropoint.Center),
		),
		gallerySection("Combobox", "Suggestions as you type: ↓↑ to pick, Enter or a click to choose, Tab for the first. Languages must be one of the list.",
			zeropoint.Row(
				zeropoint.Combobox(t, "gal.host", g.host, matching(galleryHosts, g.host, "ssh config"), false).Placeholder("Host").W(zeropoint.Px(240)),
				zeropoint.Combobox(t, "gal.lang", g.lang, matching(galleryLangs, g.lang, ""), true).Placeholder("Language").W(zeropoint.Px(200)),
			).Gap(12),
			zeropoint.Text(g.combo).Fg(t.TextDim),
		),
		gallerySection("Chips and tokens", "Filters turn on and off; type tags, ending each with a space, comma or Enter. Backspace takes the last off.",
			galleryChips(s),
			zeropoint.TokenInput(t, "gal.tags", g.tags, g.tagText, "Add tags").W(zeropoint.Px(420)),
		),
		gallerySection("Disclosure and accordion", "Sections that fold; in an accordion, one at a time.",
			zeropoint.Col(zeropoint.Disclosure(t, "gal.adv", "Advanced options", g.adv, zeropoint.Col(
				zeropoint.Switch(t, "gal.adv.trace", "Trace frames", false),
				zeropoint.Switch(t, "gal.adv.gl", "Log GL errors", true),
			).Gap(8))).W(zeropoint.Px(420)).AnimateLayout(160*time.Millisecond),
			zeropoint.Accordion(t, "gal.acc", g.acc,
				zeropoint.AccordionSection{Key: "general", Title: "General", Body: zeropoint.Text("Start-up, updates and language.").Fg(t.TextDim)},
				zeropoint.AccordionSection{Key: "keys", Title: "Keyboard", Body: zeropoint.Text("Shortcuts, and what the Menu key does.").Fg(t.TextDim)},
				zeropoint.AccordionSection{Key: "privacy", Title: "Privacy", Body: zeropoint.Text("History kept, and for how long.").Fg(t.TextDim)},
			).W(zeropoint.Px(420)).Padding(4).Radius(8).Bg(t.Surface).Border(1, t.Border),
		),
		gallerySection("Breadcrumb", "Click a place to go up to it; past four, the middle ones are under …",
			zeropoint.Breadcrumb(t, "gal.path", g.path, 4),
		),
		gallerySection("Hover card, shortcuts and coachmarks", "Rest the pointer on @ada. The tour rings each in turn.",
			galleryHelp(s),
		),
		gallerySection("Data table", "Sort, resize, pick with Ctrl and Shift; only the rows in view are built.",
			galleryTable(s),
		),
		gallerySection("Icon view", "Finder's: click, arrows, Shift and Ctrl to pick; drag over empty space for a band; double-click opens.",
			galleryIcons(s),
		),
		gallerySection("Date and time", "A month, a field that opens one (only days from today), and a time: arrows, typing or the wheel.",
			zeropoint.Row(
				zeropoint.CalendarView(t, g.cal),
				zeropoint.Col(
					zeropoint.DatePicker(t, g.due, "", "Due date"),
					zeropoint.TimeInput(t, "gal.at", g.hour, g.minute, 5),
					zeropoint.Text(galleryWhen(g)).Fg(t.TextDim),
				).Gap(10),
			).Gap(24).Align(zeropoint.Start),
		),
		gallerySection("Tree", "→ opens or goes in, ← closes or goes up, typing jumps; vendor loads when opened.",
			zeropoint.TreeView(t, g.tree).W(zeropoint.Px(360)).H(zeropoint.Px(250)).Bg(t.Surface).Border(1, t.Border),
			zeropoint.Text(g.opened).Fg(t.TextDim),
		),
		gallerySection("Context menu", "Right-click a file, or focus one and press Shift+F10 or the Menu key.",
			galleryFiles(s),
			zeropoint.Text(g.chose).Fg(t.TextDim),
		),
		gallerySection("Skeleton", "Placeholders while content loads; one light passes over them all.",
			zeropoint.Button(t, "gal.load", loadLabel).Self(zeropoint.Start),
			cards,
		),
		gallerySection("Markdown", "A document from Markdown (package markdown): select text and copy it; #links scroll.",
			zeropoint.Col(markdown.View(t, "gal.md", galleryMarkdown, markdown.Options{Syntax: highlight.For})).
				Padding(16).Radius(t.Radius).Border(1, t.Border).MaxW(zeropoint.Px(680)),
		),
	).Gap(28).Padding(20, 24)).Grow(1)
}

// galleryChips are filter chips.
func galleryChips(s *state) *zeropoint.El {
	row := zeropoint.Row().Gap(6).Wrap()
	for _, f := range []string{"running", "waiting", "failed", "remote"} {
		row.Kids(zeropoint.Chip(t, zeropoint.ChipSpec{ID: "gal.f." + f, Label: strings.ToUpper(f[:1]) + f[1:], Toggle: true, On: s.gal.filters[f]}))
	}
	return row
}

var galleryFileNames = []string{"notes.md", "build.log", "main.go"}

// galleryFiles are rows with a context menu each.
func galleryFiles(s *state) *zeropoint.El {
	g := &s.gal
	col := zeropoint.Col().Gap(2).W(zeropoint.Px(360)).Padding(4).Radius(8).Bg(t.Surface).Border(1, t.Border)
	for _, f := range galleryFileNames {
		pin := "Pin"
		if g.pinned[f] {
			pin = "Unpin"
		}
		row := zeropoint.Row(zeropoint.Icon(zeropoint.IconColumns, 14).Fg(t.TextDim), zeropoint.Text(f))
		if g.pinned[f] {
			row.Kids(zeropoint.Spacer(), zeropoint.Badge(t, "pinned", t.Accent))
		}
		col.Kids(row.ID("file."+f).Focusable().Gap(8).Align(zeropoint.Center).Padding(6, 10).Radius(5).
			Hover(func(st *zeropoint.Style) { st.Background = t.Hover }).
			Focused(func(st *zeropoint.Style) { st.Background = t.Accent.WithAlpha(0.15) }).
			ContextMenu(func() *zeropoint.El {
				return zeropoint.Menu(t,
					zeropoint.MenuItem(t, "fm.open."+f, "Open", "Enter"),
					zeropoint.MenuItem(t, "fm.rename."+f, "Rename…", "F2"),
					zeropoint.MenuItem(t, "fm.pin."+f, pin, ""),
					zeropoint.MenuSeparator(t),
					zeropoint.MenuItem(t, "fm.delete."+f, "Move to Trash", "Delete"),
				)
			}))
	}
	return col
}

// galleryEvent handles the gallery's events.
func galleryEvent(s *state, ev zeropoint.Event) bool {
	g := &s.gal
	if g.icons != nil {
		if e, ok := g.icons.Event(ev); ok {
			g.icons.Apply(e)
			return true
		}
	}
	if g.table != nil {
		if e, ok := g.table.Event(ev); ok {
			g.table.Apply(e)
			switch e.Kind {
			case zeropoint.TableSort:
				sortProcs(g)
			case zeropoint.TableSelect:
				g.tableOn = fmt.Sprintf("%d selected.", len(e.Selected))
			case zeropoint.TableActivate:
				g.tableOn = "Opened process " + e.Cursor + "."
			}
			return true
		}
	}
	for _, c := range []*zeropoint.Calendar{g.cal, g.due} {
		if e, ok := c.Event(ev); ok {
			c.Apply(e)
			return true
		}
	}
	if e, ok := ev.(zeropoint.TimeChanged); ok && e.ID == "gal.at" {
		g.hour, g.minute = e.Hour, e.Minute
		return true
	}
	if k, ok := zeropoint.AccordionEvent("gal.acc", ev); ok {
		g.acc = k
		return true
	}
	if k, ok := zeropoint.CrumbOf("gal.path", ev); ok {
		for i, c := range galleryPath {
			if c.Key == k {
				g.path = galleryPath[:i+1]
			}
		}
		return true
	}
	if e, ok := g.tree.Event(ev); ok {
		g.tree.Apply(e)
		switch e.Kind {
		case zeropoint.TreeActivate:
			g.opened = "Opened " + e.Item + "."
		case zeropoint.TreeOpen:
			if e.Item == "vendor" && len(g.tree.Items[2].Kids) == 0 {
				g.tree.Items[2].Loading = true
				go func() { // as if read from a slow disk
					time.Sleep(1200 * time.Millisecond)
					posts <- func(s *state) {
						v := &s.gal.tree.Items[2]
						v.Loading = false
						for _, m := range []string{"golang.org/x/sys", "golang.org/x/text", "github.com/go-text/typesetting"} {
							v.Kids = append(v.Kids, zeropoint.TreeItem{ID: "vendor/" + m, Label: m, Icon: zeropoint.IconFolder})
						}
					}
				}()
			}
		}
		return true
	}
	switch e := ev.(type) {
	case zeropoint.Selected:
		switch e.ID {
		case "gal.host":
			g.combo = "Chose the host " + e.Value + "."
		case "gal.lang":
			g.combo = "Chose " + e.Value + "."
		case "gal.density":
			g.density = e.Value
		case "gal.view":
			g.view = e.Value
		case "gal.c.pick":
			g.ctlPick = e.Value
		case "gal.c.sel":
			g.ctlSel = e.Value
		default:
			return false
		}
		return true
	case zeropoint.ValueChanged:
		if e.ID == "gal.c.vol" || e.ID == "gal.c.vvol" {
			g.ctlVol = e.Value
			return true
		}
		if e.ID == "gal.rating" {
			g.rating = int(e.Value)
			return true
		}
	case zeropoint.TokensChanged:
		if e.ID == "gal.tags" {
			g.tags = e.Tokens
			return true
		}
	case zeropoint.Toggled:
		switch {
		case strings.HasPrefix(e.ID, "gal.f."):
			g.filters[strings.TrimPrefix(e.ID, "gal.f.")] = e.On
		case e.ID == "gal.adv":
			g.adv = e.On
		case strings.HasPrefix(e.ID, "gal.c."):
			g.ctl[strings.TrimPrefix(e.ID, "gal.c.")] = e.On
		default:
			return false
		}
		return true
	case zeropoint.TextChanged:
		switch e.ID {
		case "gal.keys.search":
			g.keysQ = e.Text
		case "gal.tags.text":
			g.tagText = e.Text
		case "gal.host":
			g.host = e.Text
		case "gal.lang":
			g.lang = e.Text
		case "gal.c.text":
			g.ctlText = e.Text
		default:
			return false
		}
		return true
	case zeropoint.Submit:
		if e.ID == "gal.host" {
			g.combo = "Connecting to " + e.Text + " (typed)."
			return true
		}
	case zeropoint.ContextMenuOpened:
		if strings.HasPrefix(e.ID, "file.") {
			g.chose = "Menu opened for " + strings.TrimPrefix(e.ID, "file.") + "."
			return true
		}
	case zeropoint.Click:
		switch e.ID {
		case "gal.keys.open":
			g.keys, g.keysQ = true, ""
			return true
		case "gal.keys", "gal.keys.close":
			g.keys = false
			return true
		case "gal.tour.start":
			g.tour = 0
			return true
		case "gal.tour.next":
			g.tour++
			return true
		case "gal.tour.back":
			g.tour--
			return true
		case "gal.tour.done":
			g.tour = -1
			return true
		}
		if e.ID == "gal.load" {
			g.loading = !g.loading
			return true
		}
		if rest, ok := strings.CutPrefix(e.ID, "fm."); ok {
			what, f, _ := strings.Cut(rest, ".")
			if what == "pin" {
				g.pinned[f] = !g.pinned[f]
			}
			g.chose = map[string]string{"open": "Opened ", "rename": "Renaming ", "pin": "Toggled the pin on ", "delete": "Moved to the trash: "}[what] + f
			return true
		}
	}
	return false
}

const galleryMarkdown = `## Quick start

Build with **Go 1.27** and *Ghostty*'s terminal, then run the demo. See [Keys](#keys).

` + "```sh" + `
go build -tags ghostty ./cmd/zeropoint-demo
./zeropoint-demo --gallery
` + "```" + `

### Keys

| Key | Does |
|:----|:-----|
| <kbd>Ctrl+F</kbd> | Find |
| <kbd>F11</kbd> | Full screen |

- [x] Rich text, wrapped as one
- [ ] Selecting across paragraphs

> Links to other files send ` + "`LinkClicked`" + ` for the app to open.
`
