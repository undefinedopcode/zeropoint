package web

// Reflected content attributes (HTML's "Reflecting content attributes in
// IDL attributes"): which IDL attributes of which interfaces reflect
// which content attributes, and how, from the elements' definitions in
// the HTML Standard; and what getting and setting each kind does. The
// engines put accessors for these on their interfaces' prototypes.

import (
	"math"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

type reflKind uint8

const (
	rString      reflKind = iota
	rStringNull           // [LegacyNullToEmptyString] DOMString
	rStringOrNil          // DOMString?: null when absent, null removes it
	rURL                  // USVString holding a URL, resolved on getting
	rFormURL              // ... the document's URL if absent or empty
	rBool
	rEnum         // DOMString limited to only known values
	rEnumOrNil    // DOMString? limited to only known values
	rLong         // long
	rLongNonNeg   // long limited to only non-negative numbers
	rULong        // unsigned long
	rULongPos     // unsigned long limited to only positive numbers
	rULongPosFall // ... with fallback
	rClamped      // clamped unsigned long
	rDouble
	rDoublePos // double limited to only positive numbers
	rTokens    // DOMTokenList (put on by the engine)
	rMeter     // a <meter>'s numbers, kept in order as the standard has
	rProgress  // a <progress>'s value, at most its max
	rCustom    // the engine's own accessor stays
)

type reflEnum struct {
	states  map[string]string // ASCII-lowercased value → canonical keyword
	missing string            // what an absent attribute gives
	invalid string            // what an unknown value gives
	// missingNil and invalidNil: no state, null (for a nullable one).
	missingNil, invalidNil bool
}

type reflAttr struct {
	prop, attr string
	kind       reflKind
	def        int64 // integers' default
	min, max   int64 // clamped's range
	defF       float64
	enum       *reflEnum
}

// reflSpecs are each interface's reflected attributes, in short:
// "prop[=attr][:kind[(args)]]" separated by space. The attribute is the
// property lowercased (an ARIA one's after "aria-") unless given. Kinds:
// (none) string, sN null as the empty string, sn nullable, u URL, uf a
// URL that's the document's when absent or empty, b boolean, l(D) long,
// ln(D) long limited to non-negative, ul(D) unsigned long, up(D) limited
// to positive, upf(D) positive with fallback, cl(D,min,max) clamped,
// d(D) double, dp(D) double limited to positive, tl DOMTokenList,
// meter, progress, c the engine's own. e(keywords;missing;invalid) and en(...)
// (nullable) are enumerated: keywords separated by |, "~" for the empty
// string, "a>b" a non-canonical keyword a for b; a missing or invalid
// default left out is no state (the empty string), "!" no state as null;
// with one default given it's both. $RP, $CORS and $ENC are the
// referrer policy, CORS settings and form encoding enumerations.
var reflSpecs = map[string]string{
	"HTMLElement": `title lang dir:e(ltr|rtl|auto) accessKey autofocus:b inert:b
		enterKeyHint:e(enter|done|go|next|previous|search|send) inputMode:e(none|text|tel|url|email|numeric|decimal|search)`,
	"HTMLAnchorElement": `href:u target download ping rel hreflang type referrerPolicy:$RP coords charset name rev shape hrefTranslate`,
	"HTMLAreaElement":   `href:u alt coords shape target download ping rel referrerPolicy:$RP hreflang type noHref:b`,
	"HTMLAudioElement":  `src:u crossOrigin:$CORS autoplay:b loop:b controls:b defaultMuted=muted:b controlsList:tl disableRemotePlayback:b loading:e(lazy|eager;eager)`,
	"HTMLVideoElement": `src:u crossOrigin:$CORS autoplay:b loop:b controls:b defaultMuted=muted:b controlsList:tl disableRemotePlayback:b loading:e(lazy|eager;eager)
		width:ul height:ul poster:u playsInline:b`,
	"HTMLBaseElement":      `href:c target`,
	"HTMLBodyElement":      `text:sN link:sN vLink:sN aLink:sN bgColor:sN background`,
	"HTMLBRElement":        `clear`,
	"HTMLButtonElement":    `disabled:b formAction:uf formEnctype:e($ENC;;application/x-www-form-urlencoded) formMethod:e(get|post|dialog;;get) formNoValidate:b formTarget name type:e(submit|reset|button;submit) value:c`,
	"HTMLDataElement":      `value`,
	"HTMLDetailsElement":   `open:b name`,
	"HTMLDialogElement":    `open:b`,
	"HTMLDirectoryElement": `compact:b`,
	"HTMLDivElement":       `align`,
	"HTMLDListElement":     `compact:b`,
	"HTMLEmbedElement":     `src:u type width height align name`,
	"HTMLFieldSetElement":  `disabled:b name`,
	"HTMLFontElement":      `color:sN face size`,
	"HTMLFormElement": `acceptCharset=accept-charset autocomplete:e(on|off;on) enctype:e($ENC;application/x-www-form-urlencoded)
		encoding=enctype:e($ENC;application/x-www-form-urlencoded) method:e(get|post|dialog;get) name noValidate:b target rel`,
	"HTMLFrameElement":    `name scrolling src:u frameBorder longDesc:u noResize:b marginHeight:sN marginWidth:sN`,
	"HTMLFrameSetElement": `cols rows`,
	"HTMLHeadingElement":  `align`,
	"HTMLHRElement":       `align color noShade:b size width`,
	"HTMLHtmlElement":     `version`,
	"HTMLIFrameElement": `src:u csp allowPaymentRequest:b srcdoc name allow allowFullscreen:b width height referrerPolicy:$RP loading:e(lazy|eager;eager)
		align scrolling frameBorder longDesc:u marginHeight:sN marginWidth:sN`,
	"HTMLImageElement": `alt src:u srcset sizes crossOrigin:$CORS useMap isMap:b referrerPolicy:$RP decoding:e(sync|async|auto;auto) fetchPriority:e(high|low|auto;auto)
		loading:e(lazy|eager;eager) name lowsrc:u align hspace:ul vspace:ul longDesc:u border:sN`,
	// (formmethod's dialog is the form's own: an input's is invalid as
	// browsers have it.)
	"HTMLInputElement": `accept alt autocomplete dirName disabled:b formAction:uf formEnctype:e($ENC;;application/x-www-form-urlencoded) formMethod:e(get|post;;get)
		formNoValidate:b formTarget max maxLength:ln(-1) min minLength:ln(-1) multiple:b name pattern placeholder readOnly:b required:b
		size:up(20) src:u step switch:b align useMap
		type:e(hidden|text|search|tel|url|email|password|date|month|week|time|datetime-local|number|range|color|checkbox|radio|file|submit|image|reset|button;text)`,
	"HTMLLabelElement":  `htmlFor=for`,
	"HTMLLegendElement": `align`,
	"HTMLLIElement":     `value:l(0) type`,
	"HTMLLinkElement": `blocking:tl href:u crossOrigin:$CORS rel media integrity hreflang type sizes:tl referrerPolicy:$RP charset rev target fetchPriority:e(high|low|auto;auto)
		imageSrcset imageSizes as:e(fetch|audio|document|embed|font|image|manifest|object|report|script|sharedworker|style|track|video|worker|xslt)`,
	"HTMLMapElement": `name`,
	"HTMLMarqueeElement": `behavior:e(scroll|slide|alternate;scroll) bgColor direction:e(up|right|down|left;left) height hspace:ul
		scrollAmount:ul(6) scrollDelay:ul(85) trueSpeed:b vspace:ul width`,
	"HTMLMenuElement":      `compact:b`,
	"HTMLMetaElement":      `name httpEquiv=http-equiv content media scheme`,
	"HTMLMeterElement":     `value:meter min:meter max:meter low:meter high:meter optimum:meter`,
	"HTMLModElement":       `cite:u dateTime`,
	"HTMLObjectElement":    `data:u type name useMap width height align archive code declare:b hspace:ul standby vspace:ul codeBase:u codeType border:sN`,
	"HTMLOListElement":     `reversed:b start:l(1) type compact:b`,
	"HTMLOptGroupElement":  `disabled:b label`,
	"HTMLOptionElement":    `disabled:b`,
	"HTMLOutputElement":    `htmlFor=for:tl name`,
	"HTMLParagraphElement": `align`,
	"HTMLParamElement":     `name value type valueType`,
	"HTMLPreElement":       `width:l(0)`,
	"HTMLProgressElement":  `value:progress max:dp(1)`,
	"HTMLQuoteElement":     `cite:u`,
	"HTMLTemplateElement": `shadowRootMode:e(open|closed;) shadowRootSlotAssignment:e(named|manual;named) shadowRootDelegatesFocus:b shadowRootClonable:b shadowRootSerializable:b
		shadowRootCustomElementRegistry`,
	"HTMLScriptElement":       `blocking:tl src:u type noModule:b charset defer:b crossOrigin:$CORS integrity event htmlFor=for referrerPolicy:$RP fetchPriority:e(high|low|auto;auto)`,
	"HTMLSelectElement":       `autocomplete disabled:b multiple:b name required:b size:ul(0)`,
	"HTMLSlotElement":         `name`,
	"HTMLSourceElement":       `src:u type srcset sizes media width:ul height:ul`,
	"HTMLStyleElement":        `blocking:tl media type`,
	"HTMLTableCaptionElement": `align`,
	"HTMLTableCellElement": `colSpan:cl(1,1,1000) rowSpan:cl(1,0,65534) headers scope:e(row|col|rowgroup|colgroup) abbr
		align axis height width ch=char chOff=charoff noWrap:b vAlign bgColor:sN`,
	"HTMLTableColElement":     `span:cl(1,1,1000) align ch=char chOff=charoff vAlign width`,
	"HTMLTableElement":        `align border frame rules summary width bgColor:sN cellPadding:sN cellSpacing:sN`,
	"HTMLTableRowElement":     `align ch=char chOff=charoff vAlign bgColor:sN`,
	"HTMLTableSectionElement": `align ch=char chOff=charoff vAlign`,
	"HTMLTextAreaElement": `cols:upf(20) dirName disabled:b maxLength:ln(-1) minLength:ln(-1) name placeholder readOnly:b required:b
		rows:upf(2) wrap`,
	"HTMLTimeElement":  `dateTime`,
	"SVGAElement":      `download hreflang ping referrerPolicy:$RP rel relList=rel:tl type`,
	"SVGImageElement":  `crossOrigin:$CORS decoding:e(async|sync|auto;auto)`,
	"SVGScriptElement": `async:b type`,
	"SVGStyleElement":  `media title type`,
	"HTMLTrackElement": `kind:e(subtitles|captions|descriptions|chapters|metadata;subtitles;metadata) src:u srclang label default:b`,
	"HTMLUListElement": `compact:b type`,
	// ARIAMixin: the ARIA attributes, as nullable strings.
	"Element": `elementTiming role:sn ariaAtomic:sn ariaAutoComplete:sn ariaBrailleLabel:sn ariaBrailleRoleDescription:sn ariaBusy:sn
		ariaChecked:sn ariaColCount:sn ariaColIndex:sn ariaColIndexText:sn ariaColSpan:sn ariaCurrent:sn ariaDescription:sn
		ariaDisabled:sn ariaExpanded:sn ariaHasPopup:sn ariaHidden:sn ariaInvalid:sn ariaKeyShortcuts:sn ariaLabel:sn
		ariaLevel:sn ariaLive:sn ariaModal:sn ariaMultiLine:sn ariaMultiSelectable:sn ariaOrientation:sn ariaPlaceholder:sn
		ariaPosInSet:sn ariaPressed:sn ariaReadOnly:sn ariaRelevant:sn ariaRequired:sn ariaRoleDescription:sn ariaRowCount:sn
		ariaRowIndex:sn ariaRowIndexText:sn ariaRowSpan:sn ariaSelected:sn ariaSetSize:sn ariaSort:sn ariaValueMax:sn
		ariaValueMin:sn ariaValueNow:sn ariaValueText:sn`,
}

var reflMacros = strings.NewReplacer(
	"$RP", "e(~|no-referrer|no-referrer-when-downgrade|same-origin|origin|strict-origin|origin-when-cross-origin|strict-origin-when-cross-origin|unsafe-url)",
	"$CORS", "en(anonymous|use-credentials|~>anonymous;!;anonymous)",
	"$ENC", "application/x-www-form-urlencoded|multipart/form-data|text/plain",
)

// reflTable is reflSpecs parsed, by interface.
var reflTable = func() map[string][]*reflAttr {
	t := map[string][]*reflAttr{}
	for iface, spec := range reflSpecs {
		for _, f := range strings.Fields(reflMacros.Replace(spec)) {
			t[iface] = append(t[iface], parseRefl(f))
		}
	}
	return t
}()

func parseRefl(f string) *reflAttr {
	r := &reflAttr{}
	name, kind, _ := strings.Cut(f, ":")
	r.prop, r.attr, _ = strings.Cut(name, "=")
	if r.attr == "" {
		r.attr = strings.ToLower(r.prop)
		if len(r.prop) > 4 && strings.HasPrefix(r.prop, "aria") && r.prop[4] >= 'A' && r.prop[4] <= 'Z' {
			r.attr = "aria-" + r.attr[4:] // ariaValueNow: aria-valuenow
		}
	}
	kind, args, _ := strings.Cut(kind, "(")
	args = strings.TrimSuffix(args, ")")
	num := func(i int, d int64) int64 {
		if a := strings.Split(args, ","); i < len(a) && a[i] != "" {
			v, err := strconv.ParseInt(a[i], 10, 64)
			if err != nil {
				panic("reflSpecs: " + f)
			}
			return v
		}
		return d
	}
	switch kind {
	case "":
		r.kind = rString
	case "sN":
		r.kind = rStringNull
	case "sn":
		r.kind = rStringOrNil
	case "u":
		r.kind = rURL
	case "uf":
		r.kind = rFormURL
	case "b":
		r.kind = rBool
	case "l":
		r.kind, r.def = rLong, num(0, 0)
	case "ln":
		r.kind, r.def = rLongNonNeg, num(0, -1)
	case "ul":
		r.kind, r.def = rULong, num(0, 0)
	case "up":
		r.kind, r.def = rULongPos, num(0, 1)
	case "upf":
		r.kind, r.def = rULongPosFall, num(0, 1)
	case "cl":
		r.kind, r.def, r.min, r.max = rClamped, num(0, 0), num(1, 0), num(2, 0)
	case "d":
		r.kind, r.defF = rDouble, float64(num(0, 0))
	case "dp":
		r.kind, r.defF = rDoublePos, float64(num(0, 0))
	case "tl":
		r.kind = rTokens
	case "meter":
		r.kind = rMeter
	case "progress":
		r.kind = rProgress
	case "c":
		r.kind = rCustom
	case "e", "en":
		r.kind = rEnum
		if kind == "en" {
			r.kind = rEnumOrNil
		}
		parts := strings.Split(args, ";")
		en := &reflEnum{states: map[string]string{}}
		kw := func(s string) string {
			if s == "~" {
				return ""
			}
			return s
		}
		for _, k := range strings.Split(parts[0], "|") {
			from, to, alias := strings.Cut(k, ">")
			if !alias {
				to = from
			}
			en.states[asciiLower(kw(from))] = kw(to)
		}
		def := func(s string) (string, bool) {
			if s == "!" {
				return "", true
			}
			return kw(s), false
		}
		if len(parts) > 1 {
			en.missing, en.missingNil = def(parts[1])
			en.invalid, en.invalidNil = en.missing, en.missingNil
		}
		if len(parts) > 2 {
			en.invalid, en.invalidNil = def(parts[2])
		}
		r.enum = en
	default:
		panic("reflSpecs: " + f)
	}
	return r
}

// asciiLower lowercases A-Z only (as enumerated attributes' keywords
// match: a KELVIN SIGN is no k).
func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; 'A' <= c && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if 'A' <= b[j] && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

func isASCIISpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r' }

// parseHTMLInt is the rules for parsing integers: leading white space, a
// sign, and the digits up to the first that isn't one. Values too big
// for an int64 come out as ±MaxInt64 (out of every range that matters).
func parseHTMLInt(s string) (int64, bool) {
	i := 0
	for i < len(s) && isASCIISpace(s[i]) {
		i++
	}
	neg := false
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		neg = s[i] == '-'
		i++
	}
	if i >= len(s) || s[i] < '0' || s[i] > '9' {
		return 0, false
	}
	var v int64
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		if v < math.MaxInt64/10-1 {
			v = v*10 + int64(s[i]-'0')
		} else {
			v = math.MaxInt64
		}
	}
	if neg {
		v = -v
	}
	return v, true
}

