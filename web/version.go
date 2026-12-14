package web

import (
	"strconv"
	"strings"
)

// Version is zeropoint's, as it tells sites: in its user agent and its
// client hints' brands.
const Version = "0.1.0"

// brandVersion is a brand of the engine, for Sec-CH-UA and
// navigator.userAgentData.
type brandVersion struct{ Brand, Version string }

// majorVersion is Version's first number.
func majorVersion() int {
	n, _ := strconv.Atoi(strings.SplitN(Version, ".", 2)[0])
	return n
}

// uaBrands are the engine's brands: zeropoint's own (it isn't Chromium,
// so it doesn't say it is), and a GREASE brand made as Chromium makes
// its, from the major version (its punctuation, version and place), so
// that servers parse the list rather than match it. full gives full
// versions (Sec-CH-UA-Full-Version-List), else major ones.
func uaBrands(full bool) []brandVersion {
	seed := majorVersion()
	grease := greaseBrand(seed)
	own := brandVersion{"zeropoint", strconv.Itoa(seed)}
	if full {
		grease.Version += ".0.0.0"
		own.Version = Version
	}
	if seed%2 == 1 {
		return []brandVersion{own, grease}
	}
	return []brandVersion{grease, own}
}

// formatBrands is brands as Sec-CH-UA has them.
func formatBrands(bs []brandVersion) string {
	var parts []string
	for _, b := range bs {
		parts = append(parts, strconv.Quote(b.Brand)+`;v=`+strconv.Quote(b.Version))
	}
	return strings.Join(parts, ", ")
}

// greaseBrand is Chromium's GREASE brand for major version seed.
func greaseBrand(seed int) brandVersion {
	chars := []string{" ", "(", ":", "-", ".", "/", ")", ";", "=", "?", "_"}
	versions := []string{"8", "99", "24"}
	return brandVersion{"Not" + chars[seed%len(chars)] + "A" + chars[(seed+1)%len(chars)] + "Brand", versions[seed%3]}
}
