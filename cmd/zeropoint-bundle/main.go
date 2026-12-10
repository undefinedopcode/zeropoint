// Command zeropoint-bundle wraps a macOS build of a zeropoint app in an
// application bundle (Name.app), so it starts like any Mac app: from the
// Finder, the Dock or `open`, coming to the front with its name in the
// menu bar and its icon in the Dock.
//
//	go build -tags ghostty -o bin/myapp .
//	go run github.com/undefinedopcode/zeropoint/cmd/zeropoint-bundle \
//		-name "My App" -id com.example.myapp -icon icon.png bin/myapp
//
// Privacy usage descriptions (and other strings) go in Info.plist with
// -plist Key=Value. The icon is a square PNG, best 1024 pixels; it's scaled to the sizes
// macOS wants. On a Mac the bundle is signed ad hoc (or with -sign's
// identity), which Apple silicon requires to run it; notarizing for
// distribution is left to you.
//
// It needs no C libraries in the bundle: on macOS zeropoint links only
// the system's frameworks (and libghostty-vt, statically).
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"golang.org/x/image/draw"
)

// app describes the bundle to make.
type app struct {
	Name, ID, Version, MinOS string
	Binary, Icon, Out        string
	Extra                    [][2]string // more Info.plist strings, in order
}

// plistFlag collects -plist Key=Value.
type plistFlag struct{ a *app }

func (f plistFlag) String() string { return "" }

func (f plistFlag) Set(v string) error {
	k, val, ok := strings.Cut(v, "=")
	if !ok || k == "" {
		return errors.New("want Key=Value")
	}
	f.a.Extra = append(f.a.Extra, [2]string{k, val})
	return nil
}

func main() {
	var a app
	sign := flag.String("sign", "-", `code signing identity on macOS ("-": ad hoc; "": unsigned)`)
	flag.StringVar(&a.Name, "name", "", "the app's name (default: the binary's)")
	flag.StringVar(&a.ID, "id", "", "bundle identifier, as com.example.app (default: dev.zeropoint.<binary>)")
	flag.StringVar(&a.Version, "version", "1.0", "version")
	flag.StringVar(&a.MinOS, "min-macos", "12.0", "the oldest macOS it runs on")
	flag.StringVar(&a.Icon, "icon", "", "a square PNG for the icon")
	flag.Var(plistFlag{&a}, "plist", "Key=Value: a string to add to Info.plist, as a usage description\n(NSCalendarsFullAccessUsageDescription=…); repeatable")
	flag.StringVar(&a.Out, "o", "", "the bundle to write (default: <name>.app beside the binary)")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: zeropoint-bundle [flags] binary")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	a.Binary = flag.Arg(0)
	out, err := a.write()
	if err == nil && *sign != "" && runtime.GOOS == "darwin" {
		cmd := exec.Command("codesign", "--force", "--sign", *sign, out)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err = cmd.Run(); err != nil {
			err = fmt.Errorf("codesign: %w", err)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "zeropoint-bundle:", err)
		os.Exit(1)
	}
	fmt.Println(out)
}

