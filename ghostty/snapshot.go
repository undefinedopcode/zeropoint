//go:build ghostty

package ghostty

import (
	"io"

	gt "go.mitchellh.com/libghostty"
)

// Ghostty snapshots: a terminal's whole state (screens, history, modes,
// images) in Ghostty's format. A Rex server begins each terminal stream
// with one, and sends another to resync; a Source hands it over as a
// *Snapshot from Read, and the terminal starts again from it.

// A Snapshot, returned as the error from a Source's Read, is a snapshot
// to start again from before the output that follows. The terminal
// decodes it from R, which it reads only as far as the snapshot goes (so
// R can be the stream itself), then goes on reading the Source. One that
// won't decode ends the stream, as a failed Read does.
type Snapshot struct {
	R io.Reader
}

func (*Snapshot) Error() string { return "ghostty: a snapshot follows" }

// Snapshot is the terminal's state as a Ghostty snapshot.
func (t *Terminal) Snapshot() ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, io.ErrClosedPipe
	}
	return t.vt.Snapshot()
}

// setUp configures vt as the options say: a new terminal, or one decoded
// from a snapshot, which comes with nothing set.
func (t *Terminal) setUp(vt *gt.Terminal) error {
	scroll := uint(t.opts.Scrollback)
	if scroll == 0 {
		scroll = 10000
	}
	if err := vt.SetScrollbackMaxLines(&scroll); err != nil {
		return err
	}
	vt.SetEffectWritePty(func(_ *gt.Terminal, data []byte) {
		if !t.opts.NoReplies {
			t.in.write(data)
		}
	})
	t.setEffects(vt)
	return t.setKitty(vt)
}

// restore decodes a snapshot from r and puts it in place of the
// terminal's state. It decodes before taking the lock: r may be a network
// stream.
func (t *Terminal) restore(r io.Reader) error {
	d, err := gt.NewSnapshotDecoder(r)
	if err != nil {
		return err
	}
	defer d.Close()
	d.SetCompressHistory(true)
	d.SetKittyImageStorageLimit(t.imageLimit())
	vt, err := d.Decode()
	if err != nil {
		return err
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		vt.Close()
		return nil
	}
	if err := t.setUp(vt); err != nil {
		t.mu.Unlock()
		vt.Close()
		return err
	}
	t.adopt(vt)
	wake := t.wake
	t.mu.Unlock()
	if wake != nil {
		wake()
	}
	return nil
}

// adopt makes vt the terminal's, at the terminal's size and colours,
// moving over what was tied to the old one: the selection gesture, a
// search, the images. Called with the terminal locked.
func (t *Terminal) adopt(vt *gt.Terminal) {
	old := t.vt
	if t.colors != nil {
		setColors(vt, *t.colors)
	}
	if t.cursor != nil {
		vt.SetDefaultCursorStyle(t.cursor)
	}
	if t.cols > 0 && t.rows > 0 {
		vt.Resize(uint16(t.cols), uint16(t.rows), uint32(t.cellW), uint32(t.cellH))
	}
	if g, err := gt.NewSelectionGesture(); err == nil {
		t.gesture.Close(old)
		t.gesture = g
	}
	t.selecting = false
	t.vt = vt
	if t.find.s != nil {
		t.find.s.Close()
		t.find.s = nil
	}
	if q := t.find.query; q != "" {
		t.find.query = "" // so it runs again
		if s, err := gt.NewSearch(vt); err == nil {
			t.find.s = s
			t.find.query, t.find.keep, t.find.count = q, nil, 0
			s.SetNeedle([]byte(q))
			s.Run()
		}
	}
	t.images = nil
	t.rs.SetDirty(gt.RenderStateDirtyFull)
	old.Close()
}