// parseHTMLNonNeg is the rules for parsing non-negative integers.
func parseHTMLNonNeg(s string) (int64, bool) {
	v, ok := parseHTMLInt(s)
	if !ok || v < 0 {
		return 0, false
	}
	return v, true
}

// parseHTMLFloat is the rules for parsing floating-point number values:
// white space, a sign, digits, a fraction and an exponent, each as far as
// it goes; an error for no number, or one too big for a double.
func parseHTMLFloat(s string) (float64, bool) {
	i := 0
	for i < len(s) && isASCIISpace(s[i]) {
		i++
	}
	var b strings.Builder
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		if s[i] == '-' {
			b.WriteByte('-')
		}
		i++
	}
	digit := func(j int) bool { return j < len(s) && s[j] >= '0' && s[j] <= '9' }
	switch {
	case digit(i):
		for digit(i) {
			b.WriteByte(s[i])
			i++
		}
	case i < len(s) && s[i] == '.' && digit(i+1):
		b.WriteByte('0')
	default:
		return 0, false
	}
	if i < len(s) && s[i] == '.' && (digit(i+1) || i+1 < len(s) && (s[i+1] == 'e' || s[i+1] == 'E')) {
		i++ // a fraction, or "1.e2"
		if digit(i) {
			b.WriteByte('.')
		}
		for ; digit(i); i++ {
			b.WriteByte(s[i])
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		sign := ""
		if j < len(s) && (s[j] == '-' || s[j] == '+') {
			sign = s[j : j+1]
			j++
		}
		if digit(j) {
			b.WriteString("e" + sign)
			for ; digit(j); j++ {
				b.WriteByte(s[j])
			}
		}
	}
	v, err := strconv.ParseFloat(b.String(), 64)
	if err != nil && (math.IsInf(v, 0) || v == 0 && !strings.Contains(err.Error(), "range")) {
		return 0, false // too big, or not a number at all
	}
	if v == 0 {
		v = 0 // not -0
	}
	return v, true
}

