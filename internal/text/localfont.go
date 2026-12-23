package text

import (
	"encoding/binary"
	"os"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"

	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/undefinedopcode/zeropoint/internal/text/internal/fontscan"
)

// localFonts are the installed fonts by full and PostScript name, in
// lower case. The names are read (from every font's file) when one is
// first asked for.
var localFonts = sync.OnceValue(func() map[string]fontscan.Location {
	fps, err := fontscan.SystemFonts(quiet{}, "")
	if err != nil {
		return nil
	}
	names := make([][]string, len(fps))
	next := make(chan int)
	var wg sync.WaitGroup
	for range max(1, min(runtime.NumCPU(), 8)) {
		wg.Go(func() {
			for i := range next {
				names[i] = fullNames(fps[i].Location)
			}
		})
	}
	for i := range fps {
		next <- i
	}
	close(next)
	wg.Wait()
	out := map[string]fontscan.Location{}
	for i, ns := range names {
		for _, n := range ns {
			if _, ok := out[n]; !ok {
				out[n] = fps[i].Location
			}
		}
	}
	return out
})

// LocalFont is the file of the installed font with a full name ("DejaVu
// Sans Bold") or PostScript name ("DejaVuSans-Bold"), whatever its case,
// as CSS's local() names them: one font, as an sfnt; nil if there's none.
func LocalFont(name string) []byte {
	loc, ok := localFonts()[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return nil
	}
	b, err := os.ReadFile(loc.File)
	if err != nil {
		return nil
	}
	if !strings.HasPrefix(string(b[:min(4, len(b))]), "ttcf") {
		return b
	}
	return fromCollection(b, int(loc.Index))
}

// fromCollection is font i of a collection, as a file of its own.
func fromCollection(b []byte, i int) []byte {
	u32 := func(at int) int {
		if at < 0 || at+4 > len(b) {
			return -1
		}
		return int(binary.BigEndian.Uint32(b[at:]))
	}
	dir := u32(12 + 4*i)
	if i >= u32(8) || dir < 0 || dir+12 > len(b) {
		return nil
	}
	n := int(binary.BigEndian.Uint16(b[dir+4:]))
	head := 12 + 16*n
	if dir+head > len(b) {
		return nil
	}
	out := append([]byte(nil), b[dir:dir+head]...)
	for t := range n {
		rec := 12 + 16*t
		off, size := u32(dir+rec+8), u32(dir+rec+12)
		if off < 0 || size < 0 || off+size > len(b) {
			return nil
		}
		binary.BigEndian.PutUint32(out[rec+8:], uint32(len(out)))
		out = append(out, b[off:off+size]...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	return out
}

// fullNames are the full and PostScript names of the font at loc, in
// lower case.
func fullNames(loc fontscan.Location) []string {
	f, err := os.Open(loc.File)
	if err != nil {
		return nil
	}
	defer f.Close()
	lds, err := ot.NewLoaders(f)
	if err != nil || int(loc.Index) >= len(lds) {
		return nil
	}
	b, err := lds[loc.Index].RawTable(ot.MustNewTag("name"))
	if err != nil {
		return nil
	}
	return nameTable(b)
}

func nameTable(b []byte) []string {
	if len(b) < 6 {
		return nil
	}
	u16 := func(at int) int { return int(binary.BigEndian.Uint16(b[at:])) }
	n, strs := u16(2), u16(4)
	var out []string
	for i := range n {
		r := 6 + 12*i
		if r+12 > len(b) {
			break
		}
		id, size, at := u16(r+6), u16(r+8), strs+u16(r+10)
		if id != 4 && id != 6 || at+size > len(b) {
			continue
		}
		s := b[at : at+size]
		var name string
		switch u16(r) {
		case 0, 3: // Unicode, Windows
			u := make([]uint16, len(s)/2)
			for k := range u {
				u[k] = binary.BigEndian.Uint16(s[2*k:])
			}
			name = string(utf16.Decode(u))
		case 1: // Macintosh: as far as it's ASCII
			if u16(r+2) != 0 || strings.ContainsFunc(string(s), func(c rune) bool { return c >= 0x80 }) {
				continue
			}
			name = string(s)
		}
		if name = strings.ToLower(strings.TrimSpace(name)); name != "" {
			out = append(out, name)
		}
	}
	return out
}
