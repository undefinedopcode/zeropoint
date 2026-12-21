package web

import (
	"bytes"
	"fmt"
	"maps"
	"math"
	"mime/multipart"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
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
	checked                   bool
	options                   []zp.Option
	selected                  string // the value of the option selected first
	disabled, readOnly        bool
	multiple                  bool            // a <select> choosing any number
	rows                      int             // a <select>'s: more than 1 for a list box
	chosen                    map[string]bool // a multiple <select>'s options selected first
	lo, hi, step              float64
	image                     bool // an <input type=image>
}

// zvalue is a field's value as the user has left it.
type zvalue struct {
	text    string
	checked bool
	choice  string
	chosen  map[string]bool // a multiple <select>'s
	num     float64
	color   zp.Color
}

// zform is a document's fields and their values.
type zform struct {
	zoom   float32 // the page's zoom, for its controls' fonts (0: none)
	doc    *zeroDoc
	fields []*zfield
	byNode map[*dom.Node]*zfield
	byID   map[string]*zfield
	vals   map[*zfield]*zvalue
	// gen counts changes to the controls (values, places); built is the
	// places they were last built at.
	gen       uint64
	built     map[*dom.Node]layout.Placed
	colorOpen *zfield
	focused   *zfield              // whose control has the focus
	focusReq  string               // a control to give the focus to (WebState.FocusControl)
	selReq    *zp.SelectionChanged // a caret for a control (WebState.SelectControl)
}

var formInstances atomic.Uint64