const maxLong = math.MaxInt32

// reflGet is what getting r on n gives: a string, nil (null), a bool,
// an int64 or a float64. url resolves a URL as n's document does, and
// docURL is that document's URL.
func reflGet(r *reflAttr, n *dom.Node, url func(string) string, docURL func() string) any {
	v, ok := attrValue(n, r.attr)
	switch r.kind {
	case rString, rStringNull:
		return v
	case rStringOrNil:
		if !ok {
			return nil
		}
		return v
	case rURL:
		if !ok {
			return ""
		}
		return url(v)
	case rFormURL:
		if v == "" {
			return docURL()
		}
		return url(v)
	case rBool:
		return ok
	case rEnum, rEnumOrNil:
		en := r.enum
		if !ok {
			if en.missingNil {
				return nil
			}
			return en.missing
		}
		if k, ok := en.states[asciiLower(v)]; ok {
			return k
		}
		if en.invalidNil {
			return nil
		}
		return en.invalid
	case rLong:
		if i, ok := parseHTMLInt(v); ok && i >= math.MinInt32 && i <= maxLong {
			return i
		}
		return r.def
	case rLongNonNeg, rULong:
		if i, ok := parseHTMLNonNeg(v); ok && i <= maxLong {
			return i
		}
		return r.def
	case rULongPos, rULongPosFall:
		if i, ok := parseHTMLNonNeg(v); ok && i >= 1 && i <= maxLong {
			return i
		}
		return r.def
	case rClamped:
		i, ok := parseHTMLNonNeg(v)
		switch {
		case !ok:
			return r.def
		case i < r.min:
			return r.min
		case i > r.max:
			return r.max
		}
		return i
	case rDouble:
		if f, ok := parseHTMLFloat(v); ok {
			return f
		}
		return r.defF
	case rDoublePos:
		if f, ok := parseHTMLFloat(v); ok && f > 0 {
			return f
		}
		return r.defF
	case rMeter:
		return meterValue(n, r.prop)
	case rProgress:
		f, ok := parseHTMLFloat(v)
		if !ok || f < 0 {
			f = 0
		}
		max := 1.0
		if m, ok := parseHTMLFloat(n.Attr("max")); ok && m > 0 {
			max = m
		}
		return math.Min(f, max)
	}
	return nil
}

