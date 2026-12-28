package web

// The devtools' Network panel: the tab's requests in a table, and, of
// the one picked, what was sent, what came and when.

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	zp "github.com/undefinedopcode/zeropoint"
)

// devNet is the Network panel's state.
type devNet struct {
	table  zp.Table
	filter zp.FilterState
	kind   string  // the types shown ("": all; else netKinds' key)
	past   bool    // earlier pages' requests are shown too
	part   string  // what's shown of the one picked: headers, sent, body, times, messages
	ratio  float32 // the table's share of the height
	reqs   []NetEntry
	seq    uint64
	of     *Zero
	shown  []*NetEntry // the table's rows
}

// netKinds are the types of request that can be shown alone.
var netKinds = []struct{ key, label, types string }{
	{"", "All", ""},
	{"xhr", "Fetch/XHR", "fetch xhr"},
	{"doc", "Doc", "document frame"},
	{"js", "JS", "script"},
	{"css", "CSS", "style"},
	{"img", "Img", "image"},
	{"media", "Media", "media font"},
	{"ws", "WS", "websocket"},
	{"bad", "Failed", ""},
}

// devTextMax is the most of a body shown (all of it's in a saved trace).
const devTextMax = 256 << 10

func newDevNet(id string) devNet {
	n := devNet{part: "headers", ratio: 0.5}
	n.filter.ID = id + ".net.filter"
	n.table = zp.Table{ID: id + ".net", RowH: 24, Columns: []zp.Column{
		{Key: "name", Title: "Name", Width: 180, Fill: true, Sortable: true},
		{Key: "status", Title: "Status", Width: 72, Sortable: true},
		{Key: "type", Title: "Type", Width: 76, Sortable: true},
		{Key: "size", Title: "Size", Width: 74, Numeric: true, Sortable: true},
		{Key: "time", Title: "Time", Width: 70, Numeric: true, Sortable: true},
		{Key: "when", Title: "Waterfall", Width: 120, Sortable: true},
	}}
	return n
}

// netEvent updates the Network panel from ev, if it's one of its.
func (d *DevTools) netEvent(z *Zero, ev zp.Event) bool {
	n, id := &d.net, d.ID+".net"
	if n.filter.Event(ev) {
		return true
	}
	if te, ok := n.table.Event(ev); ok {
		n.table.Apply(te)
		return true
	}
	switch e := ev.(type) {
	case zp.Selected:
		switch e.ID {
		case id + ".kind":
			n.kind = e.Value
			return true
		case id + ".part":
			n.part = e.Value
			return true
		}
	case zp.Toggled:
		if e.ID == id+".past" {
			n.past = e.On
			return true
		}
	case zp.SplitChanged:
		if e.ID == id+".split" {
			n.ratio = e.Ratio
			return true
		}
	case zp.Click:
		switch e.ID {
		case id + ".clear":
			if z != nil {
				z.ClearRequests()
			}
			return true
		case id + ".done":
			n.table.Selected, n.table.Cursor = nil, ""
			return true
		case id + ".copyurl", id + ".copycurl", id + ".copybody":
			en := n.picked()
			if en == nil || d.Copy == nil {
				return true
			}
			switch e.ID {
			case id + ".copyurl":
				d.Copy(en.URL)
			case id + ".copycurl":
				d.Copy(curlOf(en))
			default:
				d.Copy(string(en.Body))
			}
			return true
		}
	}
	return false
}

// picked is the request picked, if there's one.
func (n *devNet) picked() *NetEntry {
	for i := range n.reqs {
		if n.table.Selected[strconv.FormatUint(n.reqs[i].ID, 10)] {
			return &n.reqs[i]
		}
	}
	return nil
}

