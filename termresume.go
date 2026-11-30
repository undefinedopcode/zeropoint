package zeropoint

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The Program Resume Protocol (OSC 7577, version 0.5): a program tells
// the terminal how to start it again in its current state, so a restored
// session can bring it back:
//
//	ESC ] 7577 ; pid=P:time=T:argv=B64,B64,...[:cwd=B64]:mac=HEX ST
//	ESC ] 7577 ; pid=P:time=T:clear=1:mac=HEX ST
//
// mac is hex SHA-256 of the body before ":mac=", then ":" and the token
// the terminal gave its shell in OSC7577_TOKEN, so only programs started
// in it can report. Engines check reports with ParseResume and send them
// as TerminalResume events; which to trust (atlantis's pkg/resume has
// rules) and keeping the records is the app's.

// ResumeEnv is the environment variable holding a terminal's token.
const ResumeEnv = "OSC7577_TOKEN"

// ResumeVerdict is what a resume report amounts to.
type ResumeVerdict uint8

const (
	ResumeIgnore ResumeVerdict = iota // not authentic, or stale: drop it
	ResumeSet                         // Pid's record is now Argv, Cwd
	ResumeClear                       // Pid has no record any more
	ResumeReject                      // authentic but malformed: drop Pid's record
)

// ResumeReport is a checked resume report.
type ResumeReport struct {
	Verdict ResumeVerdict
	Pid     int
	Time    time.Time
	Argv    []string // the program (a bare name or an absolute path) first
	Cwd     string   // absolute, or "" if not given
}

// TerminalResume reports a program telling the terminal how to resume it
// (OSC 7577), already authenticated. Reports that weren't are dropped.
type TerminalResume struct {
	ID string
	ResumeReport
}

func (TerminalResume) isEvent()                 {}
func (e TerminalResume) withID(id string) Event { e.ID = id; return e }

const (
	resumeWindow  = 60 * time.Second // a report's time may be this far from now
	resumeMaxArgs = 1024
)

// NewResumeToken is a new random token: 32 characters of [A-Za-z0-9_-].
func NewResumeToken() string {
	b := make([]byte, 24)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ParseResume checks a report's body (after "7577;") against token at
// now.
func ParseResume(body, token string, now time.Time) ResumeReport {
	var r ResumeReport
	if token == "" || body == "?" {
		return r
	}
	i := strings.LastIndex(body, ":mac=")
	if i < 0 {
		return r
	}
	signed, mac := body[:i], body[i+5:]
	if len(mac) != 64 || strings.ToLower(mac) != mac {
		return r
	}
	sum := sha256.Sum256([]byte(signed + ":" + token))
	if subtle.ConstantTimeCompare([]byte(mac), []byte(hex.EncodeToString(sum[:]))) != 1 {
		return r
	}

	// Authentic. The pid and time first: without them, nothing.
	pairs := map[string]string{}
	malformed := false
	for _, p := range strings.Split(signed, ":") {
		k, v, ok := strings.Cut(p, "=")
		if !ok || !resumeKey(k) || !resumeValue(v) {
			malformed = true
			continue
		}
		if _, dup := pairs[k]; dup {
			malformed = true
		}
		pairs[k] = v
	}
	pid, ok1 := resumeDecimal(pairs["pid"])
	t, ok2 := resumeDecimal(pairs["time"])
	if !ok1 || !ok2 || pid > 1<<31-1 {
		return r
	}
	r.Pid, r.Time = int(pid), time.Unix(t, 0)
	if d := now.Sub(r.Time); d > resumeWindow || d < -resumeWindow {
		return ResumeReport{}
	}
	r.Verdict = ResumeReject
	if malformed {
		return r
	}
	if need, ok := pairs["need"]; ok {
		for _, k := range strings.Split(need, ",") {
			switch k {
			case "pid", "time", "argv", "cwd", "clear", "need":
			default:
				return r
			}
		}
	}
	argv, hasArgv := pairs["argv"]
	clr, hasClear := pairs["clear"]
	switch {
	case hasArgv == hasClear:
		return r
	case hasClear:
		if clr == "1" {
			r.Verdict = ResumeClear
		}
		return r
	}
	parts := strings.Split(argv, ",")
	if len(parts) > resumeMaxArgs {
		return r
	}
	for k, p := range parts {
		s, ok := resumeText(p)
		if !ok || k == 0 && s == "" {
			return r
		}
		r.Argv = append(r.Argv, s)
	}
	// The program: a bare name (found on PATH) or an absolute path.
	if prog := r.Argv[0]; strings.HasPrefix(prog, "-") || strings.Contains(prog, "/") && !strings.HasPrefix(prog, "/") {
		r.Argv = nil
		return r
	}
	if v, ok := pairs["cwd"]; ok {
		s, ok := resumeText(v)
		if !ok || !strings.HasPrefix(s, "/") {
			r.Argv = nil
			return r
		}
		r.Cwd = s
	}
	r.Verdict = ResumeSet
	return r
}

func resumeKey(k string) bool {
	if k == "" {
		return false
	}
	for _, c := range []byte(k) {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

func resumeValue(v string) bool {
	for _, c := range []byte(v) {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("_.,+/=-", c) >= 0) {
			return false
		}
	}
	return true
}

// resumeDecimal parses a positive decimal without a leading zero.
func resumeDecimal(s string) (int64, bool) {
	if s == "" || s[0] == '0' {
		return 0, false
	}
	for _, c := range []byte(s) {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

// resumeText decodes base64 (padding optional) of UTF-8 without control
// characters.
func resumeText(v string) (string, bool) {
	b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
	if err != nil || !utf8.Valid(b) {
		return "", false
	}
	s := string(b)
	for _, c := range s {
		if c < 0x20 || c == 0x7f || c >= 0x80 && c <= 0x9f {
			return "", false
		}
	}
	return s, true
}
