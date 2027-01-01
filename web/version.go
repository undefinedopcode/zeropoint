package web

import (
	"slices"
	"strconv"
	"strings"
)

// Version is zeropoint's, as it tells sites: in its user agent and its
// client hints' brands. It's the day of the release, and from a day's
// second on which of them it is (2026.12.28.2), so that what can do more
// than the last doesn't pass for it. scripts/version.sh sets it.
const Version = "2027.1.2.10"

// brandVersion is a brand of the engine, for Sec-CH-UA and
// navigator.userAgentData.
type brandVersion struct{ Brand, Version string }

// majorVersion is Version's first number.
func majorVersion() int {
	n, _ := strconv.Atoi(strings.SplitN(Version, ".", 2)[0])
	return n
}

// uaBrands are the engine's brands, as Ladybird (another engine that
// isn't Chromium) gives its: Chrome's list for the Chrome version it's
// compatible with (chromeMajor), with zeropoint's brand where Chrome has
// "Google Chrome": the Chromium brand, and a GREASE brand made from that
// version, in the order it puts them in (so that servers parse the list
// rather than match it). full gives full versions
// (Sec-CH-UA-Full-Version-List), else major ones.
func uaBrands(full bool) []brandVersion {
	seed, _ := strconv.Atoi(chromeMajor)
	grease := greaseBrand(seed)
	chromium := brandVersion{"Chromium", chromeMajor}
	own := brandVersion{"zeropoint", strconv.Itoa(majorVersion())}
	if full {
		grease.Version += ".0.0.0"
		chromium.Version += ".0.0.0"
		own.Version = Version
	}
	// (Chromium's GenerateBrandVersionList: one of six orders, by the
	// version)
	orders := [6][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	o := orders[seed%6]
	bs := make([]brandVersion, 3)
	bs[o[0]], bs[o[1]], bs[o[2]] = grease, chromium, own
	if CurrentIdentity().NoChromium {
		bs = slices.DeleteFunc(bs, func(b brandVersion) bool { return b == chromium })
	}
	return bs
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
