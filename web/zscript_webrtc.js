// WebRTC (https://w3c.github.io/webrtc-pc/): RTCPeerConnection, its
// descriptions, candidates and data channels, RTCCertificate, and their
// events. Connections are the engine's (web/webrtc.go, pion), reached
// through rtc(op, ...args); this side keeps what pages see (the states,
// as of the task that changed them), runs a connection's operations one
// after another (its operations chain), and checks what's asked of them.
// Run after the prelude, in windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!host.rtc || typeof g.document === "undefined") return;
  var call = host.rtc;
  var EventTarget = g.EventTarget, Event = g.Event, DOMException = g.DOMException, Promise = g.Promise;
  var $ = host.priv("webrtc");
  var dispatch = EventTarget.prototype.dispatchEvent;

  // ------------------------------------------------------------ helpers --
  function iface(name, f, parent) {
    Object.defineProperty(f, "name", { value: name, configurable: true });
    if (parent) {
      Object.setPrototypeOf(f.prototype, parent.prototype);
      Object.setPrototypeOf(f, parent);
    }
    Object.defineProperty(f.prototype, Symbol.toStringTag, { value: name, configurable: true });
    Object.defineProperty(f, "prototype", { writable: false });
    Object.defineProperty(g, name, { value: f, writable: true, configurable: true, enumerable: false });
  }
  function def(o, name, f) { Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: true }); }
  function acc(o, name, get, set) {
    Object.defineProperty(get, "name", { value: "get " + name });
    if (set) Object.defineProperty(set, "name", { value: "set " + name });
    Object.defineProperty(o, name, { get: get, set: set, configurable: true, enumerable: true });
  }
  function ro(o, name, get) { acc(o, name, get); }
  function st(o, kind) {
    var s = o !== null && typeof o === "object" ? o[$] : undefined;
    if (!s || kind && !s[kind]) throw new TypeError("Illegal invocation");
    return s;
  }
  function needNew(nt, name) { if (!nt) throw new TypeError("Failed to construct '" + name + "': Please use the 'new' operator, this DOM object constructor cannot be called as a function."); }
  function illegal() { throw new TypeError("Illegal constructor"); }
  function handler(proto, name, kind) {
    var slot = host.priv("on" + name);
    acc(proto, "on" + name, function () { if (kind) st(this, kind); return this[slot] || null; }, function (f) {
      if (kind) st(this, kind);
      if (this[slot]) this.removeEventListener(name, this[slot]);
      this[slot] = typeof f === "function" || f !== null && typeof f === "object" ? f : null;
      if (this[slot]) this.addEventListener(name, this[slot]);
    });
  }
  function fire(t, e) { dispatch.call(t, typeof e === "string" ? new Event(e) : e); }
  function task(f) { host.task(f); }
  function err(name, msg) { return new DOMException(msg, name); }
  function closedErr() { return err("InvalidStateError", "The RTCPeerConnection's signalingState is 'closed'."); }
  function dict(v, what) {
    if (v === undefined || v === null) return {};
    if (typeof v !== "object" && typeof v !== "function") throw new TypeError("Failed to execute '" + what + "': The provided value is not of type 'Dictionary'.");
    return v;
  }
  function enumOf(v, values, what) {
    var s = String(v);
    if (values.indexOf(s) < 0) throw new TypeError("Failed to read the '" + what + "' property: The provided value '" + s + "' is not a valid enum value.");
    return s;
  }
  // (WebIDL's [EnforceRange] unsigned short / octet)
  function range(v, max, what) {
    var n = +v;
    if (!isFinite(n)) throw new TypeError(what + " is not a finite number.");
    n = n < 0 ? Math.ceil(n) : Math.floor(n);
    if (n < 0 || n > max) throw new TypeError(what + " is outside the range [0, " + max + "].");
    return n;
  }
  // (a USVString: lone surrogates are U+FFFD)
  function usv(v) {
    var s = String(v);
    return typeof s.toWellFormed === "function" ? s.toWellFormed() : s.replace(/[\ud800-\udbff](?![\udc00-\udfff])|(^|[^\ud800-\udbff])[\udc00-\udfff]/g, function (m, pre) { return (pre || "") + "\ufffd"; });
  }
  function utf8Len(s) {
    var n = 0;
    for (var i = 0; i < s.length; i++) {
      var c = s.charCodeAt(i);
      if (c < 0x80) n += 1;
      else if (c < 0x800) n += 2;
      else if (c >= 0xd800 && c < 0xdc00 && i + 1 < s.length) { n += 4; i++; }
      else n += 3;
    }
    return n;
  }
  // (legacy callbacks: the promise's outcome to them, and undefined)
  function legacy(p, ok, fail) {
    p.then(function (v) { ok(v); }, function (e) { if (typeof fail === "function") fail(e); });
    return Promise.resolve();
  }

  // ------------------------------------------------------------- RTCError --
  function RTCError(init, message) {
    needNew(new.target, "RTCError");
    if (arguments.length < 1) throw new TypeError("Failed to construct 'RTCError': 1 argument required, but only 0 present.");
    init = dict(init, "RTCError");
    if (!("errorDetail" in init)) throw new TypeError("Failed to construct 'RTCError': Failed to read the 'errorDetail' property from 'RTCErrorInit': Required member is undefined.");
    var detail = enumOf(init.errorDetail, ["data-channel-failure", "dtls-failure", "fingerprint-failure", "sctp-failure", "sdp-syntax-error", "hardware-encoder-not-available", "hardware-encoder-error"], "errorDetail");
    var e = Reflect.construct(DOMException, [message === undefined ? "" : String(message), "OperationError"], new.target);
    var num = function (k, max) { return init[k] === undefined || init[k] === null ? null : max ? range(init[k], max, k) : +init[k]; };
    Object.defineProperty(e, $, { value: { error: true, detail: detail, sdpLineNumber: num("sdpLineNumber"), sctpCauseCode: num("sctpCauseCode"),
      receivedAlert: num("receivedAlert"), sentAlert: num("sentAlert"), httpRequestStatusCode: num("httpRequestStatusCode") } });
    return e;
  }
  iface("RTCError", RTCError, DOMException);
  ro(RTCError.prototype, "errorDetail", function () { return st(this, "error").detail; });
  ["sdpLineNumber", "sctpCauseCode", "receivedAlert", "sentAlert", "httpRequestStatusCode"].forEach(function (k) {
    ro(RTCError.prototype, k, function () { return st(this, "error")[k]; });
  });

  function RTCErrorEvent(type, init) {
    needNew(new.target, "RTCErrorEvent");
    if (arguments.length < 2) throw new TypeError("Failed to construct 'RTCErrorEvent': 2 arguments required, but only " + arguments.length + " present.");
    init = dict(init, "RTCErrorEvent");
    if (!(init.error instanceof RTCError)) throw new TypeError("Failed to construct 'RTCErrorEvent': Failed to read the 'error' property from 'RTCErrorEventInit': Required member is undefined.");
    var e = Reflect.construct(Event, [type, init], new.target);
    Object.defineProperty(e, $, { value: { event: true, error: init.error } });
    return e;
  }
  iface("RTCErrorEvent", RTCErrorEvent, Event);
  ro(RTCErrorEvent.prototype, "error", function () { return st(this, "event").error; });

  // ------------------------------------------------- RTCSessionDescription --
  var sdpTypes = ["offer", "pranswer", "answer", "rollback"];
  function RTCSessionDescription(init) {
    needNew(new.target, "RTCSessionDescription");
    init = dict(init, "RTCSessionDescription");
    if (init.type === undefined) throw new TypeError("Failed to construct 'RTCSessionDescription': Failed to read the 'type' property from 'RTCSessionDescriptionInit': Required member is undefined.");
    var type = enumOf(init.type, sdpTypes, "type");
    Object.defineProperty(this, $, { value: { desc: true, type: type, sdp: init.sdp === undefined ? "" : String(init.sdp) } });
  }
  iface("RTCSessionDescription", RTCSessionDescription);
  ro(RTCSessionDescription.prototype, "type", function () { return st(this, "desc").type; });
  ro(RTCSessionDescription.prototype, "sdp", function () { return st(this, "desc").sdp; });
  def(RTCSessionDescription.prototype, "toJSON", function toJSON() { var s = st(this, "desc"); return { type: s.type, sdp: s.sdp }; });

  // -------------------------------------------------------- RTCIceCandidate --
  function parseCandidate(c) {
    var r = { foundation: null, component: null, priority: null, address: null, protocol: null, port: null, type: null, tcpType: null,
      relatedAddress: null, relatedPort: null, ufrag: null };
    // (RFC 8839's grammar: anything else parses to nothing)
    var fail = r;
    var m = /^(?:a=)?candidate:(.*)$/i.exec(c.trim());
    if (!m) return fail;
    var t = m[1].trim().split(/\s+/);
    if (t.length < 8 || t[6].toLowerCase() !== "typ") return fail;
    if (!/^[A-Za-z0-9+\/]{1,32}$/.test(t[0]) || !/^\d{1,3}$/.test(t[1]) || !/^[A-Za-z0-9-]+$/.test(t[2]) ||
        !/^\d{1,10}$/.test(t[3]) || !/^\d{1,5}$/.test(t[5]) || !/^[A-Za-z0-9-]+$/.test(t[7])) return fail;
    var comp = +t[1], prio = +t[3], port = +t[5];
    if (comp < 1 || comp > 256 || prio < 1 || prio > 4294967295 || port > 65535) return fail;
    var out = { foundation: t[0], component: comp === 1 ? "rtp" : comp === 2 ? "rtcp" : null, priority: prio, address: t[4],
      protocol: null, port: port, type: null, tcpType: null, relatedAddress: null, relatedPort: null, ufrag: null };
    var proto = t[2].toLowerCase(), type = t[7].toLowerCase();
    out.protocol = proto === "udp" || proto === "tcp" ? proto : null;
    out.type = ["host", "srflx", "prflx", "relay"].indexOf(type) >= 0 ? type : null;
    var raddr = null, rport = null;
    for (var i = 8; i < t.length; i += 2) {
      var k = t[i].toLowerCase(), v = t[i + 1];
      if (v === undefined) return k === "raddr" || k === "rport" || k === "tcptype" ? fail : out;
      switch (k) {
        case "raddr": raddr = v; break;
        case "rport":
          if (!/^\d{1,5}$/.test(v) || +v > 65535) return fail;
          rport = +v;
          break;
        case "tcptype":
          var tt = v.toLowerCase();
          out.tcpType = ["active", "passive", "so"].indexOf(tt) >= 0 ? tt : null;
          break;
        case "ufrag": out.ufrag = v; break;
      }
    }
    if ((raddr === null) !== (rport === null)) return fail;
    if (type !== "host" && raddr === null) return fail;
    out.relatedAddress = raddr;
    out.relatedPort = rport;
    return out;
  }
  function RTCIceCandidate(init) {
    needNew(new.target, "RTCIceCandidate");
    init = dict(init, "RTCIceCandidate");
    var mid = init.sdpMid === undefined || init.sdpMid === null ? null : String(init.sdpMid);
    var idx = init.sdpMLineIndex === undefined || init.sdpMLineIndex === null ? null : range(init.sdpMLineIndex, 65535, "sdpMLineIndex");
    if (mid === null && idx === null) throw new TypeError("Failed to construct 'RTCIceCandidate': sdpMid and sdpMLineIndex are both null.");
    var cand = init.candidate === undefined ? "" : String(init.candidate);
    var p = parseCandidate(cand);
    var ufrag = init.usernameFragment === undefined || init.usernameFragment === null ? p.ufrag : String(init.usernameFragment);
    Object.defineProperty(this, $, { value: { cand: true, candidate: cand, sdpMid: mid, sdpMLineIndex: idx, usernameFragment: ufrag, p: p } });
  }
  iface("RTCIceCandidate", RTCIceCandidate);
  var CP = RTCIceCandidate.prototype;
  ["candidate", "sdpMid", "sdpMLineIndex", "usernameFragment"].forEach(function (k) {
    ro(CP, k, function () { return st(this, "cand")[k]; });
  });
  ["foundation", "component", "priority", "address", "protocol", "port", "type", "tcpType", "relatedAddress", "relatedPort"].forEach(function (k) {
    ro(CP, k, function () { return st(this, "cand").p[k]; });
  });
  ro(CP, "relayProtocol", function () { st(this, "cand"); return null; });
  ro(CP, "url", function () { st(this, "cand"); return null; });
  def(CP, "toJSON", function toJSON() {
    var s = st(this, "cand");
    return { candidate: s.candidate, sdpMid: s.sdpMid, sdpMLineIndex: s.sdpMLineIndex, usernameFragment: s.usernameFragment };
  });

  function RTCPeerConnectionIceEvent(type, init) {
    needNew(new.target, "RTCPeerConnectionIceEvent");
    if (arguments.length < 1) throw new TypeError("Failed to construct 'RTCPeerConnectionIceEvent': 1 argument required, but only 0 present.");
    init = dict(init, "RTCPeerConnectionIceEvent");
    var c = init.candidate === undefined ? null : init.candidate;
    if (c !== null && !(c instanceof RTCIceCandidate)) throw new TypeError("Failed to construct 'RTCPeerConnectionIceEvent': Failed to read the 'candidate' property from 'RTCPeerConnectionIceEventInit': Failed to convert value to 'RTCIceCandidate'.");
    var e = Reflect.construct(Event, [type, init], new.target);
    Object.defineProperty(e, $, { value: { event: true, candidate: c, url: init.url === undefined || init.url === null ? null : String(init.url) } });
    return e;
  }
  iface("RTCPeerConnectionIceEvent", RTCPeerConnectionIceEvent, Event);
  ro(RTCPeerConnectionIceEvent.prototype, "candidate", function () { return st(this, "event").candidate; });
  ro(RTCPeerConnectionIceEvent.prototype, "url", function () { return st(this, "event").url; });

  function RTCPeerConnectionIceErrorEvent(type, init) {
    needNew(new.target, "RTCPeerConnectionIceErrorEvent");
    if (arguments.length < 2) throw new TypeError("Failed to construct 'RTCPeerConnectionIceErrorEvent': 2 arguments required, but only " + arguments.length + " present.");
    init = dict(init, "RTCPeerConnectionIceErrorEvent");
    if (init.errorCode === undefined) throw new TypeError("Failed to construct 'RTCPeerConnectionIceErrorEvent': Failed to read the 'errorCode' property from 'RTCPeerConnectionIceErrorEventInit': Required member is undefined.");
    var e = Reflect.construct(Event, [type, init], new.target);
    var opt = function (v, f) { return v === undefined || v === null ? null : f(v); };
    Object.defineProperty(e, $, { value: { event: true, address: opt(init.address, String), port: opt(init.port, function (v) { return range(v, 65535, "port"); }),
      url: init.url === undefined ? "" : String(init.url), errorCode: range(init.errorCode, 65535, "errorCode"), errorText: init.errorText === undefined ? "" : String(init.errorText) } });
    return e;
  }
  iface("RTCPeerConnectionIceErrorEvent", RTCPeerConnectionIceErrorEvent, Event);
  ["address", "port", "url", "errorCode", "errorText"].forEach(function (k) {
    ro(RTCPeerConnectionIceErrorEvent.prototype, k, function () { return st(this, "event")[k]; });
  });

  function RTCIceCandidatePair() { illegal(); }
  iface("RTCIceCandidatePair", RTCIceCandidatePair);
  ro(RTCIceCandidatePair.prototype, "local", function () { return st(this, "pair").local; });
  ro(RTCIceCandidatePair.prototype, "remote", function () { return st(this, "pair").remote; });

  // --------------------------------------------------------- RTCCertificate --
  function RTCCertificate() { illegal(); }
  iface("RTCCertificate", RTCCertificate);
  ro(RTCCertificate.prototype, "expires", function () { return st(this, "cert").expires; });
  def(RTCCertificate.prototype, "getFingerprints", function getFingerprints() {
    return st(this, "cert").fps.map(function (f) { return { algorithm: f[0], value: f[1] }; });
  });
  function newCert(r) {
    var c = Object.create(RTCCertificate.prototype);
    Object.defineProperty(c, $, { value: { cert: true, id: r[0], expires: r[1], fps: r[2] || [] } });
    return c;
  }
  function generateCertificate(alg) {
    if (arguments.length === 0) return Promise.reject(new TypeError("Failed to execute 'generateCertificate' on 'RTCPeerConnection': 1 argument required, but only 0 present."));
    return new Promise(function (resolve) {
      var a = typeof alg === "string" ? { name: alg } : dict(alg, "generateCertificate");
      var name = String(a.name || "").toUpperCase();
      var curve = "", bits = 0;
      if (name === "ECDSA") curve = String(a.namedCurve);
      else if (name === "RSASSA-PKCS1-V1_5") {
        bits = a.modulusLength >>> 0;
        var pe = a.publicExponent;
        if (!pe || pe.length !== 3 || pe[0] !== 1 || pe[1] !== 0 || pe[2] !== 1) throw err("NotSupportedError", "Only the public exponent 65537 is supported.");
        var h = a.hash && (a.hash.name || a.hash);
        if (h !== undefined && String(h).toUpperCase() !== "SHA-256") throw err("NotSupportedError", "Only SHA-256 is supported.");
      } else throw err("NotSupportedError", "Unsupported algorithm.");
      var expires = a.expires === undefined ? -1 : range(a.expires, Number.MAX_SAFE_INTEGER, "expires");
      resolve(newCert(call("cert", name, curve, bits, expires)));
    });
  }

  // ------------------------------------------------------- the transports --
  // (what the connection's states say of its ICE, DTLS and SCTP)
  function RTCIceTransport() { illegal(); }
  iface("RTCIceTransport", RTCIceTransport, EventTarget);
  var IT = RTCIceTransport.prototype;
  ro(IT, "state", function () { var s = st(this, "ice").pc; return s.closed ? "closed" : s.iceConn; });
  ro(IT, "gatheringState", function () { var s = st(this, "ice").pc; return s.gathering; });
  ro(IT, "component", function () { st(this, "ice"); return "rtp"; });
  ro(IT, "role", function () { return st(this, "ice").pc.offerer === null ? "unknown" : st(this, "ice").pc.offerer ? "controlling" : "controlled"; });
  def(IT, "getSelectedCandidatePair", function getSelectedCandidatePair() { st(this, "ice"); return null; });
  ["statechange", "gatheringstatechange", "selectedcandidatepairchange"].forEach(function (n) { handler(IT, n, "ice"); });

  function RTCDtlsTransport() { illegal(); }
  iface("RTCDtlsTransport", RTCDtlsTransport, EventTarget);
  var DT = RTCDtlsTransport.prototype;
  ro(DT, "iceTransport", function () { return st(this, "dtls").ice; });
  ro(DT, "state", function () { return dtlsState(st(this, "dtls").pc); });
  def(DT, "getRemoteCertificates", function getRemoteCertificates() { st(this, "dtls"); return []; });
  ["statechange", "error"].forEach(function (n) { handler(DT, n, "dtls"); });
  function dtlsState(s) {
    if (s.closed) return "closed";
    switch (s.conn) {
      case "connecting": return "connecting";
      case "connected": case "disconnected": return "connected";
      case "failed": return "failed";
      case "closed": return "closed";
    }
    return "new";
  }

  function RTCSctpTransport() { illegal(); }
  iface("RTCSctpTransport", RTCSctpTransport, EventTarget);
  var ST = RTCSctpTransport.prototype;
  ro(ST, "transport", function () { return st(this, "sctp").pc.dtls; });
  ro(ST, "state", function () {
    var s = st(this, "sctp").pc;
    return s.closed ? "closed" : s.sctpState;
  });
  ro(ST, "maxMessageSize", function () { return st(this, "sctp").pc.maxMessage; });
  ro(ST, "maxChannels", function () { return st(this, "sctp").pc.maxChannels; });
  handler(ST, "statechange", "sctp");

  function transports(s) {
    if (s.dtls) return;
    var mk = function (proto, priv) {
      var o = Reflect.construct(EventTarget, [], RTCIceTransport);
      Object.setPrototypeOf(o, proto);
      Object.defineProperty(o, $, { value: priv });
      return o;
    };
    var ice = mk(IT, { ice: true, pc: s });
    s.dtls = mk(DT, { dtls: true, pc: s, ice: ice });
  }

  // -------------------------------------------------------- RTCPeerConnection --
  var peers = new Map(); // id → its state
  var channels = new Map(); // id → its channel

  function checkURL(u) {
    var bad = function () { return err("SyntaxError", "Failed to construct 'RTCPeerConnection': '" + u + "' is not a valid URL."); };
    var m = /^(stuns?|turns?):(.*)$/i.exec(u);
    if (!m) throw bad();
    var scheme = m[1].toLowerCase(), rest = m[2], q = null;
    var qi = rest.indexOf("?");
    if (qi >= 0) { q = rest.slice(qi + 1); rest = rest.slice(0, qi); }
    if (q !== null && (scheme === "stun" || scheme === "stuns" || !/^transport=(udp|tcp)$/i.test(q))) throw bad();
    var hp = /^(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9.\-_~%!$&'()*+,;=]+)(?::(\d{1,5}))?$/.exec(rest);
    if (!hp || hp[2] !== undefined && +hp[2] > 65535) throw bad();
    return scheme;
  }
  function checkServers(servers) {
    if (servers === null) throw new TypeError("Failed to read the 'iceServers' property from 'RTCConfiguration': The provided value cannot be converted to a sequence.");
    if (servers === undefined) return [];
    if (typeof servers !== "object" || typeof servers[Symbol.iterator] !== "function") throw new TypeError("Failed to read the 'iceServers' property from 'RTCConfiguration': The provided value cannot be converted to a sequence.");
    return Array.from(servers).map(function (sv) {
      sv = dict(sv, "RTCPeerConnection");
      if (sv.urls === undefined) throw new TypeError("Failed to read the 'urls' property from 'RTCIceServer': Required member is undefined.");
      var urls = typeof sv.urls === "string" ? [sv.urls] : Array.from(sv.urls, String);
      var out = { urls: urls };
      if (sv.username !== undefined) out.username = String(sv.username);
      if (sv.credential !== undefined) out.credential = String(sv.credential);
      if (!urls.length) throw err("SyntaxError", "Failed to construct 'RTCPeerConnection': An ICE server needs at least one URL.");
      urls.forEach(function (u) {
        var scheme = checkURL(u);
        if ((scheme === "turn" || scheme === "turns") && (out.username === undefined || out.credential === undefined || out.credential === "" || out.username.length > 509))
          throw err("InvalidAccessError", "Failed to construct 'RTCPeerConnection': Both username and credential are required when the URL scheme is \"turn\" or \"turns\".");
      });
      return out;
    });
  }
  function readConfig(c) {
    c = dict(c, "RTCPeerConnection");
    var cfg = {
      iceServers: checkServers(c.iceServers),
      iceTransportPolicy: c.iceTransportPolicy === undefined ? "all" : enumOf(c.iceTransportPolicy, ["relay", "all"], "iceTransportPolicy"),
      bundlePolicy: c.bundlePolicy === undefined ? "balanced" : enumOf(c.bundlePolicy, ["balanced", "max-compat", "max-bundle"], "bundlePolicy"),
      rtcpMuxPolicy: c.rtcpMuxPolicy === undefined ? "require" : enumOf(c.rtcpMuxPolicy, ["require"], "rtcpMuxPolicy"),
      iceCandidatePoolSize: c.iceCandidatePoolSize === undefined ? 0 : range(c.iceCandidatePoolSize, 255, "iceCandidatePoolSize"),
      certificates: null
    };
    if (c.certificates !== undefined) {
      cfg.certificates = Array.from(c.certificates, function (x) {
        if (!(x instanceof RTCCertificate)) throw new TypeError("Failed to read the 'certificates' property from 'RTCConfiguration': Failed to convert value to 'RTCCertificate'.");
        if (st(x, "cert").expires <= Date.now()) throw err("InvalidAccessError", "Failed to construct 'RTCPeerConnection': Expired certificate(s).");
        return x;
      });
    }
    return cfg;
  }
  function toGo(cfg) {
    return JSON.stringify({ iceServers: cfg.iceServers, iceTransportPolicy: cfg.iceTransportPolicy });
  }
  function copyConfig(cfg) {
    return {
      iceServers: cfg.iceServers.map(function (s) { var o = { urls: s.urls.slice() }; if (s.username !== undefined) o.username = s.username; if (s.credential !== undefined) o.credential = s.credential; return o; }),
      iceTransportPolicy: cfg.iceTransportPolicy, bundlePolicy: cfg.bundlePolicy, rtcpMuxPolicy: cfg.rtcpMuxPolicy,
      iceCandidatePoolSize: cfg.iceCandidatePoolSize, certificates: (cfg.certificates || []).slice()
    };
  }

  function RTCPeerConnection(config) {
    needNew(new.target, "RTCPeerConnection");
    var cfg = readConfig(config);
    var self = Reflect.construct(EventTarget, [], new.target);
    var certIds = (cfg.certificates || []).map(function (c) { return st(c, "cert").id; });
    var id = call.apply(null, ["pc", toGo(cfg)].concat(certIds));
    if (!cfg.certificates) cfg.certificates = [];
    var s = {
      pc: true, id: id, self: self, cfg: cfg, closed: false, chain: Promise.resolve(), busy: 0,
      signaling: "stable", gathering: "new", iceConn: "new", conn: "new",
      desc: [null, null, null, null], // pendingLocal, currentLocal, pendingRemote, currentRemote: [type, sdp]
      lastOffer: null, lastAnswer: null, offerer: null, maxMessage: null, sctpUp: false, sctp: null, dtls: null,
      sctpState: "connecting", maxChannels: null, dtlsClient: null,
      adds: [], chans: [], wantNeg: false, negFired: false, setLocalOnce: false, opened: 0, closedChans: 0
    };
    Object.defineProperty(self, $, { value: s });
    peers.set(id, s);
    return self;
  }
  iface("RTCPeerConnection", RTCPeerConnection, EventTarget);
  var P = RTCPeerConnection.prototype;
  def(RTCPeerConnection, "generateCertificate", generateCertificate);

  function descOf(d) {
    if (!d) return null;
    if (!d.obj) Object.defineProperty(d, "obj", { value: new RTCSessionDescription({ type: d[0], sdp: d[1] }) });
    return d.obj;
  }
  ro(P, "localDescription", function () { var s = st(this, "pc"); return descOf(s.desc[0] || s.desc[1]); });
  ro(P, "currentLocalDescription", function () { return descOf(st(this, "pc").desc[1]); });
  ro(P, "pendingLocalDescription", function () { return descOf(st(this, "pc").desc[0]); });
  ro(P, "remoteDescription", function () { var s = st(this, "pc"); return descOf(s.desc[2] || s.desc[3]); });
  ro(P, "currentRemoteDescription", function () { return descOf(st(this, "pc").desc[3]); });
  ro(P, "pendingRemoteDescription", function () { return descOf(st(this, "pc").desc[2]); });
  ro(P, "signalingState", function () { return st(this, "pc").signaling; });
  ro(P, "iceGatheringState", function () { return st(this, "pc").gathering; });
  ro(P, "iceConnectionState", function () { var s = st(this, "pc"); return s.closed ? "closed" : s.iceConn; });
  ro(P, "connectionState", function () { var s = st(this, "pc"); return s.closed ? "closed" : s.conn; });
  ro(P, "canTrickleIceCandidates", function () {
    var s = st(this, "pc"), r = s.desc[2] || s.desc[3];
    return r ? /^a=ice-options:.*\btrickle\b/m.test(r[1]) : null;
  });
  ro(P, "sctp", function () { return st(this, "pc").sctp; });
  ["negotiationneeded", "icecandidate", "icecandidateerror", "signalingstatechange", "iceconnectionstatechange",
   "icegatheringstatechange", "connectionstatechange", "datachannel", "track"].forEach(function (n) { handler(P, n, "pc"); });

  def(P, "getConfiguration", function getConfiguration() { return copyConfig(st(this, "pc").cfg); });
  def(P, "setConfiguration", function setConfiguration(c) {
    var s = st(this, "pc");
    if (s.closed) throw closedErr();
    var cfg = readConfig(c);
    var old = s.cfg;
    if (cfg.certificates && (cfg.certificates.length !== old.certificates.length || cfg.certificates.some(function (x, i) { return x !== old.certificates[i]; })))
      throw err("InvalidModificationError", "Failed to execute 'setConfiguration' on 'RTCPeerConnection': Attempted to modify the PeerConnection's configuration in an unsupported way.");
    if (cfg.bundlePolicy !== old.bundlePolicy || cfg.rtcpMuxPolicy !== old.rtcpMuxPolicy || s.setLocalOnce && cfg.iceCandidatePoolSize !== old.iceCandidatePoolSize)
      throw err("InvalidModificationError", "Failed to execute 'setConfiguration' on 'RTCPeerConnection': Attempted to modify the PeerConnection's configuration in an unsupported way.");
    cfg.certificates = old.certificates;
    call("setConfig", s.id, toGo(cfg));
    s.cfg = cfg;
  });

  // chain(s, op): op run when the connection's earlier operations are
  // done; its outcome the promise's (never settled once it's closed)
  function chain(s, op) {
    if (s.closed) return Promise.reject(closedErr());
    s.busy++;
    var p = s.chain.then(function () {
      if (s.closed) return new Promise(function () {});
      return op();
    });
    s.chain = p.then(function () {}, function () {}).then(function () {
      s.busy--;
      if (s.busy === 0) checkNegotiation(s);
    });
    return p.then(function (v) {
      if (s.closed) return new Promise(function () {});
      return v;
    }, function (e) {
      if (s.closed) return new Promise(function () {});
      throw e;
    });
  }
  // (a task's later: when it's done, as the spec's "queue a task")
  function later(f) {
    return new Promise(function (resolve, reject) {
      task(function () { try { resolve(f()); } catch (e) { reject(e); } });
    });
  }
  function goCall(args) {
    try { return call.apply(null, args); } catch (e) { return { error: e }; }
  }
  function sdpError(e) {
    if (e && e.name === "OperationError") {
      var r = new RTCError({ errorDetail: "sdp-syntax-error" }, e.message);
      return r;
    }
    return e;
  }

  function offerOpts(a) {
    if (typeof a === "function") return {};
    return dict(a, "createOffer");
  }
  def(P, "createOffer", function createOffer(a, b, c) {
    var s = st(this, "pc");
    if (typeof a === "function") return legacy(this.createOffer(c), a, b);
    var opts = offerOpts(a);
    return chain(s, function () {
      if (s.signaling !== "stable" && s.signaling !== "have-local-offer") throw err("InvalidStateError", "Failed to execute 'createOffer' on 'RTCPeerConnection': The RTCPeerConnection's signalingState is '" + s.signaling + "'.");
      var r = goCall(["offer", s.id, !!opts.iceRestart]);
      if (r && r.error) throw r.error;
      return later(function () {
        s.lastOffer = r[1];
        return { type: "offer", sdp: r[1] };
      });
    });
  });
  def(P, "createAnswer", function createAnswer(a, b) {
    var s = st(this, "pc");
    if (typeof a === "function") return legacy(this.createAnswer(), a, b);
    return chain(s, function () {
      if (s.signaling !== "have-remote-offer" && s.signaling !== "have-local-pranswer") throw err("InvalidStateError", "Failed to execute 'createAnswer' on 'RTCPeerConnection': The RTCPeerConnection's signalingState is '" + s.signaling + "'.");
      var r = goCall(["answer", s.id]);
      if (r && r.error) throw r.error;
      return later(function () {
        s.lastAnswer = r[1];
        return { type: "answer", sdp: r[1] };
      });
    });
  });

  // applied(s): the states as they are now (a description's been set)
  // withAdds(s, d): a remote description with the candidates (and ends
  // of candidates) added to it since
  function withAdds(s, d) {
    if (!d || !s.adds.length) return d;
    var parts = d[1].split(/(?=\r?\nm=)/);
    s.adds.forEach(function (a) {
      var i = a.section + 1;
      if (i >= parts.length) return;
      var nl = /\r\n/.test(parts[i]) ? "\r\n" : "\n";
      if (parts[i].indexOf(nl + a.line + nl) >= 0 || parts[i].endsWith(nl + a.line)) return;
      parts[i] = parts[i].replace(/(\r?\n)?$/, function (end) { return nl + a.line + (end || ""); });
    });
    var out = [d[0], parts.join("")];
    return out;
  }
  function same(a, b) { return a === b || a && b && a[0] === b[0] && a[1] === b[1]; }
  function setDescs(s, r) {
    var next = [r[1], r[2], withAdds(s, r[3]), withAdds(s, r[4])];
    for (var i = 0; i < 4; i++) if (!same(s.desc[i], next[i])) s.desc[i] = next[i];
  }
  function applied(s) {
    var r = call("snapshot", s.id);
    if (!r) return;
    var was = s.signaling;
    setDescs(s, r);
    s.signaling = r[0];
    if (r[5] > 0 && !s.sctp) {
      transports(s);
      s.maxMessage = r[5];
      var o = Reflect.construct(EventTarget, [], RTCSctpTransport);
      Object.defineProperty(o, $, { value: { sctp: true, pc: s } });
      s.sctp = o;
    } else if (r[5] > 0) s.maxMessage = r[5];
    role(s);
    if (s.signaling !== was) fire(s.self, "signalingstatechange");
  }
  // role(s): whether it's the DTLS client (its channels' ids even) or
  // server (odd), once both descriptions say; channels without ids get
  // them (as the engine will: the lowest free of theirs)
  function setupOf(d) { var m = d && /^a=setup:(\w+)/m.exec(d[1]); return m ? m[1] : null; }
  function role(s) {
    var l = setupOf(s.desc[1] || s.desc[0]), r = setupOf(s.desc[3] || s.desc[2]);
    if (!l || !r || s.signaling !== "stable") return;
    s.dtlsClient = l === "active" ? true : l === "passive" ? false : r === "passive";
    s.chans.forEach(function (c) { var d = st(c, "dc"); if (d.sid === null && d.state !== "closed") d.sid = freeId(s); });
  }
  function freeId(s) {
    var used = {};
    s.chans.forEach(function (c) { var d = st(c, "dc"); if (d.sid !== null && d.state !== "closed") used[d.sid] = true; });
    for (var id = s.dtlsClient ? 0 : 1; id < 65534; id += 2) if (!used[id]) return id;
    return null;
  }
  // refresh(s): the descriptions' text (candidates gathered since)
  function refresh(s) {
    var r = call("snapshot", s.id);
    if (!r) return;
    var cur = s.desc.slice();
    setDescs(s, r);
    for (var i = 0; i < 4; i++) if (!cur[i] && s.desc[i]) s.desc[i] = cur[i]; // (only the text of those it has)
  }
  function readDesc(d, what) {
    if (d === undefined || d === null) return null;
    if (d instanceof RTCSessionDescription) return { type: d.type, sdp: d.sdp };
    d = dict(d, what);
    return { type: d.type === undefined ? undefined : enumOf(d.type, sdpTypes, "type"), sdp: d.sdp === undefined ? "" : String(d.sdp) };
  }
  function bad(what, s) { return err("InvalidStateError", "Failed to execute '" + what + "' on 'RTCPeerConnection': Called in wrong state: " + s.signaling); }

  def(P, "setLocalDescription", function setLocalDescription(d, ok, fail) {
    var s = st(this, "pc");
    if (typeof ok === "function") return legacy(this.setLocalDescription(d), ok, fail);
    var desc = readDesc(d, "setLocalDescription");
    return chain(s, function () {
      var type = desc && desc.type, sdp = desc ? desc.sdp : "";
      if (type === undefined || type === null)
        type = s.signaling === "stable" || s.signaling === "have-local-offer" || s.signaling === "have-remote-pranswer" ? "offer" : "answer";
      if (type === "rollback") {
        if (s.signaling !== "have-local-offer" && s.signaling !== "have-local-pranswer") throw bad("setLocalDescription", s);
        var rb = goCall(["setLocal", s.id, "rollback", ""]);
        if (rb && rb.error) throw rb.error;
        return later(function () { applied(s); });
      }
      if (type === "offer" ? s.signaling !== "stable" && s.signaling !== "have-local-offer" : s.signaling !== "have-remote-offer" && s.signaling !== "have-local-pranswer")
        throw bad("setLocalDescription", s);
      if (sdp === "") {
        var made = goCall([type === "offer" ? "offer" : "answer", s.id, false]);
        if (made && made.error) throw made.error;
        sdp = made[1];
        if (type === "offer") s.lastOffer = sdp; else s.lastAnswer = sdp;
      } else if (type === "offer" ? sdp !== s.lastOffer : sdp !== s.lastAnswer) {
        throw err("InvalidModificationError", "Failed to execute 'setLocalDescription' on 'RTCPeerConnection': The SDP does not match the previously generated SDP for this type");
      }
      var r = goCall(["setLocal", s.id, type, sdp]);
      if (r && r.error) throw sdpError(r.error);
      return later(function () {
        s.setLocalOnce = true;
        if (s.offerer === null) s.offerer = type === "offer";
        applied(s);
      });
    });
  });

  def(P, "setRemoteDescription", function setRemoteDescription(d, ok, fail) {
    var s = st(this, "pc");
    if (typeof ok === "function") return legacy(this.setRemoteDescription(d), ok, fail);
    if (arguments.length === 0) return Promise.reject(new TypeError("Failed to execute 'setRemoteDescription' on 'RTCPeerConnection': 1 argument required, but only 0 present."));
    var desc;
    try {
      desc = readDesc(d, "setRemoteDescription");
      if (!desc || desc.type === undefined) throw new TypeError("Failed to execute 'setRemoteDescription' on 'RTCPeerConnection': Failed to read the 'type' property from 'RTCSessionDescriptionInit': Required member is undefined.");
    } catch (e) { return Promise.reject(e); }
    return chain(s, function () {
      var type = desc.type;
      if (type === "rollback") {
        if (s.signaling !== "have-remote-offer" && s.signaling !== "have-remote-pranswer") throw bad("setRemoteDescription", s);
        var rb = goCall(["setRemote", s.id, "rollback", ""]);
        if (rb && rb.error) throw rb.error;
        return later(function () { applied(s); });
      }
      if (type === "offer" && s.signaling === "have-local-offer") {
        // (glare: the local offer's rolled back first)
        var back = goCall(["setLocal", s.id, "rollback", ""]);
        if (back && back.error) throw back.error;
        return later(function () { applied(s); }).then(function () { return remote(s, type, desc.sdp); });
      }
      if (type === "offer" ? s.signaling !== "stable" && s.signaling !== "have-remote-offer" : s.signaling !== "have-local-offer" && s.signaling !== "have-remote-pranswer")
        throw bad("setRemoteDescription", s);
      return remote(s, type, desc.sdp);
    });
  });
  function remote(s, type, sdp) {
    // (audio and video must be multiplexed with their RTCP)
    var secs = sdp.split(/\r?\nm=/).slice(1);
    if (secs.some(function (x) { return /^(audio|video)\b/.test(x) && !/\r?\na=rtcp-mux\b/.test(x); }))
      throw err("InvalidAccessError", "Failed to execute 'setRemoteDescription' on 'RTCPeerConnection': The remote description must use rtcp-mux.");
    var r = goCall(["setRemote", s.id, type, sdp]);
    if (!(r && r.error)) s.adds = [];
    if (r && r.error) throw sdpError(r.error);
    return later(function () {
      if (s.offerer === null) s.offerer = type !== "offer";
      applied(s);
    });
  }

  // (a remote description's media sections: their mids and ufrags)
  function sections(sdp) {
    var out = [], cur = null, sessUfrag = null;
    sdp.split(/\r?\n/).forEach(function (l) {
      if (l.indexOf("m=") === 0) { cur = { mid: null, ufrag: null }; out.push(cur); }
      else if (l.indexOf("a=mid:") === 0 && cur) cur.mid = l.slice(6).trim();
      else if (l.indexOf("a=ice-ufrag:") === 0) { if (cur) cur.ufrag = l.slice(12).trim(); else sessUfrag = l.slice(12).trim(); }
    });
    out.forEach(function (m) { if (!m.ufrag) m.ufrag = sessUfrag; });
    return out;
  }
  def(P, "addIceCandidate", function addIceCandidate(c, ok, fail) {
    var s = st(this, "pc");
    if (typeof ok === "function") return legacy(this.addIceCandidate(c), ok, fail);
    var init;
    try {
      if (c instanceof RTCIceCandidate) init = c.toJSON();
      else {
        init = dict(c, "addIceCandidate");
        init = { candidate: init.candidate === undefined ? "" : String(init.candidate), sdpMid: init.sdpMid === undefined ? null : init.sdpMid === null ? null : String(init.sdpMid),
          sdpMLineIndex: init.sdpMLineIndex === undefined || init.sdpMLineIndex === null ? null : range(init.sdpMLineIndex, 65535, "sdpMLineIndex"),
          usernameFragment: init.usernameFragment === undefined || init.usernameFragment === null ? null : String(init.usernameFragment) };
      }
      if (init.candidate !== "" && init.sdpMid === null && init.sdpMLineIndex === null) throw new TypeError("Failed to execute 'addIceCandidate' on 'RTCPeerConnection': Candidate missing values for both sdpMid and sdpMLineIndex");
    } catch (e) { return Promise.reject(e); }
    return chain(s, function () {
      var rd = s.desc[2] || s.desc[3];
      if (!rd) throw err("InvalidStateError", "Failed to execute 'addIceCandidate' on 'RTCPeerConnection': The remote description was null");
      var ms = sections(rd[1]), m = null;
      if (init.sdpMid !== null) {
        ms.forEach(function (x) { if (x.mid === init.sdpMid) m = x; });
        if (!m) throw err("OperationError", "Failed to execute 'addIceCandidate' on 'RTCPeerConnection': Error processing ICE candidate");
      } else if (init.sdpMLineIndex !== null) {
        m = ms[init.sdpMLineIndex];
        if (!m) throw err("OperationError", "Failed to execute 'addIceCandidate' on 'RTCPeerConnection': Error processing ICE candidate");
      }
      if (init.usernameFragment !== null && !ms.some(function (x) { return x.ufrag === init.usernameFragment; }))
        throw err("OperationError", "Failed to execute 'addIceCandidate' on 'RTCPeerConnection': Error processing ICE candidate");
      var at = m ? [ms.indexOf(m)] : ms.map(function (x, i) { return i; }).filter(function (i) { return init.usernameFragment === null || ms[i].ufrag === init.usernameFragment; });
      if (init.candidate === "") return later(function () {
        at.forEach(function (i) { s.adds.push({ section: i, line: "a=end-of-candidates" }); });
        refresh(s);
      });
      var r = goCall(["addIce", s.id, init.candidate, init.sdpMid === null ? "" : init.sdpMid, init.sdpMLineIndex === null ? -1 : init.sdpMLineIndex, init.usernameFragment || ""]);
      if (r && r.error) throw err("OperationError", "Failed to execute 'addIceCandidate' on 'RTCPeerConnection': Error processing ICE candidate");
      return later(function () {
        var line = "a=" + init.candidate.replace(/^a=/, "");
        if (at.length) s.adds.push({ section: at[0], line: line });
        refresh(s);
      });
    });
  });

  def(P, "restartIce", function restartIce() {
    var s = st(this, "pc");
    if (s.closed) return;
    s.wantNeg = true;
    s.negFired = false;
    checkNegotiation(s);
  });

  def(P, "close", function close() {
    var s = st(this, "pc");
    if (s.closed) return;
    s.closed = true;
    s.signaling = "closed";
    s.chans.forEach(function (c) { var d = st(c, "dc"); if (d.state !== "closed") { d.state = "closed"; } channels.delete(d.id); });
    call("close", s.id);
    peers.delete(s.id);
  });

  def(P, "getStats", function getStats(selector) {
    var s = st(this, "pc");
    if (selector !== undefined && selector !== null) return Promise.reject(err("InvalidAccessError", "Failed to execute 'getStats' on 'RTCPeerConnection': There is no sender or receiver for the track."));
    return later(function () {
      var raw = JSON.parse(s.closed ? "{}" : call("stats", s.id) || "{}");
      return newReport(raw);
    });
  });

  // ----------------------------------------------------- negotiationneeded --
  function needsNegotiation(s) {
    if (s.wantNeg) return true;
    var anyDc = s.chans.some(function (c) { return !st(c, "dc").negotiated; });
    if (!anyDc) return false;
    var ld = s.desc[1];
    return !(ld && /^m=application/m.test(ld[1]));
  }
  function checkNegotiation(s) {
    task(function () {
      if (s.closed || s.busy || s.signaling !== "stable") return;
      if (!needsNegotiation(s)) { s.negFired = false; return; }
      if (s.negFired) return;
      s.negFired = true;
      s.wantNeg = false;
      fire(s.self, "negotiationneeded");
    });
  }

  // ----------------------------------------------------------- RTCStatsReport --
  function RTCStatsReport() { illegal(); }
  iface("RTCStatsReport", RTCStatsReport);
  var RP = RTCStatsReport.prototype;
  function newReport(raw) {
    var m = new Map();
    Object.keys(raw).forEach(function (k) {
      var v = raw[k];
      if (v && typeof v === "object") {
        if (v.id === undefined) v.id = k;
        m.set(v.id, v);
      }
    });
    var r = Object.create(RP);
    Object.defineProperty(r, $, { value: { report: true, m: m } });
    return r;
  }
  ro(RP, "size", function () { return st(this, "report").m.size; });
  def(RP, "get", function get(k) { return st(this, "report").m.get(String(k)); });
  def(RP, "has", function has(k) { return st(this, "report").m.has(String(k)); });
  def(RP, "keys", function keys() { return st(this, "report").m.keys(); });
  def(RP, "values", function values() { return st(this, "report").m.values(); });
  def(RP, "entries", function entries() { return st(this, "report").m.entries(); });
  def(RP, "forEach", function forEach(f, that) {
    var r = this;
    st(this, "report").m.forEach(function (v, k) { f.call(that, v, k, r); });
  });
  Object.defineProperty(RP, Symbol.iterator, { value: RP.entries, writable: true, configurable: true });

  // ------------------------------------------------------------ RTCDataChannel --
  function RTCDataChannel() { illegal(); }
  iface("RTCDataChannel", RTCDataChannel, EventTarget);
  var D = RTCDataChannel.prototype;
  ro(D, "label", function () { return st(this, "dc").label; });
  ro(D, "ordered", function () { return st(this, "dc").ordered; });
  ro(D, "maxPacketLifeTime", function () { return st(this, "dc").maxPacketLifeTime; });
  ro(D, "maxRetransmits", function () { return st(this, "dc").maxRetransmits; });
  ro(D, "protocol", function () { return st(this, "dc").protocol; });
  ro(D, "negotiated", function () { return st(this, "dc").negotiated; });
  ro(D, "id", function () { return st(this, "dc").sid; });
  ro(D, "readyState", function () { return st(this, "dc").state; });
  ro(D, "bufferedAmount", function () { return st(this, "dc").buffered; });
  acc(D, "bufferedAmountLowThreshold", function () { return st(this, "dc").low; }, function (v) { st(this, "dc").low = (+v || 0) >>> 0; });
  acc(D, "binaryType", function () { return st(this, "dc").binaryType; }, function (v) {
    var s = st(this, "dc");
    v = String(v);
    if (v === "blob" || v === "arraybuffer") s.binaryType = v; // (others are ignored, as an enum attribute's are)
  });
  ["open", "bufferedamountlow", "error", "closing", "close", "message"].forEach(function (n) { handler(D, n, "dc"); });

  function newChannel(pcs, id, o, state) {
    var c = Reflect.construct(EventTarget, [], RTCDataChannel);
    var s = { dc: true, id: id, pc: pcs, label: o.label, ordered: o.ordered, maxPacketLifeTime: o.maxPacketLifeTime, maxRetransmits: o.maxRetransmits,
      protocol: o.protocol, negotiated: o.negotiated, sid: o.sid, state: state, buffered: 0, low: 0, binaryType: "arraybuffer", queue: [] };
    Object.defineProperty(c, $, { value: s });
    channels.set(id, c);
    pcs.chans.push(c);
    return c;
  }

  def(P, "createDataChannel", function createDataChannel(label, init) {
    var s = st(this, "pc");
    if (arguments.length < 1) throw new TypeError("Failed to execute 'createDataChannel' on 'RTCPeerConnection': 1 argument required, but only 0 present.");
    label = usv(label);
    init = dict(init, "createDataChannel");
    var o = {
      label: label,
      ordered: init.ordered === undefined ? true : !!init.ordered,
      maxPacketLifeTime: init.maxPacketLifeTime === undefined || init.maxPacketLifeTime === null ? null : range(init.maxPacketLifeTime, 65535, "maxPacketLifeTime"),
      maxRetransmits: init.maxRetransmits === undefined || init.maxRetransmits === null ? null : range(init.maxRetransmits, 65535, "maxRetransmits"),
      protocol: init.protocol === undefined ? "" : usv(init.protocol),
      negotiated: !!init.negotiated,
      sid: init.id === undefined || init.id === null ? null : range(init.id, 65535, "id")
    };
    if (s.closed) throw closedErr();
    if (utf8Len(o.label) > 65535) throw new TypeError("Failed to execute 'createDataChannel' on 'RTCPeerConnection': RTCDataChannel label too long");
    if (utf8Len(o.protocol) > 65535) throw new TypeError("Failed to execute 'createDataChannel' on 'RTCPeerConnection': RTCDataChannel protocol too long");
    if (o.maxPacketLifeTime !== null && o.maxRetransmits !== null) throw new TypeError("Failed to execute 'createDataChannel' on 'RTCPeerConnection': RTCDataChannelInit can not have both maxPacketLifeTime and maxRetransmits set");
    if (o.negotiated && o.sid === null) throw new TypeError("Failed to execute 'createDataChannel' on 'RTCPeerConnection': RTCDataChannel id must be specified when negotiated is true");
    if (o.negotiated && o.sid === 65535) throw new TypeError("Failed to execute 'createDataChannel' on 'RTCPeerConnection': RTCDataChannel id must be between 0 and 65534");
    if (o.negotiated && s.chans.some(function (c) { var d = st(c, "dc"); return d.sid === o.sid && d.state !== "closed"; }))
      throw err("OperationError", "Failed to execute 'createDataChannel' on 'RTCPeerConnection': RTCDataChannel creation failed");
    var r = call("dc", s.id, o.label, o.ordered, o.maxPacketLifeTime === null ? -1 : o.maxPacketLifeTime,
      o.maxRetransmits === null ? -1 : o.maxRetransmits, o.protocol, o.negotiated, o.sid === null ? -1 : o.sid);
    if (!o.negotiated) o.sid = r[1] >= 0 ? r[1] : s.dtlsClient !== null ? freeId(s) : null;
    var c = newChannel(s, r[0], o, "connecting");
    if (!o.negotiated) checkNegotiation(s);
    return c;
  });

  def(D, "send", function send(data) {
    var s = st(this, "dc");
    if (arguments.length < 1) throw new TypeError("Failed to execute 'send' on 'RTCDataChannel': 1 argument required, but only 0 present.");
    if (s.state !== "open") throw err("InvalidStateError", "Failed to execute 'send' on 'RTCDataChannel': RTCDataChannel.readyState is not 'open'");
    var item, size;
    if (g.Blob && data instanceof g.Blob) { item = data; size = data.size; }
    else if (data instanceof ArrayBuffer) { item = data.slice(0); size = data.byteLength; }
    else if (ArrayBuffer.isView(data)) { item = data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength); size = data.byteLength; }
    else { item = String(data); size = utf8Len(item); }
    var max = s.pc.maxMessage;
    if (max !== null && size > max) throw new TypeError("Failed to execute 'send' on 'RTCDataChannel': RTCDataChannel message is too long");
    s.buffered += size;
    s.queue.push(item);
    if (s.queue.length === 1) pump(s);
  });
  // pump: sends what's queued, in order (a Blob's bytes read first)
  function pump(s) {
    while (s.queue.length) {
      var item = s.queue[0];
      if (g.Blob && item instanceof g.Blob) {
        item.arrayBuffer().then(function (b) {
          if (s.state === "closed") { s.queue = []; return; }
          s.queue[0] = b;
          pump(s);
        });
        return;
      }
      if (s.state === "open" || s.state === "closing") {
        try { call("send", s.id, item); } catch (e) { /* (closed meanwhile) */ }
      }
      s.queue.shift();
    }
    if (s.closeAfter) { s.closeAfter = false; call("dcClose", s.id); }
  }

  def(D, "close", function close() {
    var s = st(this, "dc");
    if (s.state === "closing" || s.state === "closed") return;
    s.state = "closing";
    // (what's queued is sent first)
    if (s.queue.length) s.closeAfter = true;
    else call("dcClose", s.id);
  });

  // -------------------------------------------------------- RTCDataChannelEvent --
  function RTCDataChannelEvent(type, init) {
    needNew(new.target, "RTCDataChannelEvent");
    if (arguments.length < 2) throw new TypeError("Failed to construct 'RTCDataChannelEvent': 2 arguments required, but only " + arguments.length + " present.");
    init = dict(init, "RTCDataChannelEvent");
    if (init.channel === undefined) throw new TypeError("Failed to construct 'RTCDataChannelEvent': Failed to read the 'channel' property from 'RTCDataChannelEventInit': Required member is undefined.");
    if (!(init.channel instanceof RTCDataChannel)) throw new TypeError("Failed to construct 'RTCDataChannelEvent': Failed to read the 'channel' property from 'RTCDataChannelEventInit': Failed to convert value to 'RTCDataChannel'.");
    var e = Reflect.construct(Event, [type, init], new.target);
    Object.defineProperty(e, $, { value: { event: true, channel: init.channel } });
    return e;
  }
  iface("RTCDataChannelEvent", RTCDataChannelEvent, Event);
  ro(RTCDataChannelEvent.prototype, "channel", function () { return st(this, "event").channel; });

  // (the operations' and constructors' lengths, as their IDL's)
  function len(f, n) { Object.defineProperty(f, "length", { value: n, configurable: true }); }
  // (a promise's operations reject, rather than throw, for a wrong this)
  ["createOffer", "createAnswer", "setLocalDescription", "setRemoteDescription", "addIceCandidate", "getStats"].forEach(function (k) {
    var f = P[k];
    var w = { [k]: function () { try { return f.apply(this, arguments); } catch (e) { return Promise.reject(e); } } }[k];
    def(P, k, w);
  });
  [["createOffer", 0], ["createAnswer", 0], ["setLocalDescription", 0], ["setRemoteDescription", 1], ["addIceCandidate", 0],
   ["createDataChannel", 1], ["getStats", 0], ["setConfiguration", 0]].forEach(function (x) { len(P[x[0]], x[1]); });
  len(D.send, 1);
  len(RTCPeerConnection.generateCertificate, 1);
  [[RTCPeerConnection, 0], [RTCIceCandidate, 0], [RTCSessionDescription, 1], [RTCError, 1], [RTCErrorEvent, 2],
   [RTCDataChannelEvent, 2], [RTCPeerConnectionIceEvent, 1], [RTCPeerConnectionIceErrorEvent, 2]].forEach(function (x) { len(x[0], x[1]); });

  // ---------------------------------------------------------- the engine's news --
  function opened(c) {
    var s = st(c, "dc");
    if (s.state !== "connecting") return;
    s.state = "open";
    s.pc.opened++;
    s.pc.sctpUp = true;
    fire(c, "open");
  }
  host.rtcHook(function (kind, id, data) {
    var s = peers.get(id), c = channels.get(id), d = c && st(c, "dc");
    switch (kind) {
      case "ice":
        if (!s || s.closed) return;
        refresh(s);
        var cand = data ? new RTCIceCandidate({ candidate: data[0], sdpMid: data[1], sdpMLineIndex: data[2] < 0 ? null : data[2], usernameFragment: data[3] || null }) : null;
        fire(s.self, new RTCPeerConnectionIceEvent("icecandidate", { candidate: cand }));
        break;
      case "gathering":
        if (!s || s.closed || s.gathering === data) return;
        s.gathering = data;
        if (data === "complete") refresh(s);
        fire(s.self, "icegatheringstatechange");
        if (s.dtls) fire(st(s.dtls, "dtls").ice, "gatheringstatechange");
        break;
      case "iceconn":
        if (!s || s.closed || s.iceConn === data) return;
        s.iceConn = data;
        fire(s.self, "iceconnectionstatechange");
        if (s.dtls) fire(st(s.dtls, "dtls").ice, "statechange");
        break;
      case "conn":
        if (!s || s.closed || s.conn === data) return;
        var dtlsWas = dtlsState(s);
        s.conn = data;
        if (s.dtls && dtlsState(s) !== dtlsWas) fire(s.dtls, "statechange");
        fire(s.self, "connectionstatechange");
        break;
      case "dcnew":
        if (!s || s.closed) return;
        var ch = newChannel(s, data[0], { label: data[1], ordered: data[2], maxPacketLifeTime: data[3] < 0 ? null : data[3],
          maxRetransmits: data[4] < 0 ? null : data[4], protocol: data[5], negotiated: data[6], sid: data[7] < 0 ? null : data[7] }, "open");
        s.opened++;
        s.sctpUp = true;
        fire(s.self, new RTCDataChannelEvent("datachannel", { channel: ch }));
        // (then it's announced as open, unless closed in the meantime)
        task(function () { if (st(ch, "dc").state === "open") fire(ch, "open"); });
        break;
      case "sctp":
        if (!s || s.closed) return;
        if (data[0] === "connected") s.maxChannels = data[1] || null;
        data[2].forEach(function (x) { var ch = channels.get(x[0]); if (ch) st(ch, "dc").sid = x[1]; });
        var ns = data[0] === "connected" ? "connected" : data[0] === "closed" ? "closed" : "connecting";
        if (ns !== s.sctpState) {
          s.sctpState = ns;
          if (ns === "connected") s.sctpUp = true;
          if (s.sctp) fire(s.sctp, "statechange");
        }
        break;
      case "dcopen":
        if (!d) return;
        if (data >= 0) d.sid = data;
        opened(c);
        break;
      case "dcmsg":
        if (!d || d.state === "closed") return;
        if (d.state === "connecting") opened(c);
        var v = data[1];
        if (!data[0]) v = d.binaryType === "blob" ? new g.Blob([v]) : v;
        fire(c, new g.MessageEvent("message", { data: v }));
        break;
      case "dcdrained":
        if (!d) return;
        var before = d.buffered;
        d.buffered = Math.max(0, d.buffered - data);
        if (before > d.low && d.buffered <= d.low) fire(c, "bufferedamountlow");
        break;
      case "dcerror":
        if (!d || d.state === "closed" || d.errored) return;
        d.errored = true; // (pion's error, and the abort, are one)
        var abort = data === "abort";
        fire(c, new RTCErrorEvent("error", { error: new RTCError({ errorDetail: "sctp-failure", sctpCauseCode: abort ? 12 : null },
          abort ? "Transport channel closed" : String(data)) }));
        break;
      case "dcclose":
        if (!d || d.state === "closed") return;
        if (d.state !== "closing") { d.state = "closing"; fire(c, "closing"); }
        d.state = "closed";
        d.pc.closedChans++;
        channels.delete(d.id);
        fire(c, "close");
        break;
    }
  });
})(this);
