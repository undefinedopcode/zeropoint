// Package regexp is the engine's regular expressions: a JS pattern and
// flags compiled with regexp2 (in its ECMAScript mode), matched against
// atom strings by UTF-16 code unit, or by code point with the u or v
// flag. The pattern rewrites (v's set notation, a fast ".", astral
// characters) come from the sobek fork.
package regexp

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/dlclark/regexp2/v2"
	"github.com/dlclark/regexp2/v2/syntax"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
)

// Flags are a regexp's flags.
type Flags struct {
	Global, IgnoreCase, Multiline, DotAll, Sticky, Unicode, UnicodeSets, HasIndices bool
}

// ParseFlags parses a flags string: false if a flag is unknown or
// repeated (or both u and v).
func ParseFlags(s string) (Flags, bool) {
	var f Flags
	for _, c := range s {
		var p *bool
		switch c {
		case 'd':
			p = &f.HasIndices
		case 'g':
			p = &f.Global
		case 'i':
			p = &f.IgnoreCase
		case 'm':
			p = &f.Multiline
		case 's':
			p = &f.DotAll
		case 'u':
			p = &f.Unicode
		case 'v':
			p = &f.UnicodeSets
		case 'y':
			p = &f.Sticky
		default:
			return f, false
		}
		if *p {
			return f, false
		}
		*p = true
	}
	return f, !(f.Unicode && f.UnicodeSets)
}

// String is the flags in their canonical order ("dgimsuvy").
func (f Flags) String() string {
	var b []byte
	for _, x := range []struct {
		on bool
		c  byte
	}{{f.HasIndices, 'd'}, {f.Global, 'g'}, {f.IgnoreCase, 'i'}, {f.Multiline, 'm'}, {f.DotAll, 's'}, {f.Unicode, 'u'}, {f.UnicodeSets, 'v'}, {f.Sticky, 'y'}} {
		if x.on {
			b = append(b, x.c)
		}
	}
	return string(b)
}

// Pattern is a compiled pattern. It's safe for concurrent use; a
// Matcher (one per RegExp object) is not.
type Pattern struct {
	Flags
	full bool // match by code point (u or v)
	lazy *lazyRx

	namesOnce sync.Once
	names     []string // by group number ("" for an unnamed group)
	hasNames  bool
}

// lazyRx is a pattern checked but not yet made into a matcher: that's
// done when it's first used, since a page's scripts hold thousands of
// patterns most of which never run.
type lazyRx struct {
	once    sync.Once
	src     string
	opts    regexp2.RegexOptions
	rx      *regexp2.Regexp
	timeout time.Duration // (Bounded's: 0, none)

	// anchored is the pattern for a sticky match: only at its start, so
	// one that fails costs no search ahead (split tries every index).
	anchoredOnce sync.Once
	anchored     *regexp2.Regexp
}

func (l *lazyRx) getAnchored() *regexp2.Regexp {
	l.anchoredOnce.Do(func() {
		rx, err := regexp2.Compile(`(?u:\G)(?:`+l.src+`)`, l.opts) // (\G is an anchor where u is on)
		if err != nil {
			rx = nil // (the unanchored one, then, checked after)
		}
		l.anchored = rx
	})
	return l.anchored
}

func (l *lazyRx) get() *regexp2.Regexp {
	l.once.Do(func() {
		rx, err := regexp2.Compile(l.src, l.opts)
		if err != nil {
			// (checked already: a pattern that never matches, not a panic)
			rx = regexp2.MustCompile(`[^\s\S]`, regexp2.ECMAScript)
		}
		if l.timeout > 0 {
			rx.MatchTimeout = l.timeout
		}
		l.rx = rx
	})
	return l.rx
}

type cacheKey struct {
	src  string
	opts regexp2.RegexOptions
}

// cache holds the patterns checked so far, up to cacheMax of them.
var (
	cache    sync.Map // cacheKey: *lazyRx
	cached   atomic.Int64
	cacheMax = int64(50000)
)

