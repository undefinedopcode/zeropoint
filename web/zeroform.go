package web

import (
	"fmt"
	"maps"
	"math"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/casing"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// Forms. A page's form controls are zeropoint's own controls (a
// TextInput, Checkbox, Select…) placed where the page lays them out, so
// they look and work as the app's do; one the page styled itself (its
// own background or border) keeps the page's box, with a bare field in
// it. What the user types and ticks is kept here, by field, and a form is
// submitted as a browser does: GET with the fields in the query, or POST
// as urlencoded, multipart or plain text.

type fieldKind uint8

const (
	fieldText fieldKind = iota
	fieldPassword
	fieldTextArea
	fieldCheck
	fieldRadio
	fieldSelect
	fieldSubmit
	fieldReset
	fieldButton
	fieldHidden
	fieldRange
	fieldColor
	fieldFile
)

// zfield is a form control as the page has it.
type zfield struct {
	n    *dom.Node
	form *dom.Node // the form it belongs to, or nil
	kind fieldKind
	id   string // its control's
	name string
	// value is the page's value (a text field's initial text, a check
	// box's value when ticked); label a button's text.
	value, label, placeholder string
	options                   []zp.Option // a <select>'s, by index
	optionsAt                 uint64      // the document's Shape when they were
	disabled, readOnly        bool
	multiple                  bool // a <select> choosing any number
	rows                      int  // a <select>'s: more than 1 for a list box
	lo, hi, step              float64
	image                     bool // an <input type=image>
	// date is a date or time field's type ("date", "time"…; its kind is
	// fieldText), and secs how fine a time it was laid out for.
	date string
	secs int
}

// zvalue is a field's value as the user has left it.
type zvalue struct {
	text    string
	given   bool       // a script gave a text area its text: its default no longer counts
	comp    *fieldComp // what an input method's composing in it
	edition uint64     // counts the texts it was given but by typing (setText)
	scrolls uint64     // counts where scripts scrolled its text to (fieldscroll.go)
	// sel is its control's selection (anchor and caret, in runes), and sels
	// counts where the page put it: what the control says of it from before
	// that no longer goes. selShow: the caret's scrolled to.
	sel     [2]int
	sels    uint64
	selShow bool
	num     float64
	color   zp.Color
	date    *dateState // a date or time field's (dateOf)
}

// zform is a document's fields and their values.
type zform struct {
	logins *loginState  // its page's (loginMenu)
	dates  *dateLocale  // how its date fields write dates
	zoom   float32      // the page's zoom, for its controls' fonts (0: none)
	ts     *text.System // what its fields' text is laid out with
	doc    *zeroDoc
	fields []*zfield
	byNode map[*dom.Node]*zfield
	byID   map[string]*zfield
	vals   map[*zfield]*zvalue
	// scrolled is where its text fields' text is scrolled to (the page's
	// Zero.scrolls).
	scrolled map[*dom.Node][2]float32
	// gen counts changes to the controls (values, places); built is the
	// places they were last built at.
	gen       uint64
	built     map[*dom.Node]layout.Placed
	colorOpen *zfield
	focused   *zfield   // whose control has the focus
	focusReq  string    // a control to give the focus to (WebState.FocusControl)
	focusBack bool      // focusReq is for the page being active again
	typed     zp.WebKey // the key down in a text field
	refused   *zfield   // the page refused that key, and what the field's control did by it is to be undone
	spin      spinning  // the pointer on a number field's buttons (numberfield.go)
	shape     uint64    // the document's Shape when its fields were found
	parsed    [2]uint64 // formShape then
}

var formInstances atomic.Uint64

// formShape counts the changes to d that may change its fields.
func formShape(d *zeroDoc) [2]uint64 { return [2]uint64{d.dom.Elements(), d.dom.Names} }

// parseForm finds the document's form controls, in document order.
func parseForm(d *zeroDoc) *zform {
	inst := formInstances.Add(1)
	f := &zform{doc: d, byNode: map[*dom.Node]*zfield{}, byID: map[string]*zfield{}, vals: map[*zfield]*zvalue{}, shape: d.dom.Shape, parsed: formShape(d)}
	d.dom.Root.WalkShadow(func(n *dom.Node) bool {
		if n.Type != dom.ElementNode {
			return true
		}
		var fl *zfield
		switch n.Atom {
		case atom.Input:
			fl = inputField(n)
		case atom.Button:
			fl = &zfield{kind: buttonKind(n), value: n.Attr("value")}
		case atom.Textarea:
			fl = &zfield{kind: fieldTextArea, value: n.ChildText(), placeholder: n.Attr("placeholder")}
		case atom.Select:
			fl = &zfield{kind: fieldSelect, multiple: n.HasAttr("multiple"), rows: layout.ListRows(n)}
			fl.options = optionList(n)
		default:
			return true
		}
		fl.n, fl.name = n, n.Attr("name")
		fl.disabled, fl.readOnly = dom.Disabled(n), n.HasAttr("readonly")
		fl.form = n.FormOwner()
		fl.id = fmt.Sprintf("\x00zero-field\x00%d\x00%d", inst, len(f.fields))
		f.byNode[n], f.byID[fl.id] = fl, fl
		f.fields = append(f.fields, fl)
		return n.Atom != atom.Select
	})
	return f
}

// buttonType is what button n does: one that doesn't say, and commands
// something, only that.
func buttonType(n *dom.Node) string {
	switch t := strings.ToLower(n.Attr("type")); t {
	case "submit", "reset", "button":
		return t
	}
	if n.HasAttr("command") || n.HasAttr("commandfor") {
		return "button"
	}
	return "submit"
}

func buttonKind(n *dom.Node) fieldKind {
	switch buttonType(n) {
	case "reset":
		return fieldReset
	case "button":
		return fieldButton
	}
	return fieldSubmit
}

func inputField(n *dom.Node) *zfield {
	f := &zfield{kind: fieldText, value: n.Attr("value"), placeholder: n.Attr("placeholder")}
	switch t := strings.ToLower(strings.TrimSpace(n.Attr("type"))); t {
	case "password":
		f.kind = fieldPassword
	case "checkbox":
		f.kind = fieldCheck
	case "radio":
		f.kind = fieldRadio
	case "submit", "image":
		f.kind, f.label, f.image = fieldSubmit, f.value, t == "image"
		if f.label == "" && !n.HasAttr("value") {
			f.label = "Submit"
		}
	case "reset":
		f.kind, f.label = fieldReset, f.value
		if !n.HasAttr("value") {
			f.label = "Reset"
		}
	case "button":
		f.kind, f.label = fieldButton, f.value
	case "file":
		f.kind, f.label = fieldFile, "Choose file"
		if n.HasAttr("multiple") || n.HasAttr("webkitdirectory") {
			f.label = "Choose files"
		}
	case "hidden":
		f.kind = fieldHidden
	case "range":
		f.kind = fieldRange
		f.lo, f.hi, f.step = num(n.Attr("min"), 0), num(n.Attr("max"), 100), num(n.Attr("step"), 1)
		if f.hi < f.lo {
			f.hi = f.lo
		}
	case "date", "month", "week", "time", "datetime-local":
		f.date = t
	case "color":
		f.kind = fieldColor
		if f.value == "" {
			f.value = "#000000"
		}
	}
	if f.kind == fieldCheck || f.kind == fieldRadio {
		if !n.HasAttr("value") {
			f.value = "on"
		}
	}
	return f
}

func num(s string, def float64) float64 {
	if v, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return v
	}
	return def
}

// fresh is a field's value as the page sets it.
func (f *zfield) fresh() *zvalue {
	v := &zvalue{text: f.value}
	switch f.kind {
	case fieldRange:
		v.num, _ = strconv.ParseFloat(rangeValue(f.n, f.value), 64)
	case fieldColor:
		if c, ok := zp.ParseHex(f.value); ok {
			v.color = c
		}
	}
	return v
}

// value is field f's value.
func (fm *zform) value(f *zfield) *zvalue {
	v, ok := fm.vals[f]
	if f.kind == fieldTextArea {
		// Its text in the document may have been changed: that's its
		// default, which it goes by till it's typed in or given a value.
		if now := f.n.ChildText(); now != f.value {
			if ok && !v.given && v.text == f.value && v.comp == nil {
				v.setText(now)
			}
			f.value = now
		}
	}
	if !ok {
		v = f.fresh()
		fm.vals[f] = v
	}
	return v
}

// shownValue is what the field n shows now (layout.BuildWith).
func (z *Zero) shownValue(n *dom.Node) (string, bool) {
	if f := z.fieldAt(n); f != nil {
		switch v := z.form.value(f); f.kind {
		case fieldText, fieldTextArea, fieldPassword:
			return v.text, true
		}
		return "", false
	}
	if e := z.scriptsOn(); e != nil {
		v, ok := e.dirtyVals[n]
		return v, ok
	}
	return "", false
}

// valueMoved has the page laid out again if n's sized by its value,
// which changed.
func (z *Zero) valueMoved(n *dom.Node) {
	if n.State&dom.BaseSelect != 0 {
		n.MarkBox() // (its option's text is its content)
		z.need(dueLayout)
	}
	if c := style.Of(n); c != nil && c.SaidValue("field-sizing") == "content" || z.dateSecsMoved(n) {
		z.need(dueLayout)
	}
}

// reset puts form's fields back as the page has them.
func (fm *zform) reset(form *dom.Node) {
	fm.owned()
	for _, f := range fm.fields {
		if f.form == form {
			delete(fm.vals, f)
		}
	}
}

