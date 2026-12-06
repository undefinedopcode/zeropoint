package sobek

import (
	"fmt"
	"sync"
	"testing"
)

func TestRegexpDVFlags(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		// d: indices.
		{`JSON.stringify(/a(b)(x)?/d.exec("zab").indices)`, `[[1,3],[2,3],null]`},
		{`const m = /(?<y>\d{4})-(?<m>\d\d)/d.exec("on 2024-03"); JSON.stringify([m.indices.groups.y, m.indices.groups.m])`, `[[3,7],[8,10]]`},
		{`/a/d.hasIndices + " " + /a/.hasIndices + " " + /a/dgimsy.flags`, "true false dgimsy"},
		{`"indices" in /a/.exec("a")`, "false"},
		{`Array.from("a1b2".matchAll(/\d/dg), m => m.indices[0].join("-")).join()`, "1-2,3-4"},
		// v: set notation.
		{`/[\p{L}--[a-z]]/v.test("é") + " " + /[\p{L}--[a-z]]/v.test("e")`, "true false"},
		{`/^[\p{Script=Greek}&&\p{Letter}]+$/v.test("αβγ") + " " + /[\p{Script=Greek}&&\p{Letter}]/v.test("·")`, "true false"},
		{`/^[[a-c][x-z]]+$/v.test("abxz") + " " + /[[a-c][x-z]]/v.test("m")`, "true false"},
		{`"xabcy".match(/[\q{abc|a}x]+/v)[0]`, "xabc"},
		{`/^[^[a-z]--[aeiou]]$/v.test("b") + " " + /^[^[a-z]--[aeiou]]$/v.test("a")`, "false true"},
		{`/[\&\!]/v.test("&") + " " + /a/v.unicodeSets + " " + /a/v.unicode + " " + /a/v.flags`, "true true false v"},
		{`/./v.exec("😀")[0].length`, "2"},
		{`try { new RegExp("a", "uv"); "no" } catch (e) { e.name }`, "SyntaxError"},
		{`try { new RegExp("[a--b&&c]", "v"); "no" } catch (e) { e.name }`, "SyntaxError"},
		{`"a-b_c".split(/[\-_]/v).join()`, "a,b,c"},
		{`/^[\q{0|2|4|9\uFE0F\u20E3}--_]+$/v.test("9\uFE0F\u20E3")`, "true"},
		{`try { new RegExp("[(]", "v"); "no" } catch (e) { e.name }`, "SyntaxError"},
		{`/^[\q{0|2|9\uFE0F\u20E3}--[0-9]]$/v.test("9\uFE0F\u20E3") + " " + /^[\q{0|2|9\uFE0F\u20E3}--[0-9]]$/v.test("2")`, "true false"},
		{`/^[\q{ab|cd}&&\q{cd|x}]$/v.test("cd") + " " + /^[\q{ab|cd}&&\q{cd|x}]$/v.test("ab")`, "true false"},
		{`try { new RegExp("[^\\q{ab}]", "v"); "no" } catch (e) { e.name }`, "SyntaxError"},
		{`try { new RegExp("[a==]", "v"); "no" } catch (e) { e.name }`, "SyntaxError"},
		{`try { eval("/[(]/v; 1"); "no" } catch (e) { e.name }`, "SyntaxError"},
	} {
		if got := runJS(t, c.src); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}

// Regular expressions are parsed when their script is (an invalid literal
// is an early error, though it never runs), made into matchers when
// first used, and shared, by pattern and flags, between scripts and
// runtimes (zeropoint): the same literal in runtimes on two goroutines
// matches in each, and its flags keep it apart from the same pattern's.
func TestRegexpSharedLazy(t *testing.T) {
	if _, err := Compile("x.js", "function never() { return /(/.test('a') }", false); err == nil {
		t.Error("an invalid literal, never run, compiled")
	}
	src := `var out = []; for (var i = 0; i < 200; i++) { out.push(/b(\d+)/.exec("ab" + i)[1], /B/i.test("b"), /B/.test("b")) } out.join()`
	want := ""
	for i := range 200 {
		if i > 0 {
			want += ","
		}
		want += fmt.Sprint(i) + ",true,false"
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := New().RunString(src)
			if err != nil {
				t.Error(err)
				return
			}
			if v.String() != want {
				t.Errorf("got %.60s…", v.String())
			}
		}()
	}
	wg.Wait()
}
