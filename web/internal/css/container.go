package css

import "strings"

// ContainerQuery is what an @container rule asks: of the nearest
// container called Name ("": any) that has the axes its features need.
type ContainerQuery struct {
	Name string
	Cond []Token // empty: only that there is one
	// Width, Height, Inline and Block are the axes asked about.
	Width, Height, Inline, Block bool
	// Style says it asks about custom properties.
	Style bool
	// Anchored says it asks about position fallbacks.
	Anchored bool
	// Bad is a query that isn't one: never true.
	Bad bool
}

// Tri is a truth value, or unknown (0).
type Tri int8

const (
	Unknown Tri = 0
	True    Tri = 1
	False   Tri = -1
)

// TriOf is b as a Tri.
func TriOf(b bool) Tri {
	if b {
		return True
	}
	return False
}

// parseContainer reads an @container rule's prelude.
func parseContainer(ts []Token) ContainerQuery {
	ts = TrimWS(ts)
	var q ContainerQuery
	if len(ts) > 0 && ts[0].Kind == Ident && !ts[0].IsIdent("not") {
		if ts[0].IsIdent("none") || ts[0].IsIdent("and") || ts[0].IsIdent("or") {
			return ContainerQuery{Bad: true}
		}
		q.Name = ts[0].Value
		ts = TrimWS(ts[1:])
	}
	q.Bad = len(ts) == 0 && q.Name == "" || len(SplitTop(ts, Comma)) > 1
	q.Cond = append([]Token(nil), ts...) // (not the whole sheet's)
	EvalCondition(q.Cond, func(fn string, inner []Token) Tri {
		if fn == "style" {
			q.Style = true
			return Unknown
		}
		q.Anchored = q.Anchored || strings.EqualFold(fn, "anchored")
		if fn != "" {
			return Unknown
		}
		f, _ := ParseFeature(inner)
		switch f.Name {
		case "width":
			q.Width = true
		case "height":
			q.Height = true
		case "inline-size":
			q.Inline = true
		case "block-size":
			q.Block = true
		case "aspect-ratio", "orientation":
			q.Width, q.Height = true, true
		}
		return Unknown
	})
	return q
}

// EvalCondition evaluates a condition: not, and, or and parentheses
// around what leaf says of a feature in parentheses (fn "") or a
// function (style(), its name in fn). What it can't read is unknown.
func EvalCondition(ts []Token, leaf func(fn string, inner []Token) Tri) Tri {
	ts = TrimWS(ts)
	if len(ts) == 0 {
		return Unknown
	}
	if ts[0].IsIdent("not") {
		// (of one thing in parentheses)
		depth := 0
		for _, t := range ts[1:] {
			switch t.Kind {
			case Function, LParen, LBracket:
				depth++
			case RParen, RBracket:
				depth--
			case Ident:
				if depth == 0 {
					return Unknown
				}
			}
		}
		return -EvalCondition(ts[1:], leaf)
	}
	var parts [][]Token
	op, start, depth := "", 0, 0
	for i, t := range ts {
		switch t.Kind {
		case Function, LParen, LBracket:
			depth++
		case RParen, RBracket:
			depth--
		case Ident:
			if depth == 0 && (t.IsIdent("and") || t.IsIdent("or")) {
				o := strings.ToLower(t.Value)
				if op != "" && op != o {
					return Unknown // (mixed without parentheses)
				}
				op = o
				parts = append(parts, ts[start:i])
				start = i + 1
			}
		}
	}
	if len(parts) > 0 {
		// (Kleene's: false and unknown is false, true or unknown true)
		v := EvalCondition(ts[start:], leaf)
		for _, p := range parts {
			if x := EvalCondition(p, leaf); op == "and" {
				v = min3(v, x)
			} else {
				v = -min3(-v, -x)
			}
		}
		return v
	}
	if ts[0].Kind != LParen && ts[0].Kind != Function {
		return Unknown
	}
	inner, next := Block(ts, 0)
	if len(TrimWS(ts[next:])) > 0 {
		return Unknown
	}
	inner = TrimWS(inner)
	nested := len(inner) > 0 && (inner[0].Kind == LParen || inner[0].IsIdent("not") ||
		inner[0].Kind == Function && isQueryFn(inner[0].Value))
	if ts[0].Kind == Function {
		fn := strings.ToLower(ts[0].Value)
		if !isQueryFn(fn) {
			return Unknown
		}
		if fn == "media" || fn == "supports" {
			return leaf(fn, inner) // (conditions of their own kinds)
		}
		if nested && inner[0].Kind != Function {
			return EvalCondition(inner, func(_ string, in []Token) Tri { return leaf(fn, in) })
		}
		return leaf(fn, inner)
	}
	if nested {
		return EvalCondition(inner, leaf)
	}
	return leaf("", inner)
}