// owned looks again at which form each field is of: attributes say so, and
// scripts may have set them since.
func (fm *zform) owned() {
	for _, f := range fm.fields {
		f.form = f.n.FormOwner()
	}
}

// formReset is a reset button's click: the form's reset event, and, if
// that's not cancelled, its fields as the page has them.
func (z *Zero) formReset(form *dom.Node) {
	if e := z.scriptsOn(); e != nil { // (its own operation's not click()'s)
		was := e.agent.reacting
		e.agent.reacting = nil
		defer func() { e.agent.reacting = was }()
	}
	if e := z.scriptsOn(); e != nil && form != nil {
		if !e.uiEvent(form, "Event", "reset", true, true, nil) {
			return
		}
	}
	if z.form != nil {
		z.resetFields(form)
	}
}

// resetCustom tells the custom elements in ns that their form was reset:
// when the DOM operation running ends, or in a microtask if none is.
func (e *scriptEnv) resetCustom(ns []*dom.Node) {
	for _, n := range ns {
		def := ceOf(n)
		if def == nil || def.form == nil {
			continue
		}
		if f := def.form["formResetCallback"]; e.agent.reacting != nil {
			def.call(f, n)
		} else {
			e.inMicrotask(func() { def.call(f, n) })
		}
	}
}

// resetFields puts form's fields back as the page has them, and takes its
// files.
func (z *Zero) resetFields(form *dom.Node) {
	if e := z.scriptsOn(); e != nil && form != nil {
		if z.form.doc == e.d && z.form.shape != e.d.dom.Shape {
			z.reform(e.d) // (some may have been moved since)
		}
		// (those out of the document)
		maps.DeleteFunc(e.dirtyVals, func(n *dom.Node, _ string) bool { return n.FormOwner() == form })
	}
	z.form.reset(form)
	if form != nil {
		for _, n := range formListed(form) {
			switch {
			case n.Is(atom.Input):
				n.ResetChecked()
			case n.Is(atom.Select):
				dom.ResetSelect(n)
			case n.Is(atom.Output):
				if s, ok := n.Doc().Outputs[n]; ok {
					setText(n, s)
					delete(n.Doc().Outputs, n)
				}
			}
		}
		if e := z.scriptsOn(); e != nil {
			e.resetCustom(formListed(form))
		}
	}
	for _, f := range z.form.fields {
		if f.form == form && f.kind == fieldFile {
			z.clearFiles(z.form.doc, f.n)
		}
	}
}

// formPost is a form's POST: its body and content type, and the page it
// came from.
type formPost struct {
	body  []byte
	ctype string
	from  *url.URL
}

// formSelf is the submitter of a form submitted by a script: the form
// itself, with no button's name and value.
var formSelf = &zfield{kind: fieldHidden}

// submission is where submitting f's form goes, with submitter (nil:
// none, Enter in a field) the button that did it; post is nil for a GET.
func (fm *zform) submission(f, submitter *zfield) (*url.URL, *formPost, bool) {
	return fm.submissionBy(f, submitter, nil)
}

// submissionBy is submission with the form's data as the page's scripts
// have it (nil: there are none, or they don't say).
func (fm *zform) submissionBy(f, submitter *zfield, e *scriptEnv) (*url.URL, *formPost, bool) {
	form := f.form
	if form == nil {
		return nil, nil, false
	}
	if submitter == nil {
		// Enter in a field submits as if by the form's first button.
		for _, o := range fm.fields {
			if o.form == form && o.kind == fieldSubmit && !o.disabled {
				submitter = o
				break
			}
		}
	}
	formAttr := func(name string) string {
		if submitter != nil && submitter.n != nil && submitter.n.HasAttr("form"+name) {
			return submitter.n.Attr("form" + name)
		}
		return form.Attr(name)
	}
	multi := strings.EqualFold(strings.TrimSpace(formAttr("method")), "post") && strings.EqualFold(strings.TrimSpace(formAttr("enctype")), "multipart/form-data")
	var by *dom.Node
	if submitter != nil {
		by = submitter.n
	}
	entries, said := e.formEntries(form, by, multi)
	if said && entries == nil {
		return nil, nil, false // (submitted as its data's being gathered)
	}
	if !said {
		entries = fm.entries(form, submitter, multi)
	}
	base := fm.doc.base
	if base == nil {
		base = fm.doc.url
	}
	target := base
	if here := fm.doc.url; here != nil && here.Scheme != "about" {
		target = here // (with no action, where the page is, whatever its base)
	}
	enc := formEncoding(form, fm.doc.dom)
	if action := strings.TrimSpace(formAttr("action")); isJSURL(action) {
		return &url.URL{Scheme: "javascript"}, nil, true // (a script to run: the caller has it)
	} else if action != "" {
		u, err := wurl.RefIn(base, action, docEncoding(fm.doc.dom))
		if err != nil {
			return nil, nil, false
		}
		target = u
	}
	if target == nil || strings.EqualFold(target.Scheme, "javascript") {
		return nil, nil, false
	}
	u := *target
	if strings.TrimSpace(formAttr("action")) == "" {
		u.Fragment, u.RawFragment = "", ""
	}
	for k, x := range entries {
		if x.name == "_charset_" && (x.value == "" || x.value == "UTF-8" && said) && !x.file {
			entries[k].value = "UTF-8"
			if enc != nil {
				entries[k].value = encodingTitle(enc.Name)
			}
		}
	}
	if !strings.EqualFold(strings.TrimSpace(formAttr("method")), "post") {
		u.RawQuery, u.ForceQuery = urlEncode(entries, enc), true // ("?" though there's nothing to send)
		return &u, nil, true
	}
	p := &formPost{ctype: "application/x-www-form-urlencoded", from: fm.doc.hereURL()}
	switch strings.ToLower(strings.TrimSpace(formAttr("enctype"))) {
	case "multipart/form-data":
		p.body, p.ctype = multipartBody(entries, func(s string) string { return encodeIn(enc, s) })
	case "text/plain":
		var sb strings.Builder
		for _, x := range entries {
			sb.WriteString(x.name + "=" + x.said() + "\r\n")
		}
		p.body, p.ctype = []byte(encodeIn(enc, sb.String())), "text/plain"
	default:
		p.body = []byte(urlEncode(entries, enc))
	}
	return &u, p, true
}

// entries is form's data, submitted by submitter (nil: none), with
// files' contents if bodies.
func (fm *zform) entries(form *dom.Node, submitter *zfield, bodies bool) []formEntry {
	var out []formEntry
	add := func(n, v string) { out = append(out, formEntry{name: n, value: v}) }
	for _, o := range fm.fields {
		if o.form != form || o.disabled || o.name == "" && !(o == submitter && o.image) {
			continue
		}
		v := fm.value(o)
		switch o.kind {
		case fieldText, fieldPassword:
			add(o.name, v.text)
		case fieldTextArea:
			add(o.name, strings.ReplaceAll(strings.ReplaceAll(v.text, "\r\n", "\n"), "\n", "\r\n"))
		case fieldHidden:
			add(o.name, o.value)
		case fieldCheck, fieldRadio:
			if o.n.IsChecked() {
				add(o.name, o.value)
			}
		case fieldSelect:
			for _, x := range options(o.n) {
				if dom.Selected(x) && !dom.OptionDisabled(x) {
					add(o.name, optionValue(x))
				}
			}
		case fieldRange:
			add(o.name, strconv.FormatFloat(v.num, 'f', -1, 64))
		case fieldColor:
			add(o.name, strings.ToLower(v.color.Hex()))
		case fieldFile:
			files := fm.doc.chosen[o.n]
			if len(files) == 0 {
				out = append(out, formEntry{name: o.name, file: true})
			}
			for _, c := range files {
				x := formEntry{name: o.name, value: c.name, file: true, ctype: c.ctype}
				if bodies && c.localFile != nil {
					x.data, _ = c.read(0, c.info.Size())
				}
				out = append(out, x)
			}
		case fieldSubmit:
			if o != submitter {
				continue
			}
			if o.image {
				prefix := ""
				if o.name != "" {
					prefix = o.name + "."
				}
				add(prefix+"x", "0")
				add(prefix+"y", "0")
			} else {
				add(o.name, o.value)
			}
		}
	}
	return out
}

// said is x's value where only text can be sent: a file's name, its line
// breaks as a text's.
func (x formEntry) said() string {
	if !x.file {
		return x.value
	}
	return strings.ReplaceAll(crlf(x.value), "\n", "\r\n")
}

// urlEncode encodes fields in order (url.Values would sort them), as
// application/x-www-form-urlencoded in enc (nil: UTF-8).
func urlEncode(entries []formEntry, enc *wurl.Encoding) string {
	esc := wurl.FormEncode
	if enc != nil {
		esc = enc.FormEncode
	}
	var sb strings.Builder
	for k, x := range entries {
		if k > 0 {
			sb.WriteByte('&')
		}
		sb.WriteString(esc(x.name) + "=" + esc(x.said()))
	}
	return sb.String()
}

// encodeIn is s in enc (nil: UTF-8), what it can't encode as &#N;.
func encodeIn(enc *wurl.Encoding, s string) string {
	if enc == nil {
		return s
	}
	return string(enc.Encode(s))
}

// formEncoding is the encoding form submits in (nil: UTF-8): the first
// of its accept-charset's that's known, else its document's.
func formEncoding(form *dom.Node, d *dom.Document) *wurl.Encoding {
	if form.HasAttr("accept-charset") {
		for _, l := range strings.Fields(form.Attr("accept-charset")) {
			if wurl.KnownEncoding(l) {
				return wurl.LookupEncoding(l)
			}
		}
		return nil
	}
	return docEncoding(d)
}