// parseForm finds the document's form controls, in document order.
func parseForm(d *zeroDoc) *zform {
	inst := formInstances.Add(1)
	f := &zform{doc: d, byNode: map[*dom.Node]*zfield{}, byID: map[string]*zfield{}, vals: map[*zfield]*zvalue{}}
	forms := map[string]*dom.Node{}
	d.dom.Root.Walk(func(n *dom.Node) bool {
		if n.Is(atom.Form) && n.ID() != "" {
			forms[n.ID()] = n
		}
		return true
	})
	d.dom.Root.WalkShadow(func(n *dom.Node) bool {
		if n.Type != dom.ElementNode {
			return true
		}
		var fl *zfield
		switch n.Atom {
		case atom.Input:
			fl = inputField(n)
		case atom.Button:
			fl = &zfield{kind: fieldSubmit, value: n.Attr("value")}
			switch strings.ToLower(n.Attr("type")) {
			case "reset":
				fl.kind = fieldReset
			case "button":
				fl.kind = fieldButton
			}
		case atom.Textarea:
			fl = &zfield{kind: fieldTextArea, value: strings.TrimPrefix(n.TextContent(), "\n"), placeholder: n.Attr("placeholder")}
		case atom.Select:
			fl = &zfield{kind: fieldSelect, multiple: n.HasAttr("multiple"), rows: layout.ListRows(n), chosen: map[string]bool{}}
			first := ""
			n.Walk(func(o *dom.Node) bool {
				if !o.Is(atom.Option) {
					return true
				}
				label := strings.Join(strings.Fields(o.TextContent()), " ")
				if l := o.Attr("label"); l != "" {
					label = l
				}
				value := label
				if o.HasAttr("value") {
					value = o.Attr("value")
				}
				if len(fl.options) == 0 {
					first = value
				}
				if o.HasAttr("selected") {
					if fl.selected == "" {
						fl.selected = value
					}
					fl.chosen[value] = true
				}
				fl.options = append(fl.options, zp.Option{Value: value, Label: label})
				return false
			})
			if fl.selected == "" && fl.rows == 1 {
				fl.selected = first // a drop-down always has one
			}
		default:
			return true
		}
		fl.n, fl.name = n, n.Attr("name")
		fl.disabled, fl.readOnly = n.HasAttr("disabled"), n.HasAttr("readonly")
		for a := n.Parent; a != nil && a.Type == dom.ElementNode; a = a.Parent {
			if a.Is(atom.Form) && fl.form == nil {
				fl.form = a
			}
			if a.Is(atom.Fieldset) && a.HasAttr("disabled") {
				fl.disabled = true
			}
		}
		if id := n.Attr("form"); id != "" {
			fl.form = forms[id]
		}
		fl.id = fmt.Sprintf("\x00zero-field\x00%d\x00%d", inst, len(f.fields))
		f.byNode[n], f.byID[fl.id] = fl, fl
		f.fields = append(f.fields, fl)
		return n.Atom != atom.Button && n.Atom != atom.Select
	})
	return f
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
		f.kind, f.label = fieldFile, "Choose File"
	case "hidden":
		f.kind = fieldHidden
	case "range":
		f.kind = fieldRange
		f.lo, f.hi, f.step = num(n.Attr("min"), 0), num(n.Attr("max"), 100), num(n.Attr("step"), 1)
		if f.hi < f.lo {
			f.hi = f.lo
		}
	case "color":
		f.kind = fieldColor
		if f.value == "" {
			f.value = "#000000"
		}
	}
	if f.kind == fieldCheck || f.kind == fieldRadio {
		f.checked = n.HasAttr("checked")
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
	v := &zvalue{text: f.value, checked: f.checked, choice: f.selected}
	if f.multiple {
		v.chosen = maps.Clone(f.chosen)
	}
	switch f.kind {
	case fieldRange:
		def := f.lo + (f.hi-f.lo)/2 // the default is halfway
		v.num = max(f.lo, min(f.hi, num(f.value, def)))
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
	if !ok {
		v = f.fresh()
		fm.vals[f] = v
	}
	return v
}

// pick picks a radio button, unpicking the others of its group.
func (fm *zform) pick(f *zfield) {
	for _, o := range fm.fields {
		if o.kind == fieldRadio && o.form == f.form && o.name == f.name && (f.name != "" || o == f) {
			fm.value(o).checked = o == f
		}
	}
}

// reset puts form's fields back as the page has them.
func (fm *zform) reset(form *dom.Node) {
	for _, f := range fm.fields {
		if f.form == form {
			delete(fm.vals, f)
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

// submission is where submitting f's form goes, with submitter (nil:
// none, Enter in a field) the button that did it; post is nil for a GET.
func (fm *zform) submission(f, submitter *zfield) (*url.URL, *formPost, bool) {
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
		if submitter != nil && submitter.n.HasAttr("form"+name) {
			return submitter.n.Attr("form" + name)
		}
		return form.Attr(name)
	}
	var names, values []string
	add := func(n, v string) { names, values = append(names, n), append(values, v) }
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
			if v.checked {
				add(o.name, o.value)
			}
		case fieldSelect:
			switch {
			case o.multiple:
				for _, p := range o.options {
					if v.chosen[p.Value] {
						add(o.name, p.Value)
					}
				}
			case slices.ContainsFunc(o.options, func(p zp.Option) bool { return p.Value == v.choice }):
				add(o.name, v.choice)
			}
		case fieldRange:
			add(o.name, strconv.FormatFloat(v.num, 'f', -1, 64))
		case fieldColor:
			add(o.name, strings.ToLower(v.color.Hex()))
		case fieldFile:
			add(o.name, "")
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
	base := fm.doc.base
	if base == nil {
		base = fm.doc.url
	}
	target := base
	if action := strings.TrimSpace(formAttr("action")); action != "" {
		u, err := base.Parse(action)
		if err != nil {
			return nil, nil, false
		}
		target = u
	}
	if target == nil || strings.EqualFold(target.Scheme, "javascript") {
		return nil, nil, false
	}
	u := *target
	u.Fragment = ""
	enc := formEncoding(form, fm.doc.dom)
	for k, n := range names {
		if n == "_charset_" && values[k] == "" {
			values[k] = "UTF-8"
			if enc != nil {
				values[k] = encodingTitle(enc.Name)
			}
		}
	}
	if !strings.EqualFold(strings.TrimSpace(formAttr("method")), "post") {
		u.RawQuery = urlEncode(names, values, enc)
		return &u, nil, true
	}
	p := &formPost{ctype: "application/x-www-form-urlencoded", from: fm.doc.url}
	switch strings.ToLower(strings.TrimSpace(formAttr("enctype"))) {
	case "multipart/form-data":
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		for k, n := range names {
			w.WriteField(encodeIn(enc, n), encodeIn(enc, values[k]))
		}
		w.Close()
		p.body, p.ctype = body.Bytes(), w.FormDataContentType()
	case "text/plain":
		var sb strings.Builder
		for k, n := range names {
			sb.WriteString(n + "=" + values[k] + "\r\n")
		}
		p.body, p.ctype = []byte(encodeIn(enc, sb.String())), "text/plain"
	default:
		p.body = []byte(urlEncode(names, values, enc))
	}
	return &u, p, true
}

// urlEncode encodes fields in order (url.Values would sort them), as
// application/x-www-form-urlencoded in enc (nil: UTF-8).
func urlEncode(names, values []string, enc *wurl.Encoding) string {
	esc := wurl.FormEncode
	if enc != nil {
		esc = enc.FormEncode
	}
	var sb strings.Builder
	for k, n := range names {
		if k > 0 {
			sb.WriteByte('&')
		}
		sb.WriteString(esc(n) + "=" + esc(values[k]))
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
	for _, f := range fm.fields {
		c := style.Of(f.n)
		if c == nil {
			continue
		}
		styled := c.AuthorBox || c.Appearance == "none"
		switch f.kind {
		case fieldHidden:
		case fieldSubmit, fieldReset, fieldButton:
			// A <button> is the page's (it has content); an input button
			// the page didn't style is a Button.
			if f.n.Is(atom.Input) && !styled && !f.image {
				pg.Controls[f.n] = layout.ControlBox
			}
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
		default:
			pg.Controls[f.n] = layout.ControlBox
		}
	}
}

// moved notes where painting placed the controls; it reports whether
// they need building again.
func (fm *zform) moved(placed map[*dom.Node]layout.Placed) bool {
	if len(placed) != len(fm.built) {
		return true
	}
	for n, p := range placed {
		b, ok := fm.built[n]
		if !ok || math.Abs(float64(b.X-p.X)) > 0.25 || math.Abs(float64(b.Y-p.Y)) > 0.25 ||
			math.Abs(float64(b.W-p.W)) > 0.25 || math.Abs(float64(b.H-p.H)) > 0.25 || b.Clip != p.Clip {
			return true
		}
	}
	return false
}

// checkedStates gives d's checkboxes and radios that have been asked
// their checkedness (shown, ticked, set by a script) :checked as it is:
// the field's, not the checked attribute's.
func (z *Zero) checkedStates(d *zeroDoc) {
	fm := z.form
	if fm == nil {
		return
	}
	for _, f := range fm.fields {
		if f.kind != fieldCheck && f.kind != fieldRadio || f.n.Doc() != d.dom {
			continue
		}
		if v, ok := fm.vals[f]; ok {
			z.setChecked(f.n, v.checked)
		}
	}
}

// controls are the fields' controls, where painting last placed them.
func (fm *zform) controls(t *zp.Theme, pg *layout.Page) []zp.WebControl {
	last := fm.built
	fm.built = map[*dom.Node]layout.Placed{}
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
		if p.X >= p.Clip[0]+p.Clip[2] || p.X+p.W <= p.Clip[0] || p.Y >= p.Clip[1]+p.Clip[3] || p.Y+p.H <= p.Clip[1] {
			if fm.focused != f {
				continue
			}
		}
		mode := pg.Controls[f.n]
		x, y, w, h := p.X, p.Y, p.W, p.H
		if mode == layout.ControlContent {
			x, y, w, h = p.CX, p.CY, p.CW, p.CH
		}
		if el := fm.control(t, f, mode); el != nil {
			out = append(out, zp.WebControl{El: el, X: x, Y: y, W: w, H: h})
		}
	}
	return out
}

func (fm *zform) zoomed() float32 {
	if fm.zoom <= 0 {
		return 1
	}
	return fm.zoom
}

// control is a field's control.
func (fm *zform) control(t *zp.Theme, f *zfield, mode layout.ControlMode) *zp.El {
	v := fm.value(f)
	var e *zp.El
	switch f.kind {
	case fieldText, fieldPassword, fieldTextArea:
		if f.kind == fieldTextArea {
			e = zp.TextArea(t, f.id, v.text)
		} else {
			e = zp.TextInput(t, f.id, v.text)
		}
		if f.kind == fieldPassword {
			e.Masked()
		}
		if f.placeholder != "" {
			e.Placeholder(f.placeholder)
		}
		e.ReadOnly(f.readOnly || f.disabled)
		if mode == layout.ControlContent {
			// In the page's own box, in its font.
			e.Bare()
			if c := style.Of(f.n); c != nil {
				e.Fg(zp.Color(c.Color)).Font(layout.FontFamily(c.Style)).Size(c.Font.Size * fm.zoomed())
			}
		}
	case fieldCheck:
		e = centred(zp.Checkbox(t, f.id, "", v.checked))
	case fieldRadio:
		val := ""
		if v.checked {
			val = "on"
		}
		e = centred(zp.RadioGroup(t, f.id, []zp.Option{{Value: "on"}}, val))
	case fieldSelect:
		if f.rows == 1 && !f.multiple {
			// Compact: the page sized it for a browser's.
			e = zp.Select(t, f.id, f.options, v.choice).Padding(0, 4).Gap(2)
			break
		}
		// A list box.
		rows := make([]*zp.El, len(f.options))
		for i, o := range f.options {
			rows[i] = zp.Row(zp.Text(o.Label)).Key(o.Value).Padding(0, 4)
			if f.multiple && v.chosen[o.Value] {
				rows[i].Bg(t.Accent.WithAlpha(0.22))
			}
		}
		sel := v.choice
		if f.multiple {
			sel = ""
		}
		e = zp.ListView(t, f.id, sel, rows...).Bg(t.Sunken()).Border(1, t.Border)
	case fieldSubmit, fieldReset, fieldButton:
		e = zp.Button(t, f.id, f.label)
	case fieldFile:
		e = zp.Button(t, f.id, f.label).Dim(0.5)
	case fieldRange:
		e = zp.Slider(t, f.id, v.num, f.lo, f.hi, f.step)
	case fieldColor:
		e = zp.ColorWell(t, f.id, v.color, fm.colorOpen == f)
	default:
		return nil
	}
	if f.disabled {
		e.Dim(0.5)
	}
	return e
}

// centred puts a control at its own size in the middle of its place.
func centred(e *zp.El) *zp.El {
	return zp.Row(e).Justify(zp.Center).Align(zp.Center)
}

// event handles an event from a field's control; it reports whether the
// controls need building again.
func (z *Zero) fieldEvent(e zp.Event) {
	fm := z.form
	if fm == nil {
		return
	}
	if s, ok := e.(zp.SelectionChanged); ok {
		if f := fm.byID[s.ID]; f != nil {
			if js := z.scriptsOn(); js != nil {
				js.userSelected(f.n, s.Anchor, s.Caret)
			}
		}
		return
	}
	if e, ok := e.(zp.FocusMoved); ok {
		f := fm.byID[e.ID]
		fm.focused = f
		if f != nil {
			z.setFocus(f.n, true)
		} else if z.focusEl != nil && fm.byNode[z.focusEl] != nil {
			z.setFocus(nil, false)
		}
		return
	}
	f := fm.byID[controlID(e)]
	if f == nil || f.disabled {
		return
	}
	v := fm.value(f)
	switch e.(type) {
	case zp.Toggled, zp.Click:
		// The page hears the click first, and may stop what it does.
		if !z.mouse(f.n, "click", z.px, z.py, zp.ButtonLeft, 0) {
			fm.gen++ // the control shows the value it had
			z.restyled()
			return
		}
		if z.form != fm {
			return // the page changed under it
		}
	}
	switch e := e.(type) {
	case zp.TextChanged:
		if !f.readOnly && v.text != e.Text {
			v.text = e.Text
			z.fieldChanged(f)
		}
		return // the field has it already
	case zp.Submit:
		if f.kind != fieldTextArea {
			z.submit(f, nil)
		}
		return
	case zp.Toggled:
		v.checked = e.On
	case zp.Selected:
		switch {
		case f.kind == fieldRadio:
			fm.pick(f)
		case f.multiple:
			v.chosen[e.Value] = !v.chosen[e.Value]
		default:
			v.choice = e.Value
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
		case fieldSubmit:
			z.submit(f, f)
			return
		case fieldReset:
			fm.reset(f.form)
		}
	}
	switch e.(type) {
	case zp.Toggled, zp.Selected, zp.ValueChanged, zp.ColorChanged:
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
	if !z.submitting(f.form, submitter) {
		return // the page handles it
	}
	z.submitNow(f, submitter)
}

// submitNow submits without asking the page (form.submit()).
func (z *Zero) submitNow(f, submitter *zfield) {
	if z.form == nil || z.sandboxed("allow-forms") {
		return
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
	u, post, ok := z.form.submission(f, submitter)
	if !ok {
		return
	}
	link := u.String()
	target := f.form.Attr("target")
	if submitter != nil && submitter.n != nil && submitter.n.HasAttr("formtarget") {
		target = submitter.n.Attr("formtarget")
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
	switch t := strings.ToLower(strings.TrimSpace(target)); t {
	case "", "_self":
	case "_blank":
		z.follow(link, true) // a new window (asked of the app, without the body)
		return
	default:
		x := z.targetEngine(target)
		if x == nil {
			z.follow(link, true) // no window of that name: a new one
			return
		}
		if x != z {
			x.submitFrom(u, post, z.pageURL(), z.activated())
			return
		}
	}
	if z.navFire(navEv{kind: "push", url: link, user: z.activated(), form: true}) != "" {
		return // (cancelled, or the page took it)
	}
	z.mu.Lock()
	if e, ok := z.hist.Current(); ok {
		e.ScrollY = z.scrollY
	}
	z.hist.Push(link)
	z.mu.Unlock()
	z.navigate(u, "", false, navOpts{post: post, from: z.pageURL(), user: z.activated()})
}

// submitFrom takes another window's form submission (its target is this
// frame).
func (z *Zero) submitFrom(u *url.URL, post *formPost, from *url.URL, user bool) {
	z.mu.Lock()
	if e, ok := z.hist.Current(); ok {
		e.ScrollY = z.scrollY
	}
	z.hist.Push(u.String())
	z.mu.Unlock()
	z.navigate(u, "", false, navOpts{post: post, from: from, user: user})
}

// pageClick handles a click on the page that a control doesn't take: a
// <button> or a button the page styled, a <label>.
func (z *Zero) pageClick(n *dom.Node) bool {
	if d := summaryDetails(n); d != nil {
		toggleDetails(d)
		z.restyled()
		return true
	}
	if b := z.popoverInvoker(n); b != nil {
		if e := z.scriptsOn(); e != nil && e.popInvoke(b) {
			return true
		}
	}
	fm := z.form
	if fm == nil {
		return false
	}
	for x := element(n); x != nil && x.Type == dom.ElementNode; x = dom.FlatParentElement(x) {
		if f := fm.byNode[x]; f != nil && !f.disabled {
			switch f.kind {
			case fieldCheck, fieldRadio:
				if z.page != nil && z.page.Controls[f.n] != 0 {
					return false // its control has the click
				}
				if f.kind == fieldCheck {
					v := fm.value(f)
					v.checked = !v.checked
				} else {
					fm.pick(f)
				}
				z.fieldChanged(f)
				fm.gen++
				z.restyled()
				return true
			case fieldSubmit:
				z.submit(f, f)
				return true
			case fieldReset:
				fm.reset(f.form)
				fm.gen++
				z.restyled()
				return true
			}
			return false
		}
		if x.Is(atom.Label) {
			return z.labelClick(x)
		}
	}
	return false
}

// labelClick acts on the control a label is for: ticks it, picks it, or
// gives it the focus.
func (z *Zero) labelClick(l *dom.Node) bool {
	fm := z.form
	var f *zfield
	if id := l.Attr("for"); id != "" {
		f = fm.byNode[z.cur.dom.ByID(id)]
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
		v := fm.value(f)
		v.checked = !v.checked
	case fieldRadio:
		fm.pick(f)
	case fieldSubmit:
		z.submit(f, f)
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
		z.form.zoom = k
		ctls = z.form.controls(pt, z.page)
	}
	ctls = append(ctls, z.frameControls(pt)...)
	for i := range ctls {
		c := &ctls[i]
		c.X, c.Y, c.W, c.H = c.X*k, c.Y*k, c.W*k, c.H*k
	}
	if z.form != nil {
		if bar, ok := z.findBar(t); ok { // the browser's: not zoomed
			bar.X, bar.Y = z.laidW*k-bar.W-8, z.scrollY*k+8
			ctls = append(ctls, bar)
		}
	}
	return ctls, gen
}

// ControlsGen counts changes to the controls (the page's and its frames').
func (z *Zero) ControlsGen() uint64 {
	if th := z.th; th != nil {
		th.frameMu.Lock()
		defer th.frameMu.Unlock()
		if th.latest != nil {
			return th.latest.ctlGen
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
	return g + z.frameMoves + z.zoomGen.Load()
}

// ControlsOffset is how far the page is scrolled.
func (z *Zero) ControlsOffset() (x, y float32) {
	if th := z.th; th != nil {
		th.frameMu.Lock()
		defer th.frameMu.Unlock()
		if th.latest != nil {
			return 0, th.latest.scrollY
		}
		return 0, 0
	}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	return 0, z.scrollY * k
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
		z.frameFocus = fr
		return fr.child.ControlKey(id, e)
	}
	f := z.fieldOf(id)
	if f == nil {
		return false
	}
	// The page hears the key first, at its field (keydown and keypress,
	// or keyup), and may keep it from the control: a search box's Enter
	// in a textarea, an autocomplete's arrows, Escape.
	if z.focusEl != f.n {
		z.setFocus(f.n, true)
	}
	fm := z.form
	if !z.keyEvent(e) {
		if z.form != nil {
			z.form.gen++ // the control shows what the page made of it
		}
		return true
	}
	if z.form != fm {
		return true // the page went on (it submitted, or navigated): the control's gone
	}
	if !e.Pressed || e.Key != zp.KeyTab || e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) != 0 {
		return false
	}
	if !z.tab(e.Mods&zp.ModShift != 0) {
		return false
	}
	if z.form.focusReq == "" {
		z.form.focusReq = zp.WebFocusView // a link: the view has the focus
	}
	return true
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
	e := z.scriptsOn()
	if e == nil || !e.domDirty || z.cur == nil {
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
