// Package schemes reads and writes terminal color schemes, and has a set
// built in.
//
// It reads Konsole's .colorscheme files and Ghostty's theme files (Parse
// tells them apart), and writes Konsole's. The built-in schemes are
// popular ones under the MIT and Apache 2.0 licenses, kept as the files
// they came in (data/, each with its copyright and license). System makes
// one from a zeropoint Theme, so a terminal matches the rest of the app.
package schemes

import (
	"embed"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"

	zp "github.com/undefinedopcode/zeropoint"
)

//go:embed data/*.colorscheme
var data embed.FS

var (
	builtinOnce sync.Once
	builtin     []zp.ColorScheme
)

// Builtin is the built-in schemes, by name.
func Builtin() []zp.ColorScheme {
	builtinOnce.Do(func() {
		files, _ := fs.Glob(data, "data/*.colorscheme")
		for _, f := range files {
			b, err := data.ReadFile(f)
			if err != nil {
				continue
			}
			cs, err := ParseKonsole(b, strings.TrimSuffix(path.Base(f), ".colorscheme"))
			if err == nil {
				builtin = append(builtin, cs)
			}
		}
		sort.Slice(builtin, func(i, j int) bool { return builtin[i].Name < builtin[j].Name })
	})
	return append([]zp.ColorScheme(nil), builtin...)
}

// Named is the built-in scheme called name (its description, such as
// "Tokyo Night", or its file name, such as "TokyoNight"; case and spaces
// don't matter).
func Named(name string) (zp.ColorScheme, bool) {
	key := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, " ", "")) }
	for _, cs := range Builtin() {
		if key(cs.Name) == key(name) {
			return cs, true
		}
	}
	return zp.ColorScheme{}, false
}

// Parse reads a color scheme, Konsole's format or Ghostty's; name is used
// when the file doesn't give one (its file name, say).
func Parse(b []byte, name string) (zp.ColorScheme, error) {
	if isKonsole(b) {
		return ParseKonsole(b, name)
	}
	return ParseGhostty(b, name)
}