// ---------------------------------------------------------- controls --

// controlModes says which elements the page leaves to the controls, and
// how much of each.
func (fm *zform) controlModes(pg *layout.Page) {
	pg.Controls = map[*dom.Node]layout.ControlMode{}
	pg.ControlKey = func(n *dom.Node) string {
		if f := fm.byNode[n]; f != nil {
			return f.id
		}
		return ""
	}
	for _, f := range fm.fields {
		c := style.Of(f.n)
		if c == nil {
			continue
		}
		if f.n.State&dom.BaseSelect != 0 {
			continue // (the page draws it)
		}
		styled := c.AuthorBox || c.Appearance == "none" || c.Appearance == "menulist-button" && f.dropDown()
		switch f.kind {
		case fieldHidden:
		case fieldSubmit, fieldReset, fieldButton:
			// (the page draws them)
		case fieldText, fieldPassword, fieldTextArea:
			if styled {
				pg.Controls[f.n] = layout.ControlContent
			} else {
				pg.Controls[f.n] = layout.ControlBox
			}
		case fieldCheck, fieldRadio:
			// With appearance: none the page draws it (a CSS toggle
			// switch: its box, ::before and :checked); hidden (opacity 0,
			// clipped away) under a switch the page draws beside or over
			// it, nothing shows. Clicks and keys reach it as the page's
			// (pageClick).
			if c.Appearance != "none" && !pg.Unseen(f.n) {
				pg.Controls[f.n] = layout.ControlBox
			}
		case fieldFile:
			// (unseen, over something the page draws, the page has its
			// clicks: pageClick)
			if !pg.Unseen(f.n) {
				pg.Controls[f.n] = layout.ControlContent
			}
		case fieldSelect:
			pg.Controls[f.n] = layout.ControlBox
			if styled {
				pg.Controls[f.n] = layout.ControlContent
			}
		default:
			pg.Controls[f.n] = layout.ControlBox
		}
	}
}

// outOfSight says whether a control placed at p is wholly clipped away.
func outOfSight(p layout.Placed) bool {
	return p.X >= p.Clip[0]+p.Clip[2] || p.X+p.W <= p.Clip[0] || p.Y >= p.Clip[1]+p.Clip[3] || p.Y+p.H <= p.Clip[1]
}

// moved reports whether painting placed the controls so that they need
// building again: others are in sight, or their sizes changed. (Only
// being somewhere else, controlPlaces says.)
func (fm *zform) moved(placed map[*dom.Node]layout.Placed) bool {
	if len(placed) != len(fm.built) {
		return true
	}
	for n, p := range placed {
		b, ok := fm.built[n]
		if !ok || math.Abs(float64(b.W-p.W)) > 0.25 || math.Abs(float64(b.H-p.H)) > 0.25 || outOfSight(b) != outOfSight(p) {
			return true
		}
	}
	return false
}

// controls are the fields' controls, where painting last placed them.
func (fm *zform) controls(t *zp.Theme, pg *layout.Page) []zp.WebControl {
	last := fm.built
	fm.built = map[*dom.Node]layout.Placed{}
	themes := [2]*zp.Theme{} // light, dark
	var out []zp.WebControl
	for _, f := range fm.fields {
		p, ok := pg.Placed[f.n]
		if !ok && pg.Placed == nil {
			// A page laid out but not painted yet (a layout a script
			// asked for, between frames) hasn't placed its controls:
			// they stay where they were painted last. (Left out, the
			// toolkit would drop them, and the focus of the one typed
			// into: the key after went nowhere.)
			p, ok = last[f.n]
		}
		if !ok {
			continue
		}
		fm.built[f.n] = p
		// Wholly clipped away: nothing to show.
		if outOfSight(p) && fm.focused != f {
			continue
		}
		mode := pg.Controls[f.n]
		x, y, w, h := p.X, p.Y, p.W, p.H
		if mode == layout.ControlContent && !f.dropDown() {
			x, y, w, h = p.CX, p.CY, p.CW, p.CH
		}
		if (w <= 0 || h <= 0) && (f.kind == fieldCheck || f.kind == fieldRadio) {
			continue // (nothing of it shows)
		}
		ft, i := t, 0
		if c := style.Of(f.n); c != nil && t != nil {
			if darkAt(t, pg, c) {
				i = 1
			}
			if themes[i] == nil {
				themes[i] = inScheme(t, i == 1)
			}
			ft = themes[i]
		}
		if el := fm.control(ft, pg, f, mode); el != nil {
			zp.OnPaper(ft, el)
			if k := min(w, h) / 18; k > 1 && (f.kind == fieldCheck || f.kind == fieldRadio) {
				el.Scale(k) // (one made bigger's drawn bigger; as it comes it's the theme's size)
			}
			out = append(out, zp.WebControl{Key: f.id, El: el, X: x, Y: y, W: w, H: h})
		}
	}
	return out
}

// darkAt says whether a control with style c is dark: as its color-scheme
// says, or if it says nothing, as the app is (t) where the app's own colour
// is what's behind the page, and light elsewhere.
func darkAt(t *zp.Theme, pg *layout.Page, c *style.Computed) bool {
	if c.ColorScheme == "" || c.ColorScheme == "normal" {
		return pg.Theme != nil && pg.Canvas() == pg.Theme.Canvas && !t.IsLight()
	}
	return c.UsedDark()
}

// inScheme is t for controls in the dark colour scheme, or the light one:
// t, if it's that, or its look's own dark or light with t's fonts, sizes
// and accent. What a control's in says, not the app: a page that says
// nothing is light in a dark app too.
func inScheme(t *zp.Theme, dark bool) *zp.Theme {
	if t.IsLight() != dark {
		return t
	}
	s := t.Look.Theme(dark)
	s.Look, s.Accent, s.Transition = t.Look, t.Accent, t.Transition
	s.Radius, s.ControlRadius = t.Radius, t.ControlRadius
	s.Font, s.FontSize = t.Font, t.FontSize
	s.Mono, s.MonoSize, s.Tabs = t.Mono, t.MonoSize, t.Tabs
	return &s
}

// places are where painting last put the controls.
func (fm *zform) places(pg *layout.Page) []zp.WebControlPlace {
	var out []zp.WebControlPlace
	for _, f := range fm.fields {
		p, ok := pg.Placed[f.n]
		if !ok {
			continue
		}
		at := zp.WebControlPlace{Key: f.id, X: p.X, Y: p.Y}
		if pg.Controls[f.n] == layout.ControlContent && !f.dropDown() {
			at.X, at.Y = p.CX, p.CY
		}
		out = append(out, at)
	}
	return out
}

func (fm *zform) zoomed() float32 {
	if fm.zoom <= 0 {
		return 1
	}
	return fm.zoom
}

// slider is a range's slider: upright in vertical text (its least at the
// top, or the bottom if it runs right to left) or if it's asked to be
// (appearance: slider-vertical, its least at the bottom), and otherwise
// the way text runs.
func (fm *zform) slider(t *zp.Theme, pg *layout.Page, f *zfield, v float64) *zp.El {
	var s *style.Style
	if b := pg.BoxOf(f.n); b != nil {
		s = b.Style // (as laid out: in a turned block, it's turned with it)
	}
	switch {
	case s == nil:
	case s.Appearance == "slider-vertical":
		return zp.VSlider(t, f.id, v, f.lo, f.hi, f.step)
	case strings.HasPrefix(s.WritingMode, "vertical"), strings.HasPrefix(s.WritingMode, "sideways"):
		e := zp.VSlider(t, f.id, v, f.lo, f.hi, f.step)
		if s.Direction != "rtl" {
			e.Reversed()
		}
		return e
	case s.Direction == "rtl":
		return zp.Slider(t, f.id, v, f.lo, f.hi, f.step).Reversed()
	}
	return zp.Slider(t, f.id, v, f.lo, f.hi, f.step)
}

