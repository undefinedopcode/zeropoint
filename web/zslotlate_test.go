package web

import "testing"

// slotchange is heard by who listens just after what changed the slot, not
// by who does later. (Nothing else on the page may listen: each on a page of
// its own.) As in Chrome, but that it tells the third's first slot too, which
// had something and lost it before anyone listened.
func TestSlotChangeLate(t *testing.T) {
	const wait = `await new Promise(f => setTimeout(f, 10));`
	for _, c := range [][2]string{
		{`s.innerHTML = "<slot></slot>"; h.append("x"); on(s.firstChild);`, "0:1"},
		{`h.append("x"); s.innerHTML = "<slot></slot>"; on(s.firstChild);`, "0:1"},
		{`h.innerHTML = "<b slot=q></b>"; s.innerHTML = "<slot name=q></slot><slot name=p></slot>"; h.firstChild.slot = "p"; on(s.firstChild); on(s.lastChild);`, "1:1"},
		{`h.append("x"); s.innerHTML = "<slot></slot>"; ` + wait + ` on(s.firstChild);`, ""},
		{`h.append("x"); s.innerHTML = "<slot></slot>"; ` + wait + ` const x = s.firstChild; document.body.moveBefore(x, null); on(x);`, "0:0"},
		{`s.innerHTML = "<slot></slot>"; s.firstChild.append("f"); on(s.firstChild);`, "0:0"},
	} {
		z := scripted(t, onePage(`<body><div id=h></div>`), "https://e.com/")
		eval(t, z, `globalThis.log = []; globalThis.done = false; let i = 0;
		const on = s => { const k = i++; s.addEventListener("slotchange", () => log.push(k + ":" + s.assignedNodes().length)); };
		(async () => { const s = h.attachShadow({mode: "open"}); `+c[0]+wait+` done = true; })(); 1`)
		turnTill(t, z, "done")
		if got := eval(t, z, "log.join()"); got != c[1] {
			t.Errorf("%s: %q, not %q", c[0], got, c[1])
		}
	}
}
