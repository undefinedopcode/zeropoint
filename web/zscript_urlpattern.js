// URLPattern (the URL Pattern standard): patterns for each part of a
// URL, compiled to regular expressions; with a service worker's static
// routes' urlPattern its first use. In windows and workers alike.
(function () {
  "use strict";
  var g = globalThis;
  if (typeof g.URLPattern === "function") return;
  var URLCtor = g.URL;

  // ------------------------------------------------------------- tokens --

  var idStart, idContinue;
  try {
    idStart = new RegExp("^[$_\\p{ID_Start}]$", "u");
    idContinue = new RegExp("^[$\\u200C\\u200D\\p{ID_Continue}]$", "u");
  } catch (e) {
    idStart = /^[$_A-Za-zª-￿]$/;
    idContinue = /^[$_A-Za-z0-9‌‍ª-￿]$/;
  }
  function validName(cp, first) { return (first ? idStart : idContinue).test(cp); }
  var making = ""; // (which part's pattern errors are of)
  function fail(why) { throw new TypeError("Failed to construct 'URLPattern': " + making + why); }
  var KIND = { "open": "'{'", "close": "'}'", "end": "end of pattern", "other-modifier": "modifier", "asterisk": "asterisk", "name": "name", "regexp": "regex", "char": "character", "escaped-char": "escaped character" };
  function ascii(cp) { return cp.codePointAt(0) <= 0x7f; }

  // tokenize is the tokenizer: policy "strict" throws where "lenient"
  // makes an invalid-char token.
  function tokenize(input, policy) {
    var cps = Array.from(input), n = cps.length, list = [];
    var index = 0, next = 0, cp;
    function get(i) { cp = cps[i]; next = i + 1; }
    function add(type, nextPos, valuePos, len) {
      list.push({ type: type, index: index, value: cps.slice(valuePos, valuePos + len).join("") });
      index = nextPos;
    }
    function addDefault(type) { add(type, next, index, next - index); }
    function error(nextPos, valuePos, why, at) {
      if (policy === "strict") fail(why + " at index " + (at === undefined ? index : at) + ".");
      add("invalid-char", nextPos, valuePos, nextPos - valuePos);
    }
    function notAscii(rs, at) { error(rs, index, "Invalid non-ASCII character 0x" + cp.codePointAt(0).toString(16), at); }
    while (index < n) {
      get(index);
      if (cp === "*") { addDefault("asterisk"); continue; }
      if (cp === "+" || cp === "?") { addDefault("other-modifier"); continue; }
      if (cp === "\\") {
        if (index === n - 1) { error(next, index, "Trailing escape character"); continue; }
        var esc = next;
        get(next);
        add("escaped-char", next, esc, next - esc);
        continue;
      }
      if (cp === "{") { addDefault("open"); continue; }
      if (cp === "}") { addDefault("close"); continue; }
      if (cp === ":") {
        var np = next, ns = np;
        while (np < n) {
          get(np);
          if (!validName(cp, np === ns)) break;
          np = next;
        }
        if (np <= ns) { error(ns, index, "Missing parameter name"); continue; }
        add("name", np, ns, np - ns);
        continue;
      }
      if (cp === "(") {
        var depth = 1, rp = next, rs = rp, bad = false;
        while (rp < n) {
          get(rp);
          if (!ascii(cp)) { notAscii(rs, rp); bad = true; break; }
          if (rp === rs && cp === "?") { if (policy === "strict") fail("Regex cannot start with '?' at index " + rp); error(rs, index); bad = true; break; }
          if (cp === "\\") {
            if (rp === n - 1) { error(rs, index, "Trailing escape character", rp); bad = true; break; }
            get(next);
            if (!ascii(cp)) { notAscii(rs, rp + 1); bad = true; break; }
            rp = next;
            continue;
          }
          if (cp === ")") {
            depth--;
            if (depth === 0) { rp = next; break; }
          } else if (cp === "(") {
            depth++;
            if (rp === n - 1) { error(rs, index, "Unbalanced regex", rp); bad = true; break; }
            var tmp = next;
            get(next);
            if (cp !== "?") { error(rs, index, "Unnamed capturing groups are not allowed", rp + 1); bad = true; break; }
            next = tmp;
          }
          rp = next;
        }
        if (bad) continue;
        if (depth !== 0) { error(rs, index, "Unbalanced regex"); continue; }
        var rl = rp - rs - 1;
        if (rl === 0) { error(rs, index, "Missing regex"); continue; }
        add("regexp", rp, rs, rl);
        continue;
      }
      addDefault("char");
    }
    next = index;
    add("end", index, index, 0);
    return list;
  }

  // ------------------------------------------------------------- parts --

  function escapeRegexp(s) { return s.replace(/[.+*?^${}()[\]|\/\\]/g, "\\$&"); }
  function escapePattern(s) { return s.replace(/[+*?:{}()\\]/g, "\\$&"); }
  function segmentWildcard(o) { return "[^" + escapeRegexp(o.delimiter) + "]+?"; }
  var FULL = ".*";
  function modStr(m) { return m === "optional" ? "?" : m === "zero-or-more" ? "*" : m === "one-or-more" ? "+" : ""; }

  // parsePattern is the pattern parser: a pattern string's parts.
  function parsePattern(input, o, encode) {
    var toks = tokenize(input, "strict"), i = 0, parts = [], pending = "", nextNum = 0;
    var segWild = segmentWildcard(o);
    function tryConsume(type) {
      var t = toks[i];
      if (t.type !== type) return null;
      i++;
      return t;
    }
    function tryModifier() { return tryConsume("other-modifier") || tryConsume("asterisk"); }
    function tryRegexpOrWildcard(name) {
      var t = tryConsume("regexp");
      if (!name && !t) t = tryConsume("asterisk");
      return t;
    }
    function required(type) {
      var t = tryConsume(type);
      if (!t) {
        t = toks[i];
        fail("Unexpected " + (KIND[t.type] || t.type) + " '" + t.value + "' at index " + t.index + ", expected " + KIND[type === "close" ? "close" : "end"] + ".");
      }
      return t;
    }
    function text() {
      var s = "";
      for (;;) {
        var t = tryConsume("char") || tryConsume("escaped-char");
        if (!t) return s;
        s += t.value;
      }
    }
    function flush() {
      if (pending === "") return;
      var v = encode(pending);
      pending = "";
      parts.push({ type: "fixed-text", value: v, modifier: "none", name: "", prefix: "", suffix: "" });
    }
    function addPart(prefix, nameTok, rwTok, suffix, modTok) {
      var mod = "none";
      if (modTok) mod = modTok.value === "?" ? "optional" : modTok.value === "*" ? "zero-or-more" : "one-or-more";
      if (!nameTok && !rwTok && mod === "none") { pending += prefix; return; }
      flush();
      if (!nameTok && !rwTok) {
        if (prefix === "") return;
        parts.push({ type: "fixed-text", value: encode(prefix), modifier: mod, name: "", prefix: "", suffix: "" });
        return;
      }
      var rv;
      if (!rwTok) rv = segWild;
      else if (rwTok.type === "asterisk") rv = FULL;
      else rv = rwTok.value;
      var type = "regexp";
      if (rv === segWild) { type = "segment-wildcard"; rv = ""; } else if (rv === FULL) { type = "full-wildcard"; rv = ""; }
      var name = "";
      if (nameTok) name = nameTok.value;
      else if (rwTok) name = String(nextNum++);
      for (var k = 0; k < parts.length; k++) {
        if (parts[k].name === name) fail("Duplicate group name '" + name + "' at index " + toks[i].index + ".");
      }
      parts.push({ type: type, value: rv, modifier: mod, name: name, prefix: encode(prefix), suffix: encode(suffix) });
    }
    while (i < toks.length) {
      var ch = tryConsume("char");
      var nameTok = tryConsume("name");
      var rw = tryRegexpOrWildcard(nameTok);
      if (nameTok || rw) {
        var prefix = ch ? ch.value : "";
        if (prefix !== "" && prefix !== o.prefix) { pending += prefix; prefix = ""; }
        flush();
        addPart(prefix, nameTok, rw, "", tryModifier());
        continue;
      }
      var fixed = ch || tryConsume("escaped-char");
      if (fixed) { pending += fixed.value; continue; }
      if (tryConsume("open")) {
        var pre = text();
        var nt = tryConsume("name");
        var rt = tryRegexpOrWildcard(nt);
        var suf = text();
        required("close");
        addPart(pre, nt, rt, suf, tryModifier());
        continue;
      }
      flush();
      required("end");
    }
    return parts;
  }

  function regexpOf(parts, o) {
    var r = "^", names = [];
    for (var k = 0; k < parts.length; k++) {
      var p = parts[k];
      if (p.type === "fixed-text") {
        r += p.modifier === "none" ? escapeRegexp(p.value) : "(?:" + escapeRegexp(p.value) + ")" + modStr(p.modifier);
        continue;
      }
      names.push(p.name);
      var v = p.value;
      if (p.type === "segment-wildcard") v = segmentWildcard(o);
      else if (p.type === "full-wildcard") v = FULL;
      if (p.prefix === "" && p.suffix === "") {
        if (p.modifier === "none" || p.modifier === "optional") r += "(" + v + ")" + modStr(p.modifier);
        else r += "((?:" + v + ")" + modStr(p.modifier) + ")";
        continue;
      }
      if (p.modifier === "none" || p.modifier === "optional") {
        r += "(?:" + escapeRegexp(p.prefix) + "(" + v + ")" + escapeRegexp(p.suffix) + ")" + modStr(p.modifier);
        continue;
      }
      r += "(?:" + escapeRegexp(p.prefix) + "((?:" + v + ")(?:" + escapeRegexp(p.suffix) + escapeRegexp(p.prefix) +
        "(?:" + v + "))*)" + escapeRegexp(p.suffix) + ")";
      if (p.modifier === "zero-or-more") r += "?";
    }
    return { source: r + "$", names: names };
  }

  function isDigit(c) { return c >= "0" && c <= "9"; }

  function patternString(parts, o) {
    var r = "";
    for (var k = 0; k < parts.length; k++) {
      var p = parts[k], prev = k > 0 ? parts[k - 1] : null, nxt = k < parts.length - 1 ? parts[k + 1] : null;
      if (p.type === "fixed-text") {
        r += p.modifier === "none" ? escapePattern(p.value) : "{" + escapePattern(p.value) + "}" + modStr(p.modifier);
        continue;
      }
      var custom = !isDigit(p.name[0]);
      var group = p.suffix !== "" || (p.prefix !== "" && p.prefix !== o.prefix);
      if (!group && custom && p.type === "segment-wildcard" && p.modifier === "none" && nxt && nxt.prefix === "" && nxt.suffix === "") {
        if (nxt.type === "fixed-text") group = nxt.value !== "" && validName(Array.from(nxt.value)[0], false);
        else group = isDigit(nxt.name[0]);
      }
      if (!group && p.prefix === "" && prev && prev.type === "fixed-text" && prev.value !== "" && Array.from(prev.value).pop() === o.prefix) group = true;
      if (group) r += "{";
      r += escapePattern(p.prefix);
      if (custom) r += ":" + p.name;
      if (p.type === "regexp") r += "(" + p.value + ")";
      else if (p.type === "segment-wildcard" && !custom) r += "(" + segmentWildcard(o) + ")";
      else if (p.type === "full-wildcard") {
        if (!custom && (!prev || prev.type === "fixed-text" || prev.modifier !== "none" || group || p.prefix !== "")) r += "*";
        else r += "(" + FULL + ")";
      }
      if (p.type === "segment-wildcard" && custom && p.suffix !== "" && validName(Array.from(p.suffix)[0], false)) r += "\\";
      r += escapePattern(p.suffix);
      if (group) r += "}";
      r += modStr(p.modifier);
    }
    return r;
  }

  var DEFAULT = { delimiter: "", prefix: "" }, HOSTNAME = { delimiter: ".", prefix: "" }, PATHNAME = { delimiter: "/", prefix: "/" };

  // compile compiles the pattern of one of a URL's parts (what).
  function compile(what, input, encode, o, ignoreCase) {
    var was = making;
    making = "Invalid " + what + " pattern '" + input + "'. ";
    try { return compiled(input, encode, o, ignoreCase); } finally { making = was; }
  }
  function compiled(input, encode, o, ignoreCase) {
    var parts = parsePattern(input, o, encode);
    var re = regexpOf(parts, o), rx;
    try {
      rx = new RegExp(re.source, ignoreCase ? "vi" : "v");
    } catch (e) {
      for (var j = 0; j < parts.length; j++) {
        if (parts[j].type !== "regexp") continue;
        try { new RegExp(parts[j].value, "v"); } catch (e) { fail("Custom regular expression group '" + parts[j].value + "' is invalid."); }
      }
      fail("The pattern is too complex.");
    }
    var groups = false;
    for (var k = 0; k < parts.length; k++) if (parts[k].type === "regexp") groups = true;
    return { pattern: patternString(parts, o), regexp: rx, names: re.names, groups: groups };
  }

  // ------------------------------------------------------- canonical --

  var SPECIAL = { "ftp": "21", "file": "", "http": "80", "https": "443", "ws": "80", "wss": "443" };
  function special(s) { return Object.prototype.hasOwnProperty.call(SPECIAL, s); }
  function canonProtocol(v) {
    if (v === "") return v;
    var u;
    try { u = new URLCtor(v + "://dummy.invalid"); } catch (e) { fail("Invalid protocol '" + v + "'."); }
    return u.protocol.slice(0, -1);
  }
  function canonUsername(v) {
    if (v === "") return v;
    var u = new URLCtor("fake://dummy.invalid");
    u.username = v;
    return u.username;
  }
  function canonPassword(v) {
    if (v === "") return v;
    var u = new URLCtor("fake://dummy.invalid");
    u.password = v;
    return u.password;
  }
  function canonHostname(v, protocol) {
    v = v.replace(/[\t\n\r]/g, "");
    if (v === "") return v;
    // (a forbidden host code point fails, as the host parser has it)
    if (/[\x00\t\n\r #/:<>?@[\\\]^|]/.test(v) && !/^[^\t\n\r #/:?\\]*[/:?#\\]/.test(v)) fail("Invalid hostname '" + v + "'.");
    var u = new URLCtor((protocol && special(protocol) && protocol !== "file" ? protocol : "https") + "://dummy.invalid");
    if (protocol && !special(protocol)) u = new URLCtor(protocol + "://dummy.invalid");
    u.hostname = v;
    if (u.hostname === "dummy.invalid") fail("Invalid hostname '" + v + "'.");
    return u.hostname;
  }
  function canonIPv6(v) {
    var r = "";
    for (var c of v) {
      if (!/[0-9a-fA-F[\]:]/.test(c)) fail("Invalid IPv6 hostname character '" + c + "' in '" + v + "'.");
      r += c.toLowerCase();
    }
    return r;
  }
  function canonPort(v, protocol) {
    if (v === "") return v;
    // (its leading digits: what follows them is dropped, as the URL
    // parser's port state has it given a state override)
    var s = /^[0-9]*/.exec(v.replace(/[\t\n\r]/g, ""))[0];
    if (s === "") fail("Invalid port '" + v + "'.");
    var n = Number(s);
    if (n > 65535) fail("Invalid port '" + v + "'.");
    if (protocol !== undefined && special(protocol) && SPECIAL[protocol] === String(n)) return "";
    return String(n);
  }
  function canonPathname(v) {
    if (v === "") return v;
    var lead = v[0] === "/";
    var u = new URLCtor("fake://fake-url");
    u.pathname = lead ? v : "/-" + v;
    var r = u.pathname;
    return lead ? r : r.slice(2);
  }
  function canonOpaquePathname(v) {
    if (v === "") return v;
    var u = new URLCtor("fake:x");
    // (an opaque path: C0 controls percent-encoded, nothing else)
    var r = "";
    for (var c of v) {
      var n = c.codePointAt(0);
      r += n < 0x20 || n > 0x7e ? encodeURIComponent(c) : c;
    }
    void u;
    return r;
  }
  function canonSearch(v) {
    if (v === "") return v;
    var u = new URLCtor("fake://dummy.invalid");
    u.search = v;
    return u.search.slice(1);
  }
  function canonHash(v) {
    if (v === "") return v;
    var u = new URLCtor("fake://dummy.invalid");
    u.hash = v;
    return u.hash.slice(1);
  }

  // ------------------------------------------------------------- init --

  var COMPONENTS = ["protocol", "username", "password", "hostname", "port", "pathname", "search", "hash"];

  function absolutePathname(s, type) {
    if (s === "") return false;
    if (s[0] === "/") return true;
    if (type === "url" || s.length < 2) return false;
    return (s[0] === "\\" || s[0] === "{") && s[1] === "/";
  }

  function processInit(init, type, url) {
    var r = {};
    if (url) for (var k = 0; k < COMPONENTS.length; k++) r[COMPONENTS[k]] = "";
    var has = function (k) { return init[k] !== undefined; };
    var base = null;
    function baseStr(s) { return type === "pattern" ? escapePattern(s) : s; }
    if (has("baseURL")) {
      try { base = new URLCtor(init.baseURL); } catch (e) { fail("Invalid baseURL '" + init.baseURL + "'."); }
      if (!has("protocol")) r.protocol = baseStr(base.protocol.slice(0, -1));
      if (type !== "pattern" && !has("protocol") && !has("hostname") && !has("port") && !has("username")) r.username = baseStr(base.username);
      if (type !== "pattern" && !has("protocol") && !has("hostname") && !has("port") && !has("username") && !has("password")) r.password = baseStr(base.password);
      if (!has("protocol") && !has("hostname")) r.hostname = baseStr(base.hostname);
      if (!has("protocol") && !has("hostname") && !has("port")) r.port = base.port;
      if (!has("protocol") && !has("hostname") && !has("port") && !has("pathname")) r.pathname = baseStr(base.pathname);
      if (!has("protocol") && !has("hostname") && !has("port") && !has("pathname") && !has("search")) r.search = baseStr(base.search.slice(1));
      if (!has("protocol") && !has("hostname") && !has("port") && !has("pathname") && !has("search") && !has("hash")) r.hash = baseStr(base.hash.slice(1));
    }
    if (has("protocol")) {
      var p = init.protocol.replace(/:$/, "");
      r.protocol = type === "pattern" ? p : canonProtocol(p);
    }
    if (has("username")) r.username = type === "pattern" ? init.username : canonUsername(init.username);
    if (has("password")) r.password = type === "pattern" ? init.password : canonPassword(init.password);
    if (has("hostname")) r.hostname = type === "pattern" ? init.hostname : canonHostname(init.hostname, r.protocol);
    if (has("port")) r.port = type === "pattern" ? init.port : canonPort(init.port, r.protocol);
    if (has("pathname")) {
      var path = init.pathname;
      if (base && base.pathname[0] === "/" && !absolutePathname(path, type)) {
        var bp = baseStr(base.pathname), slash = bp.lastIndexOf("/");
        if (slash !== -1) path = bp.slice(0, slash + 1) + path;
      }
      if (type === "pattern") r.pathname = path;
      else r.pathname = r.protocol === undefined || r.protocol === "" || special(r.protocol) ? canonPathname(path) : canonOpaquePathname(path);
    }
    if (has("search")) {
      var s = init.search.replace(/^\?/, "");
      r.search = type === "pattern" ? s : canonSearch(s);
    }
    if (has("hash")) {
      var h = init.hash.replace(/^#/, "");
      r.hash = type === "pattern" ? h : canonHash(h);
    }
    return r;
  }

  // ----------------------------------------------- constructor string --

  function parseConstructorString(input) {
    var cps = Array.from(input);
    var toks = tokenize(input, "lenient");
    var result = {}, start = 0, ti = 0, inc = 1, groupDepth = 0, v6 = 0, specialProto = false, state = "init";
    function safe(i) { return i < toks.length ? toks[i] : toks[toks.length - 1]; }
    function nonSpecial(i, v) {
      var t = safe(i);
      return t.value === v && (t.type === "char" || t.type === "escaped-char" || t.type === "invalid-char");
    }
    function componentString() {
      var t = toks[ti], s = safe(start);
      return cps.slice(s.index, t.index).join("");
    }
    function change(ns, skip) {
      if (state !== "init" && state !== "authority" && state !== "done") result[state] = componentString();
      if (state !== "init" && ns !== "done") {
        var early = ["protocol", "authority", "username", "password"];
        if (early.indexOf(state) >= 0 && ["port", "pathname", "search", "hash"].indexOf(ns) >= 0 && result.hostname === undefined) result.hostname = "";
        if (early.concat(["hostname", "port"]).indexOf(state) >= 0 && (ns === "search" || ns === "hash") && result.pathname === undefined) result.pathname = specialProto ? "/" : "";
        if (early.concat(["hostname", "port", "pathname"]).indexOf(state) >= 0 && ns === "hash" && result.search === undefined) result.search = "";
      }
      state = ns;
      ti += skip;
      start = ti;
      inc = 0;
    }
    function rewind() { ti = start; inc = 0; }
    function rewindTo(s) { rewind(); state = s; }
    function searchPrefix() {
      if (nonSpecial(ti, "?")) return true;
      if (toks[ti].value !== "?") return false;
      if (ti - 1 < 0) return true;
      var pt = safe(ti - 1).type;
      return !(pt === "name" || pt === "regexp" || pt === "close" || pt === "asterisk");
    }
    while (ti < toks.length) {
      inc = 1;
      var t = toks[ti];
      if (t.type === "end") {
        if (state === "init") {
          rewind();
          if (nonSpecial(ti, "#")) change("hash", 1);
          else if (searchPrefix()) change("search", 1);
          else change("pathname", 0);
          ti += inc;
          continue;
        }
        if (state === "authority") { rewindTo("hostname"); ti += inc; continue; }
        change("done", 0);
        break;
      }
      if (t.type === "open") { groupDepth++; ti += inc; continue; }
      if (groupDepth > 0) {
        if (t.type === "close") groupDepth--;
        else { ti += inc; continue; }
      }
      switch (state) {
        case "init":
          if (nonSpecial(ti, ":")) rewindTo("protocol");
          break;
        case "protocol":
          if (nonSpecial(ti, ":")) {
            var pc = compile("protocol", componentString(), canonProtocol, DEFAULT, false);
            specialProto = matchesSpecial(pc);
            var nextState = "pathname", skip = 1;
            if (nonSpecial(ti + 1, "/") && nonSpecial(ti + 2, "/")) { nextState = "authority"; skip = 3; }
            else if (specialProto) nextState = "authority";
            change(nextState, skip);
          }
          break;
        case "authority":
          if (nonSpecial(ti, "@")) rewindTo("username");
          else if (nonSpecial(ti, "/") || searchPrefix() || nonSpecial(ti, "#")) rewindTo("hostname");
          break;
        case "username":
          if (nonSpecial(ti, ":")) change("password", 1);
          else if (nonSpecial(ti, "@")) change("hostname", 1);
          break;
        case "password":
          if (nonSpecial(ti, "@")) change("hostname", 1);
          break;
        case "hostname":
          if (nonSpecial(ti, "[")) v6++;
          else if (nonSpecial(ti, "]")) v6--;
          else if (nonSpecial(ti, ":") && v6 === 0) change("port", 1);
          else if (nonSpecial(ti, "/")) change("pathname", 0);
          else if (searchPrefix()) change("search", 1);
          else if (nonSpecial(ti, "#")) change("hash", 1);
          break;
        case "port":
          if (nonSpecial(ti, "/")) change("pathname", 0);
          else if (searchPrefix()) change("search", 1);
          else if (nonSpecial(ti, "#")) change("hash", 1);
          break;
        case "pathname":
          if (searchPrefix()) change("search", 1);
          else if (nonSpecial(ti, "#")) change("hash", 1);
          break;
        case "search":
          if (nonSpecial(ti, "#")) change("hash", 1);
          break;
      }
      ti += inc;
    }
    if (result.hostname !== undefined && result.port === undefined) result.port = "";
    return result;
  }

  function matchesSpecial(c) {
    for (var s in SPECIAL) if (c.regexp.test(s)) return true;
    return false;
  }

  function ipv6Pattern(s) {
    if (s.length < 2) return false;
    return s[0] === "[" || (s[0] === "{" || s[0] === "\\") && s[1] === "[";
  }

  // ----------------------------------------------------------- the class --

  var $ = new WeakMap();
  function self(o, what) {
    var s = $.get(o);
    if (!s) throw new TypeError("Illegal invocation" + (what ? " ('" + what + "' on 'URLPattern')" : ""));
    return s;
  }

  function initDict(v, what) {
    if (v === undefined || v === null) return {};
    if (typeof v !== "object" && typeof v !== "function") throw new TypeError("Failed to " + what + ": The provided value is not of type 'URLPatternInit'.");
    var d = {};
    var keys = ["baseURL", "hash", "hostname", "password", "pathname", "port", "protocol", "search", "username"];
    for (var k = 0; k < keys.length; k++) {
      var x = v[keys[k]];
      if (x !== undefined) d[keys[k]] = String(x);
    }
    return d;
  }

  function optionsDict(v) {
    if (v === undefined || v === null) return { ignoreCase: false };
    if (typeof v !== "object" && typeof v !== "function") throw new TypeError("Failed to construct 'URLPattern': The provided value is not of type 'URLPatternOptions'.");
    return { ignoreCase: !!v.ignoreCase };
  }

  function URLPattern(input, base, options) {
    if (!new.target) throw new TypeError("Failed to construct 'URLPattern': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    var baseURL = null;
    if (arguments.length >= 2 && typeof base === "string" || arguments.length >= 3 && base !== undefined && base !== null && typeof base !== "object") {
      baseURL = String(base);
      options = optionsDict(options);
    } else {
      options = optionsDict(arguments.length >= 3 ? options : base);
    }
    if (input === undefined) input = {};
    var init;
    if (typeof input === "string" || typeof input !== "object" && typeof input !== "function" && input !== null) {
      input = String(input);
      init = parseConstructorString(input);
      if (baseURL === null && init.protocol === undefined) throw new TypeError("Failed to construct 'URLPattern': Relative constructor string '" + input + "' must have a base URL passed as the second argument.");
      if (baseURL !== null) init.baseURL = baseURL;
    } else {
      if (baseURL !== null) throw new TypeError("Failed to construct 'URLPattern': Invalid second argument baseURL '" + baseURL + "' provided with a URLPatternInit input. Use the URLPatternInit.baseURL property instead.");
      init = initDict(input, "construct 'URLPattern'");
    }
    var p = processInit(init, "pattern", false);
    for (var k = 0; k < COMPONENTS.length; k++) if (p[COMPONENTS[k]] === undefined) p[COMPONENTS[k]] = "*";
    if (special(p.protocol) && p.port === SPECIAL[p.protocol]) p.port = "";
    var c = {};
    var ic = options.ignoreCase;
    c.protocol = compile("protocol", p.protocol, canonProtocol, DEFAULT, false);
    c.username = compile("username", p.username, canonUsername, DEFAULT, false);
    c.password = compile("password", p.password, canonPassword, DEFAULT, false);
    c.hostname = ipv6Pattern(p.hostname) ? compile("hostname", p.hostname, canonIPv6, HOSTNAME, false) : compile("hostname", p.hostname, function (v) { return canonHostname(v); }, HOSTNAME, false);
    c.port = compile("port", p.port, function (v) { return canonPort(v); }, DEFAULT, false);
    if (matchesSpecial(c.protocol)) c.pathname = compile("pathname", p.pathname, canonPathname, PATHNAME, ic);
    else c.pathname = compile("pathname", p.pathname, canonOpaquePathname, DEFAULT, ic);
    c.search = compile("search", p.search, canonSearch, DEFAULT, ic);
    c.hash = compile("hash", p.hash, canonHash, DEFAULT, ic);
    $.set(this, c);
  }

  function match(c, input, baseURL, haveBase, what) {
    var inputs = [input], vals;
    if (input !== null && (typeof input === "object" || typeof input === "function") && !(input instanceof URLCtor)) {
      if (haveBase) throw new TypeError("Failed to execute '" + what + "' on 'URLPattern': Invalid second argument baseURL '" + baseURL + "' provided with a URLPatternInit input. Use the URLPatternInit.baseURL property instead.");
      var init = initDict(input, "execute '" + what + "' on 'URLPattern'");
      try { vals = processInit(init, "url", true); } catch (e) { return null; }
    } else {
      var s = input === undefined ? "" : String(input), u;
      inputs = [s];
      try {
        var b;
        if (haveBase) {
          baseURL = String(baseURL);
          b = new URLCtor(baseURL);
          inputs.push(baseURL);
        }
        u = b ? new URLCtor(s, b) : new URLCtor(s);
      } catch (e) {
        if (haveBase) inputs = [s, baseURL];
        return null;
      }
      vals = {
        protocol: u.protocol.slice(0, -1), username: u.username, password: u.password, hostname: u.hostname,
        port: u.port, pathname: u.pathname, search: u.search.slice(1), hash: u.hash.slice(1),
      };
    }
    var out = { inputs: inputs };
    for (var k = 0; k < COMPONENTS.length; k++) {
      var name = COMPONENTS[k], comp = c[name];
      var m = comp.regexp.exec(vals[name]);
      if (!m) return null;
      var groups = {};
      for (var j = 0; j < comp.names.length; j++) groups[comp.names[j]] = m[j + 1];
      out[name] = { input: vals[name], groups: groups };
    }
    return out;
  }

  var proto = URLPattern.prototype;
  function def(name, fn) { Object.defineProperty(proto, name, { value: fn, writable: true, enumerable: true, configurable: true }); }
  def("test", function test(input, baseURL) {
    var c = self(this, "test");
    return match(c, input === undefined ? {} : input, baseURL, baseURL !== undefined, "test") !== null;
  });
  def("exec", function exec(input, baseURL) {
    var c = self(this, "exec");
    return match(c, input === undefined ? {} : input, baseURL, baseURL !== undefined, "exec");
  });
  COMPONENTS.forEach(function (name) {
    Object.defineProperty(proto, name, {
      get: Object.defineProperty(function () { return self(this, name)[name].pattern; }, "name", { value: "get " + name }),
      enumerable: true, configurable: true,
    });
  });
  Object.defineProperty(proto, "hasRegExpGroups", {
    get: Object.defineProperty(function () {
      var c = self(this, "hasRegExpGroups");
      for (var k = 0; k < COMPONENTS.length; k++) if (c[COMPONENTS[k]].groups) return true;
      return false;
    }, "name", { value: "get hasRegExpGroups" }),
    enumerable: true, configurable: true,
  });
  Object.defineProperty(proto, Symbol.toStringTag, { value: "URLPattern", configurable: true });
  Object.defineProperty(URLPattern, "length", { value: 0 });
  Object.defineProperty(g, "URLPattern", { value: URLPattern, writable: true, configurable: true, enumerable: false });
  // (for a service worker's static routes: each part's regular expression)
  var host = g.__host;
  if (host) host.urlPatternParts = function (p) {
    var c = $.get(p);
    if (!c) return null;
    var out = {};
    COMPONENTS.forEach(function (n) { out[n] = { source: c[n].regexp.source, ignoreCase: c[n].regexp.ignoreCase, groups: c[n].groups }; });
    return out;
  };
})();
