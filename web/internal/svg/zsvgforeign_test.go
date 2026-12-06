package svg

import "testing"

// A <switch> draws its first child that passes (a foreignObject, drawn
// by the page, is one: then nothing here); elements that don't pass
// aren't drawn.
func TestSwitch(t *testing.T) {
	red, none := [4]byte{255, 0, 0, 255}, [4]byte{}
	for _, c := range []struct {
		name, body string
		want       [4]byte
	}{
		{"first that passes", `<switch><rect width="10" height="10" fill="red" requiredExtensions="http://example.com/x"/><rect width="10" height="10" fill="red"/><rect width="10" height="10" fill="blue"/></switch>`, red},
		{"a foreignObject, not the fallback", `<switch><foreignObject width="10" height="10" requiredExtensions="http://www.w3.org/1999/xhtml"><div/></foreignObject><rect width="10" height="10" fill="red"/></switch>`, none},
		{"no extension: the fallback", `<switch><foreignObject width="10" height="10" requiredExtensions="http://example.com/x"/><rect width="10" height="10" fill="red"/></switch>`, red},
		{"another language", `<rect width="10" height="10" fill="red" systemLanguage="fr"/>`, none},
		{"English", `<rect width="10" height="10" fill="red" systemLanguage="fr, en-GB"/>`, red},
		{"empty requiredExtensions", `<rect width="10" height="10" fill="red" requiredExtensions=""/>`, none},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := pixel(render(t, c.body, 20, 20, nil), 20, 5, 5); got != c.want {
				t.Errorf("%v, want %v", got, c.want)
			}
		})
	}
}
