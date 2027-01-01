package style

import (
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// InertSaid says whether any page has had anything inert by its style.
var InertSaid atomic.Bool

func init() {
	word := oneOf("auto", "inert")
	saidProp("interactivity", "auto", true, func(c *computer, v []css.Token) (string, bool) {
		k, ok := word(c, v)
		if k == "inert" {
			InertSaid.Store(true)
		}
		return k, ok
	})
	dom.StyledInert = func(n *dom.Node) bool {
		if !InertSaid.Load() {
			return false
		}
		c := Of(n)
		return c != nil && c.SaidValue("interactivity") == "inert"
	}
}