// control is a field's control.
func (fm *zform) control(t *zp.Theme, pg *layout.Page, f *zfield, mode layout.ControlMode) *zp.El {
	v := fm.value(f)
	if f.date != "" {
		return fm.dateControl(t, f, mode)
	}
	var e *zp.El
	switch f.kind {
	case fieldText, fieldPassword, fieldTextArea:
		if f.kind == fieldTextArea {
			e = zp.TextArea(t, f.id, v.typed())
		} else {
			e = zp.TextInput(t, f.id, v.typed())
		}
		if f.kind == fieldPassword {
			e.Masked()
		}
		if f.placeholder != "" {
			e.Placeholder(f.placeholder)
		}
		e.ReadOnly(f.readOnly || f.disabled)
		dots := false
		if c := style.Of(f.n); c != nil {
			dots = c.TextOverflow != "" && c.TextOverflow != "clip" && f.n.State&dom.Focus == 0
		}
		e.AtRest(dots).Edition(v.edition).Limit(f.limit())
		if v.sels > 0 {
			e.SelectedAt(v.sels, v.sel[0], v.sel[1], v.selShow)
		}
		if at := fm.scrolled[f.n]; v.scrolls > 0 {
			e.ScrolledTo(v.scrolls, at[0]*fm.zoomed(), at[1]*fm.zoomed())
		}
		if c := style.Of(f.n); c != nil {
			col := layout.CaretColor(c.Style, layout.CaretShape(c.Style))
			e.CaretColor(zp.Color{R: col.R, G: col.G, B: col.B, A: col.A})
			if h := c.Highlight("selection", c.Color, nil); h != nil && (h.Color || h.Background) {
				bg, fg := fgColor(h.Style.Background.Color), fgColor(h.Style.Color)
				if !h.Background {
					bg = t.Accent.WithAlpha(0.35)
				}
				e.SelectionColors(&bg, &fg)
			}
		}
		spin, k := fm.spinOf(f), fm.zoomed()
		if mode == layout.ControlContent {
			// In the page's own box.
			e.Bare()
			if spin.shape != 0 {
				e.Padding(0, max(0, spin.shape*k), 0, max(0, -spin.shape*k))
			}
			if c := style.Of(f.n); c != nil {
				e.Fg(fgColor(textColor(c.Style))).Font(layout.FontFamily(c.Style)).Size(c.Font.Size * fm.zoomed())
			}
		} else if c := style.Of(f.n); c != nil {
			e.Size(c.Font.Size * k).Radius(min(t.ControlRadius, 4*k))
			// (its text where the page has it, in the theme's box)
			p := fm.built[f.n]
			in := func(v float32) float32 { return max(0, v*k-1) }
			e.Padding(in(p.CY-p.Y), in(p.X+p.W-p.CX-p.CW+max(0, spin.shape)), in(p.Y+p.H-p.CY-p.CH), in(p.CX-p.X+max(0, -spin.shape)))
			// The page's colour, if it isn't the browser's own (which goes
			// with a box that's the theme's here), or it's not to be seen.
			if col := textColor(c.Style); col.A == 0 || col.R != col.G || col.G != col.B {
				e.Fg(fgColor(col))
			}
		}
		if spin.shows {
			fm.paintSpin(t, f, e, spin, mode)
		}
		fm.typeset(f, e, dots)
		fm.loginMenu(t, f, e)
	case fieldCheck:
		e = centred(zp.Checkbox(t, f.id, "", f.n.IsChecked()).KeysToPage())
	case fieldRadio:
		val := ""
		if f.n.IsChecked() {
			val = "on"
		}
		e = centred(zp.RadioGroup(t, f.id, []zp.Option{{Value: "on"}}, val).KeysToPage())
	case fieldSelect:
		if s := f.n.Doc().Shape; s != f.optionsAt {
			f.options, f.optionsAt = optionList(f.n), s
		}
		shown := make([]zp.Option, 0, len(f.options)) // (what a drop-down's menu has)
		for i, o := range options(f.n) {
			if !layout.OptionHidden(o) {
				shown = append(shown, f.options[i])
			}
		}
		chosen := map[string]bool{}
		sel := ""
		for i, o := range options(f.n) {
			if dom.Selected(o) {
				sel = strconv.Itoa(i)
				chosen[sel] = true
			}
		}
		if f.dropDown() {
			e = zp.Select(t, f.id, shown, sel).SelectFace(mode == layout.ControlBox, cased(chosenOption(f, sel), f.n))
			if c := style.Of(f.n); c != nil && mode == layout.ControlBox {
				k := fm.zoomed()
				e.Font(layout.FontFamily(c.Style)).Size(c.Font.Size * k).Radius(min(t.ControlRadius, 4*k))
				if col := textColor(c.Style); col.A == 0 || col.R != col.G || col.G != col.B {
					e.Fg(fgColor(col))
				}
			}
			break
		}
		// A list box.
		e = fm.listBox(t, f, mode, sel, chosen)
	case fieldFile:
		return fm.fileControl(t, f)
	case fieldRange:
		e = fm.slider(t, pg, f, v.num)
	case fieldColor:
		e = zp.ColorWell(t, f.id, v.color, fm.colorOpen == f)
	default:
		return nil
	}
	if f.disabled && mode != layout.ControlContent { // (there its colours are the page's)
		e.Opacity(0.5)
	}
	return e
}

// chosenOption is the label of f's option value sel.
func chosenOption(f *zfield, sel string) string {
	if i, err := strconv.Atoi(sel); err == nil && i < len(f.options) {
		return f.options[i].Label
	}
	return ""
}

// cased is s, shown in n, in the case its text-transform says.
func cased(s string, n *dom.Node) string {
	c := style.Of(n)
	if c == nil {
		return s
	}
	switch c.TextTransform {
	case "uppercase", "lowercase", "capitalize":
		out, _ := casing.Transform([]rune(s), c.TextTransform, layout.LangOf(n), 0)
		return string(out)
	}
	return s
}

// dropDown says whether f is a <select> that shows only its choice.
func (f *zfield) dropDown() bool { return f.kind == fieldSelect && f.rows == 1 && !f.multiple }

// listBox is a <select>'s that shows its options: in the page's font and
// colours, in its box if it gave it one.
func (fm *zform) listBox(t *zp.Theme, f *zfield, mode layout.ControlMode, sel string, chosen map[string]bool) *zp.El {
	k, page := fm.zoomed(), mode == layout.ControlContent
	c := style.Of(f.n)
	font, size, high := "", 13.333*k, float32(17)
	var fg zp.Color
	own := false
	if c != nil {
		font, size, high = layout.FontFamily(c.Style), c.Font.Size*k, layout.OptionRow(fm.ts, c.Style, fm.webFont())
		col := textColor(c.Style)
		fg, own = fgColor(col), page || col.A == 0 || col.R != col.G || col.G != col.B
	}
	label := func(s string) *zp.El {
		e := zp.Text(cased(s, f.n)).NoWrap().Font(font).Size(size)
		if own {
			e.Fg(fg)
		}
		return e
	}
	var rows []*zp.El
	var group *dom.Node
	for i, o := range options(f.n) {
		if layout.OptionHidden(o) {
			continue
		}
		in := 2 * k
		if g := dom.OptionGroup(o); g != nil {
			if in = 20 * k; g != group {
				rows = append(rows, zp.Row(label(g.Attr("label")).Bold()).Align(zp.Center).H(zp.Px(high*k)).Padding(0, 2*k).Shrink(0))
			}
			group = g
		}
		at := strconv.Itoa(i)
		text := label(f.options[i].Label)
		r := zp.Row(text).Key(at).Align(zp.Center).H(zp.Px(high*k)).Padding(0, 2*k, 0, in).Shrink(0)
		if dom.OptionDisabled(o) {
			r.Opacity(0.4)
		}
		var bg style.Color
		if o := style.Of(o); o != nil {
			// (its own colours)
			if bg = o.Background.Color; c != nil && o.Color != c.Color && !dom.OptionDisabled(f.n) {
				text.Fg(fgColor(o.Color))
				r.Opacity(1)
			}
			if o.Font.Weight >= 600 {
				text.Bold()
			}
		}
		if bg.A > 0 {
			if r.Bg(fgColor(bg)); chosen[at] {
				sel = "" // (its own shows, chosen or not)
			}
		} else if chosen[at] {
			if page { // (as Chrome marks them)
				r.Bg(zp.RGB(206, 206, 206))
				text.Fg(zp.RGB(16, 16, 16))
			} else if f.multiple {
				r.Bg(t.Accent.WithAlpha(0.22))
			}
		}
		rows = append(rows, r)
	}
	if f.multiple || page {
		sel = ""
	}
	e := zp.ListView(t, f.id, sel, rows...)
	if page {
		for _, r := range rows {
			r.Radius(0)
		}
		return e.Bare()
	}
	return e.Bg(t.Sunken()).Border(1, t.Border)
}

// fileControl is a file input's, as browsers have it: a small button, and
// the name of what's chosen, shortened in the middle, in the input's own
// font.
func (fm *zform) fileControl(t *zp.Theme, f *zfield) *zp.El {
	k := fm.zoomed()
	size, family, fg := 13.333*k, "", t.Text
	if c := style.Of(f.n); c != nil {
		size, family, fg = c.Font.Size*k, layout.FontFamily(c.Style), fgColor(c.Color)
	}
	text := func(s string) *zp.El { return zp.Text(s).Fg(fg).Font(family).Size(size) }
	b := zp.Button(t, f.id, f.label).Padding(1*k, 7*k).Radius(min(t.ControlRadius, 4*k)).Size(size).H(zp.Pct(100)).MaxH(zp.Px(size*1.6 + 4)).NoWrap().Shrink(0)
	gap := zp.Edges{Left: 4 * k}
	rtl := false
	if c := style.Of(f.n); c != nil {
		rtl = c.Direction == "rtl"
		if s := c.Pseudo("file-selector-button"); s != nil {
			b, gap = fm.fileButton(t, f, b, s, k), zp.Edges{}
		}
	}
	name := []rune(chosenLabel(fm.doc.chosen[f.n], f))
	tail := 0
	if len(name) > 24 {
		tail = 12
	}
	said := zp.Row(
		text(string(name[:len(name)-tail])).Ellipsis().Shrink(1).MinW(zp.Px(0)),
		text(string(name[len(name)-tail:])).NoWrap().Shrink(0),
	).MinW(zp.Px(0)).Margin(gap.Top, gap.Right, gap.Bottom, gap.Left)
	e := zp.Row(b, said)
	if rtl {
		e = zp.Row(zp.Spacer(), said, b)
	}
	e.Align(zp.Center).Clip()
	if f.disabled {
		e.Opacity(0.5)
	}
	return e
}

