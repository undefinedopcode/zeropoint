package web

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// dataResponse answers a request for a data: URL: its bytes, as its
// type (text/plain;charset=US-ASCII when it gives none), as browsers
// fetch them for scripts, modules, fetch() and XHR.
func dataResponse(r *Request) (*Response, error) {
	if r.Method != "" && r.Method != http.MethodGet {
		return nil, fmt.Errorf("data: URLs answer only GET")
	}
	s := r.URL.String()
	i := strings.IndexByte(s, ',')
	if i < 5 {
		return nil, fmt.Errorf("bad data URL")
	}
	b, err := dataURL(s)
	if err != nil {
		return nil, err
	}
	meta := strings.TrimSpace(s[5:i])
	if strings.HasSuffix(strings.ToLower(meta), ";base64") {
		meta = strings.TrimSpace(meta[:len(meta)-len(";base64")])
	}
	ctype, charset := "text/plain", "US-ASCII"
	if mt, params, err := mime.ParseMediaType(meta); meta != "" && !strings.HasPrefix(meta, ";") && err == nil {
		ctype, charset = mt, params["charset"]
	} else if cs, ok := strings.CutPrefix(meta, ";charset="); ok {
		charset = cs
	}
	full := ctype
	if charset != "" {
		full += ";charset=" + charset
	}
	h := http.Header{}
	h.Set("Content-Type", full)
	h.Set("Content-Length", strconv.Itoa(len(b)))
	return &Response{URL: r.URL, Status: 200, ContentType: ctype, Charset: charset, Header: h,
		Body: io.NopCloser(bytes.NewReader(b))}, nil
}
