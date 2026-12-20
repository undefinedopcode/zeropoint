package web

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

// For debugging a page, with ZEROPOINT_WEB_SAVE set to a directory, the
// bodies of its scripts' requests (fetch and XMLHttpRequest) are saved
// there: NNNN-name.body, and NNNN-name.head with the URL, status and
// headers. ZEROPOINT_WEB_SAVE_MATCH limits it to URLs containing that.
var (
	saveDir   = os.Getenv("ZEROPOINT_WEB_SAVE")
	saveMatch = os.Getenv("ZEROPOINT_WEB_SAVE_MATCH")
	saveSeq   atomic.Int64
	saveName  = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
)

// wantSave says whether a request to u has its body saved.
func wantSave(u string) bool {
	return saveDir != "" && strings.Contains(u, saveMatch)
}

// saveBody saves a request's reply and body (see saveDir).
func saveBody(via, method, u string, reply *hostReply, data []byte) {
	if !wantSave(u) || reply == nil {
		return
	}
	name := u
	if i := strings.IndexAny(name, "?#"); i >= 0 {
		name = name[:i]
	}
	name = strings.Trim(saveName.ReplaceAllString(strings.TrimPrefix(strings.TrimPrefix(name, "https://"), "http://"), "_"), "_")
	if len(name) > 80 {
		name = name[len(name)-80:]
	}
	base := filepath.Join(saveDir, fmt.Sprintf("%04d-%s", saveSeq.Add(1), name))
	var h strings.Builder
	fmt.Fprintf(&h, "%s %s\nvia %s\n%s\n%d %s\n", method, u, cmp.Or(via, "fetch"), time.Now().Format(time.RFC3339Nano), reply.Status, reply.StatusText)
	for _, kv := range reply.Headers {
		if len(kv) == 2 {
			fmt.Fprintf(&h, "%s: %s\n", kv[0], kv[1])
		}
	}
	os.MkdirAll(saveDir, 0o700)
	os.WriteFile(base+".head", []byte(h.String()), 0o600)
	os.WriteFile(base+".body", data, 0o600)
}