// fileButton is b, file input f's button, as its ::file-selector-button,
// s, has it: the page's own colours and edges if it gives any (else the
// theme's), and its size.
func (fm *zform) fileButton(t *zp.Theme, f *zfield, b *zp.El, s *style.Style, k float32) *zp.El {
	if s.Display.Kind == style.DisplayNone {
		return zp.Row()
	}
	size := s.Font.Size * k
	if s.AuthorBox {
		label := f.label
		switch s.TextTransform {
		case "uppercase":
			label = strings.ToUpper(label)
		case "lowercase":
			label = strings.ToLower(label)
		}
		txt := zp.Text(label).Fg(fgColor(s.Color)).Font(layout.FontFamily(s)).Size(size).NoWrap()
		if s.Font.Weight >= 600 {
			txt.Bold()
		}
		pad := func(i int) float32 { return s.Padding[i].Resolve(0) * k }
		b = zp.Row(txt).ID(f.id).Focusable().Role(zp.RoleButton).Label(f.label).Shrink(0).
			Align(zp.Center).Justify(zp.Center).Padding(pad(0), pad(1), pad(2), pad(3)).
			Bg(fgColor(s.Background.Color)).Radius(s.Radius[0][0].Resolve(size) * k).
			FocusVisible(func(o *zp.Style) { o.BorderColor = t.Accent })
		if e := s.Border[0]; e.Width > 0 && e.Style != "none" && e.Style != "hidden" {
			b.Border(e.Width*k, fgColor(e.Color))
		}
	}
	edges := func(x, y int) float32 {
		return s.Padding[x].Resolve(0) + s.Padding[y].Resolve(0) + s.Border[x].Width + s.Border[y].Width
	}
	fixed := func(l style.Length, edges float32) (zp.Dim, bool) {
		if l.IsAuto() || l.HasPct() {
			return zp.Dim{}, false
		}
		v := l.Resolve(0)
		if s.BoxSizing != "border-box" {
			v += edges
		}
		return zp.Px(max(v, edges) * k), true
	}
	if w, ok := fixed(s.Width, edges(1, 3)); ok {
		b.W(w)
	}
	if h, ok := fixed(s.Height, edges(0, 2)); ok {
		b.H(h).MaxH(h)
	}
	m := func(i int) float32 { return s.Margin[i].Resolve(0) * k }
	return b.Margin(m(0), m(1), m(2), m(3))
}

// centred puts a control at its own size in the middle of its place.
func centred(e *zp.El) *zp.El {
	return zp.Row(e).Justify(zp.Center).Align(zp.Center)
}

// tellsClick says the field's control tells of its clicks itself (an
// event fieldEvent has the page hear as a click first).
func (f *zfield) tellsClick() bool {
	switch f.kind {
	case fieldCheck, fieldRadio, fieldSubmit, fieldReset, fieldButton, fieldFile:
		return true
	}
	return f.date != ""
}

// event handles an event from a field's control; it reports whether the
// controls need building again.
func (z *Zero) fieldEvent(e zp.Event) {
	fm := z.form
	if fm == nil {
		return
	}
	if s, ok := e.(zp.SelectionChanged); ok {
		if f := fm.byID[s.ID]; f != nil && fm.value(f).sels == s.Edition {
			fm.value(f).sel = [2]int{s.Anchor, s.Caret}
			if js := z.scriptsOn(); js != nil {
				js.userSelected(f.n, s.Anchor, s.Caret)
			}
		}
		return
	}
	if s, ok := e.(zp.InputScrolled); ok {
		z.userScrolledField(s)
		return
	}
	if e, ok := e.(zp.FocusMoved); ok {
		id, _ := fieldID(e.ID) // (its picker's a part of it)
		f := fm.byID[id]
		if old := fm.focused; old != f && (old != nil && old.date != "" || f != nil && f.date != "") {
			fm.gen++ // the part with the keyboard is marked
			z.restyled()
		}
		fm.focused = f
		if w := z.logins.want; w != nil && (f == nil || f.n != w) {
			z.loginClose()
		}
		if f != nil {
			z.setFocus(f.n, true)
		} else if z.focusEl != nil && fm.byNode[z.focusEl] != nil && (z.page == nil || z.page.Controls[z.focusEl] != 0) {
			z.setFocus(nil, false)
		}
		return
	}
	id, sub := fieldID(controlID(e))
	f := fm.byID[id]
	if f != nil && z.loginControl(f, sub, e) {
		return
	}
	if f == nil || f.disabled || sub != "" && f.date == "" {
		return
	}
	picking := f.date != "" && (sub == ".clear" || sub == ".now" || strings.HasPrefix(sub, ".cal") || strings.HasPrefix(sub, ".t"))
	if picking {
		z.userActivated()
		z.pickerEvent(f, sub, e)
		return // (the page hears of it by the value)
	}
	v := fm.value(f)
	switch e.(type) {
	case zp.Toggled, zp.Click, zp.Selected:
		z.userActivated()
		if _, sel := e.(zp.Selected); sel && f.kind != fieldRadio {
			break
		}
		// The page hears the click first, and may stop what it does.
		ok, done := z.clickThen(pathOf(f.n), func() bool { return z.mouse(f.n, "click", z.px, z.py, zp.ButtonLeft, 0) })
		if n := z.dblOn; n == f.n {
			z.dblOn = nil
			defer z.mouse(n, "dblclick", z.px, z.py, zp.ButtonLeft, 0)
		}
		if !ok || done {
			fm.gen++ // the control shows the value it has
			z.restyled()
			return
		}
		if z.form != fm {
			return // the page changed under it
		}
	}
	if f.date != "" {
		z.pickerEvent(f, sub, e)
		return
	}
	switch e := e.(type) {
	case zp.TextChanged:
		z.fieldTyped(f, e)
		return // the field has it already
	case zp.Submit:
		if fm.refused == f {
			fm.refused = nil
		} else if f.form != nil && f.kind != fieldTextArea {
			z.implicitSubmit(f.n)
		} else if f.kind != fieldTextArea {
			z.submit(f, nil)
		}
		return
	case zp.Selected:
		os := options(f.n)
		i, err := strconv.Atoi(e.Value)
		if err != nil || i < 0 || i >= len(os) || dom.OptionDisabled(os[i]) {
			return
		}
		if f.multiple {
			dom.SetSelected(os[i], !dom.Selected(os[i]))
		} else {
			dom.PickOption(f.n, os[i])
		}
	case zp.ValueChanged:
		v.num = e.Value
	case zp.ColorChanged:
		v.color = e.Color
	case zp.Dismiss:
		fm.colorOpen = nil
	case zp.Click:
		switch f.kind {
		case fieldColor:
			if fm.colorOpen == f {
				fm.colorOpen = nil
			} else {
				fm.colorOpen = f
			}
		case fieldSubmit, fieldReset, fieldButton:
			z.pageClick(f.n)
			return
		case fieldFile:
			z.chooseFiles(f.n)
		}
	}
	switch e.(type) {
	case zp.Selected, zp.ValueChanged, zp.ColorChanged:
		z.fieldChanged(f)
	}
	fm.gen++
	z.restyled()
}

// submit submits f's form, by submitter (nil: Enter in a field).
func (z *Zero) submit(f, submitter *zfield) {
	if z.sandboxed("allow-forms") {
		return // (a frame sandboxed without allow-forms submits nothing)
	}
	if z.firingSubmit[f.form] {
		return // (requestSubmit in its own submit event)
	}
	if z.firingSubmit == nil {
		z.firingSubmit = map[*dom.Node]bool{}
	}
	z.firingSubmit[f.form] = true
	defer delete(z.firingSubmit, f.form)
	// Interactive validation: an invalid control (an invalid event to
	// each) stops it, unless the form or its submitter says not to.
	if e := z.scriptsOn(); e != nil && f.form != nil && !f.form.HasAttr("novalidate") &&
		!(submitter != nil && submitter.n != nil && submitter.n.HasAttr("formnovalidate")) && !e.formValid(f.form) {
		return
	}
	z.loginSent(f.form, true) // (before the page hears of it: it may empty them)
	ok := z.submitting(f.form, submitter)
	delete(z.firingSubmit, f.form)
	pend, had := z.plannedSubmit[f.form]
	delete(z.plannedSubmit, f.form)
	switch {
	case ok:
		z.submitNow(f, submitter) // (it replaces one planned in the event)
	case had:
		pend() // (form.submit() in a cancelled event)
	}
}

// submitNow submits without asking the page (form.submit()).
func (z *Zero) submitNow(f, submitter *zfield) {
	if z.form == nil || z.sandboxed("allow-forms") || f.form != nil && !f.form.Connected() {
		return
	}
	// (the fields as they are now: a script may have changed the form
	// since these were found)
	if g := z.form.byNode[f.n]; g != nil {
		f = g
	}
	if submitter != nil && submitter.n != nil {
		if g := z.form.byNode[submitter.n]; g != nil {
			submitter = g
		}
	}
	if f.form != nil {
		z.loginSent(f.form, true)
	}
	var method string
	if f.form != nil {
		method = f.form.Attr("method")
	}
	if f.form != nil && submitter != nil && submitter.n != nil && submitter.n.HasAttr("formmethod") {
		method = submitter.n.Attr("formmethod")
	}
	if strings.EqualFold(strings.TrimSpace(method), "dialog") {
		// (the dialog it's in closes, with the submitter's value)
		if e := z.scriptsOn(); e != nil {
			var sn *dom.Node
			if submitter != nil {
				sn = submitter.n
			}
			e.dialogSubmit(f.form, sn)
		}
		return
	}
	u, post, ok := z.form.submissionBy(f, submitter, z.scriptsOn())
	if !ok || f.form != nil && !f.form.Connected() { // (taken out as its data was gathered)
		return
	}
	sent := navEv{source: f.form}
	if submitter != nil && submitter.n != nil {
		sent.source = submitter.n
	}
	if e := z.scriptsOn(); e != nil {
		if post != nil {
			sent.data = e.sentForm
		}
		e.sentForm = js.Undefined
	}
	link := u.String()
	action := f.form.Attr("action")
	if submitter != nil && submitter.n != nil && submitter.n.HasAttr("formaction") {
		action = submitter.n.Attr("formaction")
	}
	if isJSURL(action) {
		link = action
	}
	target := z.targetOf(f.form)
	if submitter != nil && submitter.n != nil && submitter.n.HasAttr("formtarget") {
		target = submitter.n.Attr("formtarget")
	}
	rel := formRel{ref: hasToken(f.form.Attr("rel"), "noreferrer")}
	rel.cut = rel.ref || hasToken(f.form.Attr("rel"), "noopener")
	rel.keep = !rel.cut && hasToken(f.form.Attr("rel"), "opener")
	if z.firingSubmit[f.form] || z.inClick > 0 {
		// (form.submit() in the form's submit event: planned, with the
		// form's data now, and the submission the event is for replaces
		// it unless the event is cancelled)
		if z.plannedSubmit == nil {
			z.plannedSubmit = map[*dom.Node]func(){}
		}
		z.plannedSubmit[f.form] = func() { z.submitGo(u, post, link, target, rel, sent) }
		return
	}
	z.submitGo(u, post, link, target, rel, sent)
}

