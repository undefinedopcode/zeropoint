//go:build !sobek

package web

// Profiles, for working out why a page is slow: with
// ZEROPOINT_WEB_PROFILE set (a directory), the process writes there a Go
// CPU profile and a JavaScript execution profile (the engine's: functions of
// the pages' scripts, time in Go calls included) for each 20 seconds,
// cpu-HHMMSS.pprof and js-HHMMSS.pprof by when each began; the last
// 30 of each are kept. Read them with go tool pprof.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"sort"
	"strings"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

const (
	profileWindow = 20 * time.Second
	profileKeep   = 30
)

func init() {
	if dir := os.Getenv("ZEROPOINT_WEB_PROFILE"); dir != "" {
		go profileLoop(dir)
	}
}

func profileLoop(dir string) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, "zeropoint: profiles:", err)
		return
	}
	for {
		stamp := time.Now().Format("150405")
		var cpu, jsProf bytes.Buffer
		cpuOn := pprof.StartCPUProfile(&cpu) == nil
		jsOn := js.StartProfile(&jsProf) == nil
		time.Sleep(profileWindow)
		if cpuOn {
			pprof.StopCPUProfile()
			_ = os.WriteFile(filepath.Join(dir, "cpu-"+stamp+".pprof"), cpu.Bytes(), 0o600)
		}
		if jsOn {
			js.StopProfile()
			_ = os.WriteFile(filepath.Join(dir, "js-"+stamp+".pprof"), jsProf.Bytes(), 0o600)
		}
		if !cpuOn && !jsOn {
			return // something else is profiling
		}
		pruneProfiles(dir)
	}
}

// pruneProfiles keeps the newest profileKeep of each kind.
func pruneProfiles(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	byKind := map[string][]string{}
	for _, e := range ents {
		n := e.Name()
		if k, _, ok := strings.Cut(n, "-"); ok && strings.HasSuffix(n, ".pprof") && (k == "cpu" || k == "js") {
			byKind[k] = append(byKind[k], n)
		}
	}
	for _, names := range byKind {
		if len(names) <= profileKeep {
			continue
		}
		// By modification time: the names' times wrap at midnight.
		sort.Slice(names, func(i, j int) bool {
			a, _ := os.Stat(filepath.Join(dir, names[i]))
			b, _ := os.Stat(filepath.Join(dir, names[j]))
			return a != nil && b != nil && a.ModTime().Before(b.ModTime())
		})
		for _, n := range names[:len(names)-profileKeep] {
			_ = os.Remove(filepath.Join(dir, n))
		}
	}
}
