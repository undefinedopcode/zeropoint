package style

import (
	"slices"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// meanings are what values set by scripts were before they were written
// down: a value is kept as its text, which has calculations and colours
// done to six digits, and a sixth of a wide box is out by then.
type meanings struct {
	mu   sync.Mutex
	of   map[string][]css.Token
	next []string // oldest first
}

var meant meanings

const mostMeanings = 4096

func (m *meanings) note(name, text string, ts []css.Token) {
	if !hasFunc(ts) {
		return
	}
	now := css.Tokenize(text)
	if slices.Equal(now, ts) {
		return
	}
	k := name + ":" + css.Serialize(now)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.of == nil {
		m.of = map[string][]css.Token{}
	}
	if _, ok := m.of[k]; !ok {
		if len(m.next) >= mostMeanings {
			delete(m.of, m.next[0])
			m.next = m.next[1:]
		}
		m.next = append(m.next, k)
	}
	m.of[k] = ts
}

// exact is ts, name's value, as it was meant.
func (m *meanings) exact(name string, ts []css.Token) []css.Token {
	if !hasFunc(ts) {
		return ts
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.of) > 0 {
		if v, ok := m.of[name+":"+css.Serialize(css.TrimWS(ts))]; ok {
			return v
		}
	}
	return ts
}

func hasFunc(ts []css.Token) bool {
	return slices.ContainsFunc(ts, func(t css.Token) bool { return t.Kind == css.Function })
}
