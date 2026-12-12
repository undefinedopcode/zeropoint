package regexp

import (
	"strconv"
	"strings"
	"sync"
)

// Properties of strings (v mode only): \p{RGI_Emoji} and its parts.

var (
	emojiOnce sync.Once
	emojiSets map[string]*vSet
)

// stringProperty is the set \p{name} names if name is a property of
// strings.
func stringProperty(name string) (*vSet, bool) {
	if name != "RGI_Emoji" {
		if _, ok := emojiData[name]; !ok {
			return nil, false
		}
	}
	emojiOnce.Do(func() {
		emojiSets = map[string]*vSet{}
		all := &vSet{}
		for k, data := range emojiData {
			s := parseEmoji(data)
			emojiSets[k] = s
			all.body += s.body
			all.strs = append(all.strs, s.strs...)
		}
		all.plain = all.body != ""
		emojiSets["RGI_Emoji"] = all
	})
	s := emojiSets[name]
	return &vSet{body: s.body, plain: s.plain, strs: s.strs}, true
}

func parseEmoji(data string) *vSet {
	s := &vSet{}
	cp := func(h string) rune {
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			panic(err)
		}
		return rune(v)
	}
	var body strings.Builder
	for _, e := range strings.Fields(data) {
		switch {
		case strings.Contains(e, "-"):
			a, b, _ := strings.Cut(e, "-")
			body.WriteRune(cp(a))
			body.WriteByte('-')
			body.WriteRune(cp(b))
		case !strings.Contains(e, "."):
			body.WriteRune(cp(e))
		default:
			var str strings.Builder
			for _, h := range strings.Split(e, ".") {
				str.WriteRune(cp(h))
			}
			s.strs = append(s.strs, str.String())
		}
	}
	s.body = body.String()
	s.plain = s.body != ""
	return s
}
