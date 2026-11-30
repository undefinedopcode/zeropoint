//go:build ghostty

package ghostty

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	gt "go.mitchellh.com/libghostty"

	zp "github.com/undefinedopcode/zeropoint"
)

// What programs do for the app (the bell, notifications, the working
// directory, progress and status, prompt marks, clipboard writes):
// libghostty calls these while it reads output, with the terminal held,
// so they queue zeropoint events that Update hands over.

func (t *Terminal) effectOptions() []gt.TerminalOption {
	add := func(e zp.TermEffect) { t.effects = append(t.effects, e) }
	limit := t.opts.OSCLimit
	if limit == 0 {
		limit = 64 << 10
	}
	limit = max(limit, 64) // OSC 7577 reports always
	return []gt.TerminalOption{
		gt.WithReset(func(*gt.Terminal) { add(zp.TerminalReset{}) }),
		gt.WithUnknownMaxBytes(uint(limit)),
		gt.WithUnknownSequence(func(_ *gt.Terminal, seq gt.TerminalUnknownSequence) {
			if seq.Tag != gt.TerminalUnknownSequenceOSC {
				return
			}
			num, body, _ := strings.Cut(string(seq.OSC.Content), ";")
			n, err := strconv.Atoi(num)
			if err != nil {
				return
			}
			if n == 7577 {
				if !t.opts.NoResume && !seq.OSC.Truncated {
					if r := zp.ParseResume(body, t.opts.ResumeToken, time.Now()); r.Verdict != zp.ResumeIgnore {
						add(zp.TerminalResume{ResumeReport: r})
					}
				}
				return
			}
			if t.opts.OSCLimit >= 0 {
				add(zp.TerminalOSC{Number: n, Body: body, Truncated: seq.OSC.Truncated})
			}
		}),
		gt.WithBell(func(*gt.Terminal) { add(zp.TerminalBell{}) }),
		gt.WithDesktopNotification(func(_ *gt.Terminal, n gt.TerminalDesktopNotification) {
			add(zp.TerminalNotify{Title: n.Title, Body: n.Body})
		}),
		gt.WithPwdChanged(func(vt *gt.Terminal) {
			if dir, err := vt.Pwd(); err == nil {
				add(zp.TerminalCwd{Dir: dirOf(dir)})
			}
		}),
		gt.WithProgressReport(func(_ *gt.Terminal, r gt.TerminalProgressReport) {
			st := zp.TermProgressSet
			switch r.State {
			case gt.TerminalProgressStateRemove:
				st = zp.TermProgressRemove
			case gt.TerminalProgressStateError:
				st = zp.TermProgressError
			case gt.TerminalProgressStateIndeterminate:
				st = zp.TermProgressIndeterminate
			case gt.TerminalProgressStatePause:
				st = zp.TermProgressPause
			}
			add(zp.TerminalProgress{State: st, Percent: int(r.Progress)})
		}),
		gt.WithProgramStatus(func(_ *gt.Terminal, s gt.ProgramStatus) {
			var st zp.TermStatusState
			switch s.State {
			case gt.ProgramStatusStateIdle:
				st = zp.TermStatusIdle
			case gt.ProgramStatusStateWorking:
				st = zp.TermStatusWorking
			case gt.ProgramStatusStateDone:
				st = zp.TermStatusDone
			case gt.ProgramStatusStateBlocked:
				st = zp.TermStatusBlocked
			case gt.ProgramStatusStateError:
				st = zp.TermStatusError
			case gt.ProgramStatusStateClear:
				st = zp.TermStatusClear
			default:
				return // a state from a later protocol version
			}
			var kind zp.TermStatusKind
			switch s.Kind {
			case gt.ProgramStatusKindPermission:
				kind = zp.TermNeedsPermission
			case gt.ProgramStatusKindQuestion:
				kind = zp.TermNeedsAnswer
			case gt.ProgramStatusKindAuth:
				kind = zp.TermNeedsAuth
			}
			add(zp.TerminalStatus{Record: s.ID, State: st, Kind: kind, Progress: int(s.Progress), App: s.App, Title: s.Title, Message: s.Message})
		}),
		gt.WithSemanticPrompt(func(_ *gt.Terminal, p gt.TerminalSemanticPrompt) {
			var step zp.TermPromptStep
			switch p.Kind {
			case gt.SemanticPromptStart:
				if p.PromptKind != gt.PromptPrimary {
					return // right, continuation and secondary prompts
				}
				step = zp.TermPromptShown
			case gt.SemanticPromptInputStart:
				step = zp.TermPromptInput
			case gt.SemanticPromptOutputStart:
				step = zp.TermPromptRunning
			case gt.SemanticPromptCommandEnd:
				step = zp.TermPromptEnded
			default:
				return
			}
			add(zp.TerminalPrompt{Step: step, ExitCode: p.ExitCode, HasExit: p.HasExitCode})
		}),
		gt.WithClipboardWrite(func(_ *gt.Terminal, w gt.ClipboardWrite) gt.ClipboardWriteReply {
			text, ok := "", len(w.Contents) == 0 // empty: clear it
			for _, c := range w.Contents {
				if c.MIME == "" || strings.HasPrefix(c.MIME, "text/plain") {
					text, ok = string(c.Data), true
					break
				}
			}
			if !ok {
				return gt.ClipboardWriteReply{Result: gt.ClipboardWriteUnsupported}
			}
			add(zp.TerminalClipboard{Text: text, Primary: w.Location != gt.ClipboardLocationStandard})
			return gt.ClipboardWriteReply{Result: gt.ClipboardWriteSuccess}
		}),
		gt.WithClipboardRead(func(*gt.Terminal, gt.ClipboardRead) gt.ClipboardReadReply {
			return gt.ClipboardReadReply{Result: gt.ClipboardReadDenied} // it could leak secrets
		}),
	}
}

// dirOf is the path in an OSC 7 file:// URL (from any host), or s.
func dirOf(s string) string {
	rest, ok := strings.CutPrefix(s, "file://")
	if !ok {
		return s
	}
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		rest = rest[i:]
	}
	if p, err := url.PathUnescape(rest); err == nil {
		return p
	}
	return rest
}
