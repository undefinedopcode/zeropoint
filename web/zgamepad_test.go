package web

import (
	"sync"
	"testing"
	"time"
)

// testPads are controllers a test plugs in and presses.
type testPads struct {
	mu   sync.Mutex
	pads []GamepadState
	fs   []func()
}

func (p *testPads) Pads() []GamepadState {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]GamepadState, len(p.pads))
	for i, x := range p.pads {
		x.Axes = append([]float64(nil), x.Axes...)
		x.Buttons = append([]GamepadButton(nil), x.Buttons...)
		out[i] = x
	}
	return out
}

func (p *testPads) Watch(f func()) func() {
	p.mu.Lock()
	p.fs = append(p.fs, f)
	p.mu.Unlock()
	return func() {}
}

func (p *testPads) set(f func(pads *[]GamepadState)) {
	p.mu.Lock()
	f(&p.pads)
	fs := append([]func(){}, p.fs...)
	p.mu.Unlock()
	for _, f := range fs {
		f()
	}
}

// A page sees no pads until a button's pressed; then it hears the pad
// connect, reads its state (the same Gamepad, updated), and hears it go;
// a second pad takes the next index. An insecure page sees none.
func TestGamepads(t *testing.T) {
	pads := &testPads{}
	z := scripted(t, onePage(`<!doctype html><script>var log = [];
addEventListener("gamepadconnected", function (e) { log.push("on:" + e.gamepad.index + ":" + e.isTrusted + ":" + (e.gamepad === navigator.getGamepads()[e.gamepad.index])); if (!window.pad) window.pad = e.gamepad; });
ongamepaddisconnected = function (e) { log.push("off:" + e.gamepad.index + ":" + e.gamepad.connected); };
</script>`), "https://e.com/", func(o *ZeroOptions) { o.Gamepads = pads })
	pad := GamepadState{Key: "p1", ID: "Pad (STANDARD GAMEPAD Vendor: 045e Product: 028e)", Standard: true, Changed: time.Now(),
		Axes: []float64{0, 0, 0, 0}, Buttons: make([]GamepadButton, 17)}
	pads.set(func(p *[]GamepadState) { *p = append(*p, pad) })
	time.Sleep(50 * time.Millisecond)
	if got := eval(t, z, `navigator.getGamepads().length + ":" + log.join()`); got != "0:" {
		t.Fatalf("seen before a press: %s", got)
	}
	pads.set(func(p *[]GamepadState) { (*p)[0].Buttons[0] = GamepadButton{Pressed: true, Touched: true, Value: 1} })
	waitFor(t, z, "log.length > 0")
	if got := eval(t, z, `var g = navigator.getGamepads()[0];
log.join() + "|" + [g.id, g.index, g.mapping, g.connected, g.axes.length, g.buttons.length, g.buttons[0].pressed, g.buttons[0].value, g.buttons[1].pressed,
  typeof g.timestamp, Object.isFrozen(g.axes), g.vibrationActuator.effects.length, g === pad].join()`); got != "on:0:true:true|Pad (STANDARD GAMEPAD Vendor: 045e Product: 028e),0,standard,true,4,17,true,1,false,number,true,0,true" {
		t.Fatalf("got %s", got)
	}
	// A stick moved: read on the next getGamepads.
	pads.set(func(p *[]GamepadState) { (*p)[0].Axes[1] = -0.5; (*p)[0].Buttons[0] = GamepadButton{} })
	if got := eval(t, z, `var g = navigator.getGamepads()[0]; [g.axes[1], g.buttons[0].pressed, g === pad].join()`); got != "-0.5,false,true" {
		t.Errorf("updated: %s", got)
	}
	// A second pad, then the first goes: the second keeps index 1.
	pads.set(func(p *[]GamepadState) {
		*p = append(*p, GamepadState{Key: "p2", ID: "Other (Vendor: 0079 Product: 0126)", Buttons: make([]GamepadButton, 4)})
	})
	waitFor(t, z, "log.length >= 2")
	pads.set(func(p *[]GamepadState) { *p = (*p)[1:] })
	waitFor(t, z, "log.length >= 3")
	if got := eval(t, z, `var l = navigator.getGamepads(); log.join() + "|" + l.length + ":" + l[0] + ":" + l[1].index + ":" + l[1].mapping + ":" + pad.connected`); got != "on:0:true:true,on:1:true:true,off:0:false|2:null:1::false" {
		t.Errorf("second: %s", got)
	}
	// Events can be made, but need a Gamepad.
	if got := eval(t, z, `var r = []; try { new GamepadEvent("x", {gamepad: {}}); } catch (e) { r.push(e.name); }
r.push(new GamepadEvent("x").gamepad);
try { new Gamepad(); } catch (e) { r.push(e.name); }
r.push(new GamepadEvent("gamepadconnected", {gamepad: navigator.getGamepads()[1]}).gamepad.index); r.join()`); got != "TypeError,,TypeError,1" {
		t.Errorf("constructors: %s", got)
	}

	z2 := scripted(t, &site{pages: map[string]string{"http://e.com/": `<!doctype html>`}}, "http://e.com/", func(o *ZeroOptions) { o.Gamepads = pads })
	if got := eval(t, z2, `navigator.getGamepads().length + ":" + typeof GamepadEvent`); got != "0:function" {
		t.Errorf("insecure: %s", got)
	}
}