// meterValue is a <meter>'s min, max, value, low, high or optimum: each
// as its attribute has it, or its default, then kept in order.
func meterValue(n *dom.Node, which string) float64 {
	get := func(a string, d float64) float64 {
		if f, ok := parseHTMLFloat(n.Attr(a)); ok {
			return f
		}
		return d
	}
	clamp := func(v, lo, hi float64) float64 { return math.Max(lo, math.Min(v, hi)) }
	min := get("min", 0)
	max := math.Max(get("max", 1), min)
	switch which {
	case "min":
		return min
	case "max":
		return max
	case "value":
		return clamp(get("value", 0), min, max)
	case "low":
		return clamp(get("low", min), min, max)
	case "high":
		low := clamp(get("low", min), min, max)
		return clamp(get("high", max), low, max)
	}
	return clamp(get("optimum", (min+max)/2), min, max)
}

// reflIn is a value set to a reflected attribute, converted as its kind
// needs: str for strings, num for numbers (numStr the JavaScript text of
// it), truthy for booleans; nullish for null or undefined, null for null.
type reflIn struct {
	str           string
	num           float64
	numStr        func(float64) string
	truthy        bool
	null, nullish bool
}

// reflNeeds says what of a value setting r takes: 's' a string, 'n' a
// number, 'b' a boolean.
func reflNeeds(r *reflAttr) byte {
	switch r.kind {
	case rBool:
		return 'b'
	case rLong, rLongNonNeg, rULong, rULongPos, rULongPosFall, rClamped, rDouble, rDoublePos, rMeter, rProgress:
		return 'n'
	}
	return 's'
}

