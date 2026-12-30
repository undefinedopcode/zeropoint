package regexp

import (
	"errors"
	"strings"
)

// validate reports the early errors regexp2 doesn't: group modifiers
// other than ES2025's (?ims-ims:...), and under u identity escapes
// of non-syntax characters and lone braces.
func validate(src string, full bool) error {
	class := false
	atom, next := false, false // whether what's before can be repeated
	for i := 0; i < len(src); i++ {
		c := src[i]
		atom, next = next, strings.IndexByte("(|^$*+?", c) < 0
		switch {
		case c == '\\':
			if i+1 == len(src) {
				return errors.New("\\ at end of pattern")
			}
			i++
			next = src[i] != 'b' && src[i] != 'B'
			if full {
				if err := checkEscape(src, i, class); err != nil {
					return err
				}
			}
			if c := src[i]; c == 'p' || c == 'P' || c == 'u' || c == 'k' {
				// (\p{...}, \u{...}, \k<...>: past the braces)
				if i+1 < len(src) && (src[i+1] == '{' || src[i+1] == '<') {
					if j := strings.IndexAny(src[i:], "}>"); j > 0 {
						i += j
					}
				}
			}
		case class:
			if c == ']' {
				class = false
			}
		case c == '[':
			class = true
		case full && c == ']':
			return errors.New("lone ]")
		case c == '(' && strings.HasPrefix(src[i+1:], "?"):
			if err := checkGroup(src[i+2:]); err != nil {
				return err
			}
			if strings.HasPrefix(src[i+2:], "<") && !strings.HasPrefix(src[i+3:], "=") && !strings.HasPrefix(src[i+3:], "!") {
				if j := strings.IndexByte(src[i:], '>'); j > 0 {
					i += j // (past a group name, which may hold \u{...})
				}
			}
		case full && (c == '{' || c == '}'):
			if c == '{' && quantifierAt(src[i:]) && i > 0 {
				i += strings.IndexByte(src[i:], '}')
				next = false
				continue
			}
			if c == '{' && atom {
				return errors.New("incomplete quantifier")
			}
			return errors.New("lone quantifier brackets")
		}
	}
	return nil
}

func quantifierAt(s string) bool {
	j := 1
	digits := 0
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j, digits = j+1, digits+1
	}
	if digits == 0 {
		return false
	}
	if j < len(s) && s[j] == ',' {
		j++
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
	}
	return j < len(s) && s[j] == '}'
}

// checkGroup checks what follows "(?".
func checkGroup(s string) error {
	if s == "" {
		return errors.New("invalid group")
	}
	switch s[0] {
	case ':', '=', '!':
		return nil
	case '<':
		return nil // lookbehind or a named group (regexp2 checks the name)
	}
	var seen [2]string
	side := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case 'i', 'm', 's':
			if strings.IndexByte(seen[0], c) >= 0 || strings.IndexByte(seen[1], c) >= 0 {
				return errors.New("repeated flag in modifiers")
			}
			seen[side] += string(c)
		case '-':
			if side == 1 {
				return errors.New("invalid group")
			}
			side = 1
		case ':':
			if side == 1 && seen[0] == "" && seen[1] == "" {
				return errors.New("invalid group")
			}
			return nil
		default:
			return errors.New("invalid group")
		}
	}
	return errors.New("invalid group")
}

// checkEscape checks the escape at src[i] (after its backslash) under
// u: only syntax characters, "/", "-" in a class, and the escapes
// with meanings.
func checkEscape(src string, i int, class bool) error {
	c := src[i]
	if strings.IndexByte(`^$\.*+?()[]{}|/`, c) >= 0 || c == '-' && class ||
		strings.IndexByte("dDwWsSbBfnrtvcxupPk0123456789", c) >= 0 && !(class && (c == 'B' || c == 'k')) && !(c == 'k' && !strings.HasPrefix(src[i+1:], "<")) {
		return nil
	}
	if c == 'k' && !class {
		return errors.New("invalid named reference")
	}
	return errors.New("invalid escape")
}
