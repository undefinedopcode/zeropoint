// Credential Management (navigator.credentials, Credential,
// PasswordCredential, FederatedCredential) and Web Authentication
// (PublicKeyCredential, its responses), in secure contexts when the app
// keeps credentials and asks about them (host.credOn()). The work is
// credentials.go's and webauthn.go's: host.credPassword(id, op, arg,
// mediation), host.credWebAuthn(id, op, options), host.credSignal(id,
// kind, rpId, arg), host.credAbort(id), host.credUV() and
// host.credHook(f): f(id, ok, data), data the result (JSON) or the
// error ("Name: message"). Federated credentials are made, not kept.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.Navigator || !host.credOn || !host.credOn() || !g.isSecureContext) return;
  var $ = host.priv("credentials"), make = {};
  var P = g.Promise, U8 = g.Uint8Array, AB = g.ArrayBuffer, later = g.setTimeout;
  function def(o, name, f, en) { Object.defineProperty(o, name, { value: f, writable: true, configurable: true, enumerable: en !== false }); }
  function acc(o, name, get) {
    Object.defineProperty(get, "name", { value: "get " + name });
    Object.defineProperty(o, name, { get: get, configurable: true, enumerable: true });
  }
  function st(o, kind) {
    var s = o !== null && typeof o === "object" ? o[$] : undefined;
    if (!s || (kind && s.kinds.indexOf(kind) < 0)) throw new TypeError("Illegal invocation");
    return s;
  }
  function illegal() { throw new TypeError("Illegal constructor"); }
  function dom(name, msg) { return new g.DOMException(msg, name); }
  function fromErr(data) {
    var i = data.indexOf(": "), name = data.slice(0, i), msg = data.slice(i + 2);
    return name === "TypeError" ? new TypeError(msg) : dom(name, msg);
  }

  // base64url, both ways (binary as ArrayBuffers).
  function enc(buf) {
    var b = new U8(buf), s = "";
    for (var i = 0; i < b.length; i++) s += String.fromCharCode(b[i]);
    return g.btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }
  function dec(s) {
    s = String(s).replace(/-/g, "+").replace(/_/g, "/");
    while (s.length % 4) s += "=";
    var bin = g.atob(s), out = new U8(bin.length);
    for (var i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out.buffer;
  }
  // bytes is a BufferSource's bytes (copied), or a TypeError.
  function bytes(v, what) {
    if (v instanceof AB || (g.SharedArrayBuffer && v instanceof g.SharedArrayBuffer)) return new U8(v.slice(0));
    if (AB.isView(v)) return new U8(v.buffer.slice(v.byteOffset, v.byteOffset + v.byteLength));
    throw new TypeError("Failed to read the '" + what + "' property: The provided value is not of type '(ArrayBuffer or ArrayBufferView)'.");
  }
  function dict(v, what) {
    if (v === undefined || v === null) return {};
    if (typeof v !== "object" && typeof v !== "function") throw new TypeError("The provided value is not of type '" + what + "'.");
    return v;
  }
  function req(o, k, what) {
    if (o[k] === undefined) throw new TypeError("Failed to read the '" + k + "' property from '" + what + "': Required member is undefined.");
    return o[k];
  }
  function seq(v, what) {
    if (v === undefined) return [];
    if (v === null || typeof v !== "object" || typeof v[Symbol.iterator] !== "function") throw new TypeError("Failed to read the '" + what + "' property: The provided value cannot be converted to a sequence.");
    return Array.from(v);
  }
  function oneOf(v, list, dflt) { v = v === undefined ? dflt : String(v); return list.indexOf(v) >= 0 ? v : dflt; }

  // ---------------------------------------------------------------- requests --
  var pending = new Map(), ids = 0;
  host.credHook(function (id, ok, data) {
    var p = pending.get(id);
    if (!p) return;
    pending.delete(id);
    if (p.cleanup) p.cleanup();
    if (!ok) p.reject(fromErr(data));
    else p.resolve(data === "" ? undefined : data === "null" ? null : p.make ? p.make(JSON.parse(data)) : undefined);
  });
  // ask starts a request (start(id)), its answer made by mk; a signal
  // aborts it, and a timeout (ms) is NotAllowedError.
  function ask(start, mk, signal, timeout) {
    if (signal && signal.aborted) return P.reject(signal.reason);
    return new P(function (resolve, reject) {
      var id = ++ids, timer = 0;
      var p = { resolve: resolve, reject: reject, make: mk };
      function stop(err) {
        if (!pending.has(id)) return;
        pending.delete(id);
        p.cleanup();
        host.credAbort(id);
        reject(err);
      }
      var onAbort = function () { stop(signal.reason); };
      var off = signal ? host.abort.on(signal, onAbort) : null;
      p.cleanup = function () {
        if (timer) g.clearTimeout(timer);
        if (off) off();
      };
      if (timeout) timer = later(function () { stop(dom("NotAllowedError", "The operation either timed out or was not allowed.")); }, timeout);
      pending.set(id, p);
      start(id);
    });
  }

  // ----------------------------------------------------------- credentials --
  class Credential { constructor() { if (arguments[0] !== make) illegal(); } }
  acc(Credential.prototype, "id", function () { return st(this).id; });
  acc(Credential.prototype, "type", function () { return st(this).type; });
  def(Credential, "isConditionalMediationAvailable", function isConditionalMediationAvailable() { return P.resolve(false); });

  function iconURL(v, cls) {
    if (v === undefined || v === "") return "";
    var u;
    try { u = new g.URL(String(v), g.document ? g.document.baseURI : undefined); } catch (e) { throw dom("SyntaxError", "Failed to construct '" + cls + "': The provided iconURL is not a valid URL."); }
    if (u.protocol !== "https:" && !(u.protocol === "http:" && /^(localhost|127\.0\.0\.1|\[::1\])$/.test(u.hostname)))
      throw dom("SecurityError", "Failed to construct '" + cls + "': The provided iconURL is not potentially trustworthy.");
    return u.href;
  }
  class PasswordCredential extends Credential {
    constructor(data) {
      if (arguments.length < 1) throw new TypeError("Failed to construct 'PasswordCredential': 1 argument required, but only 0 present.");
      super(make);
      var d;
      if (g.HTMLFormElement && data instanceof g.HTMLFormElement) d = fromForm(data);
      else {
        data = dict(data, "PasswordCredentialData");
        d = { id: data.id, password: data.password, name: data.name, iconURL: data.iconURL };
      }
      if (d.id === undefined || String(d.id) === "") throw new TypeError("Failed to construct 'PasswordCredential': 'id' must not be empty.");
      if (d.password === undefined || String(d.password) === "") throw new TypeError("Failed to construct 'PasswordCredential': 'password' must not be empty.");
      Object.defineProperty(this, $, { value: { kinds: ["password"], type: "password", id: String(d.id), password: String(d.password),
        name: d.name === undefined ? "" : String(d.name), iconURL: iconURL(d.iconURL, "PasswordCredential") } });
    }
  }
  // fromForm reads a form's fields by their autocomplete tokens.
  function fromForm(f) {
    var d = {};
    Array.prototype.forEach.call(f.elements, function (el) {
      var ac = (el.getAttribute("autocomplete") || "").toLowerCase().split(/\s+/);
      var v = el.value;
      if (!v || el.disabled) return;
      if (ac.indexOf("username") >= 0) d.id = v;
      else if (ac.indexOf("current-password") >= 0 || ac.indexOf("new-password") >= 0) { if (d.password === undefined || ac.indexOf("new-password") >= 0) d.password = v; }
      else if (ac.indexOf("name") >= 0 || ac.indexOf("nickname") >= 0) d.name = v;
      else if (ac.indexOf("photo") >= 0) d.iconURL = v;
    });
    return d;
  }
  acc(PasswordCredential.prototype, "password", function () { return st(this, "password").password; });
  acc(PasswordCredential.prototype, "name", function () { return st(this, "password").name; });
  acc(PasswordCredential.prototype, "iconURL", function () { return st(this, "password").iconURL; });

  class FederatedCredential extends Credential {
    constructor(data) {
      if (arguments.length < 1) throw new TypeError("Failed to construct 'FederatedCredential': 1 argument required, but only 0 present.");
      super(make);
      data = dict(data, "FederatedCredentialInit");
      var id = req(data, "id", "FederatedCredentialInit"), prov = req(data, "provider", "FederatedCredentialInit");
      if (String(id) === "") throw new TypeError("Failed to construct 'FederatedCredential': 'id' must not be empty.");
      var origin;
      try { origin = new g.URL(String(prov)).origin; } catch (e) { throw new TypeError("Failed to construct 'FederatedCredential': 'provider' must be a valid URL."); }
      Object.defineProperty(this, $, { value: { kinds: ["federated"], type: "federated", id: String(id), provider: origin,
        protocol: data.protocol === undefined ? null : String(data.protocol), name: data.name === undefined ? "" : String(data.name),
        iconURL: iconURL(data.iconURL, "FederatedCredential") } });
    }
  }
  ["provider", "protocol", "name", "iconURL"].forEach(function (k) {
    acc(FederatedCredential.prototype, k, function () { return st(this, "federated")[k]; });
  });

  // ---------------------------------------------------------------- WebAuthn --
  class AuthenticatorResponse { constructor() { if (arguments[0] !== make) illegal(); } }
  acc(AuthenticatorResponse.prototype, "clientDataJSON", function () { return st(this, "response").clientDataJSON; });
  class AuthenticatorAttestationResponse extends AuthenticatorResponse {}
  var AAR = AuthenticatorAttestationResponse.prototype;
  acc(AAR, "attestationObject", function () { return st(this, "attestation").attestationObject; });
  def(AAR, "getTransports", function getTransports() { st(this, "attestation"); return ["internal"]; });
  def(AAR, "getAuthenticatorData", function getAuthenticatorData() { return st(this, "attestation").authData.slice(0); });
  def(AAR, "getPublicKey", function getPublicKey() { return st(this, "attestation").publicKey.slice(0); });
  def(AAR, "getPublicKeyAlgorithm", function getPublicKeyAlgorithm() { return st(this, "attestation").alg; });
  def(AAR, "toJSON", function toJSON() {
    var s = st(this, "attestation");
    return { clientDataJSON: enc(s.clientDataJSON), authenticatorData: enc(s.authData), transports: ["internal"],
      publicKey: enc(s.publicKey), publicKeyAlgorithm: s.alg, attestationObject: enc(s.attestationObject) };
  });
  class AuthenticatorAssertionResponse extends AuthenticatorResponse {}
  var ASR = AuthenticatorAssertionResponse.prototype;
  ["authenticatorData", "signature", "userHandle"].forEach(function (k) {
    acc(ASR, k, function () { return st(this, "assertion")[k]; });
  });
  def(ASR, "toJSON", function toJSON() {
    var s = st(this, "assertion");
    return { clientDataJSON: enc(s.clientDataJSON), authenticatorData: enc(s.authenticatorData), signature: enc(s.signature), userHandle: s.userHandle ? enc(s.userHandle) : null };
  });

  class PublicKeyCredential extends Credential {}
  var PK = PublicKeyCredential.prototype;
  acc(PK, "rawId", function () { return st(this, "public-key").rawId; });
  acc(PK, "response", function () { return st(this, "public-key").response; });
  acc(PK, "authenticatorAttachment", function () { return st(this, "public-key").attachment; });
  def(PK, "getClientExtensionResults", function getClientExtensionResults() { return Object.assign({}, st(this, "public-key").ext); });
  def(PK, "toJSON", function toJSON() {
    var s = st(this, "public-key");
    return { id: s.id, rawId: enc(s.rawId), response: s.response.toJSON(), authenticatorAttachment: s.attachment,
      clientExtensionResults: Object.assign({}, s.ext), type: "public-key" };
  });
  def(PublicKeyCredential, "isUserVerifyingPlatformAuthenticatorAvailable", function isUserVerifyingPlatformAuthenticatorAvailable() { return P.resolve(!!host.credUV()); });
  def(PublicKeyCredential, "isConditionalMediationAvailable", function isConditionalMediationAvailable() { return P.resolve(false); });
  def(PublicKeyCredential, "getClientCapabilities", function getClientCapabilities() {
    // (keys in order, as the spec asks)
    return P.resolve({ conditionalCreate: false, conditionalGet: false, "extension:credProps": true, hybridTransport: false,
      passkeyPlatformAuthenticator: true, relatedOrigins: false, signalAllAcceptedCredentials: true,
      signalCurrentUserDetails: true, signalUnknownCredential: true, userVerifyingPlatformAuthenticator: !!host.credUV() });
  });
  // The signals: what a relying party says of its passkeys (checked,
  // and done, by host.credSignal).
  var B64U = /^[A-Za-z0-9_-]*$/;
  function signal(name, W, o, kind, read) {
    try {
      if (arguments.length < 1) throw new TypeError("Failed to execute '" + name + "' on 'PublicKeyCredential': 1 argument required, but only 0 present.");
      o = dict(o, W);
      var rp = String(req(o, "rpId", W)), arg = read(o);
    } catch (e) { return P.reject(e); }
    return ask(function (id) { host.credSignal(id, kind, rp, arg); });
  }
  function b64uArg(v, what, name) {
    v = String(v);
    if (!B64U.test(v)) throw new TypeError("Failed to execute '" + name + "' on 'PublicKeyCredential': Invalid base64url string for " + what + ".");
    return v;
  }
  def(PublicKeyCredential, "signalUnknownCredential", function signalUnknownCredential(o) {
    return signal("signalUnknownCredential", "UnknownCredentialOptions", o, "unknown", function (o) {
      return b64uArg(req(o, "credentialId", "UnknownCredentialOptions"), "credentialId", "signalUnknownCredential");
    });
  });
  def(PublicKeyCredential, "signalAllAcceptedCredentials", function signalAllAcceptedCredentials(o) {
    var W = "AllAcceptedCredentialsOptions";
    return signal("signalAllAcceptedCredentials", W, o, "accepted", function (o) {
      return JSON.stringify({ userId: b64uArg(req(o, "userId", W), "userId", "signalAllAcceptedCredentials"),
        ids: seq(req(o, "allAcceptedCredentialIds", W), "allAcceptedCredentialIds").map(function (c) { return b64uArg(c, "allAcceptedCredentialIds", "signalAllAcceptedCredentials"); }) });
    });
  });
  def(PublicKeyCredential, "signalCurrentUserDetails", function signalCurrentUserDetails(o) {
    var W = "CurrentUserDetailsOptions";
    return signal("signalCurrentUserDetails", W, o, "user", function (o) {
      return JSON.stringify({ userId: b64uArg(req(o, "userId", W), "userId", "signalCurrentUserDetails"),
        name: String(req(o, "name", W)), displayName: String(req(o, "displayName", W)) });
    });
  });
  function fromJSONBuf(o, k) { if (o && o[k] !== undefined) o[k] = dec(o[k]); }
  def(PublicKeyCredential, "parseCreationOptionsFromJSON", function parseCreationOptionsFromJSON(json) {
    var o = JSON.parse(JSON.stringify(dict(json, "PublicKeyCredentialCreationOptionsJSON")));
    fromJSONBuf(o, "challenge");
    if (o.user) fromJSONBuf(o.user, "id");
    (o.excludeCredentials || []).forEach(function (c) { fromJSONBuf(c, "id"); });
    return o;
  });
  def(PublicKeyCredential, "parseRequestOptionsFromJSON", function parseRequestOptionsFromJSON(json) {
    var o = JSON.parse(JSON.stringify(dict(json, "PublicKeyCredentialRequestOptionsJSON")));
    fromJSONBuf(o, "challenge");
    (o.allowCredentials || []).forEach(function (c) { fromJSONBuf(c, "id"); });
    return o;
  });

  function newPublicKey(r, assertion) {
    var c = Object.create(PK), resp;
    if (assertion) {
      resp = Object.create(ASR);
      Object.defineProperty(resp, $, { value: { kinds: ["response", "assertion"], clientDataJSON: dec(r.clientDataJSON),
        authenticatorData: dec(r.authenticatorData), signature: dec(r.signature), userHandle: r.userHandle ? dec(r.userHandle) : null } });
    } else {
      resp = Object.create(AAR);
      Object.defineProperty(resp, $, { value: { kinds: ["response", "attestation"], clientDataJSON: dec(r.clientDataJSON),
        attestationObject: dec(r.attestationObject), authData: dec(r.authenticatorData), publicKey: dec(r.publicKey), alg: r.alg } });
    }
    var ext = {};
    if (r.credProps) ext.credProps = { rk: true };
    Object.defineProperty(c, $, { value: { kinds: ["public-key"], type: "public-key", id: r.id, rawId: dec(r.id), response: resp, attachment: "platform", ext: ext } });
    return c;
  }

  // creationOptions reads PublicKeyCredentialCreationOptions (for the
  // host: binary as base64url).
  function creationOptions(pk) {
    var W = "PublicKeyCredentialCreationOptions";
    pk = dict(pk, W);
    var rp = dict(req(pk, "rp", W), "PublicKeyCredentialRpEntity"), user = dict(req(pk, "user", W), "PublicKeyCredentialUserEntity");
    var o = { rpName: String(req(rp, "name", "PublicKeyCredentialRpEntity")), hasRpId: rp.id !== undefined, rpId: rp.id === undefined ? "" : String(rp.id) };
    var uid = bytes(req(user, "id", "PublicKeyCredentialUserEntity"), "id");
    if (uid.length < 1 || uid.length > 64) throw new TypeError("Failed to execute 'create' on 'CredentialsContainer': The `user.id` attribute must be between 1 and 64 bytes long.");
    o.userId = enc(uid);
    o.userName = String(req(user, "name", "PublicKeyCredentialUserEntity"));
    o.displayName = String(req(user, "displayName", "PublicKeyCredentialUserEntity"));
    o.challenge = enc(bytes(req(pk, "challenge", W), "challenge"));
    o.algs = [];
    seq(req(pk, "pubKeyCredParams", W), "pubKeyCredParams").forEach(function (p) {
      p = dict(p, "PublicKeyCredentialParameters");
      var t = String(req(p, "type", "PublicKeyCredentialParameters")), a = req(p, "alg", "PublicKeyCredentialParameters") | 0;
      if (t === "public-key") o.algs.push(a);
    });
    if (seq(pk.pubKeyCredParams, "pubKeyCredParams").length > 0 && o.algs.length === 0) o.algs = [0];
    o.exclude = seq(pk.excludeCredentials, "excludeCredentials").map(function (c) {
      c = dict(c, "PublicKeyCredentialDescriptor");
      req(c, "type", "PublicKeyCredentialDescriptor");
      return enc(bytes(req(c, "id", "PublicKeyCredentialDescriptor"), "id"));
    });
    var sel = dict(pk.authenticatorSelection, "AuthenticatorSelectionCriteria");
    o.attachment = sel.authenticatorAttachment === undefined ? "" : String(sel.authenticatorAttachment);
    o.uv = oneOf(sel.userVerification, ["required", "preferred", "discouraged"], "preferred");
    var ext = dict(pk.extensions, "AuthenticationExtensionsClientInputs");
    o.credProps = !!ext.credProps;
    o.timeout = pk.timeout === undefined ? 0 : pk.timeout >>> 0;
    return o;
  }
  function requestOptions(pk) {
    var W = "PublicKeyCredentialRequestOptions";
    pk = dict(pk, W);
    var o = { challenge: enc(bytes(req(pk, "challenge", W), "challenge")), hasRpId: pk.rpId !== undefined, rpId: pk.rpId === undefined ? "" : String(pk.rpId) };
    o.allow = seq(pk.allowCredentials, "allowCredentials").map(function (c) {
      c = dict(c, "PublicKeyCredentialDescriptor");
      req(c, "type", "PublicKeyCredentialDescriptor");
      return enc(bytes(req(c, "id", "PublicKeyCredentialDescriptor"), "id"));
    });
    o.uv = oneOf(pk.userVerification, ["required", "preferred", "discouraged"], "preferred");
    o.timeout = pk.timeout === undefined ? 0 : pk.timeout >>> 0;
    var ext = dict(pk.extensions, "AuthenticationExtensionsClientInputs");
    if (ext.credProps) throw dom("NotSupportedError", "Failed to execute 'get' on 'CredentialsContainer': credProps is only for registration.");
    return o;
  }

  // ------------------------------------------------------------- container --
  class CredentialsContainer { constructor() { if (arguments[0] !== make) illegal(); } }
  var CC = CredentialsContainer.prototype;
  function badSignal(what, W) {
    return new TypeError("Failed to execute '" + what + "' on 'CredentialsContainer': Failed to read the 'signal' property from 'Credential" + W + "Options': Failed to convert value to 'AbortSignal'.");
  }
  // refuse is a rejection with err, a task from now, unless signal
  // aborts first (as browsers' are: the request's settled after it's
  // started).
  function refuse(err, signal) {
    return new P(function (resolve, reject) {
      var onAbort = function () { reject(signal.reason); };
      var off = signal ? host.abort.on(signal, onAbort) : null;
      later(function () {
        if (off) off();
        reject(err);
      }, 0);
    });
  }
  // kinds are the credential types options asks for: those kept here
  // (password, federated) may go together; the others may not, with
  // each other or them.
  function kindsOf(options) {
    var kept = 0, other = 0;
    ["password", "federated"].forEach(function (k) { if (options[k] !== undefined) kept = 1; });
    ["publicKey", "otp", "identity", "digital"].forEach(function (k) { if (options[k] !== undefined) other++; });
    return kept + other;
  }
  function opaque() { return String(g.origin) === "null"; }
  def(CC, "get", function get(options) {
    try {
      st(this, "container");
      options = dict(options, "CredentialRequestOptions");
      var mediation = oneOf(options.mediation, ["silent", "optional", "conditional", "required"], "optional");
      var signal = options.signal;
      if (signal !== undefined && !host.abort.of(signal)) return P.reject(badSignal("get", "Request"));
      if (signal && signal.aborted) return P.reject(signal.reason);
      if (kindsOf(options) !== 1) return refuse(dom("NotSupportedError", "Failed to execute 'get' on 'CredentialsContainer': Only exactly one of 'password', 'federated', and 'publicKey' (or another kind) is supported."), signal);
      if (options.password && opaque()) throw dom("SecurityError", "Failed to execute 'get' on 'CredentialsContainer': The document's origin is opaque.");
      if (options.publicKey !== undefined) {
        if (mediation === "conditional") throw dom("NotSupportedError", "Conditional mediation is not supported.");
        var o = requestOptions(options.publicKey);
        return ask(function (id) { host.credWebAuthn(id, "get", JSON.stringify(o)); }, function (r) { return newPublicKey(r, true); }, signal, o.timeout);
      }
      if (options.password) {
        return ask(function (id) { host.credPassword(id, "get", "", mediation); }, function (r) {
          return new PasswordCredential({ id: r.ID, password: r.Password, name: r.Name || undefined, iconURL: r.IconURL || undefined });
        }, signal);
      }
      return P.resolve(null);
    } catch (e) {
      return P.reject(e);
    }
  });
  def(CC, "store", function store(c) {
    try {
      st(this, "container");
      if (arguments.length < 1) throw new TypeError("Failed to execute 'store' on 'CredentialsContainer': 1 argument required, but only 0 present.");
      var s = st(c);
      if (s.type === "public-key") throw dom("NotSupportedError", "Failed to execute 'store' on 'CredentialsContainer': Cannot store a PublicKeyCredential.");
      if (s.type === "federated") throw dom("NotSupportedError", "Failed to execute 'store' on 'CredentialsContainer': Federated credentials are not kept.");
      if (opaque()) throw dom("SecurityError", "Failed to execute 'store' on 'CredentialsContainer': The document's origin is opaque.");
      var arg = JSON.stringify({ ID: s.id, Password: s.password, Name: s.name, IconURL: s.iconURL });
      return ask(function (id) { host.credPassword(id, "store", arg, ""); });
    } catch (e) {
      return P.reject(e);
    }
  });
  def(CC, "create", function create(options) {
    try {
      st(this, "container");
      options = dict(options, "CredentialCreationOptions");
      if (options.signal !== undefined && !host.abort.of(options.signal)) return P.reject(badSignal("create", "Creation"));
      if (options.signal && options.signal.aborted) return P.reject(options.signal.reason);
      var kinds = ["password", "federated", "publicKey"].filter(function (k) { return options[k] !== undefined; });
      if (kinds.length !== 1) return refuse(dom("NotSupportedError", "Failed to execute 'create' on 'CredentialsContainer': Exactly one credential type is needed."), options.signal);
      if (options.password !== undefined) {
        if (opaque()) throw dom("SecurityError", "Failed to execute 'create' on 'CredentialsContainer': The document's origin is opaque.");
        return P.resolve(new PasswordCredential(options.password));
      }
      if (options.federated !== undefined) return P.resolve(new FederatedCredential(options.federated));
      if (options.publicKey !== undefined) {
        var o = creationOptions(options.publicKey);
        if (o.attachment === "cross-platform") throw dom("NotAllowedError", "Failed to execute 'create' on 'CredentialsContainer': No security key is available.");
        return ask(function (id) { host.credWebAuthn(id, "create", JSON.stringify(o)); }, function (r) { return newPublicKey(r, false); }, options.signal, o.timeout);
      }
      return P.resolve(null);
    } catch (e) {
      return P.reject(e);
    }
  });
  def(CC, "preventSilentAccess", function preventSilentAccess() {
    try { st(this, "container"); } catch (e) { return P.reject(e); }
    return P.resolve();
  });
  Object.defineProperty(CC.get, "length", { value: 0 });
  Object.defineProperty(CC.create, "length", { value: 0 });

  var container = new CredentialsContainer(make);
  Object.defineProperty(container, $, { value: { kinds: ["container"] } });
  [["Credential", Credential], ["PasswordCredential", PasswordCredential], ["FederatedCredential", FederatedCredential],
    ["PublicKeyCredential", PublicKeyCredential], ["AuthenticatorResponse", AuthenticatorResponse],
    ["AuthenticatorAttestationResponse", AuthenticatorAttestationResponse], ["AuthenticatorAssertionResponse", AuthenticatorAssertionResponse],
    ["CredentialsContainer", CredentialsContainer]].forEach(function (c) {
    Object.defineProperty(c[1].prototype, Symbol.toStringTag, { value: c[0], configurable: true });
    def(g, c[0], c[1], false);
  });
  acc(g.Navigator.prototype, "credentials", function () {
    if (!(this instanceof g.Navigator)) throw new TypeError("Illegal invocation");
    return container;
  });
})(this);
