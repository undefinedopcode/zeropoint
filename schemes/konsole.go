package schemes

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
)

// Konsole's .colorscheme: an INI file of sections Background, Foreground,
// Color0..Color7 and their Intense forms (the bright colors), each with
// Color=r,g,b, and General with Description.

// konsoleDefault is Konsole's table, for colors a file leaves out: fg,
// bg, then the 16 palette colors.
var konsoleDefault = func() (cs zp.ColorScheme) {
	hex := []string{"#000000", "#b21818", "#18b218", "#b26818", "#1818b2", "#b218b2", "#18b2b2", "#b2b2b2",
		"#686868", "#ff5454", "#54ff54", "#ffff54", "#5454ff", "#ff54ff", "#54ffff", "#ffffff"}
	for i, h := range hex {
		cs.Palette[i] = zp.Hex(h)
	}
	cs.Foreground, cs.Background = zp.Hex("#000000"), zp.Hex("#ffffff")
	return cs
}()

var sectionRE = regexp.MustCompile(`(?m)^\s*\[[^\]]+\]\s*$`)

func isKonsole(b []byte) bool { return sectionRE.Match(b) }

// ParseKonsole reads a Konsole color scheme. Its name is its
// Description, or name if it has none.
func ParseKonsole(b []byte, name string) (zp.ColorScheme, error) {
	cs := konsoleDefault
	cs.Name = name
	found := 0
	section := ""
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' && strings.HasSuffix(line, "]") {
			section = line[1 : len(line)-1]
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if section == "General" && key == "Description" && value != "" {
			cs.Name = value
			continue
		}
		if key != "Color" {
			continue
		}
		c, ok := konsoleColor(value)
		if !ok {
			continue
		}
		switch {
		case section == "Background":
			cs.Background = c
		case section == "Foreground":
			cs.Foreground = c
		case strings.HasPrefix(section, "Color"):
			rest := strings.TrimPrefix(section, "Color")
			bright := strings.HasSuffix(rest, "Intense")
			n, err := strconv.Atoi(strings.TrimSuffix(rest, "Intense"))
			if err != nil || n < 0 || n > 7 {
				continue
			}
			if bright {
				n += 8
			}
			cs.Palette[n] = c
		default:
			continue // BackgroundIntense, ForegroundIntense, Faint: not kept
		}
		found++
	}
	if found == 0 {
		return zp.ColorScheme{}, errors.New("no colors: not a Konsole color scheme")
	}
	return cs, nil
}

// konsoleColor parses "r,g,b" (0..255).
func konsoleColor(s string) (zp.Color, bool) {
	parts := strings.Split(s, ",")
	if len(parts) < 3 {
		return zp.Color{}, false
	}
	var v [3]uint8
	for i := range 3 {
		n, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err != nil || n < 0 || n > 255 {
			return zp.Color{}, false
		}
		v[i] = uint8(n)
	}
	return zp.RGB(v[0], v[1], v[2]), true
}

// WriteKonsole writes cs as a Konsole color scheme (its cursor and
// selection colors aren't part of the format).
func WriteKonsole(w io.Writer, cs zp.ColorScheme) error {
	var b strings.Builder
	color := func(section string, c zp.Color) {
		r, g, bl := byte255(c.R), byte255(c.G), byte255(c.B)
		fmt.Fprintf(&b, "[%s]\nColor=%d,%d,%d\n\n", section, r, g, bl)
	}
	color("Background", cs.Background)
	color("BackgroundIntense", cs.Background)
	color("Foreground", cs.Foreground)
	color("ForegroundIntense", cs.Foreground)
	for i := range 8 {
		color(fmt.Sprint("Color", i), cs.Palette[i])
		color(fmt.Sprint("Color", i, "Intense"), cs.Palette[i+8])
	}
	fmt.Fprintf(&b, "[General]\nDescription=%s\nOpacity=1\n", strings.ReplaceAll(cs.Name, "\n", " "))
	_, err := io.WriteString(w, b.String())
	return err
}

func byte255(f float32) int { return int(max(0, min(f, 1))*255 + 0.5) }