// write makes the bundle, replacing any there, and returns its path.
func (a app) write() (string, error) {
	exe := filepath.Base(a.Binary)
	if a.Name == "" {
		a.Name = exe
	}
	if a.ID == "" {
		a.ID = "dev.zeropoint." + bundleIDPart(exe)
	}
	out := a.Out
	if out == "" {
		out = filepath.Join(filepath.Dir(a.Binary), a.Name+".app")
	}
	if !strings.HasSuffix(out, ".app") {
		return "", fmt.Errorf("%s: a bundle's name ends in .app", out)
	}
	if fi, err := os.Stat(out); err == nil {
		if _, err := os.Stat(filepath.Join(out, "Contents", "Info.plist")); !fi.IsDir() || err != nil {
			return "", fmt.Errorf("%s is there and isn't an app bundle", out)
		}
		if err := os.RemoveAll(out); err != nil {
			return "", err
		}
	}
	contents := filepath.Join(out, "Contents")
	for _, d := range []string{"MacOS", "Resources"} {
		if err := os.MkdirAll(filepath.Join(contents, d), 0o755); err != nil {
			return "", err
		}
	}
	if err := copyFile(a.Binary, filepath.Join(contents, "MacOS", exe), 0o755); err != nil {
		return "", err
	}
	icon := ""
	if a.Icon != "" {
		f, err := os.Open(a.Icon)
		if err != nil {
			return "", err
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			return "", fmt.Errorf("%s: %w", a.Icon, err)
		}
		var buf bytes.Buffer
		if err := writeICNS(&buf, img); err != nil {
			return "", err
		}
		icon = "AppIcon"
		if err := os.WriteFile(filepath.Join(contents, "Resources", icon+".icns"), buf.Bytes(), 0o644); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(a.infoPlist(exe, icon)), 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(contents, "PkgInfo"), []byte("APPL????"), 0o644); err != nil {
		return "", err
	}
	return out, nil
}

// bundleIDPart is s as a bundle identifier's component: letters, digits,
// hyphens and dots.
func bundleIDPart(s string) string {
	return strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '.') {
			return r
		}
		return '-'
	}, s)
}

func (a app) infoPlist(exe, icon string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`)
	kv := func(k, v string) {
		fmt.Fprintf(&b, "\t<key>%s</key>\n\t<string>%s</string>\n", k, xmlEscape(v))
	}
	kv("CFBundleDevelopmentRegion", "en")
	kv("CFBundleExecutable", exe)
	kv("CFBundleIdentifier", a.ID)
	kv("CFBundleInfoDictionaryVersion", "6.0")
	kv("CFBundleName", a.Name)
	kv("CFBundleDisplayName", a.Name)
	kv("CFBundlePackageType", "APPL")
	kv("CFBundleShortVersionString", a.Version)
	kv("CFBundleVersion", a.Version)
	if icon != "" {
		kv("CFBundleIconFile", icon)
	}
	kv("LSMinimumSystemVersion", a.MinOS)
	kv("NSPrincipalClass", "NSApplication")
	for _, e := range a.Extra {
		kv(e[0], e[1])
	}
	b.WriteString("\t<key>NSHighResolutionCapable</key>\n\t<true/>\n")
	b.WriteString("</dict>\n</plist>\n")
	return b.String()
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// icnsSizes are the icon's entries: their type and size in pixels (the
// @2x ones carry twice their nominal size). Each holds a PNG.
var icnsSizes = []struct {
	typ  string
	size int
}{
	{"icp4", 16}, {"icp5", 32}, {"ic11", 32}, {"ic12", 64},
	{"ic07", 128}, {"ic13", 256}, {"ic08", 256}, {"ic14", 512},
	{"ic09", 512}, {"ic10", 1024},
}

// writeICNS writes img as an .icns file, scaled to each of its sizes.
func writeICNS(w io.Writer, img image.Image) error {
	if b := img.Bounds(); b.Dx() != b.Dy() || b.Dx() == 0 {
		return errors.New("the icon isn't square")
	}
	var body bytes.Buffer
	for _, s := range icnsSizes {
		dst := image.NewNRGBA(image.Rect(0, 0, s.size, s.size))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		var p bytes.Buffer
		if err := png.Encode(&p, dst); err != nil {
			return err
		}
		body.WriteString(s.typ)
		binary.Write(&body, binary.BigEndian, uint32(8+p.Len()))
		body.Write(p.Bytes())
	}
	var head bytes.Buffer
	head.WriteString("icns")
	binary.Write(&head, binary.BigEndian, uint32(8+body.Len()))
	if _, err := w.Write(head.Bytes()); err != nil {
		return err
	}
	_, err := w.Write(body.Bytes())
	return err
}

func copyFile(from, to string, mode os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