// update brings the rows up to date with z's requests.
func (n *devNet) update(z *Zero) {
	if seq := z.RequestsSeq(); seq != n.seq || n.of != z || n.reqs == nil {
		n.seq, n.of, n.reqs = seq, z, z.Requests()
	}
	page, types := z.NetPage(), ""
	for _, k := range netKinds {
		if k.key == n.kind {
			types = k.types
		}
	}
	n.shown = nil // (the last table's rows have theirs)
	for i := range n.reqs {
		en := &n.reqs[i]
		switch {
		case !n.past && en.Page != page,
			n.kind == "bad" && !en.Failed(),
			types != "" && !slices.Contains(strings.Fields(types), en.Type),
			n.filter.Active() && !n.filter.Matches(en.URL, en.Method, strconv.Itoa(en.Status), en.Type, en.ContentType, en.Err):
			continue
		}
		n.shown = append(n.shown, en)
	}
	by := func(a, b *NetEntry) int { return a.Start.Compare(b.Start) }
	switch n.table.Sort {
	case "name":
		by = func(a, b *NetEntry) int { return cmp.Compare(netName(a.URL), netName(b.URL)) }
	case "status":
		by = func(a, b *NetEntry) int { return cmp.Compare(a.Status, b.Status) }
	case "type":
		by = func(a, b *NetEntry) int { return cmp.Compare(a.Type, b.Type) }
	case "size":
		by = func(a, b *NetEntry) int { return cmp.Compare(a.Size, b.Size) }
	case "time":
		by = func(a, b *NetEntry) int { return cmp.Compare(netTook(a), netTook(b)) }
	}
	slices.SortStableFunc(n.shown, func(a, b *NetEntry) int {
		if n.table.Desc {
			a, b = b, a
		}
		return by(a, b)
	})
	n.table.Keys = make([]string, len(n.shown))
	for i, en := range n.shown {
		n.table.Keys[i] = strconv.FormatUint(en.ID, 10)
	}
}

// netTook is how long a request took (so far, if it's not done).
func netTook(e *NetEntry) time.Duration {
	if e.End.IsZero() {
		return time.Since(e.Start)
	}
	return e.End.Sub(e.Start)
}

// netName is a URL's last part, as a request's called.
func netName(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	name := strings.TrimSuffix(u.Path, "/")
	name = name[strings.LastIndexByte(name, '/')+1:]
	if name == "" {
		name = u.Host
	}
	if u.RawQuery != "" {
		name += "?" + u.RawQuery
	}
	return name
}

func netStatus(e *NetEntry) string {
	switch {
	case e.Blocked:
		return "blocked"
	case e.Err == "cancelled":
		return "cancelled"
	case e.Err != "":
		return "failed"
	case e.Status == 0:
		return "pending"
	}
	return strconv.Itoa(e.Status)
}

