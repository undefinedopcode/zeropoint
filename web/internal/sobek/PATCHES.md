# sobek, in zeropoint

This is github.com/grafana/sobek at 0e687e3d4abf (2026-11-25), MIT
(LICENSE), with zeropoint's changes below. It lives here, not as a
`replace`, so that programs using zeropoint build it without one. Each
change should go upstream; to update, copy a newer sobek over this one,
rewrite the import paths, and re-apply what's still needed.

Its tests run as upstream's. test262: run upstream's
`.tc39_test262_checkout.sh` here (testdata/test262 is ignored by git),
then `go test -run TestTC39 .`.

## Changes

1. **Extra arguments overwrote variables** (vm.go, `enterFunc`). With a
   function's parameters and variables in its stash (captured by a
   closure), the arguments were all copied into the stash, so those past
   the parameters landed in the first variables' slots: in
   `function f(k) { var v; return () => [k, v] }`, `f(1, 99)()` gave
   `[1, 99]`. Callbacks called with extra arguments (forEach's index and
   array) hit it. Now only the parameters are copied, as `enterFunc1`
   does. Test: zeropoint_test.go.
