package css

import "strings"

// referrerPolicies are what referrer-policy() may say.
var referrerPolicies = map[string]bool{"no-referrer": true, "no-referrer-when-downgrade": true, "same-origin": true, "origin": true,
	"strict-origin": true, "origin-when-cross-origin": true, "strict-origin-when-cross-origin": true, "unsafe-url": true}

// URLArgs reads what's in a url("…") written as a function: its address,
// and its modifiers as Chrome writes them, in its order (each with a
// space before it). false: it isn't one.
func URLArgs(in []Token) (u, mods string, ok bool) {
	in = TrimWS(in)
	if len(in) == 0 || in[0].Kind != String {
		return "", "", false
	}
	u = in[0].Value
	var said [3]string
	for rest := TrimWS(in[1:]); len(rest) > 0; {
		if rest[0].Kind != Function {
			return "", "", false
		}
		arg, end := Block(rest, 0)
		name := strings.ToLower(rest[0].Value)
		arg, rest = TrimWS(arg), TrimWS(rest[end:])
		if len(arg) != 1 {
			return "", "", false
		}
		i, v := 0, ""
		if arg[0].Kind == Ident {
			v = strings.ToLower(arg[0].Value)
		}
		switch {
		case name == "cross-origin" && (v == "anonymous" || v == "use-credentials"):
		case name == "integrity" && arg[0].Kind == String:
			i, v = 1, Serialize(arg)
		case name == "referrer-policy" && referrerPolicies[v]:
			i = 2
		default:
			return "", "", false
		}
		if said[i] != "" {
			return "", "", false
		}
		said[i] = " " + name + "(" + v + ")"
	}
	return u, said[0] + said[1] + said[2], true
}
