package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundle(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "my-app")
	os.WriteFile(bin, []byte("\xcf\xfa\xed\xfe not really"), 0o755)
	icon := image.NewNRGBA(image.Rect(0, 0, 300, 300))
	for i := range icon.Pix {
		icon.Pix[i] = 0xff
	}
	icon.Set(150, 150, color.NRGBA{R: 255, A: 255})
	var p bytes.Buffer
	png.Encode(&p, icon)
	os.WriteFile(filepath.Join(dir, "icon.png"), p.Bytes(), 0o644)

	a := app{Name: "My <App> & Co", Version: "2.1", MinOS: "12.0", Binary: bin, Icon: filepath.Join(dir, "icon.png")}
	if err := (plistFlag{&a}).Set("NSCalendarsFullAccessUsageDescription=To show your <meetings>"); err != nil {
		t.Fatal(err)
	}
	if (plistFlag{&a}).Set("no-equals") == nil {
		t.Fatal("took a flag without =")
	}
	out, err := a.write()
	if err != nil {
		t.Fatal(err)
	}
	if out != filepath.Join(dir, "My <App> & Co.app") {
		t.Fatalf("written to %s", out)
	}
	exe, err := os.Stat(filepath.Join(out, "Contents", "MacOS", "my-app"))
	if err != nil || exe.Mode()&0o111 == 0 {
		t.Fatalf("binary: %v %v", exe, err)
	}
	plist, _ := os.ReadFile(filepath.Join(out, "Contents", "Info.plist"))
	for _, want := range []string{
		"<key>CFBundleExecutable</key>\n\t<string>my-app</string>",
		"<string>dev.zeropoint.my-app</string>",
		"<string>My &lt;App&gt; &amp; Co</string>",
		"<key>CFBundleIconFile</key>\n\t<string>AppIcon</string>",
		"<key>CFBundleShortVersionString</key>\n\t<string>2.1</string>",
		"<key>NSHighResolutionCapable</key>\n\t<true/>",
		"<key>NSCalendarsFullAccessUsageDescription</key>\n\t<string>To show your &lt;meetings&gt;</string>",
	} {
		if !strings.Contains(string(plist), want) {
			t.Errorf("Info.plist lacks %q:\n%s", want, plist)
		}
	}

	// The icon: an icns header, then each size as a PNG of that size.
	icns, _ := os.ReadFile(filepath.Join(out, "Contents", "Resources", "AppIcon.icns"))
	if string(icns[:4]) != "icns" || int(binary.BigEndian.Uint32(icns[4:])) != len(icns) {
		t.Fatalf("icns header %q", icns[:8])
	}
	rest, n := icns[8:], 0
	for len(rest) > 0 {
		typ, l := string(rest[:4]), int(binary.BigEndian.Uint32(rest[4:]))
		img, err := png.Decode(bytes.NewReader(rest[8:l]))
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		if s := icnsSizes[n]; typ != s.typ || img.Bounds().Dx() != s.size {
			t.Fatalf("entry %d: %s %d px, want %s %d", n, typ, img.Bounds().Dx(), s.typ, s.size)
		}
		rest, n = rest[l:], n+1
	}
	if n != len(icnsSizes) {
		t.Fatalf("%d entries", n)
	}

	// Again, over the first: replaced. Over something not a bundle: refused.
	if _, err := a.write(); err != nil {
		t.Fatal("rewriting:", err)
	}
	os.MkdirAll(filepath.Join(dir, "Other.app", "stuff"), 0o755)
	a.Out, a.Icon = filepath.Join(dir, "Other.app"), ""
	if _, err := a.write(); err == nil {
		t.Fatal("replaced a directory that isn't a bundle")
	}
	if _, err := os.Stat(filepath.Join(dir, "Other.app", "stuff")); err != nil {
		t.Fatal("it's gone")
	}
	a.Out = filepath.Join(dir, "x")
	if _, err := a.write(); err == nil {
		t.Fatal("wrote a bundle not named .app")
	}
}

func TestBundleIDPart(t *testing.T) {
	if got := bundleIDPart("zeropoint demo_2.é"); got != "zeropoint-demo-2.-" {
		t.Fatal(got)
	}
}
