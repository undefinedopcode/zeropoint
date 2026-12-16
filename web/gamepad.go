package web

import (
	_ "embed"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/web/internal/gamepad"
)

//go:embed zscript_gamepad.js
var scriptGamepad string

// Gamepads are the game controllers pages may read (the Gamepad API).
type Gamepads interface {
	// Pads gives the controllers connected now, in the order they came.
	Pads() []GamepadState
	// Watch calls f (on any goroutine) when a pad connects or goes, or
	// one of its buttons is pressed.
	Watch(f func()) (stop func())
}

// GamepadState is a controller's state: Key is which device it is, ID
// its name as pages see it; Standard says its buttons and axes are in
// the Gamepad API's standard mapping.
type GamepadState = gamepad.Pad

// GamepadButton is a button's state (Value from 0 to 1).
type GamepadButton = gamepad.Button

// SystemGamepads are the system's controllers (Linux: evdev's, those the
// person at the seat may read; none elsewhere yet).
func SystemGamepads() Gamepads { return gamepad.System() }

// gpState is a page's gamepads: which pad has each index, and whether
// the person has pressed a button since the page came (pages see none
// until then, as browsers have it, so a page can't list what's plugged
// in without the person using one).
type gpState struct {
	started bool
	stop    func()
	exposed bool
	slots   []string // index → pad key ("": free)
	queued  atomic.Bool
}

// gpAllowed says whether the page may use the Gamepad API: its
// Permissions-Policy's and its frame's say.
func (e *scriptEnv) gpAllowed() bool { return e.z.captureAllowed("gamepad") }

// gpReads says whether it reads pads: the app's, in a secure context.
func (e *scriptEnv) gpReads() bool {
	return e.z.gamepads != nil && e.d.url != nil && e.d.url.Scheme == "https" && e.gpAllowed()
}

// gpStart watches the pads (once), for their connecting and going.
func (e *scriptEnv) gpStart() {
	if e.gp.started || !e.gpReads() {
		return
	}
	e.gp.started = true
	e.gp.stop = e.z.gamepads.Watch(func() {
		if e.gp.queued.Swap(true) {
			return
		}
		e.post(func() {
			e.gp.queued.Store(false)
			e.gpChanged()
		})
	})
}

// gpStop stops watching (the page is going).
func (e *scriptEnv) gpStop() {
	if e.gp.stop != nil {
		e.gp.stop()
		e.gp.stop = nil
	}
}

// gpChanged tells the scripts the pads may have changed, once they're
// the page's to see.
func (e *scriptEnv) gpChanged() {
	if !e.gp.exposed {
		for _, p := range e.z.gamepads.Pads() {
			for _, b := range p.Buttons {
				if b.Pressed {
					e.gp.exposed = true
				}
			}
		}
		if !e.gp.exposed {
			return
		}
	}
	e.gpFire()
}

// gpRead is the pads the page may see, by index (nil: no pad there),
// with what each index holds kept as pads come and go.
func (e *scriptEnv) gpRead() []*GamepadState {
	e.gpStart()
	if !e.gpAllowed() {
		return nil
	}
	if !e.gpReads() {
		return []*GamepadState{}
	}
	pads := e.z.gamepads.Pads()
	byKey := map[string]int{}
	for i, p := range pads {
		byKey[p.Key] = i
	}
	for i, k := range e.gp.slots {
		if _, ok := byKey[k]; !ok {
			e.gp.slots[i] = ""
		}
	}
	for _, p := range pads {
		slot := -1
		for i, k := range e.gp.slots {
			if k == p.Key {
				slot = i
			}
		}
		if slot >= 0 {
			continue
		}
		for i, k := range e.gp.slots {
			if k == "" {
				slot = i
				break
			}
		}
		if slot < 0 {
			e.gp.slots = append(e.gp.slots, "")
			slot = len(e.gp.slots) - 1
		}
		e.gp.slots[slot] = p.Key
	}
	for len(e.gp.slots) > 0 && e.gp.slots[len(e.gp.slots)-1] == "" {
		e.gp.slots = e.gp.slots[:len(e.gp.slots)-1]
	}
	if !e.gp.exposed {
		return []*GamepadState{}
	}
	out := make([]*GamepadState, len(e.gp.slots))
	for i, k := range e.gp.slots {
		if j, ok := byKey[k]; ok {
			out[i] = &pads[j]
		}
	}
	return out
}

// gpList is gpRead as the scripts take it: [index, id, mapping, time
// (ms since 1970), axes, buttons (pressed, touched, value, …)] for each
// pad, null where there's none.
func (e *scriptEnv) gpList() []any {
	pads := e.gpRead()
	if pads == nil {
		return nil
	}
	out := make([]any, len(pads))
	for i, p := range pads {
		if p == nil {
			out[i] = nil
			continue
		}
		mapping := ""
		if p.Standard {
			mapping = "standard"
		}
		axes := make([]any, len(p.Axes))
		for j, a := range p.Axes {
			axes[j] = a
		}
		buttons := make([]any, 0, 3*len(p.Buttons))
		for _, b := range p.Buttons {
			buttons = append(buttons, b.Pressed, b.Touched, b.Value)
		}
		out[i] = []any{float64(i), p.ID, mapping, float64(p.Changed.UnixNano()) / 1e6, axes, buttons}
	}
	return out
}
