package web

import "testing"

// Input values as each type's sanitization leaves them, and the
// constraints ValidityState reports: type, pattern, range, step and a
// custom error; checkValidity and validationMessage follow them.
func TestFormConstraints(t *testing.T) {
	s := &site{pages: map[string]string{"https://f.test/": `<!doctype html><form id=f></form>`}}
	z := scripted(t, s, "https://f.test/")
	got := eval(t, z, `function inp(t, a) { var e = document.createElement("input"); e.type = t; for (var k in a || {}) e.setAttribute(k, a[k]); document.getElementById("f").appendChild(e); return e; }
function san(t, v, a) { var e = inp(t, a); e.value = v; return e.value; }
function bad(t, v, a) { var e = inp(t, a); e.value = v; var r = []; for (var k in ValidityState.prototype) if (k !== "valid" && e.validity[k]) r.push(k); return r.join("+") || "ok"; }
var out = [
  san("text", "a\nb\r"), san("url", " http://x/ "), san("email", " a@b.c , d@e.f", {multiple: ""}), san("number", "1e3"), san("number", "1."), san("number", "+1"),
  san("range", "foo"), san("range", "7", {min: 0, max: 10, step: 5}), san("range", "99", {min: 0, max: 10}), san("range", "0.3", {step: "0.1"}),
  san("date", "2026-02-29"), san("date", "2024-02-29"), san("week", "2025-W53"), san("week", "2026-W52"), san("time", "10:00:00.500"), san("time", "10:00:00"),
  san("datetime-local", "2026-01-01 10:00"), san("color", "#ABCDEF"), san("color", "red"), san("month", "2026-13"),
  bad("email", "foo"), bad("email", "a@b.c"), bad("url", "foo"), bad("url", "http://foo.org"), bad("text", "abc", {pattern: "[a-z]+"}), bad("text", "ab1", {pattern: "[a-z]+"}),
  bad("number", "100", {min: 40, max: 50}), bad("number", "30", {min: 40}), bad("number", "41", {min: 40, step: 2}), bad("number", "41", {step: "any"}),
  bad("date", "2026-01-02", {step: 2, min: "2026-01-01"}), bad("time", "23:00", {min: "22:00", max: "02:00"}), bad("time", "12:00", {min: "22:00", max: "02:00"}),
  bad("text", "x", {pattern: "["}), bad("text", "de", {pattern: "a)(b"}), bad("email", "a@b.c,x", {multiple: ""})
];
var c = inp("text"); c.setCustomValidity("nope"); out.push(c.validity.customError, c.validationMessage, c.checkValidity());
c.setCustomValidity(""); out.push(c.validity.valid);
var n = inp("number", {min: 5}); n.value = "1"; var fired = 0; n.oninvalid = function () { fired++; }; out.push(n.checkValidity(), fired, n.validationMessage);
n.disabled = true; out.push(n.checkValidity(), n.validationMessage);
JSON.stringify(out)`)
	want := `["ab","http://x/","a@b.c,d@e.f","1e3","","","50","5","10","0.3",` +
		`"","2024-02-29","","2026-W52","10:00:00.500","10:00:00","2026-01-01T10:00","#abcdef","#000000","",` +
		`"typeMismatch","ok","typeMismatch","ok","ok","patternMismatch",` +
		`"rangeOverflow","rangeUnderflow","stepMismatch","ok",` +
		`"stepMismatch","ok","rangeUnderflow+rangeOverflow",` +
		`"ok","ok","typeMismatch",` +
		`true,"nope",false,true,false,1,"Value must be greater than or equal to 5.",true,""]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
