package zeropoint

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/css"
)

// A StyleSheet styles elements by selector, as CSS does, so an app's look
// can live apart from its structure and widgets can be restyled.
//
// Selectors: type (box, text, icon), #id, .class, *, the :hover, :active
// and :focus states, and the descendant (space) and child (>)
// combinators; selector lists with commas. Values may use custom
// properties: var(--name, fallback), set in :root, plus the theme's as
// --window, --surface, --titlebar, --border, --text, --text-dim,
// --accent, --hover, --pressed, --danger, --shadow, --font, --font-size,
// --radius and --control-radius.
//
// Properties (lengths in logical pixels): background(-color), color,
// border, border-width, border-color, border-radius, padding(-side),
// margin(-side), gap, width, height, min-/max-width/height, flex,
// flex-grow, flex-shrink, flex-basis, flex-direction, flex-wrap,
// align-items, justify-content, align-self, display (none, flex, grid),
// overflow (hidden), opacity, font-family, font-size, font-weight,
// white-space (nowrap), text-overflow (ellipsis), line-clamp, transition
// (its duration), box-shadow, cursor, transform (scale, translate),
// backdrop-filter (blur).
//
// The cascade, lowest first: a widget's own style; resting-state rules,
// by specificity and then order; what the app set on the element after
// making it (like an inline style); then state styles, which win over
// resting ones as they always do in zeropoint: the widget's, the sheet's
// :hover/:active/:focus rules, the app's.
type StyleSheet struct {
	rules    []sheetRule
	vars     map[string]string
	problems []string
}

type sheetRule struct {
	sel   selector
	spec  int // ids×10000 + (classes and states)×100 + types
	order int
	decls []declaration
}

type declaration struct{ prop, value string }

// selector is compounds joined by combinators, left to right.
type selector struct {
	parts []compound
	child []bool // child[i]: parts[i] is parts[i+1]'s parent (>), else an ancestor
}

type compound struct {
	typ     string // "" or "*": any
	id      string
	classes []string
	state   elState
}

type elState uint8

const (
	stHover elState = 1 << iota
	stActive
	stFocus
)

// Check lists what the sheet ignores with theme t: unsupported
// selectors and at-rules, unknown properties, values it can't read,
// undefined variables.
func (ss *StyleSheet) Check(t *Theme) []string {
	_, problems := ss.compile(t)
	return append(slices.Clone(ss.problems), problems...)
}

// ParseStyleSheet reads a style sheet. Like a browser it skips what it
// doesn't understand (see Problems); the error is for text that isn't CSS
// at all.
func ParseStyleSheet(src string) (*StyleSheet, error) {
	ss := &StyleSheet{vars: map[string]string{}}
	s := css.StripComments(src)
	order := 0
	for {
		s = strings.TrimSpace(s)
		if s == "" {
			return ss, nil
		}
		if s[0] == '@' { // at-rules aren't supported: skip the statement or block
			i := css.ScanTo(s, ";{")
			if i < len(s) && s[i] == '{' {
				i += 1 + css.BlockEnd(s[i+1:])
			}
			ss.problems = append(ss.problems, "unsupported at-rule: "+firstLine(s[:min(i, len(s))]))
			s = s[min(i+1, len(s)):]
			continue
		}
		open := css.ScanTo(s, "{")
		if open >= len(s) {
			return ss, fmt.Errorf("zeropoint: style sheet: expected '{' after %q", firstLine(s))
		}
		prelude := strings.TrimSpace(s[:open])
		body := s[open+1:]
		end := css.BlockEnd(body)
		if end >= len(body) {
			return ss, fmt.Errorf("zeropoint: style sheet: unclosed block after %q", prelude)
		}
		decls := parseDeclarations(body[:end])
		s = body[end+1:]
		if prelude == ":root" {
			for _, d := range decls {
				if strings.HasPrefix(d.prop, "--") {
					ss.vars[d.prop] = d.value
				}
			}
			continue
		}
		for _, one := range css.SplitTop(prelude, ',') {
			sel, spec, err := parseSelector(strings.TrimSpace(one))
			if err != nil {
				ss.problems = append(ss.problems, err.Error())
				continue
			}
			ss.rules = append(ss.rules, sheetRule{sel: sel, spec: spec, order: order, decls: decls})
			order++
		}
	}
}

