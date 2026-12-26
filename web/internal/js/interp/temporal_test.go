package interp

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// TestTemporal is what test262 doesn't look at: that Temporal fills in
// when it's first looked at, whatever looks.
func TestTemporal(t *testing.T) {
	for _, src := range []string{
		`Object.keys(Temporal).length === 0 && Object.getOwnPropertyNames(Temporal).length === 9`,
		`"PlainDate" in Temporal`,
		`Object.freeze(Temporal), Object.isFrozen(Temporal) && Temporal.Now.instant() instanceof Temporal.Instant`,
		`Temporal.extra = 1, Temporal.extra === 1 && typeof Temporal.Now === "object"`,
		`delete Temporal.Now && !("Now" in Temporal) && Temporal.Instant.name === "Instant"`,
		`String(Temporal) === "[object Temporal]"`,
		`new Date(5).toTemporalInstant().toString() === "1970-01-01T00:00:00.005Z"`,
		`(d => d.constructor === Temporal.Instant)(new Date(5).toTemporalInstant())`,
		`Object.defineProperty(Temporal, "x", { value: 2 }), Temporal.x === 2 && Temporal.Duration.from("PT1H").hours === 1`,
		`Object.getOwnPropertyDescriptor(globalThis, "Temporal").enumerable === false`,
		`delete globalThis.Temporal && typeof Temporal === "undefined"`,
	} {
		rt := New()
		if v, err := rt.RunScript("t.js", src); err != nil || !v.AsBool() {
			t.Errorf("%s: %v %v", src, v, err)
		}
	}
	rt := New()
	rt.NativizeBuiltins()
	if rt.Temporal.fill == nil {
		t.Error("NativizeBuiltins filled Temporal in")
	}
	other := rt.NewRealm()
	rt.WithRealm(other, func() {
		if _, err := rt.RunScript("o.js", `var F = function () {}; F.prototype = null`); err != nil {
			t.Fatal(err)
		}
	})
	rt.hidden(rt.Global, "F", func() (v value.Value) {
		rt.WithRealm(other, func() { v, _ = rt.RunScript("o.js", `F`) })
		return
	}())
	v, err := rt.RunScript("t.js", `var d = Reflect.construct(Temporal.PlainTime, [], F); !(d instanceof Temporal.PlainTime) && Object.getPrototypeOf(d) !== Object.prototype && d.hour === 0`)
	if err != nil || !v.AsBool() {
		t.Error("another realm's prototype:", v, err)
	}
}
