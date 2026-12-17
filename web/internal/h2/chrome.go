package h2

// zeropoint's changes to x/net's HTTP/2 client (marked "(zeropoint)"),
// so that what it sends is as Chrome's is: its SETTINGS in Chrome's order
// without MAX_FRAME_SIZE, each HEADERS frame with Chrome's priority, and
// the pseudo-headers and headers in Chrome's order (httpcommon).

import (
	"strconv"
	"strings"
)

// chromeWeights are the weights Chrome gives streams by their urgency
// (its request priorities: highest, medium, low, lowest, idle…).
var chromeWeights = [8]uint16{256, 220, 183, 147, 110, 74, 37, 1}

// urgencyOf is a Priority header's urgency (u=0…7; 3 without one).
func urgencyOf(v string) int {
	for _, p := range strings.Split(v, ",") {
		if k, x, ok := strings.Cut(strings.TrimSpace(p), "="); ok && k == "u" {
			if n, err := strconv.Atoi(x); err == nil && n >= 0 && n <= 7 {
				return n
			}
		}
	}
	return 3
}
