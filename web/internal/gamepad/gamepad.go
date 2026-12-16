// Package gamepad reads game controllers: on Linux, evdev's
// (/dev/input/event*), for the Gamepad API. A Source keeps each pad's
// state, laid out as the Gamepad API's standard mapping where the pad's
// buttons and sticks say it's a gamepad of that shape, else its own
// buttons and axes in code order.
package gamepad

import (
	"fmt"
	"slices"
	"sync"
	"time"
)

// Pad is a controller's state.
type Pad struct {
	Key      string // which device it is (stable while connected)
	ID       string // as Chrome writes it: "Name (STANDARD GAMEPAD Vendor: 045e Product: 028e)"
	Standard bool   // in the standard mapping
	Axes     []float64
	Buttons  []Button
	Changed  time.Time // last input
}

// Button is a button's state: Value from 0 to 1 (an analog trigger's
// part way).
type Button struct {
	Pressed, Touched bool
	Value            float64
}

// Source reads the controllers there are, connecting as they're
// plugged in.
type Source struct {
	mu       sync.Mutex
	pads     map[string]*device
	watchers map[int]func()
	nextW    int
	started  bool
	sys      system
}

// system is the platform's: start begins finding devices (calling add
// and gone as they come and go).
type system interface {
	start(s *Source)
}

// New is a Source of the system's controllers (none where it can't read
// them).
func New() *Source {
	return &Source{pads: map[string]*device{}, watchers: map[int]func(){}, sys: sysSource()}
}

var (
	shared     *Source
	sharedOnce sync.Once
)

// System is the process's Source of the system's controllers.
func System() *Source {
	sharedOnce.Do(func() { shared = New() })
	return shared
}

func (s *Source) begin() {
	if s.started || s.sys == nil {
		return
	}
	s.started = true
	go s.sys.start(s)
}

// Pads gives the controllers connected now, in the order they came.
func (s *Source) Pads() []Pad {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.begin()
	out := make([]Pad, 0, len(s.pads))
	for _, d := range s.pads {
		out = append(out, d.pad())
	}
	slices.SortFunc(out, func(a, b Pad) int { return s.pads[a.Key].seq - s.pads[b.Key].seq })
	return out
}

// Watch calls f (on any goroutine) when a pad connects or goes, or one
// of its buttons is pressed; stop ends it.
func (s *Source) Watch(f func()) (stop func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.begin()
	id := s.nextW
	s.nextW++
	s.watchers[id] = f
	return func() {
		s.mu.Lock()
		delete(s.watchers, id)
		s.mu.Unlock()
	}
}

var seq int

// add connects a device (its layout made from its codes).
func (s *Source) add(key string, info Info) *device {
	d := newDevice(key, info)
	s.mu.Lock()
	seq++
	d.seq = seq
	s.pads[key] = d
	s.mu.Unlock()
	s.tell()
	return d
}

func (s *Source) gone(key string) {
	s.mu.Lock()
	_, ok := s.pads[key]
	delete(s.pads, key)
	s.mu.Unlock()
	if ok {
		s.tell()
	}
}

func (s *Source) tell() {
	s.mu.Lock()
	fs := make([]func(), 0, len(s.watchers))
	for _, f := range s.watchers {
		fs = append(fs, f)
	}
	s.mu.Unlock()
	for _, f := range fs {
		f()
	}
}

// has says whether the source has key connected.
func (s *Source) has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.pads[key]
	return ok
}

// Info is what a device says of itself: its name, ids, the key and
// absolute axis codes it has (with their ranges), and its driver.
type Info struct {
	Name            string
	Vendor, Product uint16
	Driver          string
	Keys            []uint16
	Abs             map[uint16]AbsInfo
}

// AbsInfo is an axis's range: values within Flat of its middle are 0.
type AbsInfo struct{ Min, Max, Flat int32 }

// Event codes (linux/input-event-codes.h).
const (
	evSyn = 0x00
	evKey = 0x01
	evAbs = 0x03

	absX, absY, absZ, absRX, absRY, absRZ = 0x00, 0x01, 0x02, 0x03, 0x04, 0x05
	absHat0X, absHat0Y                    = 0x10, 0x11

	btnJoystick = 0x120
	btnSouth    = 0x130
	btnEast     = 0x131
	btnC        = 0x132
	btnNorth    = 0x133 // (BTN_X)
	btnWest     = 0x134 // (BTN_Y)
	btnZ        = 0x135
	btnTL       = 0x136
	btnTR       = 0x137
	btnTL2      = 0x138
	btnTR2      = 0x139
	btnSelect   = 0x13a
	btnStart    = 0x13b
	btnMode     = 0x13c
	btnThumbL   = 0x13d
	btnThumbR   = 0x13e
	btnDpadUp   = 0x220
	btnDpadDown = 0x221
	btnDpadL    = 0x222
	btnDpadR    = 0x223
)

// IsPad says whether a device with these key codes is a game controller.
func IsPad(keys []uint16) bool {
	for _, k := range keys {
		if k >= btnJoystick && k < 0x140 {
			return true
		}
	}
	return false
}

// A source of a button's or axis's value: a key, an axis (to -1…1, or a
// trigger's 0…1), or one way of a hat.
type input struct {
	kind byte // 'k' key, 'a' axis, 't' trigger axis, '+' '-' hat's way
	code uint16
}

// device is a connected controller: its layout and state.
type device struct {
	key     string
	id      string
	std     bool
	seq     int
	buttons []input
	axes    []input
	abs     map[uint16]AbsInfo
	mu      sync.Mutex
	keys    map[uint16]bool
	vals    map[uint16]int32
	changed time.Time
}

