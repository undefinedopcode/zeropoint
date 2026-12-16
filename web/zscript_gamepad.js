// The Gamepad API: navigator.getGamepads(), Gamepad, GamepadButton,
// GamepadEvent and window's gamepadconnected and gamepaddisconnected (a
// page not in a secure context sees no pads). The work is gamepad.go's: host.gpAllowed(),
// host.gpRead() (the pads, by index: [index, id, mapping, time, axes,
// buttons (pressed, touched, value, …)] or null), host.gpHook(f): f()
// when pads may have come or gone. Pads show once the person has pressed
// a button. No rumble (vibrationActuator's effects are none) or touch
// surfaces (touches is empty).
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.Navigator || !g.EventTarget) return;
  var $ = host.priv("gamepad"), make = {};
  var freeze = Object.freeze, P = g.Promise, EventC = g.Event, later = g.setTimeout;
  function def(o, name, f, en) { Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: en !== false }); }
  function acc(o, name, get) {
    Object.defineProperty(get, "name", { value: "get " + name });
    Object.defineProperty(o, name, { get: get, configurable: true, enumerable: true });
  }
  function st(o, kind) {
    var s = o !== null && typeof o === "object" ? o[$] : undefined;
    if (!s || s.kind !== kind) throw new TypeError("Illegal invocation");
    return s;
  }
  function illegal() { throw new TypeError("Illegal constructor"); }

  class GamepadButton { constructor() { if (arguments[0] !== make) illegal(); } }
  ["pressed", "touched", "value"].forEach(function (k) {
    acc(GamepadButton.prototype, k, function () { return st(this, "button")[k]; });
  });

  class GamepadHapticActuator { constructor() { if (arguments[0] !== make) illegal(); } }
  acc(GamepadHapticActuator.prototype, "effects", function () { return st(this, "haptic").effects; });
  def(GamepadHapticActuator.prototype, "playEffect", function playEffect(type) {
    try { st(this, "haptic"); } catch (e) { return P.reject(e); }
    type = String(type);
    if (type !== "dual-rumble" && type !== "trigger-rumble")
      return P.reject(new TypeError("Failed to execute 'playEffect' on 'GamepadHapticActuator': The provided value '" + type + "' is not a valid enum value of type GamepadHapticEffectType."));
    return P.reject(new g.DOMException("Failed to execute 'playEffect' on 'GamepadHapticActuator': The device doesn't support this effect.", "NotSupportedError"));
  });
  def(GamepadHapticActuator.prototype, "reset", function reset() {
    try { st(this, "haptic"); } catch (e) { return P.reject(e); }
    return P.resolve("complete");
  });
  Object.defineProperty(GamepadHapticActuator.prototype.playEffect, "length", { value: 1 });

  class Gamepad { constructor() { if (arguments[0] !== make) illegal(); } }
  ["id", "index", "connected", "timestamp", "mapping", "axes", "buttons", "touches", "vibrationActuator"].forEach(function (k) {
    acc(Gamepad.prototype, k, function () { return st(this, "pad")[k]; });
  });

  // pads: index → the Gamepad there, kept while its pad's connected.
  var pads = [];
  var origin = g.performance && g.performance.timeOrigin || 0;
  function update(pad, r) {
    var s = pad[$];
    s.timestamp = Math.max(0, r[3] - origin);
    var axes = r[4];
    if (!s.axes || s.axes.length !== axes.length || axes.some(function (a, i) { return a !== s.axes[i]; })) s.axes = freeze(axes.slice());
    var b = r[5], n = b.length / 3;
    if (!s.buttons || s.buttons.length !== n) {
      var list = [];
      for (var i = 0; i < n; i++) {
        var gb = new GamepadButton(make);
        gb[$] = { kind: "button", pressed: false, touched: false, value: 0 };
        list.push(gb);
      }
      s.buttons = freeze(list);
    }
    for (var j = 0; j < n; j++) {
      var bs = s.buttons[j][$];
      bs.pressed = !!b[3 * j]; bs.touched = !!b[3 * j + 1]; bs.value = +b[3 * j + 2];
    }
  }
  function newPad(r) {
    var pad = new Gamepad(make), hap = new GamepadHapticActuator(make);
    hap[$] = { kind: "haptic", effects: freeze([]) };
    pad[$] = { kind: "pad", id: r[1], index: r[0], connected: true, mapping: r[2], vibrationActuator: hap, touches: freeze([]) };
    update(pad, r);
    return pad;
  }
  // read brings pads up to date; those come and gone fire connected and
  // disconnected.
  function read() {
    var list = host.gpRead();
    if (!list) return null;
    var gone = [], came = [];
    for (var i = 0; i < Math.max(list.length, pads.length); i++) {
      var r = list[i], pad = pads[i];
      if (pad && (!r || r[1] !== pad[$].id)) {
        pad[$].connected = false;
        gone.push(pad);
        pads[i] = pad = undefined;
      }
      if (r && !pad) {
        pads[i] = newPad(r);
        came.push(pads[i]);
      } else if (r) update(pad, r);
    }
    pads.length = list.length;
    if (gone.length || came.length) later(function () { // (as tasks)
      gone.forEach(function (p) { host.fireTrusted(g, new GamepadEvent("gamepaddisconnected", { gamepad: p })); });
      came.forEach(function (p) { host.fireTrusted(g, new GamepadEvent("gamepadconnected", { gamepad: p })); });
    }, 0);
    return pads;
  }

  class GamepadEvent extends EventC {
    constructor(type) {
      if (arguments.length < 1) throw new TypeError("Failed to construct 'GamepadEvent': 1 argument required, but only 0 present.");
      var init = arguments[1];
      if (init !== undefined && init !== null && typeof init !== "object" && typeof init !== "function") throw new TypeError("Failed to construct 'GamepadEvent': The provided value is not of type 'GamepadEventInit'.");
      var pad = init == null ? undefined : init.gamepad;
      if (pad === undefined) pad = null;
      if (pad !== null && (typeof pad !== "object" || !pad[$] || pad[$].kind !== "pad")) throw new TypeError("Failed to construct 'GamepadEvent': Failed to read the 'gamepad' property from 'GamepadEventInit': Failed to convert value to 'Gamepad'.");
      super(type, init);
      Object.defineProperty(this, $, { value: { pad: pad } });
    }
  }
  acc(GamepadEvent.prototype, "gamepad", function () {
    var p = this !== null && typeof this === "object" ? this[$] : undefined;
    if (!p || !("pad" in p)) throw new TypeError("Illegal invocation");
    return p.pad;
  });

  [["Gamepad", Gamepad], ["GamepadButton", GamepadButton], ["GamepadHapticActuator", GamepadHapticActuator], ["GamepadEvent", GamepadEvent]].forEach(function (c) {
    Object.defineProperty(c[1].prototype, Symbol.toStringTag, { value: c[0], configurable: true });
    def(g, c[0], c[1], false);
  });
  def(g.Navigator.prototype, "getGamepads", function getGamepads() {
    if (!host.gpAllowed()) throw new g.DOMException("Failed to execute 'getGamepads' on 'Navigator': Use of the Gamepad API is disallowed by permissions policy.", "SecurityError");
    var list = read();
    return list ? list.map(function (p) { return p || null; }) : [];
  });
  host.gpHook(function () { read(); });
})(this);