// MustStyleSheet is ParseStyleSheet for sheets that are constants: it
// panics on an error.
func MustStyleSheet(src string) *StyleSheet {
	ss, err := ParseStyleSheet(src)
	if err != nil {
		panic(err)
	}
	return ss
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 40 {
		s = s[:40] + "…"
	}
	return s
}

func parseDeclarations(s string) []declaration {
	var out []declaration
	for _, d := range css.SplitTop(s, ';') {
		prop, value, ok := strings.Cut(d, ":")
		if !ok {
			continue
		}
		prop = strings.ToLower(strings.TrimSpace(prop))
		value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "!important"))
		if prop != "" && value != "" {
			out = append(out, declaration{prop, strings.TrimSpace(value)})
		}
	}
	return out
}

func parseSelector(s string) (selector, int, error) {
	var sel selector
	spec := 0
	nextChild := false
	for s != "" {
		s = strings.TrimLeft(s, " \t\n")
		if s == "" {
			break
		}
		if s[0] == '>' {
			if len(sel.parts) == 0 || nextChild {
				return sel, 0, fmt.Errorf("bad selector %q", s)
			}
			nextChild = true
			s = s[1:]
			continue
		}
		i := strings.IndexAny(s, " \t\n>")
		if i < 0 {
			i = len(s)
		}
		c, sp, err := parseCompound(s[:i])
		if err != nil {
			return sel, 0, err
		}
		if len(sel.parts) > 0 {
			sel.child = append(sel.child, nextChild)
		}
		nextChild = false
		sel.parts = append(sel.parts, c)
		spec += sp
		s = s[i:]
	}
	if len(sel.parts) == 0 || nextChild {
		return sel, 0, fmt.Errorf("bad selector %q", s)
	}
	return sel, spec, nil
}

func parseCompound(s string) (compound, int, error) {
	var c compound
	spec := 0
	ident := func(s string) int {
		i := 0
		for i < len(s) && (s[i] == '-' || s[i] == '_' || s[i] >= '0' && s[i] <= '9' || s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z' || s[i] >= 0x80) {
			i++
		}
		return i
	}
	if s != "" && s[0] == '*' {
		s = s[1:]
	} else if n := ident(s); n > 0 {
		c.typ, s = s[:n], s[n:]
		switch c.typ {
		case "box", "text", "icon":
		default:
			return c, 0, fmt.Errorf("unknown element type %q (box, text or icon)", c.typ)
		}
		spec++
	}
	for s != "" {
		kind := s[0]
		n := ident(s[1:])
		if n == 0 {
			return c, 0, fmt.Errorf("bad selector at %q", s)
		}
		name := s[1 : 1+n]
		s = s[1+n:]
		switch kind {
		case '#':
			c.id = name
			spec += 10000
		case '.':
			c.classes = append(c.classes, name)
			spec += 100
		case ':':
			switch name {
			case "hover":
				c.state |= stHover
			case "active":
				c.state |= stActive
			case "focus":
				c.state |= stFocus
			default:
				return c, 0, fmt.Errorf("unsupported pseudo-class :%s", name)
			}
			spec += 100
		default:
			return c, 0, fmt.Errorf("bad selector at %q", string(kind)+name)
		}
	}
	return c, spec, nil
}

// ------------------------------------------------------------ matching --

func (c *compound) matches(n *node) bool {
	e := n.el
	if c.typ != "" && c.typ != e.typeName() {
		return false
	}
	if c.id != "" && c.id != e.id {
		return false
	}
	for _, cl := range c.classes {
		if !slices.Contains(e.classes, cl) {
			return false
		}
	}
	return c.state == 0 || c.state&n.state() == c.state
}

// state is the node's current interaction state.
func (n *node) state() elState {
	var s elState
	if n.hovered {
		s |= stHover
	}
	if n.active {
		s |= stActive
	}
	if n.focused {
		s |= stFocus
	}
	return s
}

func (e *El) typeName() string {
	switch {
	case e.kind == kindText:
		return "text"
	case e.icon != nil:
		return "icon"
	}
	return "box"
}

// matches reports whether the selector matches n, whose ancestors are
// anc (root first).
func (s *selector) matches(n *node, anc []*node) bool {
	last := len(s.parts) - 1
	if !s.parts[last].matches(n) {
		return false
	}
	return s.matchUp(last-1, anc)
}

