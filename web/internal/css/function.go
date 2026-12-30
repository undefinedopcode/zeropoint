package css

import "strings"

// CustomFunction is an @function rule: a custom function, --name().
type CustomFunction struct {
	// Prelude is its name, parameters and type, as written.
	Prelude []Token
	Body    []FunctionDecl
	Media   []MediaList
	Layer   int
}

// FunctionDecl is a declaration in an @function: a local variable's or
// result's, and the conditions it's under.
type FunctionDecl struct {
	Name      string
	Value     []Token
	Media     []MediaList
	Container [][]ContainerQuery
}

// functionBody reads an @function's declarations, in order.
func (p *parser) functionBody(ts []Token, c ctx) []FunctionDecl {
	var out []FunctionDecl
	if c.depth++; c.depth > maxNesting {
		return nil
	}
	for i := 0; i < len(ts); {
		switch ts[i].Kind {
		case Whitespace, Semicolon:
			i++
			continue
		case AtKeyword:
			name := ts[i].Value
			end, isBlock := prelude(ts, i+1)
			if !isBlock {
				i = end + 1
				continue
			}
			pre := TrimWS(ts[i+1 : end])
			body, next := Block(ts, end)
			i = next
			switch name {
			case "media":
				out = append(out, p.functionBody(body, c.withMedia(ParseMediaList(pre)))...)
			case "supports":
				if p.supports(pre) {
					out = append(out, p.functionBody(body, c)...)
				}
			case "container":
				if qs, ok := parseContainer(pre); ok {
					nc := c
					nc.container = append(c.container[:len(c.container):len(c.container)], qs)
					out = append(out, p.functionBody(body, nc)...)
				}
			}
			continue
		}
		end, isBlock := prelude(ts, i)
		if isBlock {
			// (a value with a {} in it, or a rule, which isn't one here)
			if e := declEnd(ts, i); e > 0 {
				end = e
			} else {
				_, i = Block(ts, end)
				continue
			}
		}
		if d, ok := functionDecl(ts[i:end]); ok {
			d.Media, d.Container = c.media, c.container
			out = append(out, d)
		}
		i = end + 1
	}
	return out
}

// declEnd is where the declaration of a custom property at i ends: its ;
// outside any block, or 0 if it isn't one.
func declEnd(ts []Token, i int) int {
	if ts[i].Kind != Ident || !strings.HasPrefix(ts[i].Value, "--") && !ts[i].IsIdent("result") {
		return 0
	}
	j := i + 1
	for j < len(ts) && ts[j].Kind == Whitespace {
		j++
	}
	if j >= len(ts) || ts[j].Kind != Colon {
		return 0
	}
	for d := 0; j < len(ts); j++ {
		switch ts[j].Kind {
		case Function, LParen, LBracket, LBrace:
			d++
		case RParen, RBracket, RBrace:
			d--
		case Semicolon:
			if d == 0 {
				return j
			}
		}
	}
	return len(ts)
}

func functionDecl(ts []Token) (FunctionDecl, bool) {
	ts = TrimWS(ts)
	if len(ts) < 2 || ts[0].Kind != Ident {
		return FunctionDecl{}, false
	}
	name := ts[0].Value
	if !strings.HasPrefix(name, "--") {
		if name = strings.ToLower(name); name != "result" {
			return FunctionDecl{}, false
		}
	}
	rest := TrimWS(ts[1:])
	if len(rest) == 0 || rest[0].Kind != Colon {
		return FunctionDecl{}, false
	}
	v := TrimWS(rest[1:])
	d := 0
	for _, t := range v {
		switch t.Kind {
		case Function, LParen, LBracket, LBrace:
			d++
		case RParen, RBracket, RBrace:
			d--
		}
		if d == 0 && t.Is('!') {
			return FunctionDecl{}, false
		}
	}
	return FunctionDecl{Name: name, Value: v}, true
}