// v8Reason is why a pattern's invalid, as V8 says it (its words are
// what pages see in the SyntaxError's message).
func v8Reason(err error) string {
	var se *syntax.Error
	if errors.As(err, &se) {
		switch se.Code {
		case syntax.ErrMissingParen:
			return "Unterminated group"
		case syntax.ErrUnexpectedParen:
			return "Unmatched ')'"
		case syntax.ErrInvalidRepeatSize:
			return "numbers out of order in {} quantifier"
		case syntax.ErrInvalidCharRange, syntax.ErrReversedCharRange:
			return "Range out of order in character class"
		case syntax.ErrMissingRepeatArgument, syntax.ErrInvalidRepeatOp, syntax.ErrQuantifiedAssertion:
			return "Nothing to repeat"
		case syntax.ErrDuplicateGroupName:
			return "Duplicate capture group name"
		case syntax.ErrInvalidECMAGroupName, syntax.ErrInvalidGroupName:
			return "Invalid capture group name"
		case syntax.ErrUndefinedNameRef:
			return "Invalid named capture referenced"
		case syntax.ErrMalformedNameRef:
			return "Invalid named reference"
		case syntax.ErrInvalidHex, syntax.ErrTooFewHex:
			return "Invalid Unicode escape"
		case syntax.ErrUnrecognizedEscape:
			return "Invalid escape"
		case syntax.ErrIllegalEndEscape:
			return "\\ at end of pattern"
		case syntax.ErrUnterminatedBracket:
			return "Unterminated character class"
		case syntax.ErrUnknownSlashP, syntax.ErrMalformedSlashP, syntax.ErrIncompleteSlashP:
			return "Invalid property name"
		case syntax.ErrUnrecognizedGrouping:
			return "Invalid group"
		case syntax.ErrUndefinedBackRef:
			return "Invalid decimal escape"
		case syntax.ErrMissingControl, syntax.ErrUnrecognizedControl:
			return "Invalid unicode escape"
		}
		return se.Code.String()
	}
	// (ours: validate's and vflag's, V8's words in lower case)
	m := err.Error()
	switch m {
	case "lone ]":
		return "Lone quantifier brackets"
	case "invalid unicode escape":
		return "Invalid Unicode escape"
	}
	if m != "" && m[0] >= 'a' && m[0] <= 'z' {
		m = string(m[0]-'a'+'A') + m[1:]
	}
	return m
}

// Compile compiles source (as SourceText makes it from a pattern
// string) with flags.
func Compile(source, flags string) (*Pattern, error) {
	f, ok := ParseFlags(flags)
	if !ok {
		return nil, fmt.Errorf("Invalid flags supplied to RegExp constructor '%s'", flags)
	}
	flags = f.String()
	src := source
	full := f.Unicode || f.UnicodeSets
	if f.UnicodeSets {
		s, err := convertRegexpSets(src)
		if err != nil {
			return nil, fmt.Errorf("Invalid regular expression: /%s/%s: %s", source, flags, v8Reason(err))
		}
		src = s // (as u would have it, which is what's checked)
	}
	if err := validate(src, full); err != nil {
		return nil, fmt.Errorf("Invalid regular expression: /%s/%s: %s", source, flags, v8Reason(err))
	}
	if f.IgnoreCase && !f.DotAll && !modifiesDotAll(src) {
		src = fastDot(src)
	}
	src = clampQuantifiers(src)
	if full {
		src = toUnicode(src)
	} else {
		src = distinctClasses(toUTF16(src))
	}
	opts := regexp2.ECMAScript
	if f.Multiline {
		opts |= regexp2.Multiline
	}
	if f.DotAll {
		opts |= regexp2.Singleline
	}
	if f.IgnoreCase {
		opts |= regexp2.IgnoreCase
	}
	if full {
		opts |= regexp2.Unicode
	}
	k := cacheKey{src, opts}
	l, ok := cache.Load(k)
	if !ok {
		if _, err := syntax.Parse(src, syntax.ParseOptions{RegexOptions: syntax.RegexOptions(opts)}); err != nil {
			return nil, fmt.Errorf("Invalid regular expression: /%s/%s: %s", source, flags, v8Reason(err))
		}
		if cached.Add(1) > cacheMax {
			cache.Clear() // (a page making patterns without end)
			cached.Store(0)
		}
		l, _ = cache.LoadOrStore(k, &lazyRx{src: src, opts: opts})
	}
	return &Pattern{Flags: f, full: full, lazy: l.(*lazyRx)}, nil
}

