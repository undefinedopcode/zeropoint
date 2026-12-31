package style

import (
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// more is Value for what computed.go's first switch doesn't serialise:
// the rest of the longhands, and the shorthands Chrome serialises from
// them.
func more(s *Style, p string, w, h float32, sized bool) (string, bool) {
	if get, ok := computedStrings[p]; ok {
		return orInitial(*get(s), p), true
	}
	if _, ok := saidSlot[p]; ok && !bgSaid[p] {
		v := orInitial(saidText(*s.slot(p)), p)
		if (p == "contain-intrinsic-width" || p == "contain-intrinsic-height") && s.ContentVisibility == "auto" && !strings.HasPrefix(v, "auto ") {
			v = "auto " + v // (it adds it)
		}
		return v, true
	}
	if v, ok := fontValueMore(s, p); ok {
		return v, true
	}
	if v, ok := transform3dValue(s, p, w, h, sized); ok {
		return v, true
	}
	if p == "zoom" {
		return zoomValue(s), true
	}
	if v, ok := scrollSnapValue(s, p); ok {
		return v, true
	}
	if v, ok := multicolValue(s, p); ok {
		return v, true
	}
	if v, ok := scrollbarValue(s, p); ok {
		return v, true
	}
	if v, ok := renderingValue(s, p); ok {
		return v, true
	}
	if v, ok := strokeValue(s, p); ok {
		return v, true
	}
	if v, ok := offsetValue(s, p); ok {
		return v, true
	}
	sides := [4]string{"top", "right", "bottom", "left"}
	corners := [4]string{"top-left", "top-right", "bottom-right", "bottom-left"}
	get := func(q string) string { v, _ := valueIn(s, q, w, h, sized); return v }
	if v, ok := saidShorthand(p, get); ok && p != "border-image" {
		return v, true
	}
	four := func(f func(i int) string) string { return sides4(f(0), f(1), f(2), f(3)) }

	switch p {
	// ------------------------------------------------------------ box --
	case "top", "right", "bottom", "left":
		for i, n := range sides {
			if n == p {
				return s.Inset[i].String(), true
			}
		}
	case "inset":
		return four(func(i int) string { return s.Inset[i].String() }), true
	case "margin":
		return four(func(i int) string { return get("margin-" + sides[i]) }), true
	case "padding":
		return four(func(i int) string { return get("padding-" + sides[i]) }), true
	case "width":
		return s.Width.String(), true
	case "height":
		return s.Height.String(), true
	case "min-width":
		return s.MinWidth.String(), true
	case "min-height":
		return s.MinHeight.String(), true
	case "max-width":
		return s.MaxWidth.String(), true
	case "max-height":
		return s.MaxHeight.String(), true
	case "aspect-ratio":
		if s.AspectRatioText != "" {
			return s.AspectRatioText, true
		}
		if s.AspectRatio <= 0 {
			return "auto", true
		}
		return fmtF(s.AspectRatio) + " / 1", true
	case "clear":
		return orInitial(s.Clear, p), true
	case "overflow":
		x, y := s.overflowAxis(0), s.overflowAxis(1)
		if x == y {
			return x, true
		}
		return x + " " + y, true
	case "text-overflow":
		if v, ok := strings.CutPrefix(s.TextOverflow, "\""); ok {
			return css.Serialize([]css.Token{{Kind: css.String, Value: v}}), true
		}
		return orInitial(s.TextOverflow, p), true
	case "-webkit-line-clamp":
		if s.LineClamp <= 0 {
			return "none", true
		}
		return strconv.Itoa(s.LineClamp), true
	case "object-fit":
		return orInitial(s.ObjectFit, p), true
	case "object-position":
		return twoLengths(s.PicturePlace()), true
	case "table-layout", "caption-side", "empty-cells", "direction", "unicode-bidi", "writing-mode", "hyphens",
		"word-break", "overflow-wrap", "pointer-events", "user-select", "resize", "appearance",
		"isolation", "overlay", "mix-blend-mode", "container-type", "content-visibility", "scroll-behavior",
		"text-align-last", "color-scheme", "flex-wrap", "grid-auto-flow", "text-underline-position", "contain":
		return orInitial(*strField(s, p), p), true

	// --------------------------------------------------------- borders --
	case "border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius":
		for i, n := range corners {
			if "border-"+n+"-radius" == p {
				return radius(s.Radius[i]), true
			}
		}
	case "border-image-source":
		return image(s.BorderImage), true
	case "border-image", "-webkit-border-image":
		if s.BorderImage == nil {
			return "none", true
		}
		return borderImageText(get, false), true
	case "border-radius":
		hs := four(func(i int) string { return s.Radius[i][0].String() })
		vs := four(func(i int) string { return s.Radius[i][1].String() })
		if hs == vs {
			return hs, true
		}
		return hs + " / " + vs, true
	case "border-width", "border-style", "border-color":
		part := strings.TrimPrefix(p, "border-")
		return four(func(i int) string { return get("border-" + sides[i] + "-" + part) }), true
	case "border-top", "border-right", "border-bottom", "border-left":
		return get(p+"-width") + " " + get(p+"-style") + " " + get(p+"-color"), true
	case "border":
		t := get("border-top")
		for _, n := range sides[1:] {
			if get("border-"+n) != t {
				return "", true
			}
		}
		return t, true
	case "outline-style":
		return orInitial(s.Outline.Style, p), true
	case "outline-width":
		return px(s.Outline.Width), true
	case "outline-color":
		return s.Outline.Color.String(), true
	case "outline-offset":
		return px(s.OutlineOffset), true
	case "grid-template":
		return gridTemplateText(get("grid-template-rows"), get("grid-template-columns"), get("grid-template-areas")), true
	case "grid":
		var vs []string
		for _, l := range []string{"grid-template-rows", "grid-template-columns", "grid-template-areas", "grid-auto-flow", "grid-auto-rows", "grid-auto-columns"} {
			vs = append(vs, get(l))
		}
		return strings.Join(vs, " / "), true
	case "outline":
		return get("outline-width") + " " + get("outline-style") + " " + get("outline-color"), true
	case "box-shadow":
		return shadows(s.BoxShadow, false), true

	// ------------------------------------------------------------ text --
	case "text-indent":
		return indentText(s.TextIndent.String(), s.IndentHangs, s.IndentEach), true
	case "word-spacing":
		if s.WordPct != (Length{}) {
			return s.WordPct.String(), true
		}
		return px(s.WordSpacing), true
	case "tab-size":
		if s.TabSizePx {
			return px(s.TabSize), true
		}
		return Num(float64(s.TabSize)), true
	case "text-shadow":
		return shadows(s.TextShadow, true), true
	case "text-decoration-style":
		return orInitial(s.TextDecoration.Style, p), true
	case "text-decoration-color":
		return s.TextDecoration.Color.String(), true
	case "text-decoration-inset":
		d := &s.TextDecoration
		switch a, b := d.Inset[0].String(), d.Inset[1].String(); {
		case d.InsetAuto:
			return "auto", true
		case a == b:
			return a, true
		default:
			return a + " " + b, true
		}
	case "text-decoration-thickness":
		if s.TextDecoration.FromFont {
			return "from-font", true
		}
		return s.TextDecoration.Thickness.String(), true
	case "text-decoration":
		c := get("text-decoration-color")
		if c == s.Color.String() { // (the text's)
			c = "currentcolor"
		}
		return decorationText(get("text-decoration-line"), get("text-decoration-thickness"), get("text-decoration-style"), c), true
	case "text-underline-offset":
		return s.TextUnderlineOffset.String(), true
	case "text-wrap":
		mode, sty := "wrap", orDef(s.TextWrapStyle, "auto")
		if s.TextWrap == "nowrap" {
			mode = "nowrap"
		}
		return textWrapText(mode, sty), true
	case "position-try":
		if o := orDef(s.PositionTryOrder, "normal"); o != "normal" {
			return o + " " + orDef(s.PositionTryFallbacks, "none"), true
		}
		return orDef(s.PositionTryFallbacks, "none"), true
	case "text-wrap-style":
		return orDef(s.TextWrapStyle, "auto"), true
	case "white-space":
		return whiteSpaceText(s.WhiteSpaceCollapse, s.TextWrap != "nowrap"), true
	case "font-stretch":
		if s.Font.Stretch == 0 {
			return "100%", true
		}
		return fmtF(s.Font.Stretch) + "%", true
	case "quotes":
		if s.Quotes == nil {
			return "auto", true
		}
		if len(s.Quotes) == 0 {
			return "none", true
		}
		q := make([]string, len(s.Quotes))
		for i, x := range s.Quotes {
			q[i] = quote(x)
		}
		return strings.Join(q, " "), true
	case "list-style-image":
		return image(s.ListStyleImage), true
	case "list-style":
		return get("list-style-position") + " " + get("list-style-image") + " " + get("list-style-type"), true
	case "accent-color":
		if s.AccentColor == nil {
			return "auto", true
		}
		return s.AccentColor.String(), true
	case "caret-color":
		if s.CaretColor == nil {
			return s.Color.String(), true
		}
		return s.CaretColor.String(), true
	case "-webkit-text-fill-color":
		if s.FillColor == nil {
			return s.Color.String(), true
		}
		return s.FillColor.String(), true
	case "content":
		if s.ContentNone {
			return "none", true
		}
		if v, ok := contentText(s.Content); ok {
			if s.ContentAlt != "" {
				v += " / " + s.ContentAlt
			}
			return v, true
		}
		return "normal", true
	case "counter-reset", "counter-increment", "counter-set":
		cs := map[string][]Counter{"counter-reset": s.CounterReset, "counter-increment": s.CounterIncrement, "counter-set": s.CounterSet}[p]
		if len(cs) == 0 {
			return "none", true
		}
		var out []string
		for _, c := range cs {
			out = append(out, c.Name+" "+strconv.Itoa(c.Value))
		}
		return strings.Join(out, " "), true

	// ----------------------------------------------- flex, grid, align --
	case "flex":
		return get("flex-grow") + " " + get("flex-shrink") + " " + get("flex-basis"), true
	case "flex-flow":
		return get("flex-direction") + " " + get("flex-wrap"), true
	case "flex-line-count":
		return strconv.Itoa(max(1, s.FlexLineCount)), true
	case "order":
		return strconv.Itoa(s.Order), true
	case "row-gap":
		return s.RowGap.String(), true
	case "column-gap":
		return s.ColumnGap.String(), true
	case "gap", "grid-gap":
		r, c := s.RowGap.String(), s.ColumnGap.String()
		if r == c {
			return r, true
		}
		return r + " " + c, true
	case "align-content", "align-self", "justify-items", "justify-self":
		return alignText(orInitial(*strField(s, p), p)), true
	case "place-items", "place-self", "place-content":
		part := strings.TrimPrefix(p, "place-")
		a, j := get("align-"+part), get("justify-"+part)
		if a == j {
			return a, true
		}
		return a + " " + j, true
	case "grid-template-columns":
		return toks(s.GridTemplateColumns, p), true
	case "grid-template-rows":
		return toks(s.GridTemplateRows, p), true
	case "grid-template-areas":
		if v, ok := canonical[p](s.GridTemplateAreas); ok {
			return v, true
		}
		return toks(s.GridTemplateAreas, p), true
	case "grid-auto-columns":
		return toks(s.GridAutoColumns, p), true
	case "grid-auto-rows":
		return toks(s.GridAutoRows, p), true
	case "grid-column-start":
		return toks(s.GridColumnStart, p), true
	case "grid-column-end":
		return toks(s.GridColumnEnd, p), true
	case "grid-row-start":
		return toks(s.GridRowStart, p), true
	case "grid-row-end":
		return toks(s.GridRowEnd, p), true
	case "grid-column", "grid-row":
		return gridLinesText(get(p+"-start"), get(p+"-end")), true
	case "grid-area":
		return gridLinesText(get("grid-row-start"), get("grid-column-start"), get("grid-row-end"), get("grid-column-end")), true
	case "touch-action":
		if s.TouchAction == "pan-x pan-y pinch-zoom" {
			return "manipulation", true
		}
		return orDefault(s.TouchAction, "auto"), true
	case "column-count":
		if s.ColumnCount <= 0 {
			return "auto", true
		}
		return strconv.Itoa(s.ColumnCount), true
	case "column-width":
		return s.ColumnWidth.String(), true
	case "columns":
		return ColumnsText(get("column-width"), get("column-count"), get("column-height")), true

	// --------------------------------------------------------- effects --
	case "transform":
		return transformValue(s, w, h, sized), true
	case "transform-origin":
		z := ""
		if s.TransformOriginZ != 0 {
			z = " " + px(s.TransformOriginZ)
		}
		if sized {
			return px(s.TransformOriginX.Resolve(w)) + " " + px(s.TransformOriginY.Resolve(h)) + z, true
		}
		return orLen(s.TransformOriginX, "50%") + " " + orLen(s.TransformOriginY, "50%") + z, true
	case "translate":
		return toks(s.Translate, p), true
	case "rotate":
		return toks(s.Rotate, p), true
	case "scale":
		return toks(s.Scale, p), true
	case "filter", "backdrop-filter":
		return unzoom(filterText(*filtersOf(s, p), false), s.EffectiveZoom()), true
	case "clip-path":
		return toks(s.ClipPath, p), true
	case "clip":
		return toks(s.Clip, p), true
	case "shape-outside":
		switch {
		case s.Outside == nil:
			return "none", true
		case s.Outside.Image != nil:
			return image(s.Outside.Image), true
		}
		return s.Outside.text, true
	case "shape-margin":
		if m := s.OutsideMargin; m.Kind == Fixed && m.expr == nil && !m.HasPct() {
			return px(m.Px), true
		}
		return orLen(s.OutsideMargin, "0px"), true
	case "shape-image-threshold":
		return Num(float64(s.OutsideAlpha)), true
	case "will-change":
		if !s.WillChange || s.WillChangeText == "" {
			return "auto", true
		}
		return s.WillChangeText, true

	// ------------------------------------------------------ background --
	case "background-image", "background-position-x", "background-position-y", "background-size",
		"background-repeat", "background-attachment", "background-origin", "background-clip":
		if v := s.SaidValue(p); v != "" {
			return v, true // (not one for each image: as said)
		}
		return layers(s.Background.Layers, strings.TrimPrefix(p, "background-"), p, s.Background.Clip), true
	case "background-position":
		x, y := commaList(get("background-position-x")), commaList(get("background-position-y"))
		var out []string
		for i := range max(len(x), len(y)) {
			out = append(out, x[i%len(x)]+" "+y[i%len(y)])
		}
		return strings.Join(out, ", "), true
	case "mask":
		return maskText(get)
	case "background":
		if n := len(s.Background.Layers); n > 1 {
			var lists [7][]string
			for i, p := range []string{"image", "repeat", "attachment", "position", "size", "origin", "clip"} {
				if lists[i] = commaList(get("background-" + p)); len(lists[i]) != n {
					return "", true
				}
			}
			var out []string
			for i := range n {
				at := func(l int) string { return lists[l][i] }
				t := at(0) + " " + at(1) + " " + at(2) + " " + at(3) + " / " + at(4) + " " + at(5) + " " + at(6)
				if i == n-1 {
					t = get("background-color") + " " + t
				}
				out = append(out, t)
			}
			return strings.Join(out, ", "), true
		}
		return get("background-color") + " " + get("background-image") + " " + get("background-repeat") + " " +
			get("background-attachment") + " " + get("background-position") + " / " + get("background-size") + " " +
			get("background-origin") + " " + get("background-clip"), true
	case "mask-image", "mask-position-x", "mask-position-y", "mask-size", "mask-repeat", "mask-origin", "mask-clip":
		if v := s.SaidValue(p); v != "" {
			return v, true
		}
		if len(s.Mask) == 0 && p != "mask-image" {
			return bgFirst(p), true
		}
		return layers(s.Mask, strings.TrimPrefix(p, "mask-"), p, ""), true

	// ---------------------------------------------- motion (as written) --
	case "transition-property", "transition-duration", "transition-timing-function", "transition-delay",
		"animation-name", "animation-duration", "animation-timing-function", "animation-delay",
		"animation-iteration-count", "animation-direction", "animation-fill-mode", "animation-play-state":
		v := timeList(motionField(&s.Motion, p), p)
		if t := s.SaidValue("animation-timeline"); p == "animation-duration" && (t == "" || t == "auto" || len(s.Motion.AnimationDuration) == 0) {
			// (auto is told only of what goes by another timeline)
			l := strings.Split(v, ", ")
			for i := range l {
				if l[i] == "auto" {
					l[i] = "0s"
				}
			}
			v = strings.Join(l, ", ")
		}
		return v, true
	case "transition":
		parts := []string{"transition-property", "transition-duration", "transition-timing-function", "transition-delay"}
		if s.SaidValue("transition-behavior") != "" {
			parts = append(parts, "transition-behavior")
		}
		return zip(get, parts, 0), true
	case "animation":
		for p, initial := range map[string]string{"animation-timeline": "auto", "animation-range-start": "normal", "animation-range-end": "normal"} {
			if v := s.SaidValue(p); v != "" && v != initial {
				return "", true // (it can't be said)
			}
		}
		get := func(p string) string {
			if p == "animation-duration" {
				return timeList(s.Motion.AnimationDuration, p) // (auto as it is, to be left out)
			}
			return get(p)
		}
		return zip(get, []string{"animation-duration", "animation-timing-function", "animation-delay", "animation-iteration-count",
			"animation-direction", "animation-fill-mode", "animation-play-state", "animation-name"}, 7), true
	}

	if v, ok := svgValue(s, p); ok {
		return v, true
	}
	return "", false
}

// strField is the Style's field for a keyword property kept as a string.
func strField(s *Style, p string) *string {
	switch p {
	case "table-layout":
		return &s.TableLayout
	case "caption-side":
		return &s.CaptionSide
	case "empty-cells":
		return &s.EmptyCells
	case "direction":
		return &s.Direction
	case "unicode-bidi":
		return &s.UnicodeBidi
	case "writing-mode":
		return &s.WritingMode
	case "hyphens":
		return &s.Hyphens
	case "word-break":
		return &s.WordBreak
	case "overflow-wrap":
		return &s.OverflowWrap
	case "pointer-events":
		return &s.PointerEvents
	case "user-select":
		return &s.UserSelect
	case "resize":
		return &s.Resize
	case "appearance":
		return &s.Appearance
	case "overlay":
		return &s.Overlay
	case "isolation":
		return &s.Isolation
	case "mix-blend-mode":
		return &s.MixBlendMode
	case "container-type":
		return &s.ContainerType
	case "content-visibility":
		return &s.ContentVisibility
	case "scroll-behavior":
		return &s.ScrollBehavior
	case "text-align-last":
		return &s.TextAlignLast
	case "color-scheme":
		return &s.ColorScheme
	case "flex-wrap":
		return &s.FlexWrap
	case "grid-auto-flow":
		return &s.GridAutoFlow
	case "text-underline-position":
		return &s.TextUnderlinePosition
	case "contain":
		return &s.Contain
	case "align-content":
		return &s.AlignContent
	case "align-self":
		return &s.AlignSelf
	case "justify-items":
		return &s.JustifyItems
	case "justify-self":
		return &s.JustifySelf
	}
	var none string
	return &none
}

func motionField(m *Motion, p string) []css.Token {
	return map[string][]css.Token{
		"transition-property": m.TransitionProperty, "transition-duration": m.TransitionDuration,
		"transition-timing-function": m.TransitionTimingFunction, "transition-delay": m.TransitionDelay,
		"animation-name": m.AnimationName, "animation-duration": m.AnimationDuration,
		"animation-timing-function": m.AnimationTimingFunction, "animation-delay": m.AnimationDelay,
		"animation-iteration-count": m.AnimationIterationCount, "animation-direction": m.AnimationDirection,
		"animation-fill-mode": m.AnimationFillMode, "animation-play-state": m.AnimationPlayState,
	}[p]
}

// initialOf is a property's initial value, as CSS text.
func initialOf(p string) string {
	if pr, ok := props[p]; ok {
		return strings.TrimSpace(css.Serialize(pr.initial))
	}
	return ""
}

// orInitial is v, or the property's initial value if it's unset.
func orInitial(v, p string) string {
	if v == "" {
		return initialOf(p)
	}
	return v
}

// orLen is a length, or def for an unset (zero) one.
func orLen(l Length, def string) string {
	if l == (Length{}) {
		return def
	}
	return l.String()
}

// toks is a value kept as tokens, or the property's initial value.
func toks(v []css.Token, p string) string {
	v = css.TrimWS(v)
	if len(v) == 0 {
		return initialOf(p)
	}
	return serial(v)
}

// serial is tokens as CSS text, without the space kept inside brackets:
// blur(1px), not blur( 1px).
func serial(v []css.Token) string {
	out := make([]css.Token, 0, len(v))
	for i, t := range v {
		if t.Kind == css.URL { // (written with quotes)
			out = append(out, css.Token{Kind: css.Function, Value: "url"}, css.Token{Kind: css.String, Value: t.Value}, css.Token{Kind: css.RParen})
			continue
		}
		if t.Kind == css.Whitespace {
			if len(out) > 0 && (out[len(out)-1].Kind == css.Function || out[len(out)-1].Kind == css.LParen) {
				continue
			}
			if i+1 < len(v) && v[i+1].Kind == css.RParen {
				continue
			}
		}
		out = append(out, t)
	}
	return strings.TrimSpace(css.Serialize(out))
}

// timeList is a comma-separated list kept as tokens, times in seconds as
// Chrome gives them.
func timeList(v []css.Token, p string) string {
	v = css.TrimWS(v)
	if len(v) == 0 {
		return initialOf(p)
	}
	var out []string
	for _, item := range css.SplitTop(v, css.Comma) {
		item = css.TrimWS(item)
		if len(item) == 1 && item[0].Kind == css.Dimension && item[0].Unit == "ms" {
			out = append(out, strconv.FormatFloat(item[0].Num/1000, 'f', -1, 64)+"s")
			continue
		}
		if strings.HasSuffix(p, "-timing-function") {
			out = append(out, easingText(item, true))
			continue
		}
		if p == "transition-property" {
			out = append(out, transitioned(item))
			continue
		}
		out = append(out, strings.TrimSpace(css.Serialize(item)))
	}
	return strings.Join(out, ", ")
}

// zip is a shorthand of lists, as Chrome gives it: each item's parts in
// order with what's initial left out (but a duration before a delay
// that isn't, and the part at keep when nothing's left), items separated
// by commas.
func zip(get func(string) string, parts []string, keep int) string {
	var lists [][]string
	n := 0
	for _, p := range parts {
		l := splitList(get(p))
		lists = append(lists, l)
	}
	n = len(lists[keep]) // (as many as it names)
	var items []string
	for i := range n {
		vals := make([]string, len(parts))
		show := make([]bool, len(parts))
		for k, l := range lists {
			vals[k] = l[i%len(l)]
			show[k] = vals[k] != initialOf(parts[k])
		}
		dur, delay := -1, -1
		for k, p := range parts {
			switch {
			case strings.HasSuffix(p, "-duration"):
				dur = k
			case strings.HasSuffix(p, "-delay"):
				delay = k
			}
		}
		if dur >= 0 && delay >= 0 && show[delay] {
			show[dur] = true // the first time is the duration
			if vals[dur] == "auto" {
				vals[dur] = "0s"
			}
		}
		if parts[keep] == "animation-name" && vals[keep] != "none" {
			// A name that would be read as one of the others comes after
			// that one.
			have := make([]bool, len(parts))
			for k := range parts {
				have[k] = k != keep && show[k]
			}
			if p := animationWord(css.Tokenize(vals[keep]), have); p >= 0 && p < keep {
				show[p] = true
			}
		}
		var w []string
		for k := range parts {
			if show[k] {
				w = append(w, vals[k])
			}
		}
		if w == nil {
			w = []string{vals[keep]}
		}
		items = append(items, strings.Join(w, " "))
	}
	return strings.Join(items, ", ")
}

// sides4 is four sides' values as a shorthand gives them: as few as say
// all four.
func sides4(t, r, b, l string) string {
	switch {
	case l != r:
		return t + " " + r + " " + b + " " + l
	case b != t:
		return t + " " + r + " " + b
	case r != t:
		return t + " " + r
	}
	return t
}

func radius(r [2]Length) string {
	if r[0] == r[1] {
		return r[0].String()
	}
	return r[0].String() + " " + r[1].String()
}

// shadows is box-shadow or text-shadow (no spread) as Chrome gives it:
// the colour first.
func shadows(ss []Shadow, text bool) string {
	if len(ss) == 0 {
		return "none"
	}
	var out []string
	for _, x := range ss {
		v := x.Color.String() + " " + px(x.X) + " " + px(x.Y) + " " + px(x.Blur)
		if !text {
			v += " " + px(x.Spread)
		}
		if x.Inset {
			v += " inset"
		}
		out = append(out, v)
	}
	return strings.Join(out, ", ")
}

func image(im *Image) string {
	switch {
	case im == nil:
		return "none"
	case im.text != "":
		return im.text
	case im.URL != "":
		return "url(" + quote(im.URL) + ")"
	case len(im.Gradient) > 0:
		return serial(im.Gradient)
	}
	return "none"
}

// layers is one of background's (or mask's) longhands, a value a layer.
func layers(ls []BgLayer, part, p, colourClip string) string {
	if len(ls) == 0 {
		if part == "clip" && colourClip != "" {
			return colourClip
		}
		if v, ok := bgInitial[p]; ok {
			return v
		}
		return orInitial("", p)
	}
	var out []string
	for i := range ls {
		l := &ls[i]
		var v string
		switch part {
		case "image":
			v = image(&l.Image)
		case "position-x":
			v = l.PosX.String()
		case "position-y":
			v = l.PosY.String()
		case "size":
			switch {
			case l.SizeKw != "":
				v = l.SizeKw
			case l.SizeH.Kind == Auto:
				v = l.SizeW.String()
				if l.SizeW.Kind != Auto {
					v += " auto"
				}
			default:
				v = l.SizeW.String() + " " + l.SizeH.String()
			}
		case "repeat":
			v = repeatText(orDef(l.RepeatX, "repeat"), orDef(l.RepeatY, "repeat"))
		case "attachment":
			v = orDef(l.Attachment, "scroll")
		case "origin":
			v = orDef(l.Origin, "padding-box")
		case "clip":
			v = orDef(l.Clip, "border-box")
		}
		out = append(out, v)
	}
	return strings.Join(out, ", ")
}

func orDef(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// transformValue is transform as Chrome gives it: none, or what its own
// functions make, as a matrix() (in px: percentages are of the border
// box, so 0 if it isn't sized).
func transformValue(s *Style, w, h float32, sized bool) string {
	own := s.Transforms[len(s.Transforms)-min(s.TransformOwn, len(s.Transforms)):]
	if len(own) == 0 {
		if v := css.TrimWS(s.Transform); len(v) > 0 && kw(v) != "none" {
			return serial(v) // one we don't model
		}
		return "none"
	}
	if !sized {
		w, h = 0, 0
	}
	return matrixValue(Matrix4(own, w, h))
}

func isIdent(v string) bool {
	if v == "" || v == "auto" || strings.ContainsAny(v, " /") {
		return false
	}
	_, err := strconv.Atoi(v)
	return err != nil
}

// gridLinesText is grid-row's or grid-column's value (start, end), or
// grid-area's (row start, column start, row end, column end). The later
// ones go while they're what leaving them out gives: auto, or (paired
// with a name) the same name.
func gridLinesText(v ...string) string {
	drop := func(last, pair string) bool {
		if isIdent(pair) {
			return last == pair
		}
		return last == "auto"
	}
	pair := map[int]int{4: 1, 3: 0, 2: 0} // how many there are: which the last goes by
	for n := len(v); n > 1 && drop(v[n-1], v[pair[n]]); n-- {
		v = v[:n-1]
	}
	return strings.Join(v, " / ")
}

// ComputedNames are the properties a computed style lists (its length and
// item()), in Chrome's order: alphabetical, -webkit- ones last.
func ComputedNames() []string {
	longhandsOnce.Do(func() {
		for n := range props {
			if _, ok := Value(&Style{}, n); ok && n != "page" { // (which Chrome leaves out)
				longhands = append(longhands, n)
			}
		}
		// (and the logical ones, as their physical sides' values)
		longhands = append(longhands, logicalLonghands()...)
		longhands = append(longhands, "inline-size", "block-size", "min-inline-size", "min-block-size", "max-inline-size", "max-block-size",
			"overflow-inline", "overflow-block", "overscroll-behavior-inline", "overscroll-behavior-block",
			"contain-intrinsic-inline-size", "contain-intrinsic-block-size")
		sort.Slice(longhands, func(i, j int) bool {
			wi, wj := strings.HasPrefix(longhands[i], "-"), strings.HasPrefix(longhands[j], "-")
			if wi != wj {
				return wj
			}
			return longhands[i] < longhands[j]
		})
	})
	return longhands
}

var (
	longhands     []string
	longhandsOnce sync.Once
)

// logicalLonghands are the logical sides' and corners' longhands (the
// styler maps them to physical ones as it expands declarations).
func logicalLonghands() []string {
	var out []string
	for _, side := range []string{"block-end", "block-start", "inline-end", "inline-start"} {
		out = append(out, "margin-"+side, "padding-"+side, "inset-"+side, "scroll-margin-"+side, "scroll-padding-"+side,
			"border-"+side+"-color", "border-"+side+"-style", "border-"+side+"-width")
	}
	return append(out, "corner-start-start-shape", "corner-start-end-shape", "corner-end-end-shape", "corner-end-start-shape", "border-start-start-radius", "border-start-end-radius", "border-end-end-radius", "border-end-start-radius")
}

// LogicalDir is what s's logical properties are mapped by: its direction,
// and "/" and its writing mode if that's vertical.
func (s *Style) LogicalDir() string {
	if wm := s.WritingMode; wm != "" && wm != "horizontal-tb" {
		return s.Direction + "/" + wm
	}
	return s.Direction
}

// Physical is the property p's value is read from: a logical longhand's
// physical side (by dir: LogicalDir's), an alias's
// property, or p itself.
func Physical(p, dir string) string {
	if _, ok := props[p]; ok {
		return p
	}
	if _, wm := splitDir(dir); wm != "" {
		if a, ok := verticalSizes[p]; ok {
			return a
		}
	}
	if a, ok := aliases[p]; ok && a != "" {
		p = a
		if _, ok := props[p]; ok {
			return p
		}
	}
	if _, ok := shorthands[p]; ok {
		return p
	}
	if ls := expand(p, css.Tokenize("initial"), dir); len(ls) == 1 {
		return ls[0].name
	}
	return p
}

// Names are the properties the styler takes, sorted: its longhands and
// shorthands, the logical longhands, and their aliases (but -moz- and
// -ms- ones, which Blink doesn't have).
func Names() []string {
	namesOnce.Do(func() {
		seen := map[string]bool{}
		add := func(n string) {
			if !seen[n] && !strings.HasPrefix(n, "-moz-") && !strings.HasPrefix(n, "-ms-") {
				seen[n] = true
				allNames = append(allNames, n)
			}
		}
		for n := range props {
			add(n)
		}
		for n := range shorthands {
			add(n)
		}
		for n := range aliases {
			add(n)
		}
		for _, n := range logicalLonghands() {
			add(n)
		}
		sort.Strings(allNames)
	})
	return allNames
}

var (
	allNames  []string
	namesOnce sync.Once
)

// contentText is generated content as getComputedStyle has it (false if
// there's none, or some that isn't written yet: images).
func contentText(items []ContentItem) (string, bool) {
	var out []string
	for _, it := range items {
		switch it.Kind {
		case "text":
			out = append(out, quote(it.Text))
		case "attr":
			out = append(out, "attr("+it.Name+")")
		case "counter", "counters":
			v := it.Kind + "(" + css.Serialize([]css.Token{{Kind: css.Ident, Value: it.Name}})
			if it.Kind == "counters" {
				v += ", " + quote(it.Text)
			}
			if it.Style != "" && it.Style != "decimal" {
				if strings.HasPrefix(it.Style, "symbols(") {
					v += ", " + it.Style
				} else {
					v += ", " + css.Serialize([]css.Token{{Kind: css.Ident, Value: it.Style}})
				}
			}
			out = append(out, v+")")
		case "open-quote", "close-quote", "no-open-quote", "no-close-quote":
			out = append(out, it.Kind)
		case "image":
			out = append(out, image(it.Image))
		default:
			return "", false
		}
	}
	return strings.Join(out, " "), len(out) > 0
}
