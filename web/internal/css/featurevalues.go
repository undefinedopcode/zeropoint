package css

import "strings"

// FeatureValues is an @font-feature-values rule: names for the numbers
// font-variant-alternates' functions take, of fonts of its families.
type FeatureValues struct {
	Families []string
	// Blocks are its feature value blocks, by their kind (swash,
	// styleset…).
	Blocks map[string][]FeatureValue
	Media  []MediaList
	Layer  int
}

// FeatureValue is a name and its numbers.
type FeatureValue struct {
	Name string
	Nums []int
}

// FeatureKinds are the feature value blocks there are, in the order a
// rule's written in, and how many numbers a name in each may have (0:
// any).
var FeatureKinds = []struct {
	Name string
	Most int
}{{"annotation", 1}, {"ornaments", 1}, {"stylistic", 1}, {"swash", 1}, {"character-variant", 2}, {"styleset", 0}}

// FontFamilies are the families an @font-feature-values' prelude
// names: any but the generic ones.
func FontFamilies(pre []Token) ([]string, bool) {
	var out []string
	for _, part := range SplitTop(pre, Comma) {
		part = TrimWS(part)
		if len(part) == 1 && part[0].Kind == String {
			out = append(out, part[0].Value)
			continue
		}
		var words []string
		for _, t := range part {
			switch t.Kind {
			case Whitespace:
			case Ident:
				words = append(words, t.Value)
			default:
				return nil, false
			}
		}
		if len(words) == 0 {
			return nil, false
		}
		if len(words) == 1 {
			switch strings.ToLower(words[0]) {
			case "serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui", "math", "inherit", "initial", "unset",
				"default", "revert", "revert-layer", "revert-rule", "-webkit-body", "-webkit-standard":
				return nil, false
			}
		}
		out = append(out, strings.Join(words, " "))
	}
	return out, len(out) > 0
}

// featureValues reads an @font-feature-values rule (false: it's none).
func featureValues(pre, body []Token) (FeatureValues, bool) {
	fams, ok := FontFamilies(pre)
	if !ok {
		return FeatureValues{}, false
	}
	f := FeatureValues{Families: fams, Blocks: map[string][]FeatureValue{}}
	for i := 0; i < len(body); {
		if k := body[i].Kind; k == Whitespace || k == Semicolon {
			i++
			continue
		}
		if body[i].Kind != AtKeyword {
			// (a declaration, font-display's, or nothing)
			end, isBlock := prelude(body, i)
			if i = end + 1; isBlock {
				_, i = Block(body, end)
			}
			continue
		}
		end, isBlock := prelude(body, i+1)
		if !isBlock {
			i = end + 1
			continue
		}
		in, next := Block(body, end)
		kind := strings.ToLower(body[i].Value)
		for _, k := range FeatureKinds {
			if k.Name != kind || len(TrimWS(body[i+1:end])) > 0 {
				continue
			}
			for _, d := range SplitTop(in, Semicolon) {
				if v, ok := numbersNamed(TrimWS(d), k.Most); ok {
					f.Blocks[kind] = PutFeature(f.Blocks[kind], v)
				}
			}
		}
		i = next
	}
	return f, true
}

// PutFeature is vs with v, in place of one of its name.
func PutFeature(vs []FeatureValue, v FeatureValue) []FeatureValue {
	for i := range vs {
		if vs[i].Name == v.Name {
			vs[i] = v
			return vs
		}
	}
	return append(vs, v)
}

func numbersNamed(d []Token, most int) (FeatureValue, bool) {
	if len(d) < 2 || d[0].Kind != Ident {
		return FeatureValue{}, false
	}
	v, rest := FeatureValue{Name: d[0].Value}, TrimWS(d[1:])
	if rest[0].Kind != Colon {
		return v, false
	}
	for _, t := range rest[1:] {
		switch {
		case t.Kind == Whitespace:
		case t.Kind == Number && t.Int && t.Num >= 0:
			v.Nums = append(v.Nums, int(t.Num))
		default:
			return v, false
		}
	}
	return v, len(v.Nums) > 0 && (most == 0 || len(v.Nums) <= most)
}

// ParseFeatureValues reads the text of an @font-feature-values rule.
func ParseFeatureValues(text string) (FeatureValues, bool) {
	sh := Parse(text, Options{})
	if len(sh.FeatureValues) != 1 {
		return FeatureValues{}, false
	}
	return sh.FeatureValues[0], true
}
