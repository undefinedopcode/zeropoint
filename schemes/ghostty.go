package schemes

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
)

// Ghostty's theme files: "key = value" lines, with palette = N=#rrggbb
// for the palette, background, foreground, cursor-color and
// selection-background. Other settings are ignored, as are palette
// entries above 15.

// ParseGhostty reads a Ghostty theme, named name. Colors it doesn't set
// keep Konsole's defaults; it's an error if it sets none.
func ParseGhostty(b []byte, name string) (zp.ColorScheme, error) {
	cs := konsoleDefault
	cs.Name = name
	found := 0
	var bad []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		take := func(dst *zp.Color, v string) {
			c, ok := ghosttyColor(v)
			if !ok {
				bad = append(bad, fmt.Sprintf("line %d: %q isn't a color", n, v))
				return
			}
			*dst = c
			found++
		}
		switch key {
		case "palette":
			idx, v, ok := strings.Cut(value, "=")
			i, err := strconv.Atoi(strings.TrimSpace(idx))
			switch {
			case !ok || err != nil || i < 0 || i > 255:
				bad = append(bad, fmt.Sprintf("line %d: %q isn't a palette entry", n, value))
			case i < 16:
				take(&cs.Palette[i], v)
			}
		case "background":
			take(&cs.Background, value)
		case "foreground":
			take(&cs.Foreground, value)
		case "cursor-color":
			take(&cs.Cursor, value)
		case "selection-background":
			take(&cs.Selection, value)
		}
	}
	if found == 0 {
		if len(bad) > 0 {
			return zp.ColorScheme{}, fmt.Errorf("no colors that can be read (%s)", strings.Join(bad, "; "))
		}
		return zp.ColorScheme{}, errors.New("no colors: not a Ghostty theme or a Konsole color scheme")
	}
	return cs, nil
}

// ghosttyColor parses #rrggbb, rrggbb or #rgb, maybe quoted.
func ghosttyColor(v string) (zp.Color, bool) {
	v = strings.Trim(strings.TrimSpace(v), `"`)
	if !strings.HasPrefix(v, "#") {
		v = "#" + v
	}
	if len(v) != 4 && len(v) != 7 {
		return zp.Color{}, false
	}
	return zp.ParseHex(v)
}
