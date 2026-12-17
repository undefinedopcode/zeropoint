package httpcommon

// (zeropoint) The order Chrome sends a request's headers in.

import (
	"net/http"
	"slices"
	"strings"
)

// chromeRank is where a header goes: those Chrome sends, in its order
// (a navigation's: Chrome sends either the client hints first, as here,
// or after accept; this the more often), with the page's own (unknown)
// after cache-control.
var chromeRank = func() map[string]int {
	m := map[string]int{}
	for i, k := range []string{
		"content-length", "cache-control", "pragma",
		"", // (the page's own headers)
		"sec-ch-ua", "sec-ch-ua-mobile", "sec-ch-ua-platform", "sec-ch-ua-arch", "sec-ch-ua-bitness",
		"sec-ch-ua-full-version", "sec-ch-ua-full-version-list", "sec-ch-ua-model", "sec-ch-ua-platform-version",
		"sec-ch-ua-wow64", "sec-ch-prefers-color-scheme", "sec-ch-dpr", "sec-ch-viewport-width",
		"upgrade-insecure-requests", "user-agent", "content-type", "accept",
		"origin", "sec-fetch-storage-access", "sec-fetch-site", "sec-fetch-mode", "sec-fetch-user", "sec-fetch-dest",
		"referer", "accept-encoding", "accept-language", "cookie",
		"if-none-match", "if-modified-since", "range", "priority",
	} {
		m[k] = i
	}
	return m
}()

// chromeOrder is h's keys in the order Chrome would send them (the
// page's own, by name).
func chromeOrder(h http.Header) []string {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	rank := func(k string) int {
		if r, ok := chromeRank[strings.ToLower(k)]; ok {
			return r
		}
		return chromeRank[""]
	}
	slices.SortFunc(keys, func(a, b string) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	return keys
}