func newDevice(key string, info Info) *device {
	d := &device{key: key, abs: info.Abs, keys: map[uint16]bool{}, vals: map[uint16]int32{}, changed: time.Now()}
	d.buttons, d.axes, d.std = layout(info)
	std := ""
	if d.std {
		std = "STANDARD GAMEPAD "
	}
	name := info.Name
	if name == "" {
		name = "Gamepad"
	}
	d.id = fmt.Sprintf("%s (%sVendor: %04x Product: %04x)", name, std, info.Vendor, info.Product)
	for c, a := range info.Abs {
		d.vals[c] = (a.Min + a.Max) / 2
		if c == absZ || c == absRZ {
			d.vals[c] = a.Min // (a trigger at rest)
		}
	}
	return d
}

// layout is a device's buttons and axes: the standard mapping's, if it
// has a gamepad's face buttons and two sticks, else its own in code
// order.
func layout(info Info) (buttons, axes []input, std bool) {
	has := map[uint16]bool{}
	for _, k := range info.Keys {
		has[k] = true
	}
	hasAbs := func(c uint16) bool { _, ok := info.Abs[c]; return ok }
	if has[btnSouth] && has[btnEast] && hasAbs(absX) && hasAbs(absY) && hasAbs(absRX) && hasAbs(absRY) {
		k := func(c uint16) input { return input{'k', c} }
		// xpad's X is BTN_X (north's code) on the left; others put
		// BTN_WEST there, as the kernel's gamepad layout has it.
		west, north := btnWest, btnNorth
		if info.Driver == "xpad" || info.Vendor == 0x045e {
			west, north = btnNorth, btnWest
		}
		trig := func(axis, key uint16) input {
			if hasAbs(axis) {
				return input{'t', axis}
			}
			return k(key)
		}
		dpad := func(btn uint16, hat uint16, way byte) input {
			if has[btn] || !hasAbs(hat) {
				return k(btn)
			}
			return input{way, hat}
		}
		buttons = []input{k(btnSouth), k(btnEast), k(uint16(west)), k(uint16(north)), k(btnTL), k(btnTR),
			trig(absZ, btnTL2), trig(absRZ, btnTR2), k(btnSelect), k(btnStart), k(btnThumbL), k(btnThumbR),
			dpad(btnDpadUp, absHat0Y, '-'), dpad(btnDpadDown, absHat0Y, '+'), dpad(btnDpadL, absHat0X, '-'), dpad(btnDpadR, absHat0X, '+'),
			k(btnMode)}
		axes = []input{{'a', absX}, {'a', absY}, {'a', absRX}, {'a', absRY}}
		return buttons, axes, true
	}
	keys := slices.Clone(info.Keys)
	slices.Sort(keys)
	for _, c := range keys {
		if c >= btnJoystick && c < 0x140 || c >= btnDpadUp && c <= btnDpadR || c >= 0x2c0 && c < 0x2e8 {
			buttons = append(buttons, input{'k', c})
		}
	}
	var codes []uint16
	for c := range info.Abs {
		if c < 0x2f { // (not multitouch's)
			codes = append(codes, c)
		}
	}
	slices.Sort(codes)
	for _, c := range codes {
		axes = append(axes, input{'a', c})
	}
	return buttons, axes, false
}

// event takes an input event; it says whether a button went down (for
// Watch).
func (d *device) event(typ, code uint16, v int32) (pressed bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch typ {
	case evKey:
		was := d.keys[code]
		d.keys[code] = v != 0
		d.changed = time.Now()
		return v != 0 && !was
	case evAbs:
		before := d.pressedBy(code)
		d.vals[code] = v
		d.changed = time.Now()
		// (a trigger, or a hat's way, pressed counts too)
		return d.pressedBy(code)&^before != 0
	}
	return false
}

// pressedBy is which of the buttons axis c makes are pressed, as bits.
func (d *device) pressedBy(c uint16) uint64 {
	var m uint64
	for i, b := range d.buttons {
		if b.kind != 'k' && b.code == c && d.button(b).Pressed {
			m |= 1 << i
		}
	}
	return m
}

func (d *device) axis(c uint16) float64 {
	a, ok := d.abs[c]
	if !ok || a.Max <= a.Min {
		return 0
	}
	v := d.vals[c]
	mid := float64(a.Min+a.Max) / 2
	if a.Flat > 0 && abs(float64(v)-mid) <= float64(a.Flat) {
		return 0
	}
	x := 2*(float64(v)-float64(a.Min))/float64(a.Max-a.Min) - 1
	return max(-1, min(1, x))
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// triggerPressed is how far an analog trigger goes before it's pressed.
const triggerPressed = 0.12

func (d *device) button(in input) Button {
	switch in.kind {
	case 'k':
		if d.keys[in.code] {
			return Button{true, true, 1}
		}
	case 't':
		a, ok := d.abs[in.code]
		if !ok || a.Max <= a.Min {
			return Button{}
		}
		v := (float64(d.vals[in.code]) - float64(a.Min)) / float64(a.Max-a.Min)
		v = max(0, min(1, v))
		return Button{v > triggerPressed, v > 0, v}
	case '+', '-':
		x := d.axis(in.code)
		if in.kind == '-' {
			x = -x
		}
		if x > 0.5 {
			return Button{true, true, 1}
		}
	}
	return Button{}
}

func (d *device) pad() Pad {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := Pad{Key: d.key, ID: d.id, Standard: d.std, Changed: d.changed,
		Axes: make([]float64, len(d.axes)), Buttons: make([]Button, len(d.buttons))}
	for i, a := range d.axes {
		p.Axes[i] = d.axis(a.code)
	}
	for i, b := range d.buttons {
		p.Buttons[i] = d.button(b)
	}
	return p
}
