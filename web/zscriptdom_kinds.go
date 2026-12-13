package web

import "strings"

// plainHTML are the HTML elements whose interface is HTMLElement itself
// (and those whose own interface we don't have yet): every other tag
// outside htmlKinds, but for a custom element's name, is an
// HTMLUnknownElement, as for <foo> or <blink>. (Pages and feature tests
// tell elements a browser knows by it.)
var plainHTML = set(strings.Fields(`abbr address article aside b bdi bdo cite code dd dfn dt em figcaption figure
	footer header hgroup i kbd main mark nav noscript rp rt ruby s samp search section small strong sub
	summary sup u var wbr acronym basefont big center nobr noembed noframes plaintext rb rtc strike tt
	xmp listing marquee frame frameset font param selectedcontent`)...)

// unknownTag says an HTML element of this tag is an HTMLUnknownElement.
func unknownTag(tag string) bool {
	if _, ok := htmlKinds[tag]; ok {
		return false
	}
	return !plainHTML[tag] && !strings.Contains(tag, "-")
}
