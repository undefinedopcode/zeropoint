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
// An app depending on zeropoint runs the same script from the module
// cache (it builds the library in ~/.cache/zeropoint):
//
//	eval "$(bash "$(go list -m -f '{{.Dir}}' github.com/undefinedopcode/zeropoint)/scripts/build.sh" env)"
//	go build -tags ghostty .
//
// Without the tag the package is empty, and the rest of zeropoint builds
// with plain go build.
//
// What programs do for the app arrives as zeropoint events from the
// Terminal element: the bell, notifications, the working directory,
// progress (OSC 9;4), program status (OSC 7501), program resume (OSC
// 7577, signed with Options.ResumeToken), prompt marks (OSC 133),
// clipboard writes, resets, and OSCs the terminal doesn't know. The app
// drives the rest through the Terminal: Find for search, Text to save the
// output, Pid and ForegroundPid for its processes.
package ghostty