// Bounded is p, but a match taking longer than d fails (Exec's error
// wraps ErrTimeout): for patterns run where a page's script didn't ask
// (form validation's), which mustn't hang the page.
func (p *Pattern) Bounded(d time.Duration) *Pattern {
	return &Pattern{Flags: p.Flags, full: p.full, lazy: &lazyRx{src: p.lazy.src, opts: p.lazy.opts, timeout: d}}
}

// ErrTimeout is what a Bounded pattern's match that ran out of time
// fails with.
var ErrTimeout = regexp2.ErrMatchTimeout

// GroupNames is the pattern's capture groups' names, by number (group 0
// the whole match; "" for an unnamed group), and whether any is named.
func (p *Pattern) GroupNames() ([]string, bool) {
	p.namesOnce.Do(func() {
		rx := p.lazy.get()
		nums := rx.GetGroupNumbers()
		n := 0
		for _, g := range nums {
			n = max(n, g+1)
		}
		p.names = make([]string, n)
		for _, g := range nums {
			if name := rx.GroupNameFromNumber(g); g > 0 && name != "" && name != strconv.Itoa(g) {
				p.names[g] = name
				p.hasNames = true
			}
		}
	})
	return p.names, p.hasNames
}

// Matcher matches a pattern, keeping the last subject's conversion for
// the next match on it (a global regexp's loop).
type Matcher struct {
	P      *Pattern
	last   *atom.String
	runes  []rune
	posMap []int // (by code point) each rune's code unit index, and the length
}

// NewMatcher makes a matcher for p.
func NewMatcher(p *Pattern) *Matcher { return &Matcher{P: p} }

// Exec matches from code unit start: each group's start and end (-1, -1
// where a group didn't take part), or nil for no match. With sticky
// the match must begin at start.
func (m *Matcher) Exec(s *atom.String, start int, sticky bool) ([]int, error) {
	if start > s.Len() {
		return nil, nil
	}
	if m.last != s {
		m.last = s
		m.runes, m.posMap = subjectRunes(s, m.P.full)
	}
	runes, posMap := m.runes, m.posMap
	from := start
	if posMap != nil {
		from = sort.SearchInts(posMap, start)
		if from < len(posMap) && posMap[from] != start {
			// (start is inside a surrogate pair: there, the low half)
			from--
			_, lo := utf16.EncodeRune(runes[from])
			saved := runes[from]
			runes[from] = lo
			defer func() { runes[from] = saved }()
		}
	}
	rx := m.P.lazy.get()
	if sticky {
		if a := m.P.lazy.getAnchored(); a != nil {
			rx = a
		}
	}
	var out []int
	err := rx.FindRunesMatches(runes, from, func(match regexp2.MatchView) bool {
		n := match.GroupCount()
		out = make([]int, 2*n)
		for i := range n {
			if st, l, ok := match.GroupRange(i); ok {
				if posMap != nil {
					out[2*i], out[2*i+1] = posMap[st], posMap[st+l]
				} else {
					out[2*i], out[2*i+1] = st, st+l
				}
			} else {
				out[2*i], out[2*i+1] = -1, -1
			}
		}
		return false
	})
	if err != nil {
		return nil, err
	}
	if out != nil && sticky && out[0] != start {
		return nil, nil
	}
	return out, nil
}