// reflSet sets r on n to v; it gives the name of the error to throw
// instead, if any ("IndexSizeError", or "TypeError" for a double that
// isn't finite).
func reflSet(r *reflAttr, n *dom.Node, v reflIn) string {
	setInt := func(i int64) { n.SetAttr(r.attr, strconv.FormatInt(i, 10)) }
	switch r.kind {
	case rString, rURL, rFormURL, rEnum, rTokens:
		n.SetAttr(r.attr, v.str)
	case rStringNull:
		if v.null {
			v.str = ""
		}
		n.SetAttr(r.attr, v.str)
	case rStringOrNil, rEnumOrNil:
		if v.nullish {
			n.RemoveAttr(r.attr)
		} else {
			n.SetAttr(r.attr, v.str)
		}
	case rBool:
		if v.truthy {
			n.SetAttr(r.attr, "")
		} else {
			n.RemoveAttr(r.attr)
		}
	case rLong:
		setInt(int64(toInt32(v.num)))
	case rLongNonNeg:
		i := int64(toInt32(v.num))
		if i < 0 {
			return "IndexSizeError"
		}
		setInt(i)
	case rULong, rClamped:
		i := int64(toUint32(v.num))
		if i > maxLong {
			i = r.def
		}
		setInt(i)
	case rULongPos:
		i := int64(toUint32(v.num))
		if i == 0 {
			return "IndexSizeError"
		}
		if i > maxLong {
			i = r.def
		}
		setInt(i)
	case rULongPosFall:
		i := int64(toUint32(v.num))
		if i < 1 || i > maxLong {
			i = r.def
		}
		setInt(i)
	case rDouble, rDoublePos, rMeter, rProgress:
		if math.IsNaN(v.num) || math.IsInf(v.num, 0) {
			return "TypeError"
		}
		if r.kind == rDoublePos && v.num <= 0 {
			return ""
		}
		n.SetAttr(r.attr, v.numStr(v.num))
	}
	return ""
}