// matchUp matches parts[..i] against the ancestors, backtracking over
// descendant combinators.
func (s *selector) matchUp(i int, anc []*node) bool {
	if i < 0 {
		return true
	}
	if s.child[i] { // parts[i] must be the immediate parent
		if len(anc) == 0 || !s.parts[i].matches(anc[len(anc)-1]) {
			return false
		}
		return s.matchUp(i-1, anc[:len(anc)-1])
	}
	for k := len(anc) - 1; k >= 0; k-- {
		if s.parts[i].matches(anc[k]) && s.matchUp(i-1, anc[:k]) {
			return true
		}
	}
	return false
}

// ----------------------------------------------------------- compiling --

// compiledSheet is a sheet with its values read against a theme.
type compiledSheet struct {
	rules []compiledRule
}

type compiledRule struct {
	sel   *selector
	state bool // the subject compound has a state (hover, ...)
	apply []func(*Style)
}

// compile reads every declaration's value, with var() resolved against
// the sheet's :root and the theme. Rules come out in cascade order.
func (ss *StyleSheet) compile(t *Theme) (*compiledSheet, []string) {
	vars := themeVars(t)
	for k, v := range ss.vars {
		vars[k] = v
	}
	var problems []string
	rules := slices.Clone(ss.rules)
	slices.SortStableFunc(rules, func(a, b sheetRule) int {
		if a.spec != b.spec {
			return a.spec - b.spec
		}
		return a.order - b.order
	})
	cs := &compiledSheet{}
	for i := range rules {
		r := &rules[i]
		cr := compiledRule{sel: &r.sel, state: r.sel.parts[len(r.sel.parts)-1].state != 0}
		for _, d := range r.decls {
			v, err := substitute(d.value, vars, 0)
			if err == nil {
				var f func(*Style)
				f, err = property(d.prop, v, t)
				if f != nil {
					cr.apply = append(cr.apply, f)
				}
			}
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", d.prop, err))
			}
		}
		if len(cr.apply) > 0 {
			cs.rules = append(cs.rules, cr)
		}
	}
	return cs, problems
}

func themeVars(t *Theme) map[string]string {
	col := func(c Color) string {
		return fmt.Sprintf("rgba(%g, %g, %g, %g)", c.R*255, c.G*255, c.B*255, c.A)
	}
	font := t.Font
	if font == "" {
		font = "sans-serif"
	}
	mono := t.Mono
	if mono == "" {
		mono = "monospace"
	}
	return map[string]string{
		"--window": col(t.Window), "--surface": col(t.Surface), "--titlebar": col(t.Titlebar),
		"--border": col(t.Border), "--text": col(t.Text), "--text-dim": col(t.TextDim),
		"--accent": col(t.Accent), "--hover": col(t.Hover), "--pressed": col(t.Pressed),
		"--danger": col(t.Danger), "--shadow": col(t.Shadow), "--font": font, "--mono": mono,
		"--font-size": fmt.Sprintf("%gpx", t.FontSize), "--radius": fmt.Sprintf("%gpx", t.Radius),
		"--control-radius": fmt.Sprintf("%gpx", t.ControlRadius),
	}
}

// substitute replaces var(--name[, fallback]) references.
func substitute(v string, vars map[string]string, depth int) (string, error) {
	if depth > 16 {
		return "", fmt.Errorf("var() loop")
	}
	for {
		i := strings.Index(v, "var(")
		if i < 0 {
			return v, nil
		}
		end := i + 4 + css.CloseParen(v[i+4:])
		if end >= len(v) {
			return "", fmt.Errorf("unclosed var()")
		}
		name, fallback, hasFallback := strings.Cut(v[i+4:end], ",")
		name = strings.TrimSpace(name)
		val, ok := vars[name]
		if !ok {
			if !hasFallback {
				return "", fmt.Errorf("undefined %s", name)
			}
			val = strings.TrimSpace(fallback)
		}
		val, err := substitute(val, vars, depth+1)
		if err != nil {
			return "", err
		}
		v = v[:i] + val + v[end+1:]
	}
}

// ------------------------------------------------------------- values --

func parseColorValue(s string) (Color, error) {
	c, ok := css.ParseColor(s)
	if !ok {
		return Color{}, fmt.Errorf("bad colour %q", s)
	}
	return Color(c), nil
}