// formRel is what a form's rel says of where it's sent: a window opened for
// it is to have no opener (cut) or to have one (keep: a _blank one has none
// else), and isn't told who sent it (ref).
type formRel struct{ cut, keep, ref bool }

// policy is the referrer policy it goes by ("": its page's).
func (r formRel) policy() string {
	if r.ref {
		return "no-referrer"
	}
	return ""
}

// submitGo navigates (the target it names) to a form's submission; sent
// is what the navigate event says of it.
func (z *Zero) submitGo(u *url.URL, post *formPost, link, target string, rel formRel, sent navEv) {
	if z.pdfForm(u, post) {
		return
	}
	ok, hop := z.formOK(u, link)
	if !ok {
		return
	}
	if e := z.scriptsOn(); e != nil && e.trace {
		how := "GET"
		if post != nil {
			how = "POST"
		}
		e.log("trace", "form "+how+" to "+link+" (target "+strconv.Quote(target)+")"+e.stackNow(8))
	}
	// A target: the window it names gets the submission (a hidden frame,
	// as trackers post into, not the page).
	target = tidyTarget(target)
	switch t := strings.ToLower(strings.TrimSpace(target)); t {
	case "", "_self":
	case "_blank":
		z.submitNew(u, post, link, "", !rel.keep, rel, hop)
		return
	default:
		x := z.targetEngine(target)
		if x == nil && t[0] != '_' {
			x = z.findWindow(target) // (one of its group's)
		}
		if x == nil {
			z.submitNew(u, post, link, target, rel.cut, rel, hop) // no window of that name: a new one
			return
		}
		if z.boxedFrom(x) || z.busts(x, link) {
			return
		}
		if isJSURL(link) {
			z.jsInto(x, link)
			return
		}
		if x != z {
			sent.url, sent.user = link, z.activated()
			x.formTurn++
			turn, from, by, quick := x.formTurn, z.refURL(), z, x.stillLoading()
			x.formSoon(z, func() {
				if x.formTurn != turn || x.leavingNow() || x.hearsOf(link, from) && !x.asksFirst(sent, quick) {
					return
				}
				x.submitFrom(u, post, by, from, sent.user, rel.policy(), hop)
			})
			return
		}
	}
	if z.jsLink(link) {
		return
	}
	sent.url, sent.user = link, z.activated()
	z.formTurn++
	turn, quick := z.formTurn, z.stillLoading()
	z.formSoon(z, func() {
		if z.formTurn != turn || z.leavingNow() || !z.asksFirst(sent, quick) {
			return // (cancelled, or the page took it)
		}
		if !z.mayLeave(false) {
			return
		}
		z.planFor(link, quick)
		z.navigate(u, "", false, navOpts{post: post, from: z.refURL(), policy: rel.policy(), user: sent.user, refuse: hop})
	})
}

// formSoon has z go where a form's sent: a task from now where scripts
// run, unless z's gone elsewhere by then. by is the window that sends it:
// its task while z's loading, whose page's tasks go with it when the next
// comes.
func (z *Zero) formSoon(by *Zero, f func()) {
	e := z.scriptsOn()
	if e == nil || (e.parsing || e.ready == "loading") && e.d == z.cur { // (its script's being parsed: no more is)
		f()
		return
	}
	z.mu.Lock()
	gen, loading := z.gen, z.loading || z.doc != z.cur
	z.mu.Unlock()
	if b := by.scriptsOn(); b != nil && loading {
		e = b
	}
	// (a new window's first load, still to begin, was asked for before)
	stops, opening := z.stops, z.opening
	x := z.js
	if x != nil {
		x.jsURLs++ // (the page it's in hasn't loaded till it's gone)
	}
	e.post(func() {
		if x != nil {
			defer x.jsURLOver()
		}
		z.mu.Lock()
		same := z.gen == gen || opening
		z.mu.Unlock()
		if same && z.stops == stops {
			f()
		}
	})
}

// submitNew sends a form to a window of its own, named name. One that
// needs no body nor its opener is a link the app opens.
func (z *Zero) submitNew(u *url.URL, post *formPost, link, name string, alone bool, rel formRel, hop func(*url.URL) error) {
	if z.sandboxed("allow-popups") || z.popupBlocked(link) {
		return
	}
	if z.noWindows || isJSURL(link) || z.scriptsOn() == nil && post == nil && alone {
		z.follow(link, true)
		return
	}
	from, user := z.refURL(), z.activated()
	p := z.openPopup("", popupOpts{name: name, noopener: alone, noreferrer: rel.ref})
	p.inTaskHere(func() { p.submitFrom(u, post, z, from, user, rel.policy(), hop) })
}

// submitFrom takes another window's form submission (its target is this
// frame).
func (z *Zero) submitFrom(u *url.URL, post *formPost, by *Zero, from *url.URL, user bool, policy string, hop func(*url.URL) error) {
	if z.leavingNow() || !z.mayLeave(false) {
		return
	}
	z.planFor(u.String(), false)
	z.navigate(u, "", false, navOpts{post: post, from: from, policy: by.sentPolicy(policy), user: user, refuse: hop})
}

// pageClick handles a click on the page that a control doesn't take: a
// <button> or a button the page styled, a <label>.
func (z *Zero) pageClick(n *dom.Node) bool { return z.activate(pathOf(n), true, nil) }

// labelClick acts on the control a label is for: ticks it, picks it, or
// gives it the focus.
func (z *Zero) labelClick(l *dom.Node) bool {
	fm := z.form
	if e := z.scriptsOn(); e != nil {
		// (the control's click is one the page hears, as the label's was)
		c := labelControl(l)
		if c == nil || dom.Disabled(c) {
			return false
		}
		z.setFocus(c, false)
		if f := fm.byNode[c]; f != nil {
			if f.disabled {
				return false
			}
			if z.page != nil && z.page.Controls[c] != 0 {
				fm.focusReq = f.id
			}
		}
		z.clickOn(c, true)
		z.restyled()
		return true
	}
	var f *zfield
	if id := l.Attr("for"); id != "" {
		f = fm.byNode[z.cur.dom.ByID(id).RefTarget()]
	} else {
		l.Walk(func(x *dom.Node) bool {
			if f == nil {
				f = fm.byNode[x]
			}
			return f == nil
		})
	}
	if f == nil || f.disabled {
		return false
	}
	switch f.kind {
	case fieldCheck:
		n := f.n
		n.SetChecked(!n.IsChecked())
	case fieldRadio:
		f.n.SetChecked(true)
	case fieldSubmit:
		z.submit(f, f)
		return true
	case fieldFile:
		z.chooseFiles(f.n)
		return true
	default:
		fm.focusReq = f.id
		z.restyled()
		return true
	}
	fm.gen++
	z.restyled()
	return true
}

// fieldOf is the field whose control has id, or nil.
func (z *Zero) fieldOf(id string) *zfield {
	if z.form == nil {
		return nil
	}
	return z.form.byID[id]
}

// --------------------------------------------- the WebControls methods --

// Controls are the page's form controls (zp.WebControls), and its
// frames' where the frames are.
func (z *Zero) Controls(t *zp.Theme) ([]zp.WebControl, uint64) {
	if z.th != nil {
		return z.threadControls(t)
	}
	return z.controlsHere(t)
}

// controlsHere is Controls, on the page's goroutine.
func (z *Zero) controlsHere(t *zp.Theme) ([]zp.WebControl, uint64) {
	gen := z.controlsGenHere()
	if z.page == nil {
		return nil, gen
	}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	pt := t // the page's controls' theme: zoomed with the page
	if k != 1 && t != nil {
		zt := *t
		zt.FontSize *= k
		zt.MonoSize *= k
		zt.ControlRadius *= k
		pt = &zt
	}
	var ctls []zp.WebControl
	if z.form != nil {
		z.form.zoom, z.form.ts = k, z.viewed.ts
		ctls = z.form.controls(pt, z.page)
	}
	ctls = append(ctls, z.frameControls(pt)...)
	for i := range ctls {
		c := &ctls[i]
		c.X, c.Y, c.W, c.H = c.X*k, c.Y*k, c.W*k, c.H*k
	}
	if z.form != nil {
		if bar, ok := z.findBar(t); ok { // the browser's: not zoomed
			bar.X, bar.Y, bar.W = z.findBarAt(k)
			ctls = append(ctls, bar)
		}
	}
	return ctls, gen
}

// TakeFrame has the window's calls be of the last frame the page
// committed, till the next call (zp.WebFrames).
func (z *Zero) TakeFrame() {
	if z.th != nil {
		z.th.take(true)
	}
}