func isQueryFn(s string) bool {
	return strings.EqualFold(s, "style") || strings.EqualFold(s, "media") || strings.EqualFold(s, "supports") || strings.EqualFold(s, "scroll-state") ||
		strings.EqualFold(s, "anchored")
}

// min3 is the least of two truth values (false, unknown, true).
func min3(a, b Tri) Tri {
	if a < b {
		return a
	}
	return b
}

// Feature is a query's feature: its name (min- and max- made into
// comparisons) and what it's compared with (nothing: whether it's any).
type Feature struct {
	Name string
	Cmps []Comparison
}

// Comparison is the feature Op Value.
type Comparison struct {
	Op    string // < <= > >= =
	Value []Token
}

// ParseFeature reads (name), (name: value) or a range.
func ParseFeature(ts []Token) (Feature, bool) {
	ts = TrimWS(ts)
	if len(ts) == 0 {
		return Feature{}, false
	}
	if ts[0].Kind == Ident {
		rest := TrimWS(ts[1:])
		name := ts[0].Value
		if !strings.HasPrefix(name, "--") {
			name = strings.ToLower(name)
		}
		if len(rest) == 0 {
			return Feature{Name: name}, true
		}
		if rest[0].Kind == Colon {
			op, v := "=", TrimWS(rest[1:])
			if n, ok := strings.CutPrefix(name, "min-"); ok {
				name, op = n, ">="
			} else if n, ok := strings.CutPrefix(name, "max-"); ok {
				name, op = n, "<="
			}
			return Feature{name, []Comparison{{op, v}}}, true
		}
	}
	var parts [][]Token
	var ops []string
	start, depth := 0, 0
	for i := 0; i < len(ts); i++ {
		switch t := ts[i]; {
		case t.Kind == Function || t.Kind == LParen:
			depth++
		case t.Kind == RParen:
			depth--
		case depth == 0 && (t.Is('<') || t.Is('>') || t.Is('=')):
			parts = append(parts, TrimWS(ts[start:i]))
			o := t.Value
			if o != "=" && i+1 < len(ts) && ts[i+1].Is('=') {
				o += "="
				i++
			}
			ops = append(ops, o)
			start = i + 1
		}
	}
	parts = append(parts, TrimWS(ts[start:]))
	flip := map[string]string{"<": ">", "<=": ">=", ">": "<", ">=": "<=", "=": "="}
	name := func(p []Token) string {
		if len(p) == 1 && p[0].Kind == Ident {
			return strings.ToLower(p[0].Value)
		}
		return ""
	}
	switch len(ops) {
	case 1:
		if n := name(parts[0]); n != "" {
			return Feature{n, []Comparison{{ops[0], parts[1]}}}, true
		}
		if n := name(parts[1]); n != "" {
			return Feature{n, []Comparison{{flip[ops[0]], parts[0]}}}, true
		}
	case 2:
		if n := name(parts[1]); n != "" && ops[0][0] == ops[1][0] && ops[0] != "=" {
			return Feature{n, []Comparison{{flip[ops[0]], parts[0]}, {ops[1], parts[2]}}}, true
		}
	}
	return Feature{}, false
}

// Compare is a op b.
func Compare(a float64, op string, b float64) bool {
	switch op {
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	case ">=":
		return a >= b
	}
	return a == b
}

// Ratio reads a ratio: a number, or two with a slash.
func Ratio(ts []Token) (float64, bool) { return mediaNumber("aspect-ratio", ts) }