// parseLen reads a length in logical pixels: px, em/rem (of the theme's
// font size), or a unitless number.
func parseLen(s string, t *Theme) (float32, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	k := float32(1)
	switch {
	case strings.HasSuffix(s, "px"):
		s = s[:len(s)-2]
	case strings.HasSuffix(s, "rem"):
		s, k = s[:len(s)-3], t.FontSize
	case strings.HasSuffix(s, "em"):
		s, k = s[:len(s)-2], t.FontSize
	}
	v, err := strconv.ParseFloat(s, 32)
	if err != nil {
		return 0, fmt.Errorf("bad length %q", s)
	}
	return float32(v) * k, nil
}

func parseDim(s string, t *Theme) (Dim, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "auto" {
		return Auto, nil
	}
	if p, ok := strings.CutSuffix(s, "%"); ok {
		v, err := strconv.ParseFloat(p, 32)
		if err != nil {
			return Dim{}, fmt.Errorf("bad percentage %q", s)
		}
		return Pct(float32(v)), nil
	}
	v, err := parseLen(s, t)
	return Px(v), err
}

func parseLens(s string, t *Theme) ([]float32, error) {
	var out []float32
	for _, f := range strings.Fields(s) {
		v, err := parseLen(f, t)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if n := len(out); n == 0 || n > 4 {
		return nil, fmt.Errorf("expected 1 to 4 lengths in %q", s)
	}
	return out, nil
}

// boxEdges expands 1-4 CSS values (top right bottom left).
func boxEdges(v []float32) Edges {
	switch len(v) {
	case 1:
		return Edges{v[0], v[0], v[0], v[0]}
	case 2:
		return Edges{v[0], v[1], v[0], v[1]}
	case 3:
		return Edges{v[0], v[1], v[2], v[1]}
	}
	return Edges{v[0], v[1], v[2], v[3]}
}

func parseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	var k float64
	switch {
	case strings.HasSuffix(s, "ms"):
		s, k = s[:len(s)-2], float64(time.Millisecond)
	case strings.HasSuffix(s, "s"):
		s, k = s[:len(s)-1], float64(time.Second)
	default:
		return 0, fmt.Errorf("bad duration %q", s)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("bad duration %q", s)
	}
	return time.Duration(v * k), nil
}

func parseAlign(s string) (Alignment, error) {
	switch strings.TrimSpace(strings.ToLower(s)) {
	case "start", "flex-start", "left", "top", "normal":
		return Start, nil
	case "center":
		return Center, nil
	case "end", "flex-end", "right", "bottom":
		return End, nil
	case "stretch":
		return Stretch, nil
	case "space-between":
		return SpaceBetween, nil
	case "space-around":
		return SpaceAround, nil
	case "space-evenly":
		return SpaceEvenly, nil
	}
	return 0, fmt.Errorf("unknown alignment %q", s)
}

// fn parses "name(args)".
func fn(s string) (name, args string, ok bool) {
	open := strings.IndexByte(s, '(')
	if open <= 0 || !strings.HasSuffix(s, ")") {
		return "", "", false
	}
	return strings.TrimSpace(s[:open]), s[open+1 : len(s)-1], true
}

func parseShadows(s string, t *Theme) ([]Shadow, error) {
	if strings.TrimSpace(s) == "none" {
		return []Shadow{}, nil
	}
	var out []Shadow
	for _, one := range css.SplitTop(s, ',') {
		var lens []float32
		var col *Color
		for _, tok := range splitValue(one) {
			if c, err := parseColorValue(tok); err == nil {
				col = &c
				continue
			}
			if tok == "inset" {
				return nil, fmt.Errorf("inset shadows aren't supported")
			}
			v, err := parseLen(tok, t)
			if err != nil {
				return nil, err
			}
			lens = append(lens, v)
		}
		if len(lens) < 2 || len(lens) > 4 {
			return nil, fmt.Errorf("bad shadow %q", one)
		}
		sh := Shadow{X: lens[0], Y: lens[1], Color: Hex("#000000").WithAlpha(0.5)}
		if len(lens) > 2 {
			sh.Blur = lens[2]
		}
		if len(lens) > 3 {
			sh.Spread = lens[3]
		}
		if col != nil {
			sh.Color = *col
		}
		out = append(out, sh)
	}
	return out, nil
}