// ControlPlaces are where the controls were in the last picture
// (zp.WebFrames).
func (z *Zero) ControlPlaces() []zp.WebControlPlace {
	if th := z.th; th != nil {
		th.frameMu.Lock()
		defer th.frameMu.Unlock()
		if th.shown != nil {
			return th.shown.places
		}
		return nil
	}
	return z.placesHere()
}

// placesHere is ControlPlaces, on the page's goroutine.
func (z *Zero) placesHere() []zp.WebControlPlace {
	if z.page == nil {
		return nil
	}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	var out []zp.WebControlPlace
	if z.form != nil {
		out = z.form.places(z.page)
	}
	for _, f := range z.childFrames() {
		_, sy := f.child.ControlsOffset()
		for _, p := range f.child.ControlPlaces() {
			p.X, p.Y = p.X+f.at[0], p.Y+f.at[1]-sy
			out = append(out, p)
		}
	}
	for i := range out {
		out[i].X, out[i].Y = out[i].X*k, out[i].Y*k
	}
	if z.form != nil && z.finding {
		x, y, _ := z.findBarAt(k)
		out = append(out, zp.WebControlPlace{Key: findBarKey, X: x, Y: y})
	}
	return out
}

// ControlsGen counts changes to the controls (the page's and its frames').
func (z *Zero) ControlsGen() uint64 {
	if th := z.th; th != nil {
		th.frameMu.Lock()
		defer th.frameMu.Unlock()
		if th.shown != nil {
			return th.shown.ctlGen
		}
		return 0
	}
	return z.controlsGenHere()
}

// controlsGenHere is ControlsGen, on the page's goroutine.
func (z *Zero) controlsGenHere() uint64 {
	var g uint64
	if z.form != nil {
		g = z.form.gen
	}
	for _, f := range z.frames {
		g += f.child.ControlsGen()
	}
	return g + z.zoomGen.Load()
}

// ControlsOffset is how far the page is scrolled.
func (z *Zero) ControlsOffset() (x, y float32) {
	if th := z.th; th != nil {
		th.frameMu.Lock()
		defer th.frameMu.Unlock()
		if th.shown != nil {
			return 0, th.shown.scrollY
		}
		return 0, 0
	}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	return 0, z.scrollDrawn() * k
}

// scrollDrawn is how far down the page is drawn from: scrollY, to a whole
// pixel.
func (z *Zero) scrollDrawn() float32 {
	if z.page == nil {
		return z.scrollY
	}
	return z.page.ScrollDrawn(z.scrollY)
}

// ControlEvent handles an event from a form control.
func (z *Zero) doControlEvent(e zp.Event) {
	if z.inYield() {
		z.afterYield(func() { z.ControlEvent(e) })
		return
	}
	if z.frameControlEvent(e) {
		return
	}
	if c, ok := e.(zp.Click); ok && z.menuChosen(c) || z.findEvent(e) {
		return
	}
	z.fieldEvent(e)
}

// ControlKey takes Tab from a form control, to move on in the page's
// tab order (links and fields together).
func (z *Zero) doControlKey(id string, e zp.WebKey) bool {
	z.keysHere()
	if strings.HasPrefix(id, z.menuPrefix()) { // the find bar
		if !e.Pressed {
			return false
		}
		switch {
		case e.Key == zp.KeyEscape:
			z.closeFind()
			return true
		case e.Key == zp.KeyEnter && e.Mods&zp.ModShift != 0, e.Key == zp.KeyF3 && e.Mods&zp.ModShift != 0:
			z.FindNext(true)
			z.form.gen++
			return true
		case e.Key == zp.KeyF3:
			z.FindNext(false)
			z.form.gen++
			return true
		}
		return false
	}
	if fr := z.frameFor(id); fr != nil {
		z.setFrameFocus(fr)
		if fr.child.ControlKey(id, e) {
			return true
		}
		if !e.Pressed || e.Key != zp.KeyTab || e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) != 0 || z.frameFocus != fr ||
			!z.tabOut(fr, e.Mods&zp.ModShift != 0) {
			return false
		}
		z.viewFocused()
		return true
	}
	f := z.fieldOf(id)
	if f == nil {
		return false
	}
	// The page hears the key first, at its field (keydown and keypress,
	// or keyup), and may keep it from the control: a search box's Enter
	// in a textarea, an autocomplete's arrows, Escape.
	if at := z.focusEl; at != nil && at != f.n && z.form.focused == f {
		// (a script has moved it on, and the window hasn't yet)
		if g := z.fieldAt(at); g != nil && z.page != nil && z.page.Controls[at] != 0 {
			z.form.focused = nil
			return z.doControlKey(g.id, e) || e.Pressed && z.movedKey(f.n, e) || e.Key != zp.KeyTab
		}
		return z.doKey(e) || e.Key != zp.KeyTab
	}
	if z.focusEl != f.n {
		z.setFocus(f.n, true)
	}
	if f.kind == fieldCheck || f.kind == fieldRadio {
		// Its keys are the page's, as a button's are.
		took := z.doKey(e)
		if took && e.Pressed && e.Key == zp.KeyTab {
			z.viewFocused()
		}
		return took || e.Key == zp.Key(' ') || e.Key == zp.KeyEnter
	}
	if e.Pressed {
		z.userActivated()
	}
	fm := z.form
	fm.refused, fm.typed = nil, zp.WebKey{}
	ok := z.keyEvent(e)
	if ok && e.Pressed && z.movedKey(f.n, e) {
		ok = false // (it's done, where the focus went)
	}
	if e.Pressed && z.form == fm && f.typedIn() && !f.readOnly && !f.disabled {
		ok = ok && z.fieldKey(f, e)
		if fm.typed = e; !ok && z.top().th != nil && z.form == fm {
			fm.refused = f // (the control had the key at once)
		}
	}
	if !ok {
		if z.form != nil {
			z.form.gen++ // the control shows what the page made of it
		}
		return true
	}
	if z.form != fm {
		return true // the page went on (it submitted, or navigated): the control's gone
	}
	if f.date != "" && e.Pressed && z.dateKey(f, e) {
		return true
	}
	if e.Pressed && e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) == 0 && (e.Key == zp.KeyUp || e.Key == zp.KeyDown) && numberField(f) {
		z.stepField(f, map[bool]float64{true: 1, false: -1}[e.Key == zp.KeyUp], true)
		return true
	}
	if e.Pressed && e.Key == zp.KeyDown && e.Mods == 0 && z.logins.open == nil {
		z.loginOffer(f)
	}
	if !e.Pressed || e.Key != zp.KeyTab || e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) != 0 {
		return false
	}
	if !z.tab(e.Mods&zp.ModShift != 0) {
		return false
	}
	z.viewFocused()
	return true
}

// viewFocused has the view take the focus from the control that had it, if
// Tab went to something that isn't one.
func (z *Zero) viewFocused() {
	for x := z; x != nil; {
		if x.form != nil && x.form.focusReq != "" {
			return
		}
		f := x.frameFocus
		if f == nil {
			break
		}
		x = f.child
	}
	if z.form != nil {
		z.form.focusReq = zp.WebFocusView // a link
	}
}

// FocusedField is the ID of the control (ControlEvent, ControlKey) of
// the field that has the page's focus, or "": for tools that type into a
// page as the toolkit's controls do.
func (z *Zero) FocusedField() string {
	if z.form == nil || z.focusEl == nil {
		return ""
	}
	if f := z.fieldAt(z.focusEl); f != nil {
		return f.id
	}
	return ""
}

// fieldAt is the field n is, or nil.
func (z *Zero) fieldAt(n *dom.Node) *zfield {
	if z.form == nil || n == nil {
		return nil
	}
	return z.form.byNode[n]
}

// formFresh finds the page's fields again if n is (in) a control or
// label they don't have yet: one a script made in this task, clicked
// before the page was laid out again.
func (z *Zero) formFresh(n *dom.Node) {
	if n.Is(atom.Button) && z.form != nil {
		if f := z.form.byNode[n]; f != nil {
			f.kind = buttonKind(n) // (its type may have been changed since)
		}
	}
	e := z.scriptsOn()
	if e == nil || z.cur == nil || !z.cur.needs.has(dueTree) {
		return
	}
	for x := element(n); x != nil && x.Type == dom.ElementNode; x = dom.FlatParentElement(x) {
		if x.Namespace != "" {
			continue
		}
		switch x.Atom {
		case atom.Button, atom.Input, atom.Select, atom.Textarea, atom.Label:
			if z.form == nil || z.form.byNode[x] == nil {
				z.reform(z.cur)
			}
			return
		}
	}
}

// listed says whether x is a listed form control (form.elements has
// them): input, select, textarea, button, fieldset, output, object, a
// form-associated custom element.
func listed(x *dom.Node) bool {
	if x.Type != dom.ElementNode {
		return false
	}
	if x.State&dom.FormAssociated != 0 {
		return true
	}
	if x.Namespace != "" {
		return false
	}
	switch x.Atom {
	case atom.Input, atom.Select, atom.Textarea, atom.Button, atom.Fieldset, atom.Output, atom.Object:
		return true
	}
	return false
}

// ownerForm is x's form (see dom.Node.FormOwner).
func ownerForm(x *dom.Node) *dom.Node { return x.FormOwner() }

// formListed are form n's controls, in tree order: those in it, and
// those elsewhere with a form attribute naming it.
func formListed(n *dom.Node) []*dom.Node {
	if !n.Is(atom.Form) { // (a fieldset's: those in it)
		return descendants(n, listed)
	}
	out := []*dom.Node{}
	n.WalkRefs(func(x *dom.Node) {
		if x != n && listed(x) && ownerForm(x) == n {
			out = append(out, x)
		}
	})
	return out
}

