package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Delete and Backspace around empty lines, and by words, as recorded from
// Chrome with real keys.
func TestDeleteAtEmptyLines(t *testing.T) {
	const paras = "<p>a</p><p><br></p><p>b</p>"
	for _, c := range []struct {
		html, at string
		key      zp.Key
		mods     zp.Mods
		want     string
	}{
		{"<ul><li>item1<br><br></li><li>item2</li></ul>", "0,0,0,5", zp.KeyDelete, 0, "<ul><li>item1<br></li><li>item2</li></ul>"},
		{"a<br><br>b", "0,1", zp.KeyDelete, 0, "a<br>b"},
		{"a<br><br>b", "3,0", zp.KeyBackspace, 0, "a<br>b"},
		{"a<br><br>b", "2", zp.KeyDelete, 0, "a<br>b"},
		{"a<br><br>b", "2", zp.KeyBackspace, 0, "a<br>b"},
		{paras, "0,0,1", zp.KeyDelete, 0, "<p>a</p><p>b</p>"},
		{paras, "2,0,0", zp.KeyBackspace, 0, "<p>a</p><p>b</p>"},
		{paras, "1,0", zp.KeyDelete, 0, "<p>a</p><p>b</p>"},
		{paras, "1,0", zp.KeyBackspace, 0, "<p>a</p><p>b</p>"},
		{"a<br><br>b", "0,1", zp.KeyDelete, zp.ModCtrl, "a<br>b"},
		{paras, "2,0,0", zp.KeyBackspace, zp.ModCtrl, "<p>a</p><p>b</p>"},
		{"ab<br>c", "2,1", zp.KeyBackspace, 0, "ab<br><br>"}, // (the last line stays, empty)
		{"ab<br>c", "2,0", zp.KeyDelete, 0, "ab<br><br>"},
		{"ab<br><b>c</b>", "2,0,1", zp.KeyBackspace, 0, "ab<br><br>"},
		{"ab<br><br>", "2", zp.KeyBackspace, 0, "ab<br>"},
		{"<p>one</p><p>two</p>", "1,0,0", zp.KeyBackspace, zp.ModCtrl, "<p>onetwo</p>"},
		{"<p>one</p><p>two</p>", "0,0,3", zp.KeyDelete, zp.ModCtrl, "<p>onetwo</p>"},
		{"<p>one,|two</p>", "0,0,8", zp.KeyBackspace, zp.ModCtrl, "<p>one,|</p>"},
	} {
		z := scripted(t, onePage(`<!doctype html><body><div id=e contenteditable>`+c.html+`</div><script>function put(){var x=e,p=[].slice.call(arguments);while(p.length>1)x=x.childNodes[p.shift()];e.focus();getSelection().collapse(x,p[0])}</script>`), "https://e.com/")
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		eval(t, z, "put("+c.at+")")
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		z.Key(zp.WebKey{Key: c.key, Mods: c.mods, Pressed: true})
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		if got := eval(t, z, "e.innerHTML"); got != c.want {
			t.Errorf("%s at %s, key %v %v: %s, want %s", c.html, c.at, c.key, c.mods, got, c.want)
		}
	}
}
