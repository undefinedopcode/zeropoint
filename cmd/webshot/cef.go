//go:build cef

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web"
	"github.com/undefinedopcode/zeropoint/web/cef"
)

// With -tags cef, -engine cef is Chromium through CEF. CEF's files go
// beside the executable (scripts/cef.sh). ZP_CEF_TEXTURE=1 asks for
// frames as shared textures; ZP_CEF_FLAGS adds Chromium switches;
// ZP_CEF_NOPOST=1 pumps CEF only as the view draws (for comparing).
// ZP_CEF_FPS sets the page's most frames a second (60).
func init() {
	atStart = append(atStart, cef.Subprocess)
	atExit = append(atExit, cef.Shutdown)
	engines["cef"] = func() web.Engine {
		cache, err := os.UserCacheDir()
		if err != nil {
			cache = os.TempDir()
		}
		fps, _ := strconv.Atoi(os.Getenv("ZP_CEF_FPS"))
		p := func(f func()) { post(f) }
		if os.Getenv("ZP_CEF_NOPOST") == "1" {
			p = nil
		}
		cef.Configure(cef.Options{
			Cache:         filepath.Join(cache, "zeropoint-cef"),
			Flags:         strings.Fields(os.Getenv("ZP_CEF_FLAGS")),
			SharedTexture: os.Getenv("ZP_CEF_TEXTURE") == "1",
			Post:          p,
			FrameRate:     fps,
		})
		return cef.New()
	}
}
