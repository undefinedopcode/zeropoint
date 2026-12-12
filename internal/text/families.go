package text

import (
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/undefinedopcode/zeropoint/internal/text/internal/fontscan"
)

// Family is an installed font family.
type Family struct {
	Name string
	Mono bool // fixed-pitch, as a terminal judges it (fixedPitch)
}

// Families are the installed font families (the ones fontscan's index
// of the system's fonts has), sorted by name, without the system's
// hidden ones (named with a leading "."). Each family's name and pitch
// come from its regular face's file, so it reads a file a family.
func Families() ([]Family, error) {
	fps, err := fontscan.SystemFonts(quiet{}, "")
	if err != nil {
		return nil, err
	}
	// A face a family: the one nearest regular.
	best := map[string]fontscan.Footprint{}
	for _, fp := range fps {
		b, ok := best[fp.Family]
		if !ok || regularness(fp.Aspect) < regularness(b.Aspect) {
			best[fp.Family] = fp
		}
	}
	// Read them a few at a time: a big font takes tens of milliseconds.
	locs := make(chan fontscan.Location)
	type result struct {
		name     string
		mono, ok bool
	}
	results := make(chan result)
	var wg sync.WaitGroup
	for range max(1, min(runtime.NumCPU(), 16)) {
		wg.Go(func() {
			for loc := range locs {
				var r result
				r.name, r.mono, r.ok = describe(loc)
				results <- r
			}
		})
	}
	go func() {
		for _, fp := range best {
			locs <- fp.Location
		}
		close(locs)
		wg.Wait()
		close(results)
	}()
	byName := map[string]bool{}
	for r := range results {
		if !r.ok || r.name == "" || strings.HasPrefix(r.name, ".") {
			continue
		}
		byName[r.name] = byName[r.name] || r.mono
	}
	out := make([]Family, 0, len(byName))
	for name, mono := range byName {
		out = append(out, Family{Name: name, Mono: mono})
	}
	slices.SortFunc(out, func(a, b Family) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// regularness is how far an aspect is from regular: 0 for upright, normal
// weight and width.
func regularness(a font.Aspect) float32 {
	d := a.Weight - font.WeightNormal
	if d < 0 {
		d = -d
	}
	if a.Style != font.StyleNormal {
		d += 1000
	}
	if a.Stretch != font.StretchNormal {
		d += 500
	}
	return float32(d)
}

// describe is the family name and pitch of the font at loc.
func describe(loc fontscan.Location) (name string, mono, ok bool) {
	f, err := os.Open(loc.File)
	if err != nil {
		return "", false, false
	}
	defer f.Close()
	lds, err := ot.NewLoaders(f)
	if err != nil || int(loc.Index) >= len(lds) {
		return "", false, false
	}
	ld := lds[loc.Index]
	d, _ := font.Describe(ld, nil)
	ft, err := font.NewFont(ld)
	if err != nil {
		return d.Family, false, true
	}
	return d.Family, fixedPitch(font.NewFace(ft)), true
}

// fixedPitch reports whether a face is fixed-pitch, judged as terminals
// do: by whether narrow and wide Latin glyphs share an advance.
// (font.IsMonospace requires every glyph to, which fonts like Noto Sans
// Mono fail because of a few double-width or zero-width glyphs.)
func fixedPitch(f *font.Face) bool {
	var first float32
	for _, r := range "iMW. 0" {
		gid, found := f.NominalGlyph(r)
		if !found {
			return false
		}
		adv := f.HorizontalAdvance(gid)
		if first == 0 {
			first = adv
		} else if adv != first {
			return false
		}
	}
	return true
}

// quiet is a logger for fontscan that says nothing: a font it can't read
// is left out either way.
type quiet struct{}

func (quiet) Printf(string, ...any) {}
