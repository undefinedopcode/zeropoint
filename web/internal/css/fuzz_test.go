package css

import "testing"

func FuzzParse(f *testing.F) {
	for _, s := range []string{"a{color:red}", "@media (width > 1px) { a { b: c } }", "a { & > b { c: d } }",
		":is(:has(> a), b) {}", "@font-face { unicode-range: U+0-7F, U+4??; }", "@keyframes k { from { x: 1 } }",
		"a{", "/*", "url(", "\\", "@layer a { @layer b { } }", "u+a{}"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		Parse(s, Options{})
		ParseSelectorString(s)
		ParseDecls(s)
	})
}
