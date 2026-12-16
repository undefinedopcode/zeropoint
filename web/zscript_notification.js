// Notifications (the Notifications API's Notification, for windows; no
// service worker ones). The work is notification.go's:
// host.notePermission(), host.noteRequest(cb), host.noteShow(title, body,
// tag, lang, dir, icon, silent, requireInteraction) (its id),
// host.noteClose(id), host.noteLang(s), and host.noteHook(f): f(kind, id)
// for "show", "click", "close" and "error".
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.EventTarget || !host.noteShow) return;
  var $ = host.priv("notification"), make = {}, live = new Map();
  var P = g.Promise, URLc = g.URL, clone = g.structuredClone, EventC = g.Event, freeze = Object.freeze;
  var dispatch = g.EventTarget.prototype.dispatchEvent;
  function def(o, name, f) { Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: true }); }
  function acc(o, name, get, set) {
    Object.defineProperty(get, "name", { value: "get " + name });
    if (set) Object.defineProperty(set, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: get, set: set, configurable: true, enumerable: true });
  }
  function st(o) {
    var s = o !== null && typeof o === "object" ? o[$] : undefined;
    if (!s) throw new TypeError("Illegal invocation");
    return s;
  }
  function handler(proto, name) {
    var slot = host.priv("on" + name);
    acc(proto, "on" + name, function () { st(this); return this[slot] || null; }, function (f) {
      st(this);
      if (this[slot]) this.removeEventListener(name, this[slot]);
      this[slot] = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
      if (this[slot]) this.addEventListener(name, this[slot]);
    });
  }
  var fail = "Failed to construct 'Notification': ";
  function url(v) {
    try { return new URLc(String(v), g.document ? g.document.baseURI : undefined).href; } catch (e) { return ""; }
  }
  // VibratePattern: a number or numbers, at most 10, each at most 10 s,
  // an even count (a trailing pause dropped).
  function vibration(v) {
    var a;
    if (v !== null && typeof v === "object" && typeof v[Symbol.iterator] === "function") {
      a = [];
      for (var x of v) a.push(x >>> 0);
    } else a = [v >>> 0];
    a = a.slice(0, 10).map(function (n) { return Math.min(n, 10000); });
    if (a.length % 2 === 0) a.pop();
    return a;
  }
  function actions(v) {
    var out = [];
    if (v === undefined || v === null) return out;
    if (typeof v !== "object" || typeof v[Symbol.iterator] !== "function")
      throw new TypeError(fail + "Failed to read the 'actions' property from 'NotificationOptions': The provided value cannot be converted to a sequence.");
    for (var a of v) {
      if (a === null || typeof a !== "object") throw new TypeError(fail + "The provided value is not of type 'NotificationAction'.");
      var act = a.action, icon = a.icon, title = a.title;
      if (act === undefined) throw new TypeError(fail + "Failed to read the 'action' property from 'NotificationAction': Required member is undefined.");
      act = String(act);
      if (icon !== undefined) icon = String(icon);
      if (title === undefined) throw new TypeError(fail + "Failed to read the 'title' property from 'NotificationAction': Required member is undefined.");
      title = String(title);
      var o = { action: act, title: title };
      if (icon !== undefined) o.icon = url(icon);
      out.push(o);
    }
    return out.slice(0, Notification.maxActions);
  }

  class Notification extends g.EventTarget {
    constructor(title) {
      var options = arguments[1];
      if (!new.target) throw new TypeError(fail + "Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
      if (arguments.length < 1) throw new TypeError(fail + "1 argument required, but only 0 present.");
      title = String(title);
      if (options !== undefined && options !== null && typeof options !== "object" && typeof options !== "function")
        throw new TypeError(fail + "The provided value is not of type 'NotificationOptions'.");
      var o = options || {};
      // (the members read in order, as a dictionary's are)
      var acts = actions(o.actions);
      var badge = o.badge; badge = badge === undefined ? "" : url(badge);
      var body = o.body; body = body === undefined ? "" : String(body);
      var data = o.data;
      var dir = o.dir; dir = dir === undefined ? "auto" : String(dir);
      if (dir !== "auto" && dir !== "ltr" && dir !== "rtl")
        throw new TypeError(fail + "Failed to read the 'dir' property from 'NotificationOptions': The provided value '" + dir + "' is not a valid enum value of type NotificationDirection.");
      var icon = o.icon; icon = icon === undefined ? "" : url(icon);
      var image = o.image; image = image === undefined ? "" : url(image);
      var lang = o.lang; lang = lang === undefined ? "" : String(lang);
      var navigate = o.navigate; navigate = navigate === undefined || navigate === null ? null : url(navigate) || null;
      var renotify = !!o.renotify, requireInteraction = !!o.requireInteraction;
      var silent = o.silent; silent = silent === undefined || silent === null ? null : !!silent;
      var tag = o.tag; tag = tag === undefined ? "" : String(tag);
      var timestamp = o.timestamp; timestamp = timestamp === undefined ? Date.now() : Number(timestamp);
      if (!isFinite(timestamp) || timestamp < 0) timestamp = Date.now();
      var vibrate = o.vibrate === undefined ? undefined : vibration(o.vibrate);
      if (vibrate !== undefined && silent === true) throw new TypeError(fail + "Silent notifications must not specify vibration patterns.");
      if (renotify && tag === "") throw new TypeError(fail + "Notifications which set the renotify flag must specify a non-empty tag.");
      data = data === undefined ? null : clone(data);
      super();
      var s = {
        title: title, dir: dir, lang: host.noteLang(lang), body: body, tag: tag, image: image, icon: icon, badge: badge,
        vibrate: freeze(vibrate || []), timestamp: timestamp, renotify: renotify, silent: silent,
        requireInteraction: requireInteraction, data: data, navigate: navigate, actions: freeze(acts.map(freeze)), id: ""
      };
      this[$] = s;
      s.id = host.noteShow(title, body, tag, s.lang, dir, icon, silent === true, requireInteraction);
      live.set(s.id, this);
    }
    static get permission() { return host.notePermission(); }
    static requestPermission() {
      var callback = arguments[0];
      return new P(function (res) {
        host.noteRequest(function (state) {
          if (typeof callback === "function") { try { callback(state); } catch (e) { g.reportError && g.reportError(e); } }
          res(state);
        });
      });
    }
    static get maxActions() { return 2; }
    close() { host.noteClose(st(this).id); }
  }
  Object.defineProperty(Object.getOwnPropertyDescriptor(Notification, "permission").get, "name", { value: "get permission" });
  Object.defineProperty(Object.getOwnPropertyDescriptor(Notification, "maxActions").get, "name", { value: "get maxActions" });
  var NP = Notification.prototype;
  ["title", "dir", "lang", "body", "navigate", "tag", "image", "icon", "badge", "timestamp", "renotify", "silent", "requireInteraction", "data", "actions"].forEach(function (k) {
    acc(NP, k, function () { return st(this)[k]; });
  });
  ["click", "show", "error", "close"].forEach(function (t) { handler(NP, t); });
  Object.defineProperty(NP, Symbol.toStringTag, { value: "Notification", configurable: true });
  ["permission", "maxActions", "requestPermission"].forEach(function (k) {
    var d = Object.getOwnPropertyDescriptor(Notification, k);
    d.enumerable = true;
    Object.defineProperty(Notification, k, d);
  });
  Object.defineProperty(NP, "close", { enumerable: true });
  Object.defineProperty(g, "Notification", { value: Notification, writable: true, configurable: true });

  host.noteHook(function (kind, id) {
    var n = live.get(id);
    if (!n) return;
    if (kind !== "show" && kind !== "click") live.delete(id);
    dispatch.call(n, new EventC(kind, { cancelable: kind === "click" }));
  });
})(this);