// subjectRunes is s as regexp2's input: its code units, or (full) its
// code points (lone surrogates as themselves) with each one's code unit
// index.
func subjectRunes(s *atom.String, full bool) ([]rune, []int) {
	n := s.Len()
	runes := make([]rune, 0, n)
	if s.IsLatin1() {
		for _, c := range []byte(s.Latin1()) {
			runes = append(runes, rune(c))
		}
		if !full {
			return runes, nil
		}
		pos := make([]int, n+1)
		for i := range pos {
			pos[i] = i
		}
		return runes, pos
	}
	u := s.UTF16()
	if !full {
		for _, c := range u {
			runes = append(runes, rune(c))
		}
		return runes, nil
	}
	pos := make([]int, 0, n+1)
	for i := 0; i < len(u); i++ {
		pos = append(pos, i)
		c := rune(u[i])
		if utf16.IsSurrogate(c) && c < 0xDC00 && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] < 0xE000 {
			c = utf16.DecodeRune(c, rune(u[i+1]))
			i++
		}
		runes = append(runes, c)
	}
	pos = append(pos, len(u))
	return runes, pos
}

// SourceText is a pattern string as Compile takes it: Go text, with lone
// surrogates written as \uXXXX escapes.
func SourceText(s *atom.String) string {
	if s.IsLatin1() {
		return s.String()
	}
	u := s.UTF16()
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		c := rune(u[i])
		if utf16.IsSurrogate(c) {
			if c < 0xDC00 && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] < 0xE000 {
				b.WriteRune(utf16.DecodeRune(c, rune(u[i+1])))
				i++
				continue
			}
			if i > 0 && u[i-1] == '\\' {
				b.WriteByte('\\')
			}
			fmt.Fprintf(&b, `\u%04X`, c)
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}

// ---- pattern rewrites (from the sobek fork)

// modifiesDotAll reports whether src may have a (?s:...) modifier group,
// whose "." fastDot would get wrong.
func modifiesDotAll(src string) bool {
	for i := 0; ; {
		j := strings.Index(src[i:], "(?")
		if j < 0 {
			return false
		}
		i += j + 2
		k := i
		for k < len(src) && strings.IndexByte("ims-", src[k]) >= 0 {
			k++
		}
		if k < len(src) && src[k] == ':' && strings.IndexByte(src[i:k], 's') >= 0 {
			return true
		}
	}
}

// clampQuantifiers caps quantifier counts at regexp2's limit (2^31-1):
// no subject is that long, so the pattern matches the same.
func clampQuantifiers(src string) string {
	if !strings.Contains(src, "{") {
		return src
	}
	var b strings.Builder
	for i := 0; i < len(src); i++ {
		c := src[i]
		b.WriteByte(c)
		if c == '\\' && i+1 < len(src) {
			i++
			b.WriteByte(src[i])
			continue
		}
		if c != '{' && c != ',' {
			continue
		}
		j := i + 1
		for j < len(src) && src[j] >= '0' && src[j] <= '9' {
			j++
		}
		if d := src[i+1 : j]; len(d) >= 10 && j < len(src) && (src[j] == '}' || src[j] == ',') {
			if n, err := strconv.ParseUint(d, 10, 64); err != nil || n > math.MaxInt32 {
				d = strconv.Itoa(math.MaxInt32)
			}
			b.WriteString(d)
			i = j - 1
		}
	}
	return b.String()
}

