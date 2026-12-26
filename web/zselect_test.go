package web

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// TestSelectedness: which option is selected is each option's own, as
// options come, go and change, not found by its value.
func TestSelectedness(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>
<form id=f><select id=a name=a><option>x<option id=a2>x<option>y</select></form>
<select id=p><div><span><option selected>1</option></span></div><option selected>2</option><hr><datalist><option>no</datalist></select>
<select id=sc><button><selectedcontent></selectedcontent></button><option><b>one</b><script>window.ran = (window.ran || 0) + 1</script></option><option><i>two</i></option></select>`), "https://e.com/")
	for _, c := range []struct{ js, want string }{
		{`var $ = i => document.getElementById(i), a = $("a"), a2 = $("a2"), p = $("p"), s = $("sc"), c = s.querySelector("selectedcontent"); a.selectedIndex`, "0"},
		// Two of the same value, told apart.
		{`$("a2").selected = true; [a.selectedIndex, a.value, $("a2").matches(":checked"), a.options[0].matches(":checked")].join()`, "1,x,true,false"},
		{`a2.remove(); a.selectedIndex`, "0"},
		{`a.prepend(a2); a.selectedIndex + a.selectedOptions[0].id`, "0a2"}, // (it was selected still)
		{`$("f").reset(); a.selectedIndex`, "0"},
		{`a.value = "none"; a.selectedIndex + "|" + a.value`, "-1|"},
		{`a.add(new Option("z", "z", false, true)); a.value`, "z"},
		// Options in wrappers; the last selected one parsed stays.
		{`[p.length, p.value, p.options[0].index, p.options[0].label].join()`, "2,2,0,1"},
		{`p.innerHTML = ""; p.innerHTML = "<option disabled>d<optgroup disabled><option>e</optgroup><option>f"; p.value`, "f"},
		{`p.size = 3; p.options[2].selected = false; p.selectedIndex`, "-1"},
		{`p.size = 1; p.value`, "f"},
		// <selectedcontent>: a copy, that runs nothing.
		{`c.innerHTML + window.ran`, "<b>one</b>1"},
		{`s.value = "two"; c.innerHTML`, "<i>two</i>"},
		{`s.options[1].remove(); c.innerHTML`, "<i>two</i>"},
	} {
		if got := eval(t, z, c.js); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.js, got, c.want)
		}
	}
	waitJS(t, z, `c.innerHTML === "<b>one</b>"`) // (in a while: a microtask)
}

// TestSelectNoScript: a page without scripts has its selects' too.
func TestSelectNoScript(t *testing.T) {
	d, err := dom.ParseString(`<select id=s><button><selectedcontent>old</selectedcontent></button><option>a</option><option selected><b>b</b></option></select>`)
	if err != nil {
		t.Fatal(err)
	}
	s := d.ByID("s")
	if o := dom.SelectedOption(s); o == nil || o.TextContent() != "b" {
		t.Errorf("selected: %v", o)
	}
	if got := s.FirstChild.HTML(true); got != "<button><selectedcontent><b>b</b></selectedcontent></button>" {
		t.Error(got)
	}
}