// crlf is a textarea's text with its line breaks normalized (CR LF and
// CR to LF), as its value has it.
func crlf(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// optionText is an option's text: its text (scripts' and images' aside), ASCII
// white space stripped and collapsed.
func optionText(o *dom.Node) string {
	var b strings.Builder
	var walk func(n *dom.Node)
	walk = func(n *dom.Node) {
		for c := n.FirstChild; c != nil; c = c.Next {
			switch {
			case c.Type == dom.TextNode:
				b.WriteString(c.Data)
			case c.Type == dom.ElementNode && (c.Tag != "script" || c.Namespace != "" && c.Namespace != "svg") && !c.Is(atom.Img):
				walk(c)
			}
		}
	}
	walk(o)
	return strings.Join(strings.FieldsFunc(b.String(), func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\f' || r == '\r'
	}), " ")
}

// options are a <select>'s options, in order (a <datalist>'s too).
func options(n *dom.Node) []*dom.Node {
	if n.Is(atom.Datalist) {
		return descendants(n, func(x *dom.Node) bool { return x.Is(atom.Option) })
	}
	return dom.Options(n)
}

// optionValue is option o's value: its value attribute, or its text.
func optionValue(o *dom.Node) string {
	if i := o.AttrIndexNS("", "value"); i >= 0 {
		return o.Attrs[i].Value
	}
	return optionText(o)
}

// optionLabel is option o's label: its label attribute, or its text.
func optionLabel(o *dom.Node) string {
	if i := o.AttrIndexNS("", "label"); i >= 0 {
		return o.Attrs[i].Value
	}
	return optionText(o)
}

// optionList are select n's options for its control, their values their
// indexes.
func optionList(n *dom.Node) []zp.Option {
	os := options(n)
	out := make([]zp.Option, len(os))
	for i, o := range os {
		out[i] = zp.Option{Value: strconv.Itoa(i), Label: optionLabel(o)}
		if out[i].Label == "" {
			out[i].Label = optionText(o)
		}
	}
	return out
}

// watchSelects has d's selects drawn again when what's selected in them
// changes.
func (z *Zero) watchSelects(d *zeroDoc) {
	d.dom.SelectChanged = func(sel *dom.Node) {
		if fm := z.form; fm != nil && fm.doc == d {
			fm.gen++
		}
		z.valueMoved(sel)
		z.restyled()
	}
	d.dom.CheckMoved = func(*dom.Node) {
		if fm := z.form; fm != nil && fm.doc == d {
			fm.gen++
		}
		z.restyled()
	}
}

// submitButton says whether n is a submit button: a button whose type
// is submit (or none, or one it doesn't know), or an input of type
// submit or image.
func submitButton(n *dom.Node) bool {
	switch {
	case n.Is(atom.Button):
		t := strings.ToLower(n.Attr("type"))
		return t != "button" && t != "reset"
	case n.Is(atom.Input):
		t := inputType(n)
		return t == "submit" || t == "image"
	}
	return false
}

// cloneValues gives the controls in clone y the values those in n, which it's a clone of, have now: as browsers' cloning
// steps copy them.
func (e *scriptEnv) cloneValues(n, y *dom.Node) {
	if n == nil || y == nil {
		return
	}
	var walk func(a, b *dom.Node)
	walk = func(a, b *dom.Node) {
		if a.Type == dom.ElementNode && a.Namespace == "" && (a.Is(atom.Input) || a.Is(atom.Textarea)) {
			if fm, f := e.field(a); f != nil {
				if _, has := fm.vals[f]; has {
					if s, dirty := fm.dirtyValue(f); dirty && (b.Is(atom.Input) || b.Is(atom.Textarea)) {
						e.setDirty(b, s)
					}
				}
			} else if dv, ok := e.dirtyVals[a]; ok && (b.Is(atom.Input) || b.Is(atom.Textarea)) {
				e.setDirty(b, dv)
			}
		}
		for ca, cb := a.FirstChild, b.FirstChild; ca != nil && cb != nil; ca, cb = ca.Next, cb.Next {
			walk(ca, cb)
		}
	}
	walk(n, y)
}

func (e *scriptEnv) setDirty(n *dom.Node, s string) {
	if e.dirtyVals == nil {
		e.dirtyVals = map[*dom.Node]string{}
	}
	e.dirtyVals[n] = s
}

// valueMode is an input type's value mode: "value" (its value is its
// own), "default" (its value attribute), "default/on" (that, or "on"),
// or "filename".
func valueMode(t string) string {
	switch t {
	case "hidden", "submit", "image", "reset", "button":
		return "default"
	case "checkbox", "radio":
		return "default/on"
	case "file":
		return "filename"
	}
	return "value"
}

// setFieldValue sets field f's value to s, as a script does.
func setFieldValue(fm *zform, f *zfield, s string) {
	v := fm.value(f)
	v.given = true
	switch f.kind {
	case fieldCheck, fieldRadio, fieldSubmit, fieldReset, fieldButton, fieldHidden:
		f.n.SetAttr("value", s)
		f.value = s
	case fieldSelect:
		var pick *dom.Node
		for _, o := range options(f.n) {
			if optionValue(o) == s {
				pick = o
				break
			}
		}
		dom.PickOption(f.n, pick)
	case fieldRange:
		if x, err := strconv.ParseFloat(s, 64); err == nil {
			v.num = x
		}
	case fieldColor:
		v.color = zp.Hex(s)
	default:
		v.setText(s)
		if v.date != nil {
			v.date.from = "\x00" // its parts are s's, and no longer what was being typed
		}
	}
}

// selectValue is a select's value: its (first) selected option's, or "".
func selectValue(n *dom.Node) string {
	if o := dom.SelectedOption(n); o != nil {
		return optionValue(o)
	}
	return ""
}

// dirtyValue is field f's value as a string, and whether it differs from
// the one the page gave it (its value is dirty, near enough).
func (fm *zform) dirtyValue(f *zfield) (string, bool) {
	v, ok := fm.vals[f]
	if !ok {
		return "", false
	}
	fr := f.fresh()
	switch f.kind {
	case fieldRange:
		return strconv.FormatFloat(v.num, 'f', -1, 64), v.given || v.num != fr.num
	case fieldColor:
		return v.color.Hex(), v.given || v.color != fr.color
	case fieldText, fieldPassword:
		return v.text, v.given || v.text != fr.text
	case fieldTextArea:
		return v.text, v.given || v.text != fr.text
	}
	return "", false
}

// defaultChanged: input n's value attribute did, which is what it holds
// till it's typed in or given a value.
func (e *scriptEnv) defaultChanged(n *dom.Node) {
	fm := e.z.form
	if fm == nil {
		return
	}
	f := fm.byNode[n]
	if f == nil {
		return
	}
	if v := fm.vals[f]; v != nil {
		if _, dirty := fm.dirtyValue(f); dirty || v.comp != nil {
			return
		}
		delete(fm.vals, f)
	}
	f.value = n.Attr("value")
	if (f.kind == fieldCheck || f.kind == fieldRadio) && !n.HasAttr("value") {
		f.value = "on"
	}
	fm.gen++
}

// inputTypeChanged: input n's type changed (from old, none if !had): its
// value carries over as the spec's value modes have it, and the form
// has its new kind.
func (e *scriptEnv) inputTypeChanged(n *dom.Node, old string, had bool) {
	ot := "text"
	if had {
		ot = inputTypeOf(old)
	}
	nt := inputType(n)
	om, nm := valueMode(ot), valueMode(nt)
	if selectable(n) && !selectableType(ot) {
		delete(e.textSels, n) // (at its start)
	}
	if om == "filename" && nm != om && e.d != nil {
		e.z.clearFiles(e.d, n)
	}
	if fm, f := e.field(n); f != nil {
		cur, dirty := fm.dirtyValue(f)
		e.z.reform(e.d)
		fm = e.z.form
		f2 := fm.byNode[n]
		if f2 == nil {
			return
		}
		switch {
		case om == "value" && nm != "value":
			delete(fm.vals, f2)
			if dirty && cur != "" && nm != "filename" {
				n.SetAttr("value", cur)
				f2.value = cur
			}
		case om != "value" && nm == "value":
			delete(fm.vals, f2)
		case om == "value" && nm == "value":
			delete(fm.vals, f2)
			if dirty {
				setFieldValue(fm, f2, cur)
			}
		}
		fm.gen++
		e.z.restyled()
		return
	}
	dv, dirty := e.dirtyVals[n]
	if om == "value" && nm != "value" {
		delete(e.dirtyVals, n)
		if dirty && dv != "" && nm != "filename" {
			n.SetAttr("value", dv)
		}
	}
}

// inputTypeOf is the input type a type attribute of s gives.
func inputTypeOf(s string) string {
	t := strings.ToLower(strings.TrimSpace(s))
	switch t {
	case "hidden", "text", "search", "tel", "url", "email", "password", "date", "month", "week", "time",
		"datetime-local", "number", "range", "color", "checkbox", "radio", "file", "submit", "image", "reset", "button":
		return t
	}
	return "text"
}

// formValid checks form's controls' constraints, firing invalid at each
// that fails one; it says whether none did.
func (e *scriptEnv) formValid(form *dom.Node) bool {
	ok := true
	for _, x := range formListed(form) {
		if willValidate(x) && !e.validity(x).valid() {
			ok = false
			e.fire(x, newEvent("invalid", false, true))
		}
	}
	return ok
}
