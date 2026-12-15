package web

// The host operations the prelude's MediaSource and SourceBuffer drive
// their media with (media.Source), the same for both script engines:
// each engine gives them their arguments (hostArgs) and makes what they
// return a value of its own.

import (
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/media"
)

// hostArgs is a host operation's arguments.
type hostArgs interface {
	num(i int) float64
	str(i int) string
	bytes(i int) []byte
	truthy(i int) bool
}

// mediaSources is a page's MediaSources and SourceBuffers, by id.
type mediaSources struct {
	seq  uint64
	srcs map[uint64]*media.Source
	bufs map[uint64]*media.SourceBuffer
}

func flatTracks(ts []media.Track) []any {
	out := make([]any, 0, len(ts)*4)
	for _, t := range ts {
		out = append(out, t.Video, t.ID, t.Language, t.Label)
	}
	return out
}

func flatRanges(r [][2]float64) []any {
	out := make([]any, 0, len(r)*2)
	for _, x := range r {
		out = append(out, x[0], x[1])
	}
	return out
}

// mediaSourceOps are the operations, by name; what they return is a
// float64, a string, a bool, a []any or nil (undefined).
func (e *scriptEnv) mediaSourceOps(open func(src *media.Source, video bool) uint64) map[string]func(a hostArgs) any {
	if e.mse == nil {
		e.mse = &mediaSources{srcs: map[uint64]*media.Source{}, bufs: map[uint64]*media.SourceBuffer{}}
	}
	m := e.mse
	src := func(a hostArgs) *media.Source { return m.srcs[uint64(a.num(0))] }
	buf := func(a hostArgs) *media.SourceBuffer { return m.bufs[uint64(a.num(0))] }
	return map[string]func(a hostArgs) any{
		// sbTracks(sb): its tracks, four values each: video (a bool),
		// id, language, label.
		"sbTracks": func(a hostArgs) any {
			if b := buf(a); b != nil {
				return flatTracks(b.Tracks())
			}
			return []any{}
		},
		// mediaTracks(player): its resource's tracks, as sbTracks has
		// them (none till it's open; a MediaSource's SourceBuffers say
		// theirs).
		"mediaTracks": func(a hostArgs) any {
			if p := e.media[uint64(a.num(0))]; p != nil {
				return flatTracks(p.trackList())
			}
			return []any{}
		},
		// mediaChoose(player, audioOn, audioSB, audioID, videoOn,
		// videoSB, videoID): the tracks it plays (the enabled sound
		// track, the selected video track; SB 0: the resource's own).
		"mediaChoose": func(a hostArgs) any {
			if p := e.media[uint64(a.num(0))]; p != nil {
				p.choose(trackPick{audioBuf: m.bufs[uint64(a.num(2))], audio: a.str(3), videoBuf: m.bufs[uint64(a.num(5))], video: a.str(6)},
					a.truthy(1), a.truthy(4))
			}
			return nil
		},
		// msNew(): a new MediaSource's id.
		"msNew": func(a hostArgs) any {
			m.seq++
			m.srcs[m.seq] = media.NewSource()
			return float64(m.seq)
		},
		"msSupports": func(a hostArgs) any { return media.SourceSupports(a.str(0)) },
		// msAdd(ms, type): a new SourceBuffer's id (0: the type's not
		// supported).
		"msAdd": func(a hostArgs) any {
			s := src(a)
			if s == nil {
				return 0.0
			}
			b, err := s.AddBuffer(a.str(1))
			if err != nil {
				return 0.0
			}
			m.seq++
			m.bufs[m.seq] = b
			return float64(m.seq)
		},
		// msRemove(ms, sb)
		"msRemove": func(a hostArgs) any {
			s, b := src(a), m.bufs[uint64(a.num(1))]
			if s != nil && b != nil {
				s.RemoveBuffer(b)
				delete(m.bufs, uint64(a.num(1)))
			}
			return nil
		},
		"msDuration": func(a hostArgs) any {
			if s := src(a); s != nil {
				return s.Duration()
			}
			return math.NaN()
		},
		"msSetDuration": func(a hostArgs) any {
			if s := src(a); s != nil {
				s.SetDuration(a.num(1))
			}
			return nil
		},
		"msEnded": func(a hostArgs) any {
			if s := src(a); s != nil {
				s.SetEnded(a.truthy(1))
			}
			return nil
		},
		"msBuffered": func(a hostArgs) any {
			if s := src(a); s != nil {
				return flatRanges(s.Buffered())
			}
			return []any{}
		},
		// msHighest(ms, start): the highest frame start (or end) of
		// what's buffered.
		"msHighest": func(a hostArgs) any {
			if s := src(a); s != nil {
				if a.truthy(1) {
					return s.HighestStart()
				}
				return s.HighestEnd()
			}
			return 0.0
		},
		// msVideoSize(ms): its pictures' size, w × 65536 + h.
		"msVideoSize": func(a hostArgs) any {
			if s := src(a); s != nil {
				w, h := s.VideoSize()
				return float64(w*65536 + h)
			}
			return 0.0
		},
		// sbParsing(sb): whether it's in a media segment (a cluster).
		"sbParsing": func(a hostArgs) any {
			in := false
			if b := buf(a); b != nil {
				b.Get(func(b *media.SourceBuffer) { in = b.InCluster() })
			}
			return in
		},
		// msOpen(ms, video): a player of its media (its id).
		"msOpen": func(a hostArgs) any {
			if s := src(a); s != nil {
				return float64(open(s, a.truthy(1)))
			}
			return 0.0
		},
		// sbAppend(sb, bytes): -1 if it's not a byte stream this plays
		// (or doesn't follow from what came), else 1 if an
		// initialization segment came, 3 if it was its first; 0
		// otherwise.
		"sbAppend": func(a hostArgs) any {
			b := buf(a)
			if b == nil {
				return -1.0
			}
			res, err := b.Append(a.bytes(1))
			switch {
			case err != nil:
				return -1.0
			case res.First:
				return 3.0
			case res.Got:
				return 1.0
			}
			return 0.0
		},
		"sbAbort": func(a hostArgs) any {
			if b := buf(a); b != nil {
				b.Abort()
			}
			return nil
		},
		// sbChangeType(sb, type): what's appended next is of that type.
		"sbChangeType": func(a hostArgs) any {
			if b := buf(a); b != nil {
				b.ChangeType(a.str(1))
			}
			return nil
		},
		"sbRemove": func(a hostArgs) any {
			if b := buf(a); b != nil {
				b.Remove(a.num(1), a.num(2))
			}
			return nil
		},
		"sbBuffered": func(a hostArgs) any {
			if b := buf(a); b != nil {
				return flatRanges(b.Buffered())
			}
			return []any{}
		},
		// sbSet(sb, timestampOffset, appendWindowStart, appendWindowEnd)
		"sbSet": func(a hostArgs) any {
			if b := buf(a); b != nil {
				b.Set(func(b *media.SourceBuffer) { b.Offset, b.WinStart, b.WinEnd = a.num(1), a.num(2), a.num(3) })
			}
			return nil
		},
		// sbOffset(sb): timestampOffset (sequence mode moves it on).
		"sbOffset": func(a hostArgs) any {
			off := 0.0
			if b := buf(a); b != nil {
				b.Get(func(b *media.SourceBuffer) { off = b.Offset })
			}
			return off
		},
		"sbSequence": func(a hostArgs) any {
			if b := buf(a); b != nil {
				b.SetSequence(a.truthy(1))
			}
			return nil
		},
	}
}
