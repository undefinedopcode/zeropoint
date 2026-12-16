package gamepad

import (
	"os"
	"testing"
	"time"
)

func xboxInfo() Info {
	st := AbsInfo{Min: -32768, Max: 32767, Flat: 128}
	tr := AbsInfo{Min: 0, Max: 255}
	hat := AbsInfo{Min: -1, Max: 1}
	return Info{Name: "Xbox 360 Controller", Vendor: 0x045e, Product: 0x028e, Driver: "xpad",
		Keys: []uint16{btnSouth, btnEast, btnNorth, btnWest, btnTL, btnTR, btnSelect, btnStart, btnMode, btnThumbL, btnThumbR},
		Abs:  map[uint16]AbsInfo{absX: st, absY: st, absRX: st, absRY: st, absZ: tr, absRZ: tr, absHat0X: hat, absHat0Y: hat}}
}

// An xpad controller is in the standard mapping: its face buttons (X on
// the left), triggers as analog buttons, the hat as the d-pad, sticks
// as the four axes; a press is told of, a stick's move isn't.
func TestStandardPad(t *testing.T) {
	s := &Source{pads: map[string]*device{}, watchers: map[int]func(){}}
	told := 0
	s.Watch(func() { told++ })
	d := s.add("/dev/input/event9", xboxInfo())
	if told != 1 {
		t.Fatalf("connect told %d", told)
	}
	p := s.Pads()[0]
	if !p.Standard || p.ID != "Xbox 360 Controller (STANDARD GAMEPAD Vendor: 045e Product: 028e)" || len(p.Buttons) != 17 || len(p.Axes) != 4 {
		t.Fatalf("pad %+v", p)
	}
	for i, a := range p.Axes {
		if a != 0 {
			t.Errorf("axis %d at rest is %v", i, a)
		}
	}
	for i, b := range p.Buttons {
		if b.Pressed || b.Value != 0 {
			t.Errorf("button %d at rest is %+v", i, b)
		}
	}
	if !d.event(evKey, btnNorth, 1) { // (xpad's X)
		t.Error("press not told")
	}
	if d.event(evAbs, absX, 32767) || d.event(evAbs, absY, 100) {
		t.Error("a stick's move told")
	}
	if !d.event(evAbs, absRZ, 255) || d.event(evAbs, absZ, 20) {
		t.Error("triggers: right pressed should tell, left a touch shouldn't")
	}
	if !d.event(evAbs, absHat0Y, -1) {
		t.Error("d-pad up not told")
	}
	p = s.Pads()[0]
	if !p.Buttons[2].Pressed || p.Buttons[3].Pressed {
		t.Errorf("X: %+v Y: %+v", p.Buttons[2], p.Buttons[3])
	}
	if p.Axes[0] != 1 || p.Axes[1] != 0 {
		t.Errorf("sticks %v (in the dead zone is 0)", p.Axes)
	}
	if b := p.Buttons[7]; !b.Pressed || b.Value != 1 {
		t.Errorf("right trigger %+v", b)
	}
	if b := p.Buttons[6]; b.Pressed || !b.Touched || b.Value < 0.07 || b.Value > 0.08 {
		t.Errorf("left trigger %+v", b)
	}
	if !p.Buttons[12].Pressed || p.Buttons[13].Pressed {
		t.Errorf("d-pad %+v %+v", p.Buttons[12], p.Buttons[13])
	}
	s.gone("/dev/input/event9")
	if len(s.Pads()) != 0 || told != 2 {
		t.Errorf("gone: %d pads, told %d", len(s.Pads()), told)
	}
}

// A controller of another shape keeps its own buttons and axes, in code
// order; another vendor's west button is BTN_WEST.
func TestOtherPads(t *testing.T) {
	s := &Source{pads: map[string]*device{}, watchers: map[int]func(){}}
	ax := AbsInfo{Min: 0, Max: 255, Flat: 15}
	d := s.add("j", Info{Name: "Controller", Vendor: 0x0079, Product: 0x0126,
		Keys: []uint16{0x121, 0x120, 0x122, 0x12b},
		Abs:  map[uint16]AbsInfo{absY: ax, absX: ax, absHat0X: {Min: -1, Max: 1}}})
	p := s.Pads()[0]
	if p.Standard || p.ID != "Controller (Vendor: 0079 Product: 0126)" || len(p.Buttons) != 4 || len(p.Axes) != 3 {
		t.Fatalf("pad %+v", p)
	}
	d.event(evKey, 0x121, 1)
	d.event(evAbs, absX, 0)
	p = s.Pads()[0]
	if !p.Buttons[1].Pressed || p.Buttons[0].Pressed || p.Axes[0] != -1 {
		t.Errorf("state %+v", p)
	}
	ps := xboxInfo()
	ps.Name, ps.Vendor, ps.Driver = "DualSense", 0x054c, "playstation"
	d2 := s.add("ps", ps)
	d2.event(evKey, btnWest, 1)
	if p := s.Pads()[1]; p.Key != "ps" || !p.Buttons[2].Pressed {
		t.Errorf("square isn't buttons[2]: %+v", p.Buttons[:4])
	}
	if IsPad([]uint16{0x110, 0x111}) || !IsPad([]uint16{0x130}) {
		t.Error("IsPad")
	}
}

// The system's controllers, read (ZP_REAL_GAMEPAD=1, with one plugged
// in): press a button within ten seconds.
func TestRealPads(t *testing.T) {
	if os.Getenv("ZP_REAL_GAMEPAD") != "1" {
		t.Skip("ZP_REAL_GAMEPAD=1 reads the controllers plugged in")
	}
	s := New()
	pressed := make(chan bool, 16)
	s.Watch(func() { pressed <- true })
	deadline := time.After(10 * time.Second)
	for {
		select {
		case <-pressed:
			for _, p := range s.Pads() {
				t.Logf("%s: axes %v", p.ID, p.Axes)
				for i, b := range p.Buttons {
					if b.Pressed {
						t.Logf("  button %d pressed", i)
					}
				}
			}
		case <-deadline:
			pads := s.Pads()
			if len(pads) == 0 {
				t.Fatal("no controllers")
			}
			for _, p := range pads {
				t.Logf("%s: %d buttons, axes %v", p.ID, len(p.Buttons), p.Axes)
			}
			return
		}
	}
}