// splitValue splits on spaces outside parentheses: "1px solid rgb(1, 2, 3)".
func splitValue(s string) []string {
	var out []string
	for _, f := range css.SplitTop(strings.TrimSpace(s), ' ') {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// property compiles one declaration into a function that sets it.
func property(prop, v string, t *Theme) (func(*Style), error) {
	lv := strings.ToLower(strings.TrimSpace(v))
	color := func(set func(*Style, Color)) (func(*Style), error) {
		c, err := parseColorValue(v)
		return func(s *Style) { set(s, c) }, err
	}
	dim := func(set func(*Style, Dim)) (func(*Style), error) {
		d, err := parseDim(v, t)
		return func(s *Style) { set(s, d) }, err
	}
	length := func(set func(*Style, float32)) (func(*Style), error) {
		l, err := parseLen(v, t)
		return func(s *Style) { set(s, l) }, err
	}
	number := func(set func(*Style, float32)) (func(*Style), error) {
		f, err := strconv.ParseFloat(lv, 32)
		if err != nil {
			return nil, fmt.Errorf("bad number %q", v)
		}
		return func(s *Style) { set(s, float32(f)) }, nil
	}
	edgesOf := func(set func(*Style, Edges)) (func(*Style), error) {
		l, err := parseLens(v, t)
		if err != nil {
			return nil, err
		}
		e := boxEdges(l)
		return func(s *Style) { set(s, e) }, nil
	}
	side := func(get func(*Style) *Edges, which int) (func(*Style), error) {
		l, err := parseLen(v, t)
		return func(s *Style) {
			e := get(s)
			*[4]*float32{&e.Top, &e.Right, &e.Bottom, &e.Left}[which] = l
		}, err
	}
	align := func(set func(*Style, Alignment)) (func(*Style), error) {
		a, err := parseAlign(v)
		return func(s *Style) { set(s, a) }, err
	}
	switch prop {
	case "background", "background-color":
		return color(func(s *Style, c Color) { s.Background = c })
	case "color":
		return color(func(s *Style, c Color) { s.Foreground = c })
	case "border-color":
		return color(func(s *Style, c Color) { s.BorderColor = c })
	case "border-width":
		return length(func(s *Style, l float32) { s.BorderWidth = l })
	case "border":
		if lv == "none" || lv == "0" {
			return func(s *Style) { s.BorderWidth = 0 }, nil
		}
		var w *float32
		var col *Color
		for _, tok := range splitValue(v) {
			if tok == "solid" {
				continue
			}
			if c, err := parseColorValue(tok); err == nil {
				col = &c
			} else if l, err := parseLen(tok, t); err == nil {
				w = &l
			} else {
				return nil, fmt.Errorf("bad border %q (only solid borders)", v)
			}
		}
		return func(s *Style) {
			if w != nil {
				s.BorderWidth = *w
			}
			if col != nil {
				s.BorderColor = *col
			}
		}, nil
	case "border-radius":
		l, err := parseLens(v, t)
		if err != nil {
			return nil, err
		}
		e := boxEdges(l) // top-left, top-right, bottom-right, bottom-left
		return func(s *Style) { s.Radius = [4]float32{e.Top, e.Right, e.Bottom, e.Left} }, nil
	case "padding":
		return edgesOf(func(s *Style, e Edges) { s.Padding = e })
	case "margin":
		return edgesOf(func(s *Style, e Edges) { s.Margin = e })
	case "padding-top", "padding-right", "padding-bottom", "padding-left":
		return side(func(s *Style) *Edges { return &s.Padding }, sideIndex(prop))
	case "margin-top", "margin-right", "margin-bottom", "margin-left":
		return side(func(s *Style) *Edges { return &s.Margin }, sideIndex(prop))
	case "gap":
		return length(func(s *Style, l float32) { s.Gap = l })
	case "width":
		return dim(func(s *Style, d Dim) { s.Width = d })
	case "height":
		return dim(func(s *Style, d Dim) { s.Height = d })
	case "min-width":
		return dim(func(s *Style, d Dim) { s.MinW = d })
	case "min-height":
		return dim(func(s *Style, d Dim) { s.MinH = d })
	case "max-width":
		return dim(func(s *Style, d Dim) { s.MaxW = d })
	case "max-height":
		return dim(func(s *Style, d Dim) { s.MaxH = d })
	case "flex-basis":
		return dim(func(s *Style, d Dim) { s.Basis = d })
	case "flex-grow":
		return number(func(s *Style, f float32) { s.Grow = f })
	case "flex-shrink":
		return number(func(s *Style, f float32) { s.Shrink = f })
	case "flex":
		f := splitValue(lv)
		grow, err := strconv.ParseFloat(f[0], 32)
		if err != nil {
			return nil, fmt.Errorf("bad flex %q", v)
		}
		shrink := float64(1)
		if len(f) > 1 {
			if shrink, err = strconv.ParseFloat(f[1], 32); err != nil {
				return nil, fmt.Errorf("bad flex %q", v)
			}
		}
		basis := Px(0)
		if len(f) > 2 {
			if basis, err = parseDim(f[2], t); err != nil {
				return nil, err
			}
		}
		return func(s *Style) { s.Grow, s.Shrink, s.Basis = float32(grow), float32(shrink), basis }, nil
	case "flex-direction":
		switch lv {
		case "row":
			return func(s *Style) { s.Column = false }, nil
		case "column":
			return func(s *Style) { s.Column = true }, nil
		}
	case "flex-wrap":
		return func(s *Style) { s.Wrap = lv == "wrap" }, nil
	case "align-items":
		return align(func(s *Style, a Alignment) { s.Align = a })
	case "justify-content":
		return align(func(s *Style, a Alignment) { s.Justify = a })
	case "align-self":
		if lv == "auto" {
			return func(s *Style) { s.SelfSet = false }, nil
		}
		return align(func(s *Style, a Alignment) { s.Self, s.SelfSet = a, true })
	case "display":
		switch lv {
		case "none":
			return func(s *Style) { s.Hidden = true }, nil
		case "flex":
			return func(s *Style) { s.Hidden, s.Grid = false, false }, nil
		case "grid":
			return func(s *Style) { s.Hidden, s.Grid = false, true }, nil
		}
	case "overflow":
		switch lv {
		case "hidden", "clip":
			return func(s *Style) { s.Clip = true }, nil
		case "visible":
			return func(s *Style) { s.Clip = false }, nil
		}
	case "opacity":
		return number(func(s *Style, f float32) { s.Opacity = f })
	case "font-family":
		fam := strings.Trim(strings.TrimSpace(css.SplitTop(v, ',')[0]), `"'`)
		return func(s *Style) { s.Font = fam }, nil
	case "font-size":
		return length(func(s *Style, l float32) { s.FontSize = l })
	case "font-weight":
		bold := lv == "bold" || lv == "bolder"
		if n, err := strconv.Atoi(lv); err == nil {
			bold = n >= 600
		} else if !bold && lv != "normal" {
			break
		}
		return func(s *Style) { s.Bold = bold }, nil
	case "white-space":
		return func(s *Style) { s.NoWrap = lv == "nowrap" || lv == "pre" }, nil
	case "text-overflow":
		return func(s *Style) { s.Ellipsis = lv == "ellipsis" }, nil
	case "line-clamp", "-webkit-line-clamp":
		n, err := strconv.Atoi(lv)
		if err != nil {
			break
		}
		return func(s *Style) { s.MaxLines, s.Ellipsis = n, n > 0 }, nil
	case "transition", "transition-duration":
		for _, tok := range splitValue(css.SplitTop(v, ',')[0]) {
			if d, err := parseDuration(tok); err == nil {
				return func(s *Style) { s.Transition = d }, nil
			}
		}
		if lv == "none" {
			return func(s *Style) { s.Transition = 0 }, nil
		}
	case "box-shadow":
		sh, err := parseShadows(v, t)
		if err != nil {
			return nil, err
		}
		return func(s *Style) { s.Shadows = sh }, nil
	case "cursor":
		c, ok := map[string]Cursor{
			"default": CursorDefault, "auto": CursorDefault, "pointer": CursorPointer, "text": CursorText,
			"move": CursorMove, "col-resize": CursorResizeCol, "ew-resize": CursorResizeCol,
			"row-resize": CursorResizeRow, "ns-resize": CursorResizeRow,
			"nwse-resize": CursorResizeNWSE, "se-resize": CursorResizeNWSE, "nw-resize": CursorResizeNWSE,
			"nesw-resize": CursorResizeNESW, "sw-resize": CursorResizeNESW, "ne-resize": CursorResizeNESW,
		}[lv]
		if ok {
			return func(s *Style) { s.Cursor, s.CursorOn = c, true }, nil
		}
	case "transform":
		var sets []func(*Style)
		for _, tok := range splitValue(lv) {
			name, args, ok := fn(tok)
			if !ok {
				if tok == "none" {
					sets = append(sets, func(s *Style) { s.Scale, s.TranslateX, s.TranslateY = 1, 0, 0 })
					continue
				}
				return nil, fmt.Errorf("bad transform %q", tok)
			}
			a := strings.FieldsFunc(args, func(r rune) bool { return r == ',' || r == ' ' })
			switch name {
			case "scale":
				k, err := strconv.ParseFloat(a[0], 32)
				if err != nil {
					return nil, fmt.Errorf("bad scale %q", tok)
				}
				sets = append(sets, func(s *Style) { s.Scale = float32(k) })
			case "translate", "translatex", "translatey":
				var xy [2]float32
				for i, arg := range a[:min(len(a), 2)] {
					l, err := parseLen(arg, t)
					if err != nil {
						return nil, err
					}
					xy[i] = l
				}
				if name == "translatey" {
					xy = [2]float32{0, xy[0]}
				}
				sets = append(sets, func(s *Style) { s.TranslateX, s.TranslateY = xy[0], xy[1] })
			default:
				return nil, fmt.Errorf("unsupported transform %s()", name)
			}
		}
		return func(s *Style) {
			for _, f := range sets {
				f(s)
			}
		}, nil
	case "-zp-glass":
		if m, ok := materialNames[lv]; ok {
			return func(s *Style) { s.Glass = m }, nil
		}
		return nil, fmt.Errorf("unknown material %q", lv)
	case "backdrop-filter":
		if lv == "none" {
			return func(s *Style) { s.BackdropBlur = 0 }, nil
		}
		if name, args, ok := fn(lv); ok && name == "blur" {
			l, err := parseLen(args, t)
			return func(s *Style) { s.BackdropBlur = l }, err
		}
	default:
		return nil, fmt.Errorf("unknown property")
	}
	return nil, fmt.Errorf("unsupported value %q", v)
}

func sideIndex(prop string) int {
	switch {
	case strings.HasSuffix(prop, "-top"):
		return 0
	case strings.HasSuffix(prop, "-right"):
		return 1
	case strings.HasSuffix(prop, "-bottom"):
		return 2
	}
	return 3
}

// ------------------------------------------------------------- cascade --

// styleFields are Style's fields, for finding what the app changed after
// a widget made an element.
var styleFields = reflect.TypeFor[Style]().NumField()

// cascade computes n's style with the sheet: see StyleSheet for the order.
// matched are the sheet's rules that match n (in cascade order).
func (n *node) cascade(matched []*compiledRule) Style {
	e := n.el
	s := e.base
	for _, r := range matched {
		if !r.state {
			for _, f := range r.apply {
				f(&s)
			}
		}
	}
	// What the app set after the widget: fields that differ from the
	// widget's own style.
	cur, base, out := reflect.ValueOf(&e.style).Elem(), reflect.ValueOf(&e.base).Elem(), reflect.ValueOf(&s).Elem()
	for i := range styleFields {
		if f := cur.Field(i); !reflect.DeepEqual(f.Interface(), base.Field(i).Interface()) {
			out.Field(i).Set(f)
		}
	}
	states := n.state()
	apply := func(fs []func(*Style), from, to int, on bool) {
		if on {
			for _, f := range fs[from:to] {
				f(&s)
			}
		}
	}
	// Widget state styles, then the sheet's, then the app's.
	apply(e.hover, 0, e.baseHover, n.hovered)
	apply(e.active, 0, e.baseActive, n.active)
	apply(e.focus, 0, e.baseFocus, n.focused)
	for _, r := range matched {
		if r.state && r.sel.parts[len(r.sel.parts)-1].state&states != 0 {
			for _, f := range r.apply {
				f(&s)
			}
		}
	}
	apply(e.hover, e.baseHover, len(e.hover), n.hovered)
	apply(e.active, e.baseActive, len(e.active), n.active)
	apply(e.focus, e.baseFocus, len(e.focus), n.focused)
	apply(e.focusIn, 0, len(e.focusIn), n.focusIn)
	return s
}

// match lists the compiled rules matching n.
func (cs *compiledSheet) match(n *node, anc []*node, buf []*compiledRule) []*compiledRule {
	buf = buf[:0]
	for i := range cs.rules {
		if r := &cs.rules[i]; r.sel.matches(n, anc) {
			buf = append(buf, r)
		}
	}
	return buf
}
