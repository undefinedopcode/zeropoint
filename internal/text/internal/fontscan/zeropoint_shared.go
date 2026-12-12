package fontscan

import (
	"slices"
	"sync"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
)

// (zeropoint) Several font maps sharing the system index and the faces
// loaded from disk; see PATCHES.md.

var (
	sharedIndexOnce sync.Once
	sharedDB        fontSet
	sharedScripts   map[language.Script][]int
)

// sharedSystemIndex returns the system fonts as a database and script map
// for a font map with no fonts yet. The slices are shared by every map,
// clipped so that a map's appends copy them rather than write into them.
func sharedSystemIndex() (fontSet, map[language.Script][]int) {
	sharedIndexOnce.Do(func() {
		sharedDB = slices.Clip(systemFonts.flatten())
		sharedScripts = map[language.Script][]int{}
		for i, fp := range sharedDB {
			for _, script := range fp.Scripts {
				sharedScripts[script] = append(sharedScripts[script], i)
			}
		}
		for s, ix := range sharedScripts {
			sharedScripts[s] = slices.Clip(ix)
		}
	})
	scripts := make(map[language.Script][]int, len(sharedScripts))
	for s, ix := range sharedScripts {
		scripts[s] = ix
	}
	return sharedDB, scripts
}

// FaceCache holds the faces loaded from disk by the font maps sharing it
// (see [FontMap.ShareFaces]), so that each file is parsed once rather than
// once per map. Like the maps, it is not safe for concurrent use: the maps
// sharing one must be used from one goroutine at a time.
type FaceCache struct {
	faces map[Location]*font.Face
}

// NewFaceCache returns an empty cache.
func NewFaceCache() *FaceCache {
	return &FaceCache{faces: map[Location]*font.Face{}}
}

// ShareFaces has fm look in c for faces before it loads them from disk,
// and add the ones it loads.
func (fm *FontMap) ShareFaces(c *FaceCache) { fm.shared = c }

// load loads fp's face from disk, or takes it from c (which may be nil).
func (c *FaceCache) load(fp Footprint) (*font.Face, error) {
	if c == nil {
		return fp.loadFromDisk()
	}
	if face, ok := c.faces[fp.Location]; ok {
		return face, nil
	}
	face, err := fp.loadFromDisk()
	if err != nil {
		return nil, err
	}
	c.faces[fp.Location] = face
	return face, nil
}
