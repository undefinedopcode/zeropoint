package web

import "testing"

// Text changing leaves the form's fields as found; text in a control, or
// anything else that may change one, has them found again.
func TestFormFoundAgain(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": `<!doctype html><p id=p>Text</p><form id=f></form>
<textarea id=t>One</textarea><select id=s><option id=o>A</select><input id=i form=f>`}}, "https://e.com/")
	do := func(js string, same bool) {
		t.Helper()
		was := z.form
		eval(t, z, js)
		z.scriptLayout()
		if (z.form == was) != same {
			t.Errorf("%s: the fields kept: %v", js, z.form == was)
		}
	}
	do(`p.firstChild.data = "Other"`, true)
	do(`p.textContent = "Another"`, true)
	do(`p.append("more")`, true)
	do(`t.textContent = "Two"`, false)
	if f := z.form.byNode[z.cur.dom.ByID("t")]; f.value != "Two" {
		t.Errorf("the <textarea> has %q", f.value)
	}
	do(`o.firstChild.data = "B"`, false)
	if f := z.form.byNode[z.cur.dom.ByID("s")]; f.options[0].Label != "B" {
		t.Errorf("the <option> is %q", f.options[0].Label)
	}
	do(`p.append(document.createElement("input"))`, false)
	do(`f.id = "g"; p.textContent = "Text"`, false)
	if f := z.form.byNode[z.cur.dom.ByID("i")]; f.form != nil {
		t.Error("the <input> is still of the form it named")
	}
}
