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

2. **Async generators** (asyncgen.go; compiler.go `scope.asyncGen`;
   compiler_expr.go, compiler_stmt.go; runtime.go globals). `async
   function*`, async generator methods (object, class, static, private)
   and `AsyncGeneratorFunction`. An async generator is a generator (the
   same coroutine machinery) driven by a queue of next/throw/return
   requests, each answered with a promise: an `await` suspends it until
   the promise settles; a `yield` answers the front request; `yield*`
   passes requests on to the inner async (or sync, wrapped) iterator. The
   compiler emits `yield await v` for `yield v` and `return await v` for
   `return v` in them. New: %AsyncIteratorPrototype%,
   %AsyncGeneratorPrototype%, %AsyncGeneratorFunction.prototype%. test262's
   async-iteration feature is no longer skipped (tc39_test.go). Tests:
   zeropoint_asyncgen_test.go.

3. **The async-from-sync iterator** (runtime.go,
   `createAsyncFromSyncIterator`) passes next/return's argument on and
   has `throw`, as `yield*` in an async generator needs.

4. **Methods named `__proto__`** (compiler_expr.go): only a `__proto__:
   value` property sets the prototype, so `{ __proto__: a, __proto__() {} }`
   is no longer a duplicate-`__proto__` syntax error.

5. **RegExp `d` and `v` flags** (regexp.go, builtin_regexp.go,
   regexp_v.go). `d`: exec results get `indices` (and
   `indices.groups`); `hasIndices`. `v`: its classes, with set notation
   (`--`, `&&`, nested classes, `\q{…}` strings), are rewritten as u-mode
   regexp2 patterns: a class's single characters become lookaheads over
   an expression matching one, its strings alternatives (longest first),
   with set operations on strings done at compile time; v's reserved
   class characters and doubled punctuators are syntax errors;
   `unicodeSets`. `flags` reads and writes them in the spec's order.
   Not supported: properties of strings (`\p{RGI_Emoji}`), and `\q`
   strings ignore `i`. test262's regexp-match-indices and regexp-v-flag
   features are no longer skipped. Tests: zeropoint_regexp_test.go.

6. **Unused regexp literals are checked** (compiler_expr.go): an invalid
   literal is a SyntaxError when compiled, even when its value isn't
   used (`/[(]/v;`).

7. **structuredClone** (zeropoint_clone.go): `Runtime.StructuredClone`,
   the HTML structured clone (primitives and their objects, Date,
   RegExp, ArrayBuffer, typed arrays, DataView, Map, Set, errors,
   arrays, plain objects; cycles and shared references kept), with a
   hook for the host's objects. A `*CloneError` for what can't be cloned.

8. **WeakRef and FinalizationRegistry** (zeropoint_weakref.go; runtime.go
   `keptObjects`, `finSchedule`; builtin_global.go). Targets are held by
   Go weak pointers; deref keeps its target until the job ends (`leave`).
   Callbacks come by `runtime.AddCleanup` through the host's
   `SetFinalizationScheduler`, or never without one. test262's WeakRef
   and FinalizationRegistry features are no longer skipped.

9. **"." under i** (regexp_fastdot.go): compiled as
   `[^\n\r  ]` (what it is without s), as regexp2 takes ~13ms
   to compile "." case-folded.

10. **Throw hook** (zeropoint_throw.go; vm.go `handleThrow`; runtime.go
    `throwHook`): `Runtime.SetThrowHook` is told of each exception as
    it's thrown, caught or not (once, though rethrown through Go), for
    tracing pages that swallow their errors.

11. **test262 baseline** (zeropoint_tc39_test.go; tc39_test.go
    `runTC39File`, `TestTC39`): with `ZP_TC39_BASELINE=dir`, TestTC39
    writes each directory's pass, fail and skip counts to dir/dirs.txt
    and the failing files to dir/failures.txt. The fork's are in
    docs/jsengine/test262, the baseline a new engine is held to.
