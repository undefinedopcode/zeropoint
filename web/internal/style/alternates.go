package style

import (
	"fmt"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// font-variant-alternates' functions, whose names @font-feature-values
// rules give numbers.

// alternateKinds are its values, in the order they're written in, and
// how many names each function takes (0: any; -1: it's a word).
var alternateKinds = []struct {
	name string
	most int
}{{"stylistic", 1}, {"historical-forms", -1}, {"styleset", 0}, {"character-variant", 0}, {"swash", 1}, {"ornaments", 1}, {"annotation", 1}}

// alternatesValue reads a font-variant-alternates ("" for normal).
func alternatesValue(v []css.Token) (string, bool) {
	ws := words(v)
	if len(ws) == 1 && kw(ws[0]) == "normal" {
		return "", true
	}
	got := make([]string, len(alternateKinds))
	for _, w := range ws {
		i := slices.IndexFunc(alternateKinds, func(k struct {
			name string
			most int
		}) bool {
			return strings.EqualFold(w[0].Value, k.name) && (k.most < 0) == (w[0].Kind == css.Ident) && w[0].Kind != css.String
		})
		if i < 0 || got[i] != "" {
			return "", false
		}
		if alternateKinds[i].most < 0 {
			got[i] = alternateKinds[i].name
			continue
		}
		in, end := css.Block(w, 0)
		if w[0].Kind != css.Function || end != len(w) {
			return "", false
		}
		var names []string
		for _, p := range css.SplitTop(in, css.Comma) {
			n, ok := customIdent(css.TrimWS(p))
			if !ok {
				return "", false
			}
			names = append(names, css.Serialize([]css.Token{{Kind: css.Ident, Value: n}}))
		}
		if len(names) == 0 || alternateKinds[i].most > 0 && len(names) > alternateKinds[i].most {
			return "", false
		}
		got[i] = alternateKinds[i].name + "(" + strings.Join(names, ", ") + ")"
	}
	got = slices.DeleteFunc(got, func(s string) bool { return s == "" })
	return strings.Join(got, " "), len(got) > 0
}

// addFeatureValues takes in an @font-feature-values rule: a name said
// again is the later one's.
func (st *Styler) addFeatureValues(f css.FeatureValues) {
	if st.featureValues == nil {
		st.featureValues = map[string]map[string][]css.FeatureValue{}
	}
	for _, fam := range f.Families {
		fam = strings.ToLower(fam)
		if st.featureValues[fam] == nil {
			st.featureValues[fam] = map[string][]css.FeatureValue{}
		}
		for kind, vs := range f.Blocks {
			for _, v := range vs {
				st.featureValues[fam][kind] = css.PutFeature(st.featureValues[fam][kind], v)
			}
		}
	}
}

// namedFeatures are the OpenType features font-variant-alternates'
// functions turn on in f, as "tag value" pairs: those its families' rules
// have names for.
func (st *Styler) namedFeatures(f *Font) string {
	if len(st.featureValues) == 0 {
		return ""
	}
	var of map[string][]css.FeatureValue
	for _, fam := range f.Families {
		if of = st.featureValues[strings.ToLower(strings.Trim(fam, `"`))]; of != nil {
			break
		}
	}
	if of == nil {
		return ""
	}
	var out []string
	add := func(tag string, v int) { out = append(out, fmt.Sprint(tag, " ", v)) }
	for _, w := range words(css.Tokenize(f.Alternates)) {
		if w[0].Kind != css.Function {
			continue
		}
		in, _ := css.Block(w, 0)
		for _, p := range css.SplitTop(in, css.Comma) {
			p = css.TrimWS(p)
			i := slices.IndexFunc(of[w[0].Value], func(v css.FeatureValue) bool { return len(p) == 1 && v.Name == p[0].Value })
			if i < 0 {
				continue
			}
			nums := of[w[0].Value][i].Nums
			switch w[0].Value {
			case "stylistic":
				add("salt", nums[0])
			case "swash":
				add("swsh", nums[0])
				add("cswh", nums[0])
			case "ornaments":
				add("ornm", nums[0])
			case "annotation":
				add("nalt", nums[0])
			case "styleset":
				for _, n := range nums {
					if n >= 1 && n <= 20 {
						add(fmt.Sprintf("ss%02d", n), 1)
					}
				}
			case "character-variant":
				v := 1
				if len(nums) > 1 {
					v = nums[1]
				}
				if nums[0] >= 1 && nums[0] <= 99 {
					add(fmt.Sprintf("cv%02d", nums[0]), v)
				}
			}
		}
	}
	return strings.Join(out, ",")
}

// FamiliesText is a list of families as a rule writes it.
func FamiliesText(fams []string) string {
	out := make([]string, len(fams))
	for i, n := range fams {
		if out[i] = n; Generic(n) || !bareFamily(n) || strings.HasPrefix(n, "--") {
			out[i] = quote(n)
		}
	}
	return strings.Join(out, ", ")
}
