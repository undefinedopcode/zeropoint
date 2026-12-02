package zeropoint

import "testing"

func TestAboutSheet(t *testing.T) {
	a := AboutInfo{Icon: IconInfo, Name: "App", Version: "1.2 (abc)", Summary: "One line\nand another",
		Details: []string{"zeropoint · linux", "MIT"}, Link: "https://example.com/app"}
	if got := a.VersionInfo(); got != "App 1.2 (abc)\nzeropoint · linux\n" {
		t.Fatalf("version info %q", got)
	}
	h := newHarness(t, Modal(&DarkTheme, "about", true, AboutSheet(&DarkTheme, "about", a, false)))
	for _, id := range []string{"about.name", "about.version", "about.link", "about.copy", "about.close"} {
		if !h.has(id) {
			t.Fatalf("no %s", id)
		}
	}
	// Centred: the name and version share a middle.
	n, v := h.node("about.name"), h.node("about.version")
	if d := (n.abs.X + n.abs.W/2) - (v.abs.X + v.abs.W/2); d > 1 || d < -1 {
		t.Fatalf("not centred: %v", d)
	}
	h.events()
	h.click(h.node("about.link"))
	clicked := false
	for _, e := range h.events() {
		if c, ok := e.(Click); ok && c.ID == "about.link" {
			clicked = true
		}
	}
	if !clicked {
		t.Fatal("link click not sent")
	}
}
