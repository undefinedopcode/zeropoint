package interp

import (
	"fmt"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// runModules runs the module main of srcs (by name) and returns what it
// logged with log(...).
func runModules(t *testing.T, srcs map[string]string) string {
	t.Helper()
	rt := New()
	var out []string
	logFn := rt.NewNative("log", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		var parts []string
		for _, a := range args {
			parts = append(parts, show(rt, a))
		}
		out = append(out, strings.Join(parts, " "))
		return value.Undefined, nil
	})
	rt.Global.DefineOwnProperty(rt.key("log"), object.Property{Value: logFn.Value(), Flags: object.Writable | object.Configurable})
	mods := map[string]*Module{}
	var load func(name string) (*Module, error)
	load = func(name string) (*Module, error) {
		if m := mods[name]; m != nil {
			return m, nil
		}
		src, ok := srcs[name]
		if !ok {
			return nil, fmt.Errorf("no module %q", name)
		}
		m, err := rt.CompileModule(name, src)
		if err != nil {
			return nil, err
		}
		mods[name] = m
		return m, nil
	}
	rt.SetModuleResolver(func(_ *Module, spec string) (*Module, error) { return load(spec) })
	rt.SetImportMeta(func(m *Module, meta *object.Object) {
		meta.DefineOwnProperty(rt.key("url"), object.Property{Value: atom.New("mod:" + m.Name).Value(), Flags: object.Default})
	})
	m, err := load("main")
	if err != nil {
		return "error: " + err.Error()
	}
	if err := rt.RunModule(m); err != nil {
		out = append(out, "error: "+err.Error())
	}
	return strings.Join(out, "|")
}

func TestModules(t *testing.T) {
	for _, c := range []struct {
		name string
		srcs map[string]string
		want string
	}{
		{"live bindings", map[string]string{
			"main": `import { n, inc } from "a"; log(n); inc(); log(n)`,
			"a":    `export let n = 1; export function inc() { n++ }`,
		}, "1|2"},
		{"defaults and renames", map[string]string{
			"main": `import d, { x as y } from "a"; import f from "b"; import C from "c"; log(d, y, f.name, f(), C.name)`,
			"a":    `export default 6 * 7; const x = "x"; export { x }`,
			"b":    `export default function () { return "f" }`,
			"c":    `export default class {}`,
		}, "42 x default f default"},
		{"cycle with hoisted function", map[string]string{
			"main": `import { b } from "b"; export function a() { return "a" } log(b())`,
			"b":    `import { a } from "main"; export function b() { return a() + "b" } log(a())`,
		}, "a|ab"},
		{"namespace and re-exports", map[string]string{
			"main": `import * as ns from "r"; log(Object.keys(ns).join(), ns.x, ns.y, ns[Symbol.toStringTag], Object.isExtensible(ns)); try { ns.x = 1 } catch (e) { log(e.name) }`,
			"r":    `export * from "a"; export { z as y } from "a"; export * as inner from "a"`,
			"a":    `export const x = 1, z = 2`,
		}, "inner,x,y,z 1 2 Module false|TypeError"},
		{"tdz", map[string]string{
			"main": `import { v } from "b"; export let w = 1;`,
			"b":    `import { w } from "main"; export let v = 1; try { w } catch (e) { log(e.name) }`,
		}, "ReferenceError"},
		{"import assignment", map[string]string{
			"main": `import { v } from "b"; try { v = 2 } catch (e) { log(e.name, v) }`,
			"b":    `export var v = 1`,
		}, "TypeError 1"},
		{"top-level await", map[string]string{
			"main": `import { v } from "b"; log("main", v)`,
			"b":    `log("b start"); export let v = await Promise.resolve(5); log("b end")`,
		}, "b start|b end|main 5"},
		{"import() and import.meta", map[string]string{
			"main": `log(import.meta.url); import("b").then(ns => log(ns.v, ns.default)); log("sync")`,
			"b":    `export const v = 3; export default import.meta.url`,
		}, "mod:main|sync|3 mod:b"},
		{"missing export", map[string]string{
			"main": `import { nope } from "b"`,
			"b":    `export const v = 3`,
		}, "error: SyntaxError: The requested module 'b' does not provide an export named 'nope'"},
		{"throw", map[string]string{
			"main": `import "b"; log("not run")`,
			"b":    `throw new Error("boom")`,
		}, "error: Error: boom"},
	} {
		if got := runModules(t, c.srcs); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