func netSize(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1e6:
		return fmt.Sprintf("%.1f kB", float64(n)/1e3)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

func netTime(d time.Duration) string {
	if d < 10*time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}

// netPanel is the Network panel.
func (d *DevTools) netPanel(t *zp.Theme, z *Zero) *zp.El {
	n, id := &d.net, d.ID+".net"
	if z == nil {
		return zp.Col(zp.Text("No page.").Fg(t.TextDim).Padding(8)).Grow(1)
	}
	n.update(z)
	opts := make([]zp.Option, len(netKinds))
	for i, k := range netKinds {
		opts[i] = zp.Option{Value: k.key, Label: k.label}
	}
	bar := zp.Row(zp.Select(t, id+".kind", opts, n.kind).Shrink(0),
		zp.Chip(t, zp.ChipSpec{ID: id + ".past", Label: "Earlier pages", Toggle: true, On: n.past}).ID(id+".past"),
		zp.FilterField(t, &n.filter, "Filter"), zp.Spacer(),
		zp.Button(t, id+".clear", "Clear").Tooltip("Forget the requests so far")).
		Gap(6).Align(zp.Center).Padding(4, 8).Shrink(0).Wrap()

	shown := n.shown
	var from, to time.Time
	var wire, size int64
	failed, blocked := 0, 0
	now := time.Now()
	for _, en := range shown {
		end := en.End
		if end.IsZero() {
			end = now
		}
		if from.IsZero() || en.Start.Before(from) {
			from = en.Start
		}
		if end.After(to) {
			to = end
		}
		wire, size = wire+en.Wire, size+en.Size
		if en.Blocked {
			blocked++
		} else if en.Failed() {
			failed++
		}
	}
	span := max(to.Sub(from), time.Millisecond)
	n.table.Cell = func(row, col int) *zp.El {
		en := shown[row]
		fg := t.Text
		if en.Blocked || en.Err == "cancelled" {
			fg = t.TextDim
		} else if en.Failed() {
			fg = t.Danger
		}
		text := func(s string) *zp.El { return zp.Text(s).Size(t.FontSize - 1).Fg(fg).Ellipsis() }
		switch col {
		case 0:
			return text(netName(en.URL)).Tooltip(en.Method + " " + en.URL)
		case 1:
			return text(netStatus(en))
		case 2:
			return text(en.Type).Fg(t.TextDim)
		case 3:
			if en.Cached {
				return text("cache").Fg(t.TextDim)
			}
			return text(netSize(cmp.Or(en.Wire, en.Size)))
		case 4:
			return text(netTime(netTook(en)))
		}
		return netBar(t, en, from, span, now)
	}
	table := zp.DataTable(t, &n.table).Grow(1).H(zp.Px(0))

	sum := fmt.Sprintf("%d requests · %s came, %s decoded", len(shown), netSize(wire), netSize(size))
	if len(shown) > 0 {
		sum += " · " + netTime(span)
	}
	if failed > 0 {
		sum += fmt.Sprintf(" · %d failed", failed)
	}
	if blocked > 0 {
		sum += fmt.Sprintf(" · %d blocked", blocked)
	}
	foot := zp.Row(zp.Text(sum).Size(t.FontSize-2).Fg(t.TextDim).Ellipsis()).Padding(3, 8).Shrink(0)
	list := zp.Col(bar, table, foot).Grow(1).MinH(zp.Px(0))
	en := n.picked()
	if en == nil {
		return list
	}
	return zp.Split(t, id+".split", true, n.ratio, list, d.netDetail(t, en)).Grow(1).MinH(zp.Px(0))
}

// netBar is a request's bar in the waterfall: waiting, then its answer
// coming.
func netBar(t *zp.Theme, en *NetEntry, from time.Time, span time.Duration, now time.Time) *zp.El {
	pct := func(d time.Duration) float32 { return float32(max(0, d)) / float32(span) * 100 }
	end := en.End
	if end.IsZero() {
		end = now
	}
	head := en.Head
	if head.IsZero() || head.After(end) {
		head = end
	}
	c := t.Accent
	if en.Failed() {
		c = t.Danger
	}
	return zp.Row(
		zp.Row().W(zp.Pct(pct(en.Start.Sub(from)))).Shrink(1),
		zp.Row().W(zp.Pct(pct(head.Sub(en.Start)))).H(zp.Px(8)).Bg(c.WithAlpha(0.35)).Shrink(1),
		zp.Row().W(zp.Pct(pct(end.Sub(head)))).MinW(zp.Px(2)).H(zp.Px(8)).Bg(c).Shrink(0),
	).Align(zp.Center).W(zp.Pct(100)).H(zp.Pct(100)).Clip()
}

// netDetail is what's known of the request picked.
func (d *DevTools) netDetail(t *zp.Theme, en *NetEntry) *zp.El {
	n, id := &d.net, d.ID+".net"
	opts := []zp.Option{{Value: "headers", Label: "Headers"}}
	if len(en.Sent) > 0 {
		opts = append(opts, zp.Option{Value: "sent", Label: "Payload"})
	}
	if en.Type == "websocket" {
		opts = append(opts, zp.Option{Value: "messages", Label: "Messages"})
	} else {
		opts = append(opts, zp.Option{Value: "body", Label: "Response"})
	}
	opts = append(opts, zp.Option{Value: "times", Label: "Timing"})
	part := n.part
	if !slices.ContainsFunc(opts, func(o zp.Option) bool { return o.Value == part }) {
		part = "headers"
	}
	bar := zp.Row(zp.Segmented(t, id+".part", opts, part).Shrink(0), zp.Spacer()).Gap(6).Align(zp.Center).Padding(4, 8).Shrink(0).Wrap()
	if d.Copy != nil {
		bar.Kids(zp.Button(t, id+".copyurl", "Copy URL"), zp.Button(t, id+".copycurl", "Copy as cURL").Tooltip("With its cookies: take care where it goes"))
		if part == "body" && len(en.Body) > 0 && utf8.Valid(en.Body) {
			bar.Kids(zp.Button(t, id+".copybody", "Copy response"))
		}
	}
	bar.Kids(zp.IconButton(t, id+".done", zp.IconClose).Tooltip("Close the request"))

	var body *zp.El
	key := id + "." + part + "." + strconv.FormatUint(en.ID, 10)
	lines := func(kids ...*zp.El) *zp.El {
		return zp.Scroll(kids...).Grow(1).H(zp.Px(0)).SelectableText().ID(key)
	}
	code := func(s string) *zp.El { return zp.CodeView(t, key, s).Grow(1).H(zp.Px(0)) }
	switch part {
	case "sent":
		s := devText(en.Sent, en.RequestHeader.Get("Content-Type"))
		if en.SentCut {
			s += "\n… (more, not kept)"
		}
		body = code(s)
	case "body":
		switch {
		case len(en.Body) > 0:
			s := devText(en.Body, en.ContentType)
			if en.Cut {
				s += "\n… (more, not kept)"
			}
			body = code(s)
		case en.Kept && !en.End.IsZero(), en.Err != "":
			body = lines(devNote(t, "It has no body."))
		case en.Kept:
			body = lines(devNote(t, "Nothing yet."))
		default:
			body = lines(devNote(t, "Not kept: it came before the developer tools were open. Reload the page to see what comes."))
		}
	case "times":
		body = lines(netTimes(t, en)...)
	case "messages":
		var rows []*zp.El
		for i, m := range en.Messages {
			mark, fg := "↓", t.Text
			if m.Out {
				mark, fg = "↑", t.Accent
			}
			s := string(m.Data)
			if m.Binary {
				s = fmt.Sprintf("(binary, %s) %s", netSize(int64(m.Size)), hex.EncodeToString(m.Data[:min(len(m.Data), 64)]))
			} else if m.Size > len(m.Data) {
				s += "…"
			}
			rows = append(rows, devPair(t, m.Time.Format("15:04:05.000")+" "+mark, s, fg).Key(strconv.Itoa(en.MsgCount-len(en.Messages)+i)))
		}
		if len(rows) == 0 {
			rows = append(rows, devNote(t, fmt.Sprintf("%d messages, none of them kept: they're kept while the developer tools are open.", en.MsgCount)))
		}
		body = lines(rows...).FollowEnd()
	default:
		body = lines(netHeads(t, en)...)
	}
	return zp.Col(bar, body).Grow(1).MinH(zp.Px(0))
}

func devNote(t *zp.Theme, s string) *zp.El {
	return zp.Text(s).Fg(t.TextDim).Wrap().Padding(8)
}

// devPair is a name and its value, which selects.
func devPair(t *zp.Theme, k, v string, fg zp.Color) *zp.El {
	return zp.Row(
		zp.RichText(t, "", zp.Span{Text: k}).Fg(t.TextDim).Size(t.FontSize-1).Shrink(0).MaxW(zp.Pct(45)),
		zp.RichText(t, "", zp.Span{Text: v}).Fg(fg).Mono().Size(t.FontSize-1).Wrap().Grow(1).MinW(zp.Px(0)),
	).Gap(8).Padding(2, 8).Shrink(0)
}

func devHead(t *zp.Theme, s string) *zp.El {
	return zp.Text(s).Bold().Size(t.FontSize-1).Padding(8, 8, 3, 8).Shrink(0)
}

func netHeads(t *zp.Theme, en *NetEntry) []*zp.El {
	pair := func(k, v string) *zp.El { return devPair(t, k, v, t.Text) }
	out := []*zp.El{devHead(t, "General"), pair("URL", en.URL), pair("Method", en.Method)}
	status := netStatus(en)
	if en.Status != 0 {
		status += " " + http.StatusText(en.Status)
	}
	out = append(out, pair("Status", status))
	if en.Err != "" {
		out = append(out, devPair(t, "Error", en.Err, t.Danger))
	}
	from := ""
	switch {
	case en.Worker:
		from = "a service worker"
	case en.Cached:
		from = "the cache"
	}
	for _, p := range [][2]string{{"Protocol", en.Proto}, {"Mode", en.Mode}, {"Answered by", from}, {"In", en.Frame}} {
		if p[1] != "" {
			out = append(out, pair(p[0], p[1]))
		}
	}
	add := func(title string, h http.Header) {
		if len(h) == 0 {
			return
		}
		out = append(out, devHead(t, title))
		keys := make([]string, 0, len(h))
		for k := range h {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			for _, v := range h[k] {
				out = append(out, pair(k, v))
			}
		}
	}
	for _, r := range en.Redirects {
		add(fmt.Sprintf("Redirect: %d from %s", r.Status, r.URL), r.Header)
	}
	add("Response headers", en.Header)
	add("Request headers", en.RequestHeader)
	return out
}

func netTimes(t *zp.Theme, en *NetEntry) []*zp.El {
	out := []*zp.El{devPair(t, "Started", en.Start.Format("15:04:05.000"), t.Text)}
	tm, total := harTimings(en)
	for _, p := range [][2]string{{"blocked", "Waiting for a turn"}, {"dns", "Name lookup"}, {"connect", "Connecting"}, {"ssl", "of it, TLS"},
		{"send", "Sending"}, {"wait", "Waiting for the answer"}, {"receive", "Receiving"}} {
		v, _ := tm[p[0]].(float64)
		if v < 0 {
			continue
		}
		out = append(out, zp.Row(
			zp.Text(p[1]).Fg(t.TextDim).Size(t.FontSize-1).W(zp.Px(150)).Shrink(0),
			zp.Text(fmt.Sprintf("%.1f ms", v)).Mono().Size(t.FontSize-1).W(zp.Px(84)).Shrink(0),
			zp.Row(zp.Row().W(zp.Pct(float32(v/max(total, 0.001)*100))).H(zp.Px(8)).Bg(t.Accent)).Grow(1).MinW(zp.Px(0)).Clip(),
		).Gap(8).Align(zp.Center).Padding(2, 8).Shrink(0))
	}
	if en.End.IsZero() {
		return append(out, devNote(t, "It isn't done yet."))
	}
	return append(out, devPair(t, "In all", fmt.Sprintf("%.1f ms", total), t.Text))
}

// devText is a body to show: JSON laid out, and what isn't text in hex.
func devText(b []byte, ctype string) string {
	if !utf8.Valid(b) {
		if utf8.Valid(b[:max(0, len(b)-3)]) { // (cut inside a character)
			return strings.ToValidUTF8(string(b), "")
		}
		return hex.Dump(b[:min(len(b), 4<<10)])
	}
	if strings.Contains(ctype, "json") && len(b) <= devTextMax {
		var out bytes.Buffer
		if json.Indent(&out, b, "", "  ") == nil {
			return out.String()
		}
	}
	if len(b) > devTextMax {
		return strings.ToValidUTF8(string(b[:devTextMax]), "") + "\n… (the rest is in a saved trace)"
	}
	return string(b)
}

// curlOf is a command that makes the request again.
func curlOf(en *NetEntry) string {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	out := []string{"curl " + q(en.URL)}
	if en.Method != http.MethodGet {
		out = append(out, "-X "+q(en.Method))
	}
	keys := make([]string, 0, len(en.RequestHeader))
	for k := range en.RequestHeader {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		for _, v := range en.RequestHeader[k] {
			out = append(out, "-H "+q(k+": "+v))
		}
	}
	if len(en.Sent) > 0 && utf8.Valid(en.Sent) {
		out = append(out, "--data-raw "+q(string(en.Sent)))
	}
	return strings.Join(append(out, "--compressed"), " \\\n  ")
}
