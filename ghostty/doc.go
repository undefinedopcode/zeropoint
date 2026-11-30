// Package ghostty is a zeropoint.TermEngine built on libghostty-vt,
// Ghostty's terminal emulator library, running a program on a PTY.
//
//	eng, err := ghostty.Start(ghostty.Options{})
//	...
//	zeropoint.Terminal(theme, "term", eng)
//
// It links libghostty-vt statically from a pinned Ghostty revision built
// with Zig, so it is behind the ghostty build tag and needs the
// environment scripts/build.sh sets up:
//
//	eval "$(scripts/build.sh env)"
//	go build -tags ghostty ./cmd/zeropoint-demo
//
// Without the tag the package is empty, and the rest of zeropoint builds
// with plain go build.
package ghostty