// toInt32 and toUint32 are WebIDL's long and unsigned long conversions
// of a number (ECMAScript's ToInt32 and ToUint32).
func toUint32(f float64) uint32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	f = math.Mod(math.Trunc(f), 4294967296)
	if f < 0 {
		f += 4294967296
	}
	return uint32(f)
}

func toInt32(f float64) int32 { return int32(toUint32(f)) }

// docRefl are Document's attributes reflecting its html element's (dir)
// and its body element's (the colors) attributes.
var docRefl = []struct{ prop, iface, of string }{
	{"dir", "HTMLElement", "dir"}, {"fgColor", "HTMLBodyElement", "text"}, {"linkColor", "HTMLBodyElement", "link"},
	{"vlinkColor", "HTMLBodyElement", "vLink"}, {"alinkColor", "HTMLBodyElement", "aLink"}, {"bgColor", "HTMLBodyElement", "bgColor"},
}

func reflFind(iface, prop string) *reflAttr {
	for _, r := range reflTable[iface] {
		if r.prop == prop {
			return r
		}
	}
	return nil
}

// docReflTarget is the element a document's reflected attribute is on:
// its html element, or (for body) the body element if that is a <body>.
func docReflTarget(doc *dom.Node, body bool) *dom.Node {
	var root *dom.Node
	for c := doc.FirstChild; c != nil; c = c.Next {
		if c.Type == dom.ElementNode {
			root = c
			break
		}
	}
	if root == nil || root.Tag != "html" || root.Namespace != "" {
		return nil
	}
	if !body {
		return root
	}
	for c := root.FirstChild; c != nil; c = c.Next {
		if c.Type == dom.ElementNode && c.Namespace == "" && (c.Tag == "body" || c.Tag == "frameset") {
			if c.Tag == "body" {
				return c
			}
			return nil
		}
	}
	return nil
}