// fastDot rewrites "." outside classes as [^\n\r  ], which it
// is exactly without the s flag. Under i, regexp2 compiles "." as a
// case-folded class of nearly every character, ~13ms a time (routers
// build such patterns per route); the class takes microseconds.
func fastDot(src string) string {
	if !strings.Contains(src, ".") {
		return src
	}
	var b strings.Builder
	cls := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '\\':
			b.WriteByte(c)
			if i+1 < len(src) {
				i++
				b.WriteByte(src[i])
			}
			continue
		case cls:
			if c == ']' {
				cls = false
			}
		case c == '[':
			cls = true
		case c == '.':
			b.WriteString(`[^\n\r  ]`)
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func decodeHex(s string) (int, bool) {
	n, err := strconv.ParseUint(s, 16, 32)
	return int(n), err == nil
}

// distinctClasses works round regexp2 (2.13 to 2.18) taking two classes
// for one if they differ only in surrogates (its key for a class has them
// all as U+FFFD), so /[\ud800-\udbff][\udc00-\udfff]/ never matched: each
// class with surrogates in it also gets characters of its own, past
// U+FFFF, that no subject has (without the u flag, they're code units).
// Some, not one: it tries a class of a few as strings, again with U+FFFD.
func distinctClasses(p string) string {
	if strings.Count(p, "[") < 2 || !strings.Contains(p, `\ud`) && !strings.Contains(p, `\uD`) {
		return p
	}
	var out strings.Builder
	n := 0
	for i := 0; i < len(p); {
		switch p[i] {
		case '\\':
			end := min(i+2, len(p))
			out.WriteString(p[i:end])
			i = end
			continue
		case '[':
		default:
			out.WriteByte(p[i])
			i++
			continue
		}
		end, has := i+1, false
		for end < len(p) && p[end] != ']' {
			if p[end] == '\\' {
				if end+3 < len(p) && p[end+1] == 'u' && p[end+2]|0x20 == 'd' && p[end+3] >= '8' {
					has = true
				}
				end++
			}
			end++
		}
		end = min(end+1, len(p))
		class := p[i:end]
		if has {
			head := "["
			if strings.HasPrefix(class, "[^") {
				head = "[^"
			}
			out.WriteString(head)
			from := rune(0x20000 + n*64) // (ideographs: no case)
			out.WriteRune(from)
			out.WriteByte('-')
			out.WriteRune(from + 63)
			if class = class[len(head):]; class[0] == '-' {
				out.WriteByte('\\')
			}
			n = (n + 1) & 0x1ff
		}
		out.WriteString(class)
		i = end
	}
	return out.String()
}

// toUnicode turns \uXXXX\uXXXX surrogate pairs into the characters.
func toUnicode(p string) string {
	var sb strings.Builder
	pos := 0
	for i := 0; i < len(p)-11; {
		r, size := utf8.DecodeRuneInString(p[i:])
		if r == '\\' {
			i++
			if p[i] == 'u' && p[i+5] == '\\' && p[i+6] == 'u' {
				if first, ok := decodeHex(p[i+1 : i+5]); ok && first >= 0xD800 && first < 0xDC00 {
					if second, ok := decodeHex(p[i+7 : i+11]); ok && second >= 0xDC00 && second < 0xE000 {
						sb.WriteString(p[pos : i-1])
						sb.WriteRune(utf16.DecodeRune(rune(first), rune(second)))
						i += 11
						pos = i
						continue
					}
				}
			}
			i++
		} else {
			i += size
		}
	}
	if pos > 0 {
		sb.WriteString(p[pos:])
		return sb.String()
	}
	return p
}

// toUTF16 turns astral characters into \uXXXX\uXXXX pairs (matched by
// code unit).
func toUTF16(p string) string {
	var sb strings.Builder
	pos := 0
	var prev rune
	for i := 0; i < len(p); {
		r, size := utf8.DecodeRuneInString(p[i:])
		if r > 0xFFFF {
			sb.WriteString(p[pos:i])
			if prev == '\\' {
				sb.WriteRune('\\')
			}
			first, second := utf16.EncodeRune(r)
			fmt.Fprintf(&sb, `\u%04X\u%04X`, first, second)
			pos = i + size
		}
		i += size
		prev = r
	}
	if pos > 0 {
		sb.WriteString(p[pos:])
		return sb.String()
	}
	return p
}
