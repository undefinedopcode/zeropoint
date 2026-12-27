// Intl over locale data that web/cmd/intlgen takes from Chrome's (ICU's
// CLDR data): symbols, patterns and names for some 35 locales; others
// get their language's, then the user's, then en-US. Formatting follows
// those patterns as Chrome does; time zones go through the engine (__tz,
// Go's zone database), collation and segmenting through Go (x/text's
// collation, UAX #29).
(function (g) {
  "use strict";
  if (g.Intl) return;
  var tz = g.__tz, native = g.__intl;
  delete g.__tz;
  delete g.__intl;
  var AVAIL = Array.from(native.locales), USER = Array.from(native.languages);

  // Each of Intl's objects' own state, which scripts don't see: slots(o)
  // is o's, made if it has none; $(o) is one of Intl's.
  class Slots extends (function (o) { return o; }) {
    #s = { __proto__: null };
    static has(o) { return o !== null && (typeof o === "object" || typeof o === "function") && #s in o; }
    static of(o) { return o.#s; }
  }
  function slots(o) { if (!Slots.has(o)) new Slots(o); return Slots.of(o); }
  var $ = Slots.of;
  // is reports that o is one that the constructor C made.
  function is(o, C) { return Slots.has(o) && Slots.of(o).C === C; }
  function shown(v) {
    if (v === null || typeof v !== "object") return String(v);
    var c = v.constructor;
    return "#<" + (typeof c === "function" && c.name || "Object") + ">";
  }
  // brand is o's slots, for C's method called name.
  function brand(o, C, name) {
    if (!is(o, C)) throw new TypeError("Method " + name + " called on incompatible receiver " + shown(o));
    return Slots.of(o);
  }
  // copy is r as an ordinary object.
  function copy(r) { return Object.fromEntries(Object.entries(r)); }
  // text is v as a string (a symbol throws).
  function text(v) { return `${v}`; }
  // methods defines a constructor's methods and getters, and what all of
  // them have.
  function methods(C, name, length, list) {
    var pr = C.prototype;
    Object.getOwnPropertyNames(list).forEach(function (k) {
      var d = Object.getOwnPropertyDescriptor(list, k);
      d.enumerable = false;
      Object.defineProperty(pr, k, d);
    });
    Object.defineProperty(pr, Symbol.toStringTag, { value: "Intl." + name, configurable: true });
    Object.defineProperty(C, "prototype", { writable: false });
    Object.defineProperty(C, "length", { value: length, configurable: true });
    if (C !== Locale) def(C, "supportedLocalesOf", { supportedLocalesOf(locales) {
      var list = canon(locales);
      owner = "Intl." + name + ".supportedLocalesOf";
      if (arguments[1] !== undefined) matcher(coerce(arguments[1]));
      return list.filter(function (x) { return dataLocale(x) !== ""; });
    } }.supportedLocalesOf);
  }
  function def(o, name, v) {
    Object.defineProperty(o, name, { value: v, writable: true, configurable: true, enumerable: false });
  }
  // Tags (UTS 35's locale identifiers). TAGS is what intlgen recorded of
  // their aliases and likely subtags, read when first needed.
  var TAGS = null;
  function tags() {
    if (!TAGS) {
      TAGS = JSON.parse(native.tags());
      var l = TAGS.likely;
      TAGS.likely = { __proto__: null };
      Object.keys(l).forEach(function (to) { l[to].split(" ").forEach(function (x) { TAGS.likely[x] = to; }); });
    }
    return TAGS;
  }
  function badTag(x) { throw new RangeError("Invalid language tag: " + x); }
  // USUAL are tags that are canonical as they stand but for case.
  var USUAL = /^(en|de|fr|es|it|pt|nl|sv|da|nb|fi|pl|cs|tr|ru|uk|ja|zh|ko|ar|he|hi|id|th|vi)(-(Hans|Hant|Latn|Cyrl))?(-(US|GB|AU|CA|IN|DE|AT|CH|FR|BE|ES|MX|AR|CO|IT|BR|PT|NL|SE|DK|NO|FI|PL|CZ|TR|RU|UA|JP|CN|TW|HK|KR|EG|IL|ID|TH|VN|NZ|IE|ZA|SG))?$/;
  var LANG = /^([a-z]{2,3}|[a-z]{5,8})$/, SCRIPT = /^[a-z]{4}$/, REGION = /^([a-z]{2}|\d{3})$/, VARIANT = /^([a-z0-9]{5,8}|\d[a-z0-9]{3})$/;
  // read takes a tag apart: {lang, script, region, variants, u: {attrs,
  // keys}, t: {lang, fields}, more (the other extensions), x}.
  function read(tag) {
    var p = tag.toLowerCase().split("-"), i = 0;
    if (!/^[a-z0-9]+(-[a-z0-9]+)*$/i.test(tag) || p.some(function (q) { return q.length > 8; })) badTag(tag);
    function names(t) {
      if (i >= p.length || !LANG.test(p[i])) badTag(tag);
      t.lang = p[i++]; t.script = t.region = ""; t.variants = [];
      if (i < p.length && SCRIPT.test(p[i])) t.script = p[i][0].toUpperCase() + p[i++].slice(1);
      if (i < p.length && REGION.test(p[i])) t.region = p[i++].toUpperCase();
      while (i < p.length && VARIANT.test(p[i])) {
        if (t.variants.indexOf(p[i]) >= 0) badTag(tag);
        t.variants.push(p[i++]);
      }
      return t;
    }
    function values(re) { var v = []; while (i < p.length && re.test(p[i])) v.push(p[i++]); return v; }
    var T = names({ u: null, t: null, more: [], x: "" }), seen = "";
    while (i < p.length) {
      var c = p[i++], from = i;
      if (c.length !== 1 || seen.indexOf(c) >= 0) badTag(tag);
      seen += c;
      if (c === "x") { T.x = p.slice(i).join("-"); i = p.length; }
      else if (c === "u") {
        T.u = { attrs: values(/^.{3,8}$/).filter(function (a, k, l) { return l.indexOf(a) === k; }), keys: { __proto__: null } };
        while (i < p.length && /^[a-z0-9][a-z]$/.test(p[i])) { var k = p[i++], v = values(/^.{3,8}$/).join("-"); if (!(k in T.u.keys)) T.u.keys[k] = v; }
      } else if (c === "t") {
        T.t = { lang: null, fields: { __proto__: null } };
        if (i < p.length && LANG.test(p[i])) T.t.lang = names({});
        while (i < p.length && /^[a-z]\d$/.test(p[i])) {
          var f = p[i++], w = values(/^.{3,8}$/).join("-");
          if (!w) badTag(tag);
          if (!(f in T.t.fields)) T.t.fields[f] = w;
        }
      } else T.more.push([c].concat(values(/^.{2,8}$/)).join("-"));
      if (i === from) badTag(tag);
    }
    return T;
  }
  function namesOf(t) { return [t.lang, t.script, t.region].concat(t.variants).filter(Boolean).join("-"); }
  function write(T) {
    var ext = T.more.slice(), k;
    if (T.u) {
      k = Object.keys(T.u.keys).sort().map(function (k) { return T.u.keys[k] ? k + "-" + T.u.keys[k] : k; });
      if (k.length || T.u.attrs.length) ext.push(["u"].concat(T.u.attrs.slice().sort(), k).join("-"));
    }
    if (T.t) ext.push(["t"].concat(T.t.lang ? namesOf(T.t.lang).toLowerCase() : [], Object.keys(T.t.fields).sort().map(function (f) { return f + "-" + T.t.fields[f]; })).join("-"));
    return [namesOf(T)].concat(ext.sort(), T.x ? "x-" + T.x : []).join("-");
  }
  // renamed puts what a language, script and so on are called now in t.
  function renamed(t) {
    var G = tags();
    function become(to) {
      var n = read(to);
      t.lang = n.lang;
      t.script = t.script || n.script;
      t.region = t.region || n.region;
    }
    t.variants.sort();
    t.variants.slice().forEach(function (v) {
      var to = Object.hasOwn(G.tags, t.lang + "-" + v) && G.tags[t.lang + "-" + v];
      if (to) { become(to); t.variants.splice(t.variants.indexOf(v), 1); }
    });
    if (t.lang === "sgn" && t.region && Object.hasOwn(G.tags, "sgn-" + t.region)) { t.lang = G.tags["sgn-" + t.region]; t.region = ""; }
    if (Object.hasOwn(G.longer, t.lang) && namesOf(t) !== t.lang) t.lang = G.longer[t.lang];
    if (Object.hasOwn(G.languages, t.lang)) become(G.languages[t.lang]);
    if (Object.hasOwn(G.scripts, t.script)) t.script = G.scripts[t.script];
    if (Object.hasOwn(G.regions, t.region)) {
      // (of several, the one where the language is at home)
      var to = G.split[t.region], home = to && likely(t.lang, t.script, "");
      t.region = home && to.indexOf(home[2]) >= 0 ? home[2] : G.regions[t.region];
    }
    t.variants.slice().forEach(function (v) {
      if (!Object.hasOwn(G.variants, v)) return;
      var as = G.variants[v], at = t.variants.indexOf(v);
      if (as.indexOf("u-") === 0) return;
      if (!as || SCRIPT.test(as.toLowerCase())) { t.variants.splice(at, 1); t.script = t.script || as; return; }
      t.variants[at] = as;
      if (v === "heploc" && t.variants.indexOf("hepburn") >= 0) t.variants.splice(t.variants.indexOf("hepburn"), 1);
    });
    t.variants = t.variants.filter(function (v, i, l) { return l.indexOf(v) === i; }).sort();
  }
  function tidy(T) {
    var G = tags(), k, v;
    renamed(T);
    if ((v = T.variants.indexOf("posix")) >= 0) {
      T.variants.splice(v, 1);
      T.u = T.u || { attrs: [], keys: { __proto__: null } };
      if (!("va" in T.u.keys)) T.u.keys.va = "posix";
    }
    if (T.u) for (k in T.u.keys) {
      v = T.u.keys[k];
      var as = G.values[k === "rg" ? "sd" : k];
      if (as && Object.hasOwn(as, v)) v = as[v];
      T.u.keys[k] = v === "true" ? "" : v;
    }
    if (T.t) {
      if (T.t.lang) renamed(T.t.lang);
      for (k in T.t.fields) if (G.tvalues[k] && Object.hasOwn(G.tvalues[k], T.t.fields[k])) T.t.fields[k] = G.tvalues[k][T.t.fields[k]];
    }
    return T;
  }
  var KNOWN = new Map();
  function canonTag(x) {
    if (USUAL.test(x)) return x;
    var c = KNOWN.get(x);
    if (c === undefined) {
      if (KNOWN.size > 200) KNOWN.clear();
      KNOWN.set(x, c = write(tidy(read(x))));
    }
    return c;
  }
  // likely is a tag's likely language, script and region (AddLikelySubtags),
  // null if there's no saying.
  function likely(l, s, r) {
    var G = tags(), d, a;
    if (l && l !== "und") {
      if (!(d = G.likely[l])) return s && r ? [l, s, r] : null;
      d = d.split("-");
      if (s && r) return [l, s, r];
      if (s) return [l, s, Object.hasOwn(G.byScript, l + "-" + s) ? G.byScript[l + "-" + s] : d[1]];
      if (r) return [l, Object.hasOwn(G.byRegion, l + "-" + r) ? G.byRegion[l + "-" + r] : d[0], r];
      return [l, d[0], d[1]];
    }
    if (s) {
      a = (Object.hasOwn(G.undScript, s) ? G.undScript[s] : "en-US").split("-");
      return [r && Object.hasOwn(G.undBoth, s + "-" + r) ? G.undBoth[s + "-" + r] : a[0], s, r || a[1]];
    }
    if (!r) return ["en", "Latn", "US"];
    if (!Object.hasOwn(G.undRegion, r)) return ["en", "Latn", r];
    return G.undRegion[r] ? G.undRegion[r].split("-").concat(r) : null;
  }
  function canon(l) {
    if (l === undefined) return [];
    var out = [], add = function (t) { if (out.indexOf(t) < 0) out[out.length] = t; };
    if (typeof l === "string") return [canonTag(l)];
    if (locales.has(l)) return [locales.get(l).tag];
    if (l === null) throw new TypeError("Cannot convert undefined or null to object");
    l = Object(l);
    for (var i = 0, n = Math.min(Math.max(Math.trunc(Number(l.length)) || 0, 0), Number.MAX_SAFE_INTEGER); i < n; i++) {
      if (!(i in l)) continue;
      var x = l[i];
      if (typeof x !== "string" && (typeof x !== "object" && typeof x !== "function" || x === null)) throw new TypeError("Language ID should be string or object.");
      add(locales.has(x) ? locales.get(x).tag : canonTag(text(x)));
    }
    return out;
  }
  var locales = new WeakMap(); // (Intl.Locale's state)
  // parse: a tag's language, script, region and -u- keywords.
  function parse(tag) {
    var p = tag.split("-"), t = { lang: p[0], script: "", region: "", u: { __proto__: null } }, i = 1;
    if (p[i] && /^[a-z]{4}$/i.test(p[i])) t.script = p[i++];
    if (p[i] && (p[i].length === 2 || /^\d{3}$/.test(p[i]))) t.region = p[i++];
    var u = p.indexOf("u"), x = p.indexOf("x");
    if (x > 0) { p = p.slice(0, x); if (u > x) u = -1; }
    if (u > 0) {
      for (var k = u + 1; k < p.length && p[k].length > 1; k++) {
        if (p[k].length === 2) { var key = p[k], vals = []; while (p[k + 1] && p[k + 1].length > 2) vals.push(p[++k]); t.u[key] = vals.join("-") || "true"; }
      }
    }
    t.base = [t.lang, t.script, t.region].filter(Boolean).join("-");
    return t;
  }
  // The data locale for a tag: itself, its language and region, CLDR's
  // nearest parent we have, or its language's main one; "" for none.
  // Languages' main regions, where it isn't the language's own code.
  var LIKELY = { en: "US", ja: "JP", ko: "KR", sv: "SE", da: "DK", cs: "CZ", uk: "UA", ar: "EG", he: "IL", hi: "IN", vi: "VN", nb: "NO", nn: "NO", zh: "CN", pt: "BR", el: "GR", fa: "IR", ms: "MY", sr: "RS" };
  var EN001 = /^(US|PR|UM|VI|AS|GU|MP|PH|CA)$/;
  function dataLocale(tag) {
    var t = parse(tag), c = [];
    if (t.region) c.push(t.lang + "-" + t.region);
    switch (t.lang) {
      case "en": if (t.region && !EN001.test(t.region)) c.push("en-GB"); c.push("en-US"); break;
      case "zh": c.push(t.script === "Hant" || /^(TW|HK|MO)$/.test(t.region) ? "zh-TW" : "zh-CN"); break;
      case "no": case "nn": c.push("nb-NO"); break;
      case "pt": c.push(t.region && t.region !== "BR" ? "pt-PT" : "pt-BR"); break;
      case "es": if (t.region && t.region !== "ES") c.push("es-MX"); break;
      case "de": if (t.region === "LI") c.push("de-CH"); break;
    }
    c.push(t.lang + "-" + (LIKELY[t.lang] || t.lang.toUpperCase()));
    for (var i = 0; i < c.length; i++) if (AVAIL.indexOf(c[i]) >= 0) return c[i];
    for (i = 0; i < AVAIL.length; i++) if (AVAIL[i].split("-")[0] === t.lang) return AVAIL[i];
    return "";
  }
  // data: a locale's data, each section parsed when first used.
  var DATA = {};
  function data(loc) {
    if (!(loc in DATA)) {
      var d = DATA[loc] = { loc: loc }, got = {};
      ["info", "dates", "ranges", "numbers", "relative", "lists", "names"].forEach(function (k) {
        Object.defineProperty(d, k, { get: function () {
          if (!(k in got)) got[k] = JSON.parse(native.data(loc, k) || "null");
          return got[k];
        } });
      });
    }
    return DATA[loc];
  }
  // inCalendar is a locale's data for dates in the calendar ca: {dates,
  // ranges}, its own with the calendar's names and patterns.
  function inCalendar(loc, d, ca) {
    var D = d.dates;
    if (ca === (D.calendar || "gregory")) return d;
    var made = d.calendars || (d.calendars = { __proto__: null });
    if (made[ca]) return made[ca];
    var X = d.calendarData || (d.calendarData = JSON.parse(native.calendars(loc))), C = X.C[ca], T = X.T;
    var x = Object.create(D), P = x.patterns = { __proto__: null }, R = { __proto__: null };
    var isDate = /dateStyle|weekday|era|year|month|day=/, own = function (from, to) { Object.keys(from).forEach(function (k) { if (!isDate.test(k.replace("dayPeriod", ""))) to[k] = from[k]; }); };
    own(D.patterns, P);
    Object.keys(C.times).forEach(function (k) { P[k] = { t: C.times[k] }; });
    var p = T[C.p];
    X.K.forEach(function (k, i) { P[k] = { t: T[p[i]] }; });
    x.months = C.months; x.monthsAlone = C.monthsAlone; x.monthsFull = C.monthsFull; x.eras = C.eras; x.leap = C.leap; x.years = C.years;
    ["days", "daysAlone", "periods"].forEach(function (k) { if (C[k]) x[k] = C[k]; });
    x.glue = Object.assign({ __proto__: null }, D.glue, C.glue);
    return made[ca] = { dates: x, get ranges() {
      if (!R.made) {
        var all = d.ranges, r = T[C.r];
        own(all, R);
        R.sep = C.sep;
        X.K.forEach(function (k, i) {
          var g = T[r[i]], y = R[k] = { __proto__: null };
          for (var f in g) y[f] = g[f].map(function (n) { return T[n]; });
        });
        R.made = true;
      }
      return R;
    } };
  }
  // Numbering systems, by their digits' first (the rest follow it).
  var NUMS = {};
  ("adlm:1e950,ahom:11730,arab:660,arabext:6f0,bali:1b50,beng:9e6,bhks:11c50,brah:11066,cakm:11136,cham:aa50,deva:966,diak:11950,fullwide:ff10,gara:10d40," +
    "gong:11da0,gonm:11d50,gujr:ae6,gukh:16130,guru:a66,hanidec:0,hmng:16b50,hmnp:1e140,java:a9d0,kali:a900,kawi:11f50,khmr:17e0,knda:ce6,krai:16d70,lana:1a80," +
    "lanatham:1a90,laoo:ed0,latn:30,lepc:1c40,limb:1946,mathbold:1d7ce,mathdbl:1d7d8,mathmono:1d7f6,mathsanb:1d7ec,mathsans:1d7e2,mlym:d66,modi:11650,mong:1810," +
    "mroo:16a60,mtei:abf0,mymr:1040,mymrepka:116da,mymrpao:116d0,mymrshan:1090,mymrtlng:a9f0,nagm:1e4f0,newa:11450,nkoo:7c0,olck:1c50,onao:1e5f1,orya:b66," +
    "osma:104a0,outlined:1ccf0,rohg:10d30,saur:a8d0,segment:1fbf0,shrd:111d0,sind:112f0,sinh:de6,sora:110f0,sund:1bb0,sunu:11bf0,takr:116c0,talu:19d0,tamldec:be6," +
    "telu:c66,thai:e50,tibt:f20,tirh:114d0,tnsa:16ac0,tols:11de0,vaii:a620,wara:118e0,wcho:1e2f0").split(",").forEach(function (x) { x = x.split(":"); NUMS[x[0]] = parseInt(x[1], 16); });
  function digitsOf(nu) {
    if (nu === "latn") return null;
    if (nu === "hanidec") return Array.from("\u3007\u4e00\u4e8c\u4e09\u56db\u4e94\u516d\u4e03\u516b\u4e5d");
    return Array.from({ length: 10 }, function (_, i) { return String.fromCodePoint(NUMS[nu] + i); });
  }
  // symbols is a locale's data for numbers in the numbering system nu:
  // Arabic's two have their own signs, others the Latin digits'.
  function symbols(N, nu) {
    if (nu === N.nu) return N;
    var x = N.sys[nu] || N.sys.latn;
    return x ? Object.assign(Object.create(N), x) : N;
  }
  var CALENDARS = ["buddhist", "chinese", "coptic", "dangi", "ethioaa", "ethiopic", "gregory", "hebrew", "indian", "islamic", "islamic-civil", "islamic-rgsa",
    "islamic-tbla", "islamic-umalqura", "iso8601", "japanese", "persian", "roc"];
  var CALENDAR_ALIAS = { islamicc: "islamic-civil", "ethiopic-amete-alem": "ethioaa" };
  // KEYWORDS are the -u- keys formatters go by: whether v is a value of
  // one, for a locale with data d.
  var KEYWORDS = {
    ca: function (v) { return CALENDARS.indexOf(v) >= 0; },
    co: function (v, d) { return d.info.collations.indexOf(v) >= 0; },
    hc: function (v) { return /^h(11|12|23|24)$/.test(v); },
    kf: function (v) { return /^(upper|lower|false)$/.test(v); },
    kn: function (v) { return /^(true|false)$/.test(v); },
    nu: function (v) { return Object.hasOwn(NUMS, v); }
  };
  // resolve is ResolveLocale: of the tags in list, the first we have, or
  // the user's, or en-US: {locale, data, u}, u being the values of the
  // keywords want has: want's own (undefined: it isn't asked for; null:
  // none, whatever the tag says), else the tag's (and it's in locale).
  function resolve(list, want) {
    var d, found = null, t;
    for (var i = 0; i < list.length && !found; i++) if ((d = dataLocale(list[i]))) found = parse(list[i]);
    for (i = 0; i < USER.length && !found; i++) {
      try { if ((d = dataLocale(canonTag(USER[i])))) { found = parse(canonTag(USER[i])); found.u = { __proto__: null }; } } catch (e) {}
    }
    if (!found) { d = "en-US"; found = parse(d); }
    d = data(d);
    var u = { __proto__: null }, kept = "";
    for (var k in want || Object.create(null)) {
      var ok = KEYWORDS[k], v = found.u[k], w = want[k];
      if (k === "ca") { v = CALENDAR_ALIAS[v] || v; w = CALENDAR_ALIAS[w] || w; }
      if (v !== undefined && ok(v, d)) u[k] = v; else v = undefined;
      if (w === null) { delete u[k]; v = undefined; } else if (w !== undefined && w !== v && ok(w, d)) { u[k] = w; v = undefined; }
      if (v !== undefined) kept += "-" + k + (v === "true" ? "" : "-" + v);
    }
    return { locale: found.base + (kept && "-u" + kept), data: d, u: u };
  }
  var owner = "Intl"; // (the constructor reading options, for their messages)
  // Options: anything but null (coerce), or an object (strict).
  function coerce(o) {
    if (o === undefined) return Object.create(null);
    if (o === null) throw new TypeError(owner + " called on null or undefined");
    return Object(o);
  }
  function strict(o) {
    if (o === undefined) return Object.create(null);
    if (o === null || typeof o !== "object" && typeof o !== "function") throw new TypeError("invalid_argument");
    return o;
  }
  function opt(o, k, allowed, d) {
    var v = o[k];
    if (v === undefined) return d;
    v = text(v);
    if (allowed && allowed.indexOf(v) < 0) throw new RangeError("Value " + v + " out of range for " + owner + " options property " + k);
    return v;
  }
  function bool(o, k, d) { var v = o[k]; return v === undefined ? d : Boolean(v); }
  function matcher(o) { opt(o, "localeMatcher", ["lookup", "best fit"]); }
  // keyword is an option that's a -u- keyword's value.
  function keyword(o, k) {
    var v = opt(o, k);
    if (v !== undefined && !/^[a-z0-9]{3,8}(-[a-z0-9]{3,8})*$/i.test(v)) throw new RangeError("Invalid " + k + " : " + v);
    return v === undefined ? v : v.toLowerCase();
  }
  function whole(v, k, lo, hi, d) {
    if (v === undefined) return d;
    v = +v;
    if (isNaN(v) || v < lo || v > hi) throw new RangeError(k + " value is out of range.");
    return Math.floor(v);
  }
  function num(o, k, lo, hi, d) { return whole(o[k], k, lo, hi, d); }
  function join(parts) { return parts.map(function (p) { return p.value; }).join(""); }
  function pad(n, w) { n = String(n); while (n.length < w) n = "0" + n; return n; }
  // localDigits: ASCII digits in s as the numbering system's.
  function localDigits(s, digits) {
    if (!digits || digits[0] === "0") return s;
    return String(s).replace(/[0-9]/g, function (c) { return digits[c.charCodeAt(0) - 48]; });
  }
  // ----------------------------------------------------------- plurals --
  // CLDR's plural rules for the languages we have data for, over the
  // operands of a number as formatted: n (absolute value), i (integer
  // digits), v (count of visible fraction digits), f (them).
  function operands(s) {
    s = String(s).replace(/^-/, "");
    var p = s.split("."), f = p[1] || "";
    return { n: Number(s), i: Number(p[0]), v: f.length, f: Number(f || 0), t: Number(f.replace(/0+$/, "") || 0) };
  }
  function inR(x, a, b) { return x >= a && x <= b && x === Math.floor(x); }
  function million(o) { return o.i !== 0 && !o.e && o.i % 1000000 === 0 && o.v === 0 || o.e > 5; }
  var CARDINAL = {
    en: function (o) { return o.i === 1 && o.v === 0 ? "one" : "other"; },
    da: function (o) { return o.n === 1 || (o.t !== 0 && (o.i === 0 || o.i === 1)) ? "one" : "other"; },
    es: function (o) { return o.n === 1 ? "one" : million(o) ? "many" : "other"; },
    fr: function (o) { return o.i === 0 || o.i === 1 ? "one" : million(o) ? "many" : "other"; },
    pt: function (o) { return inR(o.i, 0, 1) ? "one" : million(o) ? "many" : "other"; },
    ptPT: function (o) { return o.i === 1 && o.v === 0 ? "one" : million(o) ? "many" : "other"; },
    it: function (o) { return o.i === 1 && o.v === 0 ? "one" : million(o) ? "many" : "other"; },
    pl: function (o) {
      var a = o.i % 10, b = o.i % 100;
      if (o.i === 1 && o.v === 0) return "one";
      if (o.v === 0 && inR(a, 2, 4) && !inR(b, 12, 14)) return "few";
      if (o.v === 0 && (o.i !== 1 && inR(a, 0, 1) || inR(a, 5, 9) || inR(b, 12, 14))) return "many";
      return "other";
    },
    cs: function (o) { return o.i === 1 && o.v === 0 ? "one" : inR(o.i, 2, 4) && o.v === 0 ? "few" : o.v !== 0 ? "many" : "other"; },
    ru: function (o) {
      var a = o.i % 10, b = o.i % 100;
      if (o.v !== 0) return "other";
      if (a === 1 && b !== 11) return "one";
      if (inR(a, 2, 4) && !inR(b, 12, 14)) return "few";
      return "many";
    },
    tr: function (o) { return o.n === 1 ? "one" : "other"; },
    ar: function (o) {
      var b = o.n % 100;
      return o.n === 0 ? "zero" : o.n === 1 ? "one" : o.n === 2 ? "two" : inR(b, 3, 10) ? "few" : inR(b, 11, 99) ? "many" : "other";
    },
    he: function (o) { return (o.i === 1 && o.v === 0) || (o.i === 0 && o.v !== 0) ? "one" : o.i === 2 && o.v === 0 ? "two" : "other"; },
    hi: function (o) { return o.i === 0 || o.n === 1 ? "one" : "other"; },
    other: function () { return "other"; }
  };
  ["de", "nl", "sv", "fi", "et"].forEach(function (l) { CARDINAL[l] = CARDINAL.en; });
  CARDINAL.nb = CARDINAL.no = CARDINAL.nn = CARDINAL.tr;
  CARDINAL.uk = CARDINAL.ru;
  var ORDINAL = {
    en: function (o) {
      var a = o.n % 10, b = o.n % 100;
      return a === 1 && b !== 11 ? "one" : a === 2 && b !== 12 ? "two" : a === 3 && b !== 13 ? "few" : "other";
    },
    fr: function (o) { return o.n === 1 ? "one" : "other"; },
    it: function (o) { return [11, 8, 80, 800].indexOf(o.n) >= 0 ? "many" : "other"; },
    sv: function (o) { var a = o.n % 10, b = o.n % 100; return (a === 1 || a === 2) && b !== 11 && b !== 12 ? "one" : "other"; },
    uk: function (o) { return o.n % 10 === 3 && o.n % 100 !== 13 ? "few" : "other"; },
    hi: function (o) { return o.n === 1 ? "one" : o.n === 2 || o.n === 3 ? "two" : o.n === 4 ? "few" : o.n === 6 ? "many" : "other"; },
    vi: function (o) { return o.n === 1 ? "one" : "other"; },
    other: function () { return "other"; }
  };
  function pluralRule(locale, type) {
    var t = parse(locale), l = t.lang;
    if (type === "ordinal") return ORDINAL[l] || ORDINAL.other;
    if (l === "pt" && t.region && t.region !== "BR") return CARDINAL.ptPT;
    return CARDINAL[l] || CARDINAL.other;
  }

  // ----------------------------------------------------------- numbers --
  var INCREMENTS = [1, 2, 5, 10, 20, 25, 50, 100, 200, 250, 500, 1000, 2000, 2500, 5000];
  var UNITS = ("acre bit byte celsius centimeter day degree fahrenheit fluid-ounce foot gallon gigabit gigabyte gram hectare hour inch kilobit " +
    "kilobyte kilogram kilometer liter megabit megabyte meter microsecond mile mile-scandinavian milliliter millimeter millisecond minute month " +
    "nanosecond ounce percent petabyte pound second stone terabit terabyte week yard year").split(" ");
  // asLegacy is what NumberFormat or DateTimeFormat gives when called: as
  // new does, or (as it was once) given one of its own, that, holding it.
  var LEGACY = Symbol("IntlLegacyConstructedSymbol");
  function asLegacy(C, self, f) {
    if (self === null || typeof self !== "object" && typeof self !== "function" || !C.prototype.isPrototypeOf(self)) return f;
    Object.defineProperty(self, LEGACY, { value: f });
    return self;
  }
  function unwrap(o, C, name) { return !is(o, C) && o !== null && typeof o === "object" && C.prototype.isPrototypeOf(o) ? o[LEGACY] : o; }
  function NumberFormat() {
    var f = new.target ? this : Object.create(NumberFormat.prototype), list = canon(arguments[0]);
    owner = "Intl.NumberFormat";
    var o = coerce(arguments[1]);
    matcher(o);
    var res = resolve(list, { __proto__: null, nu: keyword(o, "numberingSystem") }), q = slots(f), nu = res.u.nu || res.data.numbers.nu;
    var N = q.N = symbols(res.data.numbers, nu);
    q.C = NumberFormat;
    q.digits = digitsOf(nu);
    q.plural = pluralRule(res.locale, "cardinal");
    var r = q.r = { __proto__: null, locale: res.locale, numberingSystem: nu };
    r.style = opt(o, "style", ["decimal", "percent", "currency", "unit"], "decimal");
    var curD = 0, cur = opt(o, "currency");
    if (cur === undefined) { if (r.style === "currency") throw new TypeError("Currency code is required with currency style."); }
    else if (!/^[a-z]{3}$/i.test(cur)) throw new RangeError("Invalid currency code : " + cur);
    var cd = opt(o, "currencyDisplay", ["symbol", "narrowSymbol", "code", "name"], "symbol"), cs = opt(o, "currencySign", ["standard", "accounting"], "standard");
    var unit = opt(o, "unit");
    if (unit === undefined) { if (r.style === "unit") throw new TypeError("Invalid unit argument for Intl.NumberFormat() ''"); }
    else if (!unit.split("-per-").every(function (u, i, a) { return a.length < 3 && UNITS.indexOf(u) >= 0; })) throw new RangeError("Invalid unit argument for Intl.NumberFormat() '" + unit + "'");
    var ud = opt(o, "unitDisplay", ["short", "narrow", "long"], "short");
    if (r.style === "currency") {
      r.currency = cur.toUpperCase();
      r.currencyDisplay = cd;
      r.currencySign = cs;
      var c = N.currencies[r.currency];
      curD = c ? c.d : 2;
    }
    if (r.style === "unit") { r.unit = unit; r.unitDisplay = ud; }
    r.notation = opt(o, "notation", NOTATIONS, "standard");
    var isCur = r.style === "currency" && r.notation === "standard";
    digitOptions(r, o, isCur ? curD : 0, isCur ? curD : r.style === "percent" ? 0 : 3);
    var compact = opt(o, "compactDisplay", ["short", "long"], "short");
    if (r.notation === "compact") r.compactDisplay = compact;
    var ug = o.useGrouping, ugDef = r.notation === "compact" ? "min2" : "auto";
    if (ug === undefined) r.useGrouping = ugDef;
    else if (ug === true) r.useGrouping = "always";
    else if (!ug) r.useGrouping = false;
    else {
      ug = text(ug);
      if (ug === "true" || ug === "false") ug = ugDef;
      else if (!/^(min2|auto|always)$/.test(ug)) throw new RangeError("Value " + ug + " out of range for " + owner + " options property useGrouping");
      r.useGrouping = ug;
    }
    r.signDisplay = opt(o, "signDisplay", ["auto", "never", "always", "exceptZero", "negative"], "auto");
    return new.target ? undefined : asLegacy(NumberFormat, this, f);
  }
  var NOTATIONS = ["standard", "scientific", "engineering", "compact"];
  // digitOptions reads how a number's rounded (SetNumberFormatDigitOptions).
  function digitOptions(r, o, defMin, defMax) {
    r.minimumIntegerDigits = num(o, "minimumIntegerDigits", 1, 21, 1);
    var minF = o.minimumFractionDigits, maxF = o.maximumFractionDigits, minS = o.minimumSignificantDigits, maxS = o.maximumSignificantDigits;
    var inc = num(o, "roundingIncrement", 1, 5000, 1);
    if (INCREMENTS.indexOf(inc) < 0) throw new RangeError("roundingIncrement value is out of range.");
    var mode = opt(o, "roundingMode", ["ceil", "floor", "expand", "trunc", "halfCeil", "halfFloor", "halfExpand", "halfTrunc", "halfEven"], "halfExpand");
    var priority = opt(o, "roundingPriority", ["auto", "morePrecision", "lessPrecision"], "auto");
    var zeros = opt(o, "trailingZeroDisplay", ["auto", "stripIfInteger"], "auto");
    if (inc !== 1) defMax = defMin;
    var hasS = minS !== undefined || maxS !== undefined, hasF = minF !== undefined || maxF !== undefined;
    var needS = true, needF = true;
    if (priority === "auto") { needS = hasS; if (needS || !hasF && r.notation === "compact") needF = false; }
    if (needS && hasS) {
      r.minimumSignificantDigits = whole(minS, "minimumSignificantDigits", 1, 21, 1);
      r.maximumSignificantDigits = whole(maxS, "maximumSignificantDigits", r.minimumSignificantDigits, 21, 21);
    } else if (needS) { r.minimumSignificantDigits = 1; r.maximumSignificantDigits = 21; }
    if (needF && hasF) {
      minF = whole(minF, "minimumFractionDigits", 0, 100, undefined);
      maxF = whole(maxF, "maximumFractionDigits", 0, 100, undefined);
      if (minF === undefined) minF = Math.min(defMin, maxF);
      else if (maxF === undefined) maxF = Math.max(defMax, minF);
      else if (minF > maxF) throw new RangeError("maximumFractionDigits value is out of range.");
      r.minimumFractionDigits = minF;
      r.maximumFractionDigits = maxF;
    } else if (needF) { r.minimumFractionDigits = defMin; r.maximumFractionDigits = defMax; }
    if (!needS && !needF) {
      r.minimumFractionDigits = r.maximumFractionDigits = 0;
      r.minimumSignificantDigits = 1;
      r.maximumSignificantDigits = 2;
      priority = "morePrecision";
      r.implied = true;
    }
    if (inc !== 1) {
      if (priority !== "auto" || needS) throw new TypeError("RoundingType is not fractionDigits");
      if (r.minimumFractionDigits !== r.maximumFractionDigits) throw new RangeError("maximumFractionDigits value is out of range.");
    }
    r.roundingIncrement = inc;
    r.roundingMode = mode;
    r.roundingPriority = priority;
    r.trailingZeroDisplay = zeros;
  }
  // group: an integer's digits in groups, as the locale groups them.
  function group(s, mode, N) {
    var min = mode === "always" ? 1 : mode === "min2" ? 2 : N.minGroup;
    if (mode === false || s.length < N.primary + min) return [s];
    var out = [s.slice(-N.primary)];
    s = s.slice(0, -N.primary);
    while (s.length > N.secondary) { out.unshift(s.slice(-N.secondary)); s = s.slice(0, -N.secondary); }
    if (s) out.unshift(s);
    return out;
  }
  // Numbers are formatted from their exact decimal digits, {neg, int,
  // frac} (as a Number's shortest, a BigInt's or a string's own), or
  // {neg, nan} or {neg, inf}.
  function plain(t) {
    var m = /^([+-]?)(\d*)\.?(\d*)(?:e([+-]?\d+))?$/i.exec(t);
    var x = { neg: m[1] === "-", int: m[2], frac: m[3] };
    return shift(x, Number(m[4] || 0));
  }
  // shift is x with its point k places on.
  function shift(x, k) {
    var i = x.int, f = x.frac;
    if (k > 0) { f = f.padEnd(k, "0"); i += f.slice(0, k); f = f.slice(k); }
    if (k < 0) { i = i.padStart(-k + 1, "0"); f = i.slice(k) + f; i = i.slice(0, k); }
    return { neg: x.neg, int: i.replace(/^0+/, "") || "0", frac: f.replace(/0+$/, "") };
  }
  function decimal(v) {
    if (typeof v === "object" && v !== null || typeof v === "function") {
      var prim = v[Symbol.toPrimitive];
      v = prim !== undefined && prim !== null ? prim.call(v, "number") : typeof v.valueOf() !== "object" ? v.valueOf() : v.toString();
    }
    if (typeof v === "bigint") return plain(String(v));
    if (typeof v === "string") {
      var t = v.trim();
      if (/^[+-]?(\d+\.?\d*|\.\d+)(e[+-]?\d+)?$/i.test(t) && Math.abs(Number((/e(.*)$/i.exec(t) || [0, 0])[1])) < 10000) return plain(t);
    }
    var n = Number(v);
    if (isNaN(n)) return { neg: false, nan: true };
    if (!isFinite(n)) return { neg: n < 0, inf: true };
    var d = plain(String(Math.abs(n)));
    d.neg = n < 0 || Object.is(n, -0);
    return d;
  }
  function isZero(x) { return x.int === "0" && !/[1-9]/.test(x.frac); }
  // magnitude: the power of ten of x's first digit.
  function magnitude(x) { return x.int !== "0" ? x.int.length - 1 : -/[1-9]|$/.exec(x.frac).index - 1; }
  // roundTo rounds x (not its sign) to a multiple of inc in the place of
  // 10^-places.
  function roundTo(x, places, inc, mode) {
    var y = shift(x, places), n = BigInt(y.int), I = BigInt(inc), rem = n % I, down = n - rem;
    if (rem !== 0n || y.frac) {
      var twice = rem * 2n, half = twice > I || twice === I && y.frac ? 1 : twice === I ? 0 : -1;
      if (half < 0 && twice + 1n === I && y.frac) half = y.frac[0] > "5" || y.frac[0] === "5" && y.frac.length > 1 ? 1 : y.frac === "5" ? 0 : -1;
      var up;
      switch (mode) {
        case "ceil": up = !x.neg; break;
        case "floor": up = x.neg; break;
        case "expand": up = true; break;
        case "trunc": up = false; break;
        case "halfCeil": up = half > 0 || half === 0 && !x.neg; break;
        case "halfFloor": up = half > 0 || half === 0 && x.neg; break;
        case "halfTrunc": up = half > 0; break;
        case "halfEven": up = half > 0 || half === 0 && (down / I) % 2n === 1n; break;
        default: up = half >= 0;
      }
      if (up) down += I;
    }
    return shift({ neg: x.neg, int: String(down), frac: "" }, -places);
  }
  // rounded: x as r's digit options round it, with the zeros they want.
  function rounded(x, r) {
    var bySig, byFrac;
    if (r.maximumSignificantDigits !== undefined) {
      var places = r.maximumSignificantDigits - 1 - magnitude(x);
      bySig = isZero(x) ? { neg: x.neg, int: "0", frac: "" } : roundTo(x, places, 1, r.roundingMode);
      var want = r.minimumSignificantDigits - 1 - (isZero(bySig) ? 0 : magnitude(bySig));
      if (want > 0) bySig.frac = bySig.frac.padEnd(want, "0");
      bySig.to = places;
    }
    if (r.maximumFractionDigits !== undefined) {
      byFrac = roundTo(x, r.maximumFractionDigits, r.roundingIncrement, r.roundingMode);
      byFrac.frac = byFrac.frac.padEnd(r.minimumFractionDigits, "0");
      byFrac.to = r.maximumFractionDigits;
    }
    var y = !byFrac ? bySig : !bySig ? byFrac : (r.roundingPriority === "lessPrecision") === (bySig.to > byFrac.to) ? byFrac : bySig;
    if (r.trailingZeroDisplay === "stripIfInteger" && !/[1-9]/.test(y.frac)) y.frac = "";
    return { neg: x.neg, int: y.int, frac: y.frac };
  }
  // compactEntry: the compact pattern for a number of magnitude k ({div,
  // t}), or null.
  function compactEntry(N, display, k) {
    var ks = N.compact[display] || N.compact.short;
    if ((k -= 3) < 0) return null;
    var e = ks[Math.min(k, ks.length - 1)];
    return e && e.div > 1 ? e : null;
  }
  // numberParts: x formatted; approx gives it an approximately sign.
  function numberParts(self, x, approx, plural) {
    var r = $(self).r, N = $(self).N, D = $(self).digits;
    var neg = x.neg, finite = !x.nan && !x.inf, a = x;
    if (finite && r.style === "percent") a = shift(a, 2);

    // The number itself: its digits, group and decimal separators, and
    // a compact form's pattern or an exponent.
    var core = [], compact = null, exp = 0, shown = NaN, d;
    function push(list, t, v) { list.push({ type: t, value: v }); }
    if (x.nan) push(core, "nan", N.nan);
    else if (x.inf) push(core, "infinity", N.inf);
    else {
      // by: how far a number's point is moved, for its magnitude.
      var zeroX = isZero(a), by = function (k) {
        if (r.notation === "compact") { compact = compactEntry(N, r.compactDisplay, k); return compact ? Math.round(Math.log10(compact.div)) : 0; }
        if (r.notation === "scientific") return exp = k;
        if (r.notation === "engineering") return exp = Math.floor(k / 3) * 3;
        return 0;
      };
      if (zeroX) d = rounded(a, r);
      else {
        var k0 = magnitude(a), s0 = by(k0);
        d = rounded(shift(a, -s0), r);
        // (rounded up to the next: 999,999 is 1M)
        if (r.notation !== "standard" && !isZero(d) && magnitude(d) + s0 > k0) d = rounded(shift(a, -by(k0 + 1)), r);
      }
      shown = Number(d.int + "." + d.frac);
      d.int = pad(d.int, r.minimumIntegerDigits);
      var gs = group(d.int, r.useGrouping, N);
      var isCur = r.style === "currency";
      gs.forEach(function (gp, i) { if (i) push(core, "group", isCur ? N.currencyGroup : N.group); push(core, "integer", localDigits(gp, D)); });
      if (d.frac) { push(core, "decimal", isCur ? N.currencyDecimal : N.decimal); push(core, "fraction", localDigits(d.frac, D)); }
      if (r.notation === "scientific" || r.notation === "engineering") {
        push(core, "exponentSeparator", N.exp);
        if (exp < 0) push(core, "exponentMinusSign", N.minus);
        push(core, "exponentInteger", localDigits(String(Math.abs(exp)), D));
      }
    }
    var zero = shown === 0 || !!x.nan;
    var sign = "";
    switch (r.signDisplay) {
      case "auto": sign = neg ? "-" : ""; break;
      case "negative": sign = neg && !zero ? "-" : ""; break;
      case "always": sign = neg ? "-" : "+"; break;
      case "exceptZero": sign = zero ? "" : neg ? "-" : "+"; break;
    }
    var cat = plural || $(self).plural(operands(d ? d.int.replace(/^0+(?=\d)/, "") + (d.frac ? "." + d.frac : "") : "0"));
    if (compact) {
      var ct = (shown === 1 && compact.t["1"]) || compact.t[cat] || compact.t.other || compact.t[Object.keys(compact.t)[0]];
      var c2 = [];
      ct.forEach(function (tk) {
        if (typeof tk === "string") push(c2, "literal", tk);
        else if (tk[0] === "#") c2 = c2.concat(core);
        else if (tk[0] === "c") push(c2, "compact", tk[1]);
      });
      core = c2;
    }

    // The number in its pattern, with its sign and symbols.
    var tmpl, out = [];
    if (r.style === "currency") {
      tmpl = N.currencyT[r.currencyDisplay + "/" + r.currencySign] || N.currencyT[r.currencyDisplay + "/standard"];
    } else if (r.style === "percent") tmpl = N.percentT;
    else tmpl = N.decimalT;
    // (accounting's parentheses are for less than nothing)
    if (sign === "+" && r.currencySign === "accounting") tmpl = N.currencyT[r.currencyDisplay + "/standard"];
    tmpl = sign === "-" || sign === "+" ? tmpl[1] : tmpl[0];
    var cur = r.currency && N.currencies[r.currency];
    var sym = !cur ? r.currency : r.currencyDisplay === "narrowSymbol" ? cur.n : r.currencyDisplay === "code" ? r.currency : cur.s;
    var curName = cur ? cur.names[cat] || cur.names.other : r.currency;
    tmpl.forEach(function (tk, i) {
      if (typeof tk === "string") { push(out, "literal", sign === "+" ? tk.replace(N.minus, N.plus) : tk); return; }
      switch (tk[0]) {
        case "#": out = out.concat(core); break;
        case "-": push(out, sign === "+" ? "plusSign" : "minusSign", sign === "+" ? N.plus : N.minus); break;
        case "+": push(out, "plusSign", N.plus); break;
        case "%": push(out, "percentSign", tk[1]); break;
        case "¤c": push(out, "currency", r.currency); break;
        case "¤n": push(out, "currency", curName); break;
        case "¤":
          // A symbol of letters is kept apart from the digits.
          var nb = tmpl[i + 1], pb = tmpl[i - 1];
          if (nb && nb[0] === "#" && /\p{L}$/u.test(sym)) { push(out, "currency", sym); push(out, "literal", " "); break; }
          if (pb && pb[0] === "#" && /^\p{L}/u.test(sym)) { push(out, "literal", " "); push(out, "currency", sym); break; }
          push(out, "currency", sym);
          break;
      }
    });
    if (r.style === "unit") {
      var u = N.units[r.unit], ut = u && (u[r.unitDisplay][cat] || u[r.unitDisplay].other), o3 = [];
      if (!ut) ut = [["#"], " ", ["u", r.unit]];
      ut.forEach(function (tk) {
        if (typeof tk === "string") push(o3, "literal", tk);
        else if (tk[0] === "#") o3 = o3.concat(out);
        else if (tk[0] === "u") push(o3, "unit", tk[1]);
      });
      out = o3;
    }
    if (approx) {
      var at = out.findIndex(function (p) { return p.type !== "literal"; });
      out.splice(Math.max(at, 0), 0, { type: "approximatelySign", value: N.approx });
    }
    return out;
  }
  var NUMBER_ORDER = ["locale", "numberingSystem", "style", "currency", "currencyDisplay", "currencySign", "unit", "unitDisplay", "minimumIntegerDigits",
    "minimumFractionDigits", "maximumFractionDigits", "minimumSignificantDigits", "maximumSignificantDigits", "useGrouping", "notation", "compactDisplay",
    "signDisplay", "roundingIncrement", "roundingMode", "roundingPriority", "trailingZeroDisplay"];
  // A range: each end, what they share before or after (a unit, a symbol
  // that comes last) once; ends that look alike are one, about.
  function rangeParts(f, a, b) {
    if (a === undefined) throw new TypeError("Invalid start : undefined");
    if (b === undefined) throw new TypeError("Invalid end : undefined");
    var x = decimal(a), y = decimal(b);
    if (x.nan) throw new RangeError("Invalid start : NaN");
    if (y.nan) throw new RangeError("Invalid end : NaN");
    function src(l, s) { l.forEach(function (p) { p.source = s; }); return l; }
    var p = numberParts(f, x), q = numberParts(f, y);
    if (join(p) === join(q)) return src(numberParts(f, x, true), "shared");
    // What's round the digits is said once when both ends have the same
    // and it's more than a character; a unit always, as the last has it.
    var isNum = function (t) { return /^(integer|fraction|group|decimal|nan|infinity)$/.test(t.type); };
    var split = function (l) {
      var a = l.findIndex(isNum), b = l.length;
      if (a < 0) return null;
      while (!isNum(l[b - 1])) b--;
      return [l.slice(0, a), l.slice(a, b), l.slice(b)];
    };
    var unit = $(f).r.style === "unit", head = [], tail = [];
    // (a dual's pattern has no digits: another's)
    if (unit && !split(q)) q = numberParts(f, y, false, "other");
    if (unit && !split(p)) p = numberParts(f, x, false, "other");
    var P = split(p), Q = split(q), round = function (S) { return join(S[0]) + "\0" + join(S[2]); };
    if (P && Q && (unit || round(P) === round(Q) && Array.from(round(P)).length > 2)) { head = Q[0]; tail = Q[2]; p = P[1]; q = Q[1]; }
    // The dash has spaces round it when either end is more than digits.
    var sep = $(f).N.range || "\u2013";
    var digit = function (t) { return /^(integer|fraction|group|decimal)$/.test(t.type); };
    if (!(p.every(digit) && q.every(digit)) && sep.trim() === sep) sep = " " + sep + " ";
    return src(head, "shared").concat(src(p, "startRange"), [{ type: "literal", value: sep, source: "shared" }], src(q, "endRange"), src(tail, "shared"));
  }
  // quick is a number's text the short way: where all that varies is its
  // digits, what goes round them is worked out once. null: it has to be
  // done in full.
  function quick(f, q, v) {
    if (typeof v !== "number" || !(v > -1e15 && v < 1e15)) return null;
    var k = q.quick;
    if (k === undefined) {
      var r = q.r;
      k = q.quick = null;
      if (r.notation === "standard" && r.minimumSignificantDigits === undefined && r.roundingMode === "halfExpand" && r.roundingIncrement === 1 && r.signDisplay === "auto" &&
        r.trailingZeroDisplay === "auto" && r.style !== "unit" && r.currencyDisplay !== "name") {
        var cur = r.style === "currency", around = function (x) {
          var a = "", b = "", seen = false;
          numberParts(f, x).forEach(function (p) {
            if (/^(integer|decimal|fraction|group)$/.test(p.type)) seen = true;
            else if (seen) b += p.value; else a += p.value;
          });
          return [a, b];
        };
        k = q.quick = { up: around(decimal(1)), down: around(decimal(-1)), min: r.minimumFractionDigits, max: r.maximumFractionDigits, ints: r.minimumIntegerDigits,
          percent: r.style === "percent", group: cur ? q.N.currencyGroup : q.N.group, point: cur ? q.N.currencyDecimal : q.N.decimal, digits: q.digits,
          from: r.useGrouping === false ? Infinity : q.N.primary + (r.useGrouping === "always" ? 1 : r.useGrouping === "min2" ? 2 : q.N.minGroup) };
      }
    }
    if (k === null) return null;
    var neg = v < 0 || v === 0 && 1 / v < 0, t = String(neg ? -v : v), at = t.indexOf("."), int = at < 0 ? t : t.slice(0, at), frac = at < 0 ? "" : t.slice(at + 1);
    if (t.indexOf("e") >= 0) return null;
    if (k.percent) {
      frac = frac.padEnd(2, "0");
      int = (int + frac.slice(0, 2)).replace(/^0+(?=\d)/, "");
      frac = frac.slice(2);
    }
    if (frac.length > k.max) {
      var up = frac.charCodeAt(k.max) >= 53;
      frac = frac.slice(0, k.max);
      if (up) {
        // One more in the last place.
        var all = int + frac, i = all.length - 1;
        while (i >= 0 && all[i] === "9") i--;
        all = (i < 0 ? "1" : all.slice(0, i) + String.fromCharCode(all.charCodeAt(i) + 1)) + "0".repeat(all.length - 1 - i);
        int = all.slice(0, all.length - k.max);
        frac = all.slice(all.length - k.max);
      }
    }
    var n = frac.length;
    while (n > k.min && frac[n - 1] === "0") n--;
    if (n < frac.length) frac = frac.slice(0, n);
    if (frac.length < k.min) frac = frac.padEnd(k.min, "0");
    if (int.length < k.ints) int = int.padStart(k.ints, "0");
    if (int.length >= k.from) int = group(int, q.r.useGrouping, q.N).join(k.group);
    t = frac ? int + k.point + frac : int;
    if (k.digits) t = localDigits(t, k.digits);
    var a = neg ? k.down : k.up;
    return a[0] + t + a[1];
  }
  function formatNumber(f, q, v) {
    var t = quick(f, q, v);
    return t !== null ? t : join(numberParts(f, decimal(v)));
  }
  // bound is f's format function, the same each time it's asked for.
  function bound(q, make) { return q.bound || (q.bound = make); }
  methods(NumberFormat, "NumberFormat", 0, {
    resolvedOptions() {
      var r = brand(unwrap(this, NumberFormat), NumberFormat, "UnwrapNumberFormat").r, o = { __proto__: null };
      NUMBER_ORDER.forEach(function (k) { if (r[k] !== undefined) o[k] = r[k]; });
      return copy(o);
    },
    formatToParts(value) { brand(this, NumberFormat, "Intl.NumberFormat.prototype.formatToParts"); return numberParts(this, decimal(value)); },
    get format() {
      var f = unwrap(this, NumberFormat), q = brand(f, NumberFormat, "get Intl.NumberFormat.prototype.format");
      return bound(q, function () { return (value) => formatNumber(f, q, value); }());
    },
    formatRange(start, end) { brand(this, NumberFormat, "Intl.NumberFormat.prototype.formatRange"); return join(rangeParts(this, start, end)); },
    formatRangeToParts(start, end) { brand(this, NumberFormat, "Intl.NumberFormat.prototype.formatRangeToParts"); return rangeParts(this, start, end); }
  });

  // ------------------------------------------------------------- dates --
  var DATE_FIELDS = ["weekday", "era", "year", "month", "day"], TIME_FIELDS = ["hour", "minute", "second", "fractionalSecondDigits"];
  var FIELDS = DATE_FIELDS.concat(["dayPeriod"], TIME_FIELDS);
  var KEY_ORDER = ["dateStyle", "timeStyle", "weekday", "era", "year", "month", "day", "dayPeriod", "hour", "minute", "second", "fractionalSecondDigits", "hour12", "timeZoneName"];
  function key(o) {
    return KEY_ORDER.filter(function (k) { return o[k] !== undefined; }).map(function (k) { return k + "=" + o[k]; }).join(",");
  }

  // What the options give a kind of value: the fields that count for it
  // (one of them is enough), and those it has if there are none.
  var DAY_FIELDS = ["weekday", "year", "month", "day"], CLOCK_FIELDS = ["dayPeriod"].concat(TIME_FIELDS);
  var COUNT = { date: DAY_FIELDS, time: CLOCK_FIELDS, any: DAY_FIELDS.concat(CLOCK_FIELDS), yearMonth: ["year", "month"], monthDay: ["month", "day"] };
  var DEFAULTS = { date: ["year", "month", "day"], time: ["hour", "minute", "second"], yearMonth: ["year", "month"], monthDay: ["month", "day"] };
  DEFAULTS.all = DEFAULTS.zoned = DEFAULTS.date.concat(DEFAULTS.time);
  // choose is GetDateTimeFormat: the fields of r shown for a value that
  // needs one of COUNT[required] (null: r has fields, but none of those).
  // only: r's other fields don't show.
  function choose(r, required, defaults, only) {
    var q = { __proto__: null }, need = true;
    if (!only) KEY_ORDER.forEach(function (k) { if (r[k] !== undefined) q[k] = r[k]; });
    else if (r.era !== undefined && /^(date|yearMonth|any)$/.test(required)) q.era = r.era;
    COUNT[required].forEach(function (k) { if (r[k] !== undefined) { q[k] = r[k]; need = false; } });
    if (need) {
      if (only && COUNT.any.some(function (k) { return r[k] !== undefined; })) return null;
      DEFAULTS[defaults].forEach(function (k) { q[k] = "numeric"; });
      if (defaults === "zoned" && q.timeZoneName === undefined) q.timeZoneName = "short";
    }
    return q;
  }
  function DateTimeFormat() {
    var f = new.target ? this : Object.create(DateTimeFormat.prototype);
    setup(f, arguments[0], arguments[1], "any", "date");
    return new.target ? undefined : asLegacy(DateTimeFormat, this, f);
  }
  // make is a DateTimeFormat for a toLocaleString: what it needs, its
  // defaults, and a ZonedDateTime's zone.
  function make(locales, o, required, defaults, zone) {
    return setup(Object.create(DateTimeFormat.prototype), locales, o, required, defaults, zone);
  }
  function setup(f, locales, o, required, defaults, forZone) {
    var list = canon(locales);
    owner = "Intl.DateTimeFormat";
    o = coerce(o);
    matcher(o);
    var ca = keyword(o, "calendar"), nu = keyword(o, "numberingSystem"), h12 = bool(o, "hour12"), hco = opt(o, "hourCycle", ["h11", "h12", "h23", "h24"]);
    var res = resolve(list, { __proto__: null, ca: ca, hc: h12 !== undefined ? null : hco, nu: nu }), D = res.data.dates, s = slots(f);
    s.C = DateTimeFormat;
    nu = res.u.nu || res.data.numbers.nu;
    var tzo = o.timeZone;
    if (tzo !== undefined && forZone) throw new TypeError("Invalid option : timeZone");
    var zone = tzo === undefined ? forZone || "" : text(tzo);
    if (zone === "" && tzo !== undefined) throw new RangeError("Invalid time zone specified: ");
    var info = tz(0, offsetZone(zone));
    if (!info) throw new RangeError("Invalid time zone specified: " + zone);
    if (/^(GMT|Etc\/UTC|Etc\/GMT)$/.test(info[8])) info[8] = "UTC";
    s.d = res.data; s.digits = digitsOf(nu); s.decimal = symbols(res.data.numbers, nu).decimal;
    var cal = res.u.ca || D.calendar || "gregory";
    s.x = inCalendar(res.data.loc, res.data, cal);
    D = s.x.dates;
    var r = s.r = { __proto__: null, locale: res.locale, calendar: cal, numberingSystem: nu, timeZone: info[8] };
    var w = { __proto__: null }, two = ["numeric", "2-digit"], widths = ["narrow", "short", "long"], get = function (k, vals) { var v = opt(o, k, vals); if (v !== undefined) w[k] = v; };
    get("weekday", widths); get("era", widths); get("year", two); get("month", two.concat(widths)); get("day", two); get("dayPeriod", widths);
    get("hour", two); get("minute", two); get("second", two);
    var fsd = num(o, "fractionalSecondDigits", 1, 3, undefined);
    if (fsd !== undefined) w.fractionalSecondDigits = fsd;
    get("timeZoneName", ["short", "long", "shortOffset", "longOffset", "shortGeneric", "longGeneric"]);
    opt(o, "formatMatcher", ["basic", "best fit"]);
    var ds = opt(o, "dateStyle", ["full", "long", "medium", "short"]);
    var ts = opt(o, "timeStyle", ["full", "long", "medium", "short"]);
    if ((ds || ts) && Object.keys(w).length) throw new TypeError("Invalid option : option");
    if (ts && required === "date" || ds && required === "time") throw new TypeError("Invalid option : " + (ts ? "timeStyle" : "dateStyle"));
    var hc = res.u.hc;
    // The hour cycle: asked for, the locale's (-u-hc-), or its default.
    var dflt = D.hourCycle, defaultH12 = dflt === "h11" || dflt === "h12";
    if (h12 !== undefined) hc = h12 ? (dflt === "h11" ? "h11" : "h12") : (dflt === "h24" ? "h24" : "h23");
    s.hc = hc = hc || dflt;
    // The pattern: Chrome's for these options, else its date and its
    // time patterns joined.
    s.h12 = (hc === "h11" || hc === "h12") !== defaultH12 ? !defaultH12 : undefined;
    var q = ds || ts ? { dateStyle: ds, timeStyle: ts } : choose(w, required, defaults);
    s.w = w;
    s.instant = defaults === "date" && !ds && !ts ? choose(w, "any", "all") : q;
    if (q.hour !== undefined || ts) { r.hourCycle = hc; r.hour12 = hc === "h11" || hc === "h12"; }
    s.q = cycled(f, q);
    s.t = pattern(D, s.q);
    // (times' fields are as the pattern has them)
    if (!ds && !ts) {
      var has = fieldsShown(s.t, q.fractionalSecondDigits ? ["hour", "minute"] : ["hour", "minute", "second"]);
      FIELDS.concat(["timeZoneName"]).forEach(function (k) { if (q[k] !== undefined && !(k === "dayPeriod" && !r.hour12)) r[k] = has[k] || q[k]; });
    }
    if (ds) r.dateStyle = ds;
    if (ts) r.timeStyle = ts;
    return f;
  }
  // cycled is q with the hour cycle its pattern goes by, if it isn't the
  // locale's.
  function cycled(f, q) {
    var x = { __proto__: null };
    KEY_ORDER.forEach(function (k) { if (q[k] !== undefined) x[k] = q[k]; });
    if ($(f).h12 !== undefined && (q.hour !== undefined || q.timeStyle)) x.hour12 = $(f).h12;
    return x;
  }
  // fieldsShown is the fields a pattern shows, as options.
  var TOKENS = { E: ["weekday"], c: ["weekday"], G: ["era"], y: ["year", "numeric"], yy: ["year", "2-digit"], r: ["year", "numeric"], U: ["year", "numeric"], MMF: ["month"], M: ["month", "numeric"], MM: ["month", "2-digit"], MMM: ["month"], LLL: ["month"],
    d: ["day", "numeric"], dd: ["day", "2-digit"], h: ["hour", "numeric"], hh: ["hour", "2-digit"], H: ["hour", "numeric"], HH: ["hour", "2-digit"], m: ["minute", "numeric"], mm: ["minute", "2-digit"],
    s: ["second", "numeric"], ss: ["second", "2-digit"], S: ["fractionalSecondDigits"], B: ["dayPeriod"] };
  function fieldsShown(tmpl, fields) {
    var q = { __proto__: null };
    tmpl.forEach(function (tk) {
      var t = typeof tk !== "string" && TOKENS[tk[0]];
      if (t && fields.indexOf(t[0]) >= 0 && (t[1] || tk[1])) q[t[0]] = t[1] || tk[1];
    });
    return q;
  }
  // What each of Temporal's types shows: with styles, those of the
  // styles' fields that are its; else the options', or its defaults.
  var KINDS = {
    PlainDate: { show: DATE_FIELDS, required: "date", defaults: "date" },
    PlainYearMonth: { show: ["era", "year", "month"], required: "yearMonth", defaults: "yearMonth" },
    PlainMonthDay: { show: ["month", "day"], required: "monthDay", defaults: "monthDay" },
    PlainTime: { show: CLOCK_FIELDS, required: "time", defaults: "time" },
    PlainDateTime: { show: FIELDS, required: "any", defaults: "all" }
  };
  // plan is how f shows a value of a kind: {q, t}, its fields and its
  // pattern.
  function plan(f, kind) {
    var plans = $(f).plans || ($(f).plans = {});
    if (plans[kind]) return plans[kind];
    var r = $(f).r, D = $(f).x.dates, k = KINDS[kind], q;
    if (kind === "Instant") q = $(f).instant;
    else if (r.dateStyle || r.timeStyle) {
      if (kind === "PlainTime" ? !r.timeStyle : kind !== "PlainDateTime" && !r.dateStyle) q = null;
      else if (kind === "PlainDate") q = { dateStyle: r.dateStyle };
      else if (kind === "PlainTime" || kind === "PlainDateTime") {
        q = { timeStyle: r.timeStyle };
        if (/^(full|long)$/.test(r.timeStyle)) q = fieldsShown(pattern(D, cycled(f, q)), CLOCK_FIELDS);
        if (kind === "PlainDateTime" && r.dateStyle) {
          var x = cycled(f, q), d = pattern(D, { dateStyle: r.dateStyle });
          return plans[kind] = { q: Object.assign({ dateStyle: r.dateStyle }, x), t: r.timeStyle ? glued(D, r.dateStyle, d, pattern(D, x)) : d };
        }
      } else q = fieldsShown(pattern(D, { dateStyle: r.dateStyle }), k.show);
    } else q = choose($(f).w, k.required, k.defaults, true);
    if (!q) throw new TypeError("Invalid argument for Temporal." + kind + ": the format has none of its fields");
    q = cycled(f, q);
    return plans[kind] = { q: q, t: pattern(D, q) };
  }
  function kindOf(x) { var T = typeof x === "object" ? native.temporal(x) : null; return T ? T[0] : ""; }
  function formattable(x) { var k = kindOf(x); return k && k !== "Duration" ? x : +x; }
  // handle is HandleDateTimeValue: x's fields and how they show.
  function handle(f, x) {
    var T = x === undefined ? null : native.temporal(x);
    if (!T || T[0] === "Duration") return { q: $(f).q, t: $(f).t, at: fields(x, $(f).r.timeZone, $(f).r.calendar) };
    var kind = T[0], cal = T[2];
    if (kind === "ZonedDateTime") throw new TypeError("Temporal.ZonedDateTime not supported in DateTimeFormat methods. Use toLocaleString() instead.");
    if (cal && cal !== $(f).r.calendar && !(cal === "iso8601" && (kind === "PlainDate" || kind === "PlainDateTime")))
      throw new RangeError("Mismatched calendars.");
    var p = plan(f, kind);
    return { q: p.q, t: p.t, at: fields(T[1], kind === "Instant" ? $(f).r.timeZone : "UTC", $(f).r.calendar), kind: kind };
  }
  // modern is the name D has zone by: Asia/Kolkata for Asia/Calcutta.
  var MODERN = null;
  function modern(D, zone) {
    if (!MODERN) { MODERN = {}; Object.keys(D.zones).forEach(function (n) { var i = tz(0, n); if (i) MODERN[i[8]] = n; }); }
    return MODERN[zone];
  }
  // offsetZone is a zone that's an offset (+0530, -08) as ±hh:mm; others
  // are as they are.
  function offsetZone(z) {
    var m = /^([+-])([01]\d|2[0-3])(?::?([0-5]\d))?$/.exec(z);
    if (!m) { if (/^[+-]/.test(z)) throw new RangeError("Invalid time zone specified: " + z); return z; }
    var t = m[2] + ":" + (m[3] || "00");
    return (t === "00:00" ? "+" : m[1]) + t;
  }
  function pattern(D, q) {
    var p = D.patterns[key(q)];
    if (p) return p.t;
    // (by an hour, or by each other, minutes and seconds have two digits)
    if (q.hour && q.minute === "numeric" || q.hour && q.second === "numeric") {
      var q3 = Object.assign({ __proto__: null }, q);
      if (q.minute) q3.minute = "2-digit";
      if (q.second) q3.second = "2-digit";
      if ((p = D.patterns[key(q3)])) return p.t;
    }
    if (q.hour12 !== undefined) {
      var q2 = Object.assign({ __proto__: null }, q); delete q2.hour12;
      if ((p = D.patterns[key(q2)]) && p.t.some(function (t) { return t[0] === "a" || t[0] === "B"; }) === q.hour12) return p.t;
      if (q.dateStyle || q.timeStyle) {
        // A style with the other hour cycle: the time's pattern from its
        // fields.
        var tq = { hour: "numeric", minute: "2-digit", hour12: q.hour12 };
        if (q.timeStyle && q.timeStyle !== "short") tq.second = "2-digit";
        if (q.timeStyle === "full" || q.timeStyle === "long") tq.timeZoneName = q.timeStyle === "full" ? "long" : "short";
        var tt = pattern(D, tq);
        if (!q.dateStyle) return tt;
        var dt = D.patterns[key({ dateStyle: q.dateStyle })].t;
        return glued(D, q.dateStyle, dt, tt);
      }
    }
    if (q.dateStyle && q.timeStyle) return glued(D, q.dateStyle, D.patterns[key({ dateStyle: q.dateStyle })].t, pattern(D, without(q, ["dateStyle"])));
    // Its date part, time part and zone, each as Chrome has it.
    var dq = { __proto__: null }, tq2 = { __proto__: null }, hasD = false, hasT = false;
    DATE_FIELDS.forEach(function (k) { if (q[k] !== undefined) { dq[k] = q[k]; hasD = true; } });
    if (q.dayPeriod !== undefined) { tq2.dayPeriod = q.dayPeriod; hasT = true; }
    ["hour", "minute", "second", "hour12"].forEach(function (k) { if (q[k] !== undefined) { tq2[k] = q[k]; hasT = hasT || k !== "hour12"; } });
    var d = hasD ? key(dq) === "era=" + dq.era ? [["G", dq.era]] : (D.patterns[key(dq)] || D.patterns[key(withoutEra(dq))] || { t: [] }).t : null;
    if (d && !(d[0] && d[0][0] === "G" && d.length === 1) && dq.era && !D.patterns[key(dq)])
      d = d.some(function (x) { return x[0] === "G"; }) ? d.map(function (x) { return x[0] === "G" ? ["G", dq.era] : x; }) : d.concat([" ", ["G", dq.era]]);
    // (minutes are always two digits by an hour: its patterns say so)
    if (tq2.dayPeriod && tq2.hour) { ["minute", "second"].forEach(function (k) { if (tq2[k]) tq2[k] = "2-digit"; }); if (tq2.hour === "2-digit" && !D.patterns[key(tq2)]) tq2.hour = "numeric"; }
    var t = hasT ? (D.patterns[key(tq2)] || D.patterns[key(withoutH12(tq2))] || { t: [] }).t : null;
    if (t && q.fractionalSecondDigits) {
      var fs = D.patterns["hour=numeric,minute=2-digit,second=2-digit,fractionalSecondDigits=3"].t;
      var si = fs.findIndex(function (x) { return x[0] === "S"; });
      var sep = typeof fs[si - 1] === "string" ? fs[si - 1] : ".";
      var ti = t.map(function (x) { return x[0]; }).lastIndexOf(t.filter(function (x) { return x[0] === "s" || x[0] === "ss"; }).length ? (t.some(function (x) { return x[0] === "ss"; }) ? "ss" : "s") : "-");
      t = ti >= 0 ? t.slice(0, ti + 1).concat([sep, ["S", q.fractionalSecondDigits]], t.slice(ti + 1)) : t.concat([["S", q.fractionalSecondDigits]]);
    } else if (!t && q.fractionalSecondDigits) t = [["S", q.fractionalSecondDigits]];
    var out = d && t ? glued(D, q.month === "long" ? q.weekday ? "full" : "long" : q.month === "short" ? "medium" : "short", d, t) : d || t || [];
    if (q.timeZoneName) {
      var zp = D.patterns[key({ hour: "numeric", minute: "2-digit", timeZoneName: q.timeZoneName })] || D.patterns[key({ hour: "numeric", minute: "2-digit", timeZoneName: "short" })];
      var zi = zp.t.findIndex(function (x) { return x[0] === "z"; });
      var z = ["z", q.timeZoneName];
      if (zi === zp.t.length - 1) out = out.concat([typeof zp.t[zi - 1] === "string" ? zp.t[zi - 1] : " ", z]);
      else if (zi === 0) out = [z, typeof zp.t[1] === "string" ? zp.t[1] : " "].concat(out);
      else out = out.concat([" ", z]);
    }
    return out;
  }
  function withoutEra(q) { var x = Object.assign({ __proto__: null }, q); delete x.era; return x; }
  function withoutH12(q) { var x = Object.assign({ __proto__: null }, q); delete x.hour12; return x; }
  function glued(D, style, d, t) {
    var gl = D.glue[style] || D.glue.short || { dateFirst: true, lit: ", " };
    return gl.dateFirst ? d.concat([gl.lit], t) : t.concat([gl.lit], d);
  }
  function fields(d, zone, cal) {
    var t = d === undefined ? Date.now() : +d;
    if (!(Math.abs(t) <= 864e13)) throw new RangeError("Invalid time value");
    var x = tz(t, zone);
    var c = null, wd = x[6];
    if (cal && cal !== "gregory" && cal !== "iso8601") {
      c = native.calendarDate(cal, Math.floor((t + x[9] * 6e4) / 864e5));
      if (c) x[0] = /^(japanese|roc|ethiopic)$/.test(cal) ? c[1] : c[2], x[1] = c[3], x[2] = c[4];
    }
    return { c: c, y: x[0], mo: x[1], d: x[2], h: x[3], mi: x[4], s: x[5], wd: wd, abbr: x[7], zone: x[8], off: x[9], ms: ((t % 1000) + 1000) % 1000 };
  }
  // offsetName: "GMT+5:30" as the locale writes it (short), or
  // "GMT+05:30" (long).
  // offsetName: "GMT+5:30" as the locale writes it (short), or
  // "GMT+05:30" (long), from its examples: +5:30, -8 and 0.
  function offsetName(D, off, long, digits) {
    var ex = D.offsets[long ? "longOffset" : "shortOffset"];
    if (off === 0) return ex[2];
    var re = /^(.*?)([+\-\u2212])(\d+)(?:(\D+)(\d\d))?(\D*)$/;
    var p = re.exec(asciiDigits(ex[0], digits)), n = re.exec(asciiDigits(ex[1], digits));
    if (!p || !n) return "GMT" + (off < 0 ? "-" : "+") + Math.floor(Math.abs(off) / 60);
    var e = off < 0 ? n : p, a = Math.abs(off), h = Math.floor(a / 60), mm = a % 60;
    var body = (long ? pad(h, 2) : String(h)) + (long || mm ? (p[4] || ":") + pad(mm, 2) : "");
    return e[1] + e[2] + localDigits(body, digits) + e[6];
  }
  function asciiDigits(s, digits) {
    if (!digits || digits[0] === "0") return s;
    return s.replace(/./g, function (c) { var i = digits.indexOf(c); return i >= 0 ? String(i) : c; });
  }
  function zoneName(D, t, w, digits) {
    if (w === "shortOffset" || w === "longOffset") return offsetName(D, t.off, w === "longOffset", digits);
    var long = w === "long" || w === "longGeneric";
    if (/^[+-]/.test(t.zone)) { var on = offsetName(D, t.off, long, digits); return t.off ? on : on.replace(/[+-].*$/, ""); }
    if (/^(UTC|Etc\/UTC|Etc\/GMT|GMT)$/.test(t.zone)) return D.utc[long ? "long" : "short"];
    var z = D.zones[t.zone] || D.zones[D.zoneAlias[t.zone]] || D.zones[modern(D, t.zone)], n = z && z[t.off];
    if (n) return n[long ? "long" : "short"];
    return offsetName(D, t.off, long, digits);
  }
  // monthName is a month's name of a set of them: a leap month's is made
  // from the one before.
  function monthName(names, t) {
    if (Array.isArray(names)) return names[t.mo - 1];
    var k = t.c ? t.c[5] : String(t.mo);
    // (Hebrew months that are but numbers count Adar I)
    if ("6+" in names && k in names && /^\d+$/.test(names[k]) && parseInt(names[k], 10) !== t.mo && !/L/.test(k)) return pad(t.mo, names[k].length);
    return k in names ? names[k] : (names.leap || "{0}").replace("{0}", names[parseInt(k, 10)]);
  }
  function eraName(names, t) {
    if (Array.isArray(names)) return names[t.c || t.y > 0 ? 1 : 0];
    return names[t.c ? t.c[0] in names ? t.c[0] : "" : "" in names ? "" : t.y > 0 ? "ce" : "bce"];
  }
  // chinese is a number in Chinese digits (hanidec), as days are counted
  // (hanidays), or a reign's first year (jpan).
  function chinese(v, how) {
    var g = digitsOf("hanidec"), one = function (i) { return i ? g[i] : ""; };
    if (how === "jpan") return v === 1 ? "\u5143" : String(v);
    if (how === "hanidec") return localDigits(String(v), g);
    return v <= 10 ? "\u521d" + (v === 10 ? "\u5341" : g[v]) : v < 20 ? "\u5341" + g[v - 10] : v === 20 ? "\u4e8c\u5341" : v < 30 ? "\u5eff" + one(v - 20) : "\u4e09\u5341" + one(v - 30);
  }
  function render(dtf, tmpl, t) {
    var r = $(dtf).r, D = $(dtf).x.dates, dg = $(dtf).digits, parts = [];
    function push(type, v) { parts.push({ type: type, value: String(v) }); }
    function n(v) { return localDigits(String(v), dg); }
    var hc = $(dtf).hc, yr = t.y, cyclic = t.c && D.years ? ((yr - 1984) % 60 + 60) % 60 : -1;
    function month(v) { return t.c && D.leap && /L/.test(t.c[5]) ? D.leap.replace("{0}", v) : v; }
    t.mn = cyclic >= 0 ? parseInt(t.c[5], 10) : t.mo; // (leap months have the number of the one before)
    tmpl.forEach(function (tk, i) {
      if (typeof tk === "string") {
        // (a second's fraction follows the numbering system's own point)
        if (r.numberingSystem !== $(dtf).d.numbers.nu && tmpl[i + 1] && tmpl[i + 1][0] === "S") tk = $(dtf).decimal;
        parts.push({ type: "literal", value: tk });
        return;
      }
      switch (tk[0]) {
        case "E": push("weekday", D.days[tk[1]][t.wd]); break;
        case "e": push("weekday", n(t.wd + 1)); break;
        case "c": push("weekday", D.daysAlone[tk[1]][t.wd]); break;
        case "G": push("era", eraName(D.eras[tk[1]], t)); break;
        case "y": 
          var yv = cyclic >= 0 ? cyclic + 1 : yr > 0 || t.c ? yr : 1 - yr;
          push("year", tk[1] && !(tk[1] === "jpan" && yv !== 1) ? chinese(yv, tk[1]) : n(yv));
          break;
        case "r": push("relatedYear", tk[1] ? chinese(yr, tk[1]) : n(yr)); break;
        case "U": push("yearName", D.years[cyclic]); break;
        case "yy": push("year", n(pad(cyclic >= 0 ? cyclic + 1 : ((yr % 100) + 100) % 100, 2))); break;
        case "M": push("month", month(n(t.mn))); break;
        case "MM": push("month", month(n(pad(t.mn, 2)))); break;
        case "MMM": push("month", monthName(D.months[tk[1]], t)); break;
        case "LLL": push("month", monthName(D.monthsAlone[tk[1]], t)); break;
        case "MMF": push("month", monthName(D.monthsFull[tk[1]], t)); break;
        case "d": push("day", tk[1] ? chinese(t.d, tk[1]) : n(t.d)); break;
        case "dd": push("day", n(pad(t.d, 2))); break;
        case "h": case "hh": case "H": case "HH":
          // (Japanese counts from 0 after a period's name: 夜中0時)
          var h = hc === "h11" || hc === "h12" && r.dayPeriod && /^ja/.test(r.locale) ? t.h % 12 : hc === "h12" ? (t.h % 12 || 12) : hc === "h24" ? (t.h || 24) : t.h;
          push("hour", n(tk[0].length === 2 ? pad(h, 2) : h));
          break;
        case "m": push("minute", n(t.mi)); break;
        case "mm": push("minute", n(pad(t.mi, 2))); break;
        case "s": push("second", n(t.s)); break;
        case "ss": push("second", n(pad(t.s, 2))); break;
        case "S": push("fractionalSecond", n(pad(t.ms, 3).slice(0, tk[1]))); break;
        case "a": push("dayPeriod", D.ampm[t.h < 12 ? 0 : 1]); break;
        case "B":
          if (tk[1]) {
            // (noon is only the hour's very start, if minutes show)
            var noon = t.h === 12 && !(r.minute && t.mi) && !(r.second && t.s);
            push("dayPeriod", noon && D.noon[tk[1]] || D.dayPeriods[tk[1]][t.h]);
            break;
          }
          push("dayPeriod", D.periods ? D.periods[t.h] : D.ampm[t.h < 12 ? 0 : 1]); break;
        case "z": push("timeZoneName", zoneName(D, t, tk[1] || r.timeZoneName, dg)); break;
      }
    });
    return parts;
  }
  // A range: within a year (or a month), as Chrome shows such ranges
  // for these options; otherwise both ends in full.
  function isClock(tk) { return typeof tk !== "string" && /^[hHmsSBa]/.test(tk[0]); }
  function without(q, ks) { var r = { __proto__: null }; for (var k in q) if (ks.indexOf(k) < 0) r[k] = q[k]; return r; }
  // rangeParts2 is the range from x to y, as fields q (whose pattern is
  // t), as ICU does it: by the largest field the ends differ in, the
  // pattern Chrome has for that; or both in full; or one, when they
  // differ in nothing that shows.
  function rangeParts2(f, q, t, x, y) {
    var D = $(f).x.dates, R = $(f).x.ranges, r12 = $(f).hc === "h12" || $(f).hc === "h11";
    var part = function (tm, at, s) { return render(f, tm, at).map(function (p) { p.source = s; return p; }); };
    var ends = function (tm) { return part(tm, x, "startRange").concat([{ type: "literal", value: tm.some(isClock) ? R.sep : D.rangeSep, source: "shared" }], part(tm, y, "endRange")); };
    var by = function (g) {
      return part(g[0], x, "shared").concat(part(g[1], x, "startRange"), [{ type: "literal", value: g[2], source: "shared" }], part(g[3], y, "endRange"), part(g[4], x, "shared"));
    };
    var LEVELS = [["y", x.y !== y.y || x.c && x.c[0] !== y.c[0]], ["M", x.mo !== y.mo], ["d", x.d !== y.d], ["a", r12 && x.h < 12 !== y.h < 12], ["h", x.h !== y.h], ["m", x.mi !== y.mi], ["s", x.s !== y.s], ["S", x.ms !== y.ms]];
    var diff = LEVELS.findIndex(function (l) { return l[1]; });
    // The smallest field that shows.
    var ts = q.timeStyle, low = q.fractionalSecondDigits ? 7 : q.second || ts && ts !== "short" ? 6 : q.minute || ts ? 5 : q.hour ? 4 : q.dayPeriod ? 3
      : q.day || q.weekday || q.dateStyle ? 2 : q.month ? 1 : 0;
    if (diff < 0 || diff > low) return part(t, x, "shared");
    if (diff === 7 && Math.floor(x.ms / Math.pow(10, 3 - q.fractionalSecondDigits)) === Math.floor(y.ms / Math.pow(10, 3 - q.fractionalSecondDigits))) return part(t, x, "shared");
    var dq = without(q, CLOCK_FIELDS.concat(["timeStyle", "hour12", "timeZoneName"])), tq = without(q, DATE_FIELDS.concat(["dateStyle"]));
    var hasD = Object.keys(dq).length > 0, hasT = low > 2, g, name = LEVELS[diff][0];
    // By the whole of it, when Chrome's is known (minutes are two digits).
    if (hasD && hasT && (g = R[key(q.minute ? Object.assign({ __proto__: null }, q, { minute: "2-digit" }) : q)])) {
      g = g[name] || name === "m" && g.h;
      if (g) return by(g);
    }
    if (!hasT) {
      g = !q.timeZoneName && R[key(dq)];
      return g && g[name] ? by(g[name]) : ends(t);
    }
    if (diff <= 2) {
      // Different days: with what of the date tells them apart.
      if (dq.dateStyle) return ends(t);
      var more = { __proto__: null }, any = false;
      ["year", "month", "day"].forEach(function (k, i) { if (!q[k] && (!hasD || i >= diff)) { more[k] = "numeric"; any = true; } });
      if (!any) return ends(t);
      dq = Object.assign({ __proto__: null }, dq, more);
      if (ts === "medium" || ts === "short") {
        tq = Object.assign({ hour: "numeric", minute: "2-digit" }, ts === "medium" ? { second: "2-digit" } : {}, q.hour12 === undefined ? {} : { hour12: q.hour12 });
      } else if (ts || q.fractionalSecondDigits) return ends(glued(D, "short", pattern(D, dq), t));
      if (r12 && tq.hour) tq.hour = "numeric";
      if (hasD) return ends(glued(D, "short", pattern(D, dq), pattern(D, tq)));
      return ends(pattern(D, Object.assign({ __proto__: null }, dq, tq)));
    }
    if (hasD) {
      // A day's times: the date once.
      if (tq.timeZoneName === "long" || ts === "full") tq = Object.assign(without(tq, ["timeStyle"]), ts ? { hour: "numeric", minute: "2-digit", second: "2-digit" } : {}, { timeZoneName: "short" });
      var time = rangeParts2(f, tq, pattern(D, tq), x, y), date = part(pattern(D, dq), x, "shared"), lit = [{ type: "literal", value: R.glue.lit, source: "shared" }];
      return R.glue.dateFirst ? date.concat(lit, time) : time.concat(lit, date);
    }
    var kq = ts === "short" ? Object.assign({ hour: "numeric", minute: "2-digit" }, q.hour12 === undefined ? {} : { hour12: q.hour12 }) : without(q, []);
    if (kq.minute) kq.minute = "2-digit";
    g = !kq.second && !q.dayPeriod && R[key(kq)];
    g = g && (g[name] || g.h);
    return g ? by(g) : ends(t);
  }
  function dateRange(f, a, b) {
    if (a === undefined || b === undefined) throw new TypeError("startDate or endDate cannot be undefined");
    a = formattable(a); b = formattable(b);
    if (kindOf(a) !== kindOf(b)) throw new TypeError("Invalid argument: the two aren't of the same type");
    var X = handle(f, a), Y = handle(f, b), x = X.at, y = Y.at, q = X.q;
    // (literals side by side are one)
    var out = [];
    rangeParts2(f, q, X.t, x, y).forEach(function (p) {
      var l = out[out.length - 1];
      if (l && l.type === "literal" && p.type === "literal" && l.source === p.source) l.value += p.value;
      else if (p.type !== "literal" || p.value) out.push(p);
    });
    return out;
  }
  function dateParts(f, d) { var h = handle(f, d); return render(f, h.t, h.at); }
  methods(DateTimeFormat, "DateTimeFormat", 0, {
    resolvedOptions() { return copy(brand(unwrap(this, DateTimeFormat), DateTimeFormat, "UnwrapDateTimeFormat").r); },
    formatToParts(date) { brand(this, DateTimeFormat, "Intl.DateTimeFormat.prototype.formatToParts"); return dateParts(this, date); },
    get format() {
      var f = unwrap(this, DateTimeFormat), q = brand(f, DateTimeFormat, "get Intl.DateTimeFormat.prototype.format");
      return bound(q, function () { return (date) => join(dateParts(f, date)); }());
    },
    formatRange(startDate, endDate) { brand(this, DateTimeFormat, "Intl.DateTimeFormat.prototype.formatRange"); return join(dateRange(this, startDate, endDate)); },
    formatRangeToParts(startDate, endDate) { brand(this, DateTimeFormat, "Intl.DateTimeFormat.prototype.formatRangeToParts"); return dateRange(this, startDate, endDate); }
  });

  // ---------------------------------------------------- relative times --
  var RUNITS = ["year", "quarter", "month", "week", "day", "hour", "minute", "second"];
  function RelativeTimeFormat() {
    if (!new.target) throw new TypeError("Constructor Intl.RelativeTimeFormat requires 'new'");
    var list = canon(arguments[0]);
    owner = "Intl.RelativeTimeFormat";
    var o = coerce(arguments[1]), q = slots(this);
    matcher(o);
    var res = resolve(list, { __proto__: null, nu: keyword(o, "numberingSystem") });
    q.C = RelativeTimeFormat;
    q.d = res.data;
    q.r = { __proto__: null, locale: res.locale, style: opt(o, "style", ["long", "short", "narrow"], "long"), numeric: opt(o, "numeric", ["always", "auto"], "always"), numberingSystem: res.u.nu || res.data.numbers.nu };
    q.nf = new NumberFormat(parse(res.locale).base, { __proto__: null, numberingSystem: q.r.numberingSystem });
    q.plural = pluralRule(res.locale, "cardinal");
  }
  function relativeParts(q, v, unit, name) {
    v = +v;
    unit = text(unit);
    var u = RUNITS.indexOf(unit) >= 0 ? unit : unit.replace(/s$/, "");
    if (RUNITS.indexOf(u) < 0) throw new RangeError("Invalid unit argument for " + name + "() '" + unit + "'");
    if (!isFinite(v)) throw new RangeError("Value need to be finite number for " + name + "()");
    var r = q.r, R = q.d.relative;
    if (r.numeric === "auto" && Math.floor(v) === v && Math.abs(v) <= 2) {
      var s = R.auto[u][r.style][String(v)];
      if (s) return [{ type: "literal", value: s }];
    }
    var past = v < 0 || (v === 0 && 1 / v < 0), a = decimal(Math.abs(v));
    var n = numberParts(q.nf, a).map(function (p) { p.unit = u; return p; });
    var d = rounded(a, $(q.nf).r);
    var cat = q.plural(operands(d.int + (d.frac ? "." + d.frac : "")));
    var byCat = R.units[u][r.style][past ? "past" : "future"];
    var t = byCat[cat] || byCat.other, out = [];
    t.forEach(function (tk) {
      if (typeof tk === "string") out.push({ type: "literal", value: tk });
      else if (tk[0] === "#") out = out.concat(n);
    });
    return out;
  }
  methods(RelativeTimeFormat, "RelativeTimeFormat", 0, {
    resolvedOptions() { return copy(brand(this, RelativeTimeFormat, "Intl.RelativeTimeFormat.prototype.resolvedOptions").r); },
    format(value, unit) { var n = "Intl.RelativeTimeFormat.prototype.format"; return join(relativeParts(brand(this, RelativeTimeFormat, n), value, unit, n)); },
    formatToParts(value, unit) { var n = "Intl.RelativeTimeFormat.prototype.formatToParts"; return relativeParts(brand(this, RelativeTimeFormat, n), value, unit, n); }
  });

  // ----------------------------------------------------------- plurals --
  function PluralRules() {
    if (!new.target) throw new TypeError("Constructor Intl.PluralRules requires 'new'");
    var list = canon(arguments[0]);
    owner = "Intl.PluralRules";
    var o = coerce(arguments[1]), q = slots(this);
    matcher(o);
    var res = resolve(list), r = q.r = { __proto__: null, locale: res.locale };
    q.C = PluralRules;
    r.type = opt(o, "type", ["cardinal", "ordinal"], "cardinal");
    r.notation = opt(o, "notation", NOTATIONS, "standard");
    digitOptions(r, o, 0, 3);
    var compact = opt(o, "compactDisplay", ["short", "long"], "short");
    if (r.notation === "compact") r.compactDisplay = compact;
    var cats = res.data.info.plurals[r.type] || ["other"];
    r.pluralCategories = ["zero", "one", "two", "few", "many", "other"].filter(function (c) { return cats.indexOf(c) >= 0; });
    q.N = res.data.numbers;
    q.rule = pluralRule(res.locale, r.type);
  }
  function plural(q, x) {
    if (x.nan || x.inf) return "other";
    var r = q.r, e = 0;
    var by = function (k) {
      if (r.notation === "compact") { var c = compactEntry(q.N, r.compactDisplay, k); return c ? Math.round(Math.log10(c.div)) : 0; }
      return r.notation === "scientific" ? k : r.notation === "engineering" ? Math.floor(k / 3) * 3 : 0;
    };
    var d = rounded(x, r);
    if (r.notation !== "standard" && !isZero(x)) {
      var k = magnitude(x);
      e = by(k);
      d = rounded(shift(x, -e), r);
      if (!isZero(d) && magnitude(d) + e > k) d = rounded(shift(x, -(e = by(k + 1))), r);
    }
    // (the operands are the whole number's; e is its power of ten)
    if (e) d = shift(d, e);
    var ops = operands(d.int + (d.frac ? "." + d.frac : ""));
    ops.e = e;
    return q.rule(ops);
  }
  var PLURAL_ORDER = ["locale", "type", "notation", "compactDisplay", "minimumIntegerDigits", "minimumFractionDigits", "maximumFractionDigits", "minimumSignificantDigits",
    "maximumSignificantDigits", "pluralCategories", "roundingIncrement", "roundingMode", "roundingPriority", "trailingZeroDisplay"];
  methods(PluralRules, "PluralRules", 0, {
    resolvedOptions() {
      var r = brand(this, PluralRules, "Intl.PluralRules.prototype.resolvedOptions").r, o = { __proto__: null };
      PLURAL_ORDER.forEach(function (k) { if (r[k] !== undefined && !(r.implied && /FractionDigits$/.test(k))) o[k] = r[k]; });
      o.pluralCategories = o.pluralCategories.slice();
      return copy(o);
    },
    select(value) { return plural(brand(this, PluralRules, "Intl.PluralRules.prototype.select"), decimal(+value)); },
    selectRange(start, end) {
      var q = brand(this, PluralRules, "Intl.PluralRules.prototype.selectRange");
      if (start === undefined) throw new TypeError("Invalid startRange : undefined");
      if (end === undefined) throw new TypeError("Invalid endRange : undefined");
      var a = +start, b = +end;
      if (isNaN(a)) throw new RangeError("Invalid startRange : NaN");
      if (isNaN(b)) throw new RangeError("Invalid endRange : NaN");
      return plural(q, decimal(b));
    }
  });

  // --------------------------------------------------------- collation --
  function Collator() {
    var list = canon(arguments[0]), f = new.target ? this : Object.create(Collator.prototype);
    owner = "Intl.Collator";
    var o = coerce(arguments[1]), q = slots(f);
    q.C = Collator;
    var usage = opt(o, "usage", ["sort", "search"], "sort");
    matcher(o);
    var co = keyword(o, "collation"), kn = bool(o, "numeric"), kf = opt(o, "caseFirst", ["upper", "lower", "false"]);
    var res = resolve(list, { __proto__: null, co: co, kf: kf, kn: kn === undefined ? undefined : String(kn) }), lang = parse(res.locale).lang;
    var sens = opt(o, "sensitivity", ["base", "accent", "case", "variant"], "variant"), punct = bool(o, "ignorePunctuation", lang === "th");
    var r = q.r = { __proto__: null, locale: res.locale, usage: usage, sensitivity: sens, ignorePunctuation: punct, collation: res.u.co || res.data.info.collation || "default",
      numeric: res.u.kn === "true", caseFirst: res.u.kf || (lang === "da" ? "upper" : "false") };
    q.cmp = native.collator(parse(res.locale).base, r.sensitivity, r.numeric, res.u.kf || "", r.ignorePunctuation, usage === "search" ? "search" : res.u.co || "");
    return new.target ? undefined : f;
  }
  methods(Collator, "Collator", 0, {
    resolvedOptions() { return copy(brand(this, Collator, "Intl.Collator.prototype.resolvedOptions").r); },
    get compare() {
      var q = brand(this, Collator, "get Intl.Collator.prototype.compare"), c = q.cmp;
      return bound(q, function () { return (x, y) => c(text(x), text(y)); }());
    }
  });

  // ------------------------------------------------------------- lists --
  function ListFormat() {
    if (!new.target) throw new TypeError("Constructor Intl.ListFormat requires 'new'");
    var list = canon(arguments[0]);
    owner = "Intl.ListFormat";
    var o = strict(arguments[1]), q = slots(this);
    matcher(o);
    var res = resolve(list);
    q.C = ListFormat;
    q.d = res.data;
    q.r = { __proto__: null, locale: res.locale, type: opt(o, "type", ["conjunction", "disjunction", "unit"], "conjunction"), style: opt(o, "style", ["long", "short", "narrow"], "long") };
  }
  function listParts(q, list) {
    var items = [], r = q.r, L = q.d.lists[r.type + "/" + r.style], parts = [];
    if (list !== undefined) for (var it of list) {
      if (typeof it !== "string") throw new TypeError("Iterable yielded " + shown(it) + " which is not a string");
      items.push(it);
    }
    items.forEach(function (it, i) {
      if (i) {
        var n = items.length, sep;
        if (n === 2) sep = L.two;
        else if (i === n - 1) sep = n === 3 ? L.end3 : L.end;
        else if (i === 1) sep = L.start;
        else sep = L.middle;
        parts.push({ type: "literal", value: sep });
      }
      parts.push({ type: "element", value: it });
    });
    return parts;
  }
  methods(ListFormat, "ListFormat", 0, {
    resolvedOptions() { return copy(brand(this, ListFormat, "Intl.ListFormat.prototype.resolvedOptions").r); },
    format(list) { return join(listParts(brand(this, ListFormat, "Intl.ListFormat.prototype.format"), list)); },
    formatToParts(list) { return listParts(brand(this, ListFormat, "Intl.ListFormat.prototype.formatToParts"), list); }
  });

  // -------------------------------------------------------- segmenting --
  function Segmenter() {
    if (!new.target) throw new TypeError("Constructor Intl.Segmenter requires 'new'");
    var list = canon(arguments[0]);
    owner = "Intl.Segmenter";
    var o = strict(arguments[1]), q = slots(this);
    matcher(o);
    q.C = Segmenter;
    q.r = { __proto__: null, locale: resolve(list).locale, granularity: opt(o, "granularity", ["grapheme", "word", "sentence"], "grapheme") };
  }
  // boundaries are where s's segments start, and whether each is a word.
  function boundaries(s, gr) {
    var b, at = [], word = null, i;
    if (gr === "word") {
      b = native.segment(s, "word"); word = [];
      for (i = 0; i < b.length; i += 2) { at.push(b[i]); word.push(b[i + 1] === 1); }
    } else if (gr === "grapheme") at = Array.from(native.segment(s, "grapheme"));
    else {
      var re = /[^.!?\u3002\uff01\uff1f]*(?:[.!?]+(?:\s+|$)|[.!?]+|[\u3002\uff01\uff1f]+\s*|$)/g, m, open = false;
      while ((m = re.exec(s)) !== null && m[0] !== "") {
        if (!open) at.push(m.index);
        // (a point within a word or a number doesn't end one)
        open = /[.!?]$/.test(m[0]) && re.lastIndex < s.length;
      }
    }
    return { s: s, at: at, word: word };
  }
  function segment(B, i) {
    var x = { segment: B.s.slice(B.at[i], i + 1 < B.at.length ? B.at[i + 1] : B.s.length), index: B.at[i], input: B.s };
    if (B.word) x.isWordLike = B.word[i];
    return x;
  }
  function Segments() {}
  function SegmentIterator() {}
  var iterators = Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]()));
  Object.defineProperties(Segments.prototype, Object.getOwnPropertyDescriptors({
    containing(index) {
      var B = brand(this, Segments, "%Segments.prototype%.containing").B, i = Math.trunc(+index) || 0, lo = 0, hi = B.at.length;
      if (i < 0 || i >= B.s.length) return undefined;
      while (hi - lo > 1) { var mid = lo + hi >> 1; if (B.at[mid] <= i) lo = mid; else hi = mid; }
      return segment(B, lo);
    },
    [Symbol.iterator]() {
      var B = brand(this, Segments, "%Segments.prototype%[Symbol.iterator]").B, it = Object.create(SegmentIterator.prototype), q = slots(it);
      q.C = SegmentIterator; q.B = B; q.i = 0;
      return it;
    }
  }));
  Object.setPrototypeOf(SegmentIterator.prototype, iterators);
  Object.defineProperties(SegmentIterator.prototype, Object.getOwnPropertyDescriptors({
    next() {
      var q = brand(this, SegmentIterator, "%SegmentIterator.prototype%.next");
      return q.i < q.B.at.length ? { value: segment(q.B, q.i++), done: false } : { value: undefined, done: true };
    }
  }));
  [Segments, SegmentIterator].forEach(function (C) {
    delete C.prototype.constructor;
    Reflect.ownKeys(C.prototype).forEach(function (k) { Object.defineProperty(C.prototype, k, { enumerable: false }); });
  });
  Object.defineProperty(SegmentIterator.prototype, Symbol.toStringTag, { value: "Segmenter String Iterator", configurable: true });
  methods(Segmenter, "Segmenter", 0, {
    resolvedOptions() { return copy(brand(this, Segmenter, "Intl.Segmenter.prototype.resolvedOptions").r); },
    segment(input) {
      var q = brand(this, Segmenter, "Intl.Segmenter.prototype.segment"), segs = Object.create(Segments.prototype), x = slots(segs);
      x.C = Segments;
      x.B = boundaries(text(input), q.r.granularity);
      return segs;
    }
  });

  // ----------------------------------------------------- locales, names --
  var WEEKDAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
  function Locale(tag, o) {
    owner = "Intl.Locale";
    if (!new.target) throw new TypeError("Constructor Intl.Locale requires 'new'");
    if (typeof tag !== "string" && (typeof tag !== "object" || tag === null)) throw new TypeError("First argument to Intl.Locale constructor can't be empty or missing");
    var T;
    if (locales.has(tag)) T = locales.get(tag).tag;
    else {
      T = String(tag);
      if (T === "") throw new RangeError("First argument to Intl.Locale constructor can't be empty or missing");
      try { T = canonTag(T); } catch (e) { throw new RangeError("Incorrect locale information provided"); }
    }
    T = read(T);
    o = o === undefined ? { __proto__: null } : coerce(o);
    var get = function (k, re) {
      var v = opt(o, k);
      if (v !== undefined && !re.test(v)) throw new RangeError("Incorrect locale information provided");
      return v === undefined ? undefined : v.toLowerCase();
    };
    var v = get("language", /^([a-z]{2,3}|[a-z]{5,8})$/i);
    if (v !== undefined) T.lang = v;
    if ((v = get("script", /^[a-z]{4}$/i)) !== undefined) T.script = v[0].toUpperCase() + v.slice(1);
    if ((v = get("region", /^([a-z]{2}|\d{3})$/i)) !== undefined) T.region = v.toUpperCase();
    if ((v = get("variants", /^([a-z0-9]{5,8}|\d[a-z0-9]{3})(-([a-z0-9]{5,8}|\d[a-z0-9]{3}))*$/i)) !== undefined) {
      T.variants = v.split("-");
      if (new Set(T.variants).size < T.variants.length) throw new RangeError("Incorrect locale information provided");
    }
    var type = /^[a-z0-9]{3,8}(-[a-z0-9]{3,8})*$/i, u = { __proto__: null };
    u.ca = get("calendar", type);
    u.co = get("collation", type);
    var fw = opt(o, "firstDayOfWeek");
    if (fw !== undefined) {
      if (/^[0-7]$/.test(fw)) fw = WEEKDAYS[(+fw + 6) % 7];
      if (!type.test(fw)) throw new RangeError("Incorrect locale information provided");
      u.fw = fw.toLowerCase();
    }
    u.hc = opt(o, "hourCycle", ["h11", "h12", "h23", "h24"]);
    u.kf = opt(o, "caseFirst", ["upper", "lower", "false"]);
    if ((v = bool(o, "numeric")) !== undefined) u.kn = String(v);
    u.nu = get("numberingSystem", type);
    for (var k in u) if (u[k] !== undefined) (T.u || (T.u = { attrs: [], keys: { __proto__: null } })).keys[k] = u[k];
    keep(this, tidy(T));
  }
  // keep makes l the Locale of the canonical tag T.
  function keep(l, T) {
    var k = T.u ? T.u.keys : { __proto__: null };
    var x = { language: T.lang, script: T.script || undefined, region: T.region || undefined, variants: T.variants.join("-") || undefined, baseName: namesOf(T), tag: write(T), u: { __proto__: null } };
    for (var i in k) x.u[i] = k[i];
    x.u.kn = "kn" in k && k.kn === "";
    locales.set(l, x);
    return l;
  }
  function loc(l, name) { var x = l !== null && typeof l === "object" && locales.get(l); if (!x) throw new TypeError("Method Intl.Locale.prototype" + (name ? "." + name : "") + " called on incompatible receiver " + shown(l)); return x; }
  var LOCALE = {};
  LOCALE.toString = function () { loc(this, "toString"); return loc(this).tag; };
  function localeData(l) { var d = dataLocale(loc(l).baseName); return d ? data(d) : null; }
  function relocated(l, p) {
    var T = read(l.tag);
    T.lang = p[0]; T.script = p[1]; T.region = p[2];
    return keep(Object.create(Locale.prototype), T);
  }
  // (Zzzz and ZZ are an unknown script and region)
  function known(v) { return v === "Zzzz" || v === "ZZ" ? "" : v || ""; }
  LOCALE.maximize = function () {
    var x = loc(this, "maximize");
    var whole = x.language !== "und" && x.script && x.region;
    return relocated(x, !whole && likely(x.language, known(x.script), known(x.region)) || [x.language, x.script || "", x.region || ""]);
  };
  LOCALE.minimize = function () {
    // The shortest that maximizes to the same.
    var x = loc(this, "minimize"), m = likely(x.language, known(x.script), known(x.region));
    if (!m) return relocated(x, [x.language, x.script || "", x.region || ""]);
    return relocated(x, [[m[0], "", ""], [m[0], "", m[2]], [m[0], m[1], ""]].find(function (p) { return String(likely(p[0], p[1], p[2])) === String(m); }) || m);
  };
  [["language"], ["script"], ["region"], ["variants"], ["baseName"], ["calendar", "ca"], ["caseFirst", "kf"], ["collation", "co"], ["firstDayOfWeek", "fw"], ["hourCycle", "hc"], ["numeric", "kn"], ["numberingSystem", "nu"]].forEach(function (p) {
    Object.defineProperty(LOCALE, p[0], { configurable: true, enumerable: true,
      get: Object.getOwnPropertyDescriptor({ get [p[0]]() { var x = loc(this, p[0]); return p[1] ? x.u[p[1]] : x[p[0]]; } }, p[0]).get });
  });
  LOCALE.getCalendars = function () { loc(this, "getCalendars"); var u = loc(this).u, d = localeData(this), c = d && d.dates.calendar || "gregory"; return u.ca ? [u.ca] : c !== "gregory" ? [c, "gregory"] : /^ja/.test(loc(this).baseName) ? ["gregory", "japanese"] : ["gregory"]; };
  LOCALE.getCollations = function () { loc(this, "getCollations"); var u = loc(this).u; return u.co ? [u.co] : ["emoji", "eor"]; };
  LOCALE.getHourCycles = function () { loc(this, "getHourCycles"); var u = loc(this).u, d = localeData(this); return [u.hc || (d ? d.dates.hourCycle : "h12")]; };
  LOCALE.getNumberingSystems = function () { loc(this, "getNumberingSystems"); var u = loc(this).u, d = localeData(this); return [u.nu || (d ? d.numbers.nu : "latn")]; };
  LOCALE.getTimeZones = function () { loc(this, "getTimeZones"); var x = loc(this); return x.region ? Array.from(native.zones(x.region)).sort() : undefined; };
  LOCALE.getTextInfo = function () { loc(this, "getTextInfo"); var d = localeData(this); return { direction: d && d.info.dir || "ltr" }; };
  LOCALE.getWeekInfo = function () { loc(this, "getWeekInfo");
    var d = localeData(this), w = d && d.info.week, fw = WEEKDAYS.indexOf(loc(this).u.fw);
    return { firstDay: fw >= 0 ? fw + 1 : w ? w.firstDay : 7, weekend: w ? w.weekend.slice() : [6, 7] };
  };
  // (as methods: they aren't constructors)
  Object.getOwnPropertyNames(LOCALE).forEach(function (k) {
    var f = Object.getOwnPropertyDescriptor(LOCALE, k).value;
    if (f) LOCALE[k] = { [k]() { return f.call(this); } }[k];
  });
  methods(Locale, "Locale", 1, LOCALE);

  function DisplayNames(locales, options) {
    if (!new.target) throw new TypeError("Constructor Intl.DisplayNames requires 'new'");
    var list = canon(locales);
    owner = "Intl.DisplayNames";
    if (options === undefined) throw new TypeError("invalid_argument");
    var o = strict(options), q = slots(this);
    matcher(o);
    var res = resolve(list), r = q.r = { __proto__: null, locale: res.locale };
    q.C = DisplayNames;
    q.d = res.data;
    r.style = opt(o, "style", ["narrow", "short", "long"], "long");
    r.type = opt(o, "type", ["language", "region", "script", "currency", "calendar", "dateTimeField"]);
    if (r.type === undefined) throw new TypeError("invalid_argument");
    r.fallback = opt(o, "fallback", ["code", "none"], "code");
    var ld = opt(o, "languageDisplay", ["dialect", "standard"], "dialect");
    if (r.type === "language") r.languageDisplay = ld;
  }
  // What each type's codes look like.
  var CODES = { region: /^([a-z]{2}|\d{3})$/i, script: /^[a-z]{4}$/i, currency: /^[a-z]{3}$/i, calendar: /^[a-z0-9]{3,8}(-[a-z0-9]{3,8})*$/i,
    dateTimeField: /^(era|year|quarter|month|weekOfYear|weekday|day|dayPeriod|hour|minute|second|timeZoneName)$/, language: /^([a-z]{2,3}|[a-z]{5,8})(-[a-z]{4})?(-([a-z]{2}|\d{3}))?(-([a-z0-9]{5,8}|\d[a-z0-9]{3}))*$/i };
  function nameOf(q, code) {
    code = text(code);
    var t = q.r.type, names = q.d.names, v;
    if (!CODES[t].test(code)) throw new RangeError("invalid_argument");
    if (t === "language") {
      var c = canonTag(code);
      if (q.r.languageDisplay === "dialect") v = names.language[c];
      if (v === undefined) {
        var p = parse(c), base = names.language[p.lang];
        if (base !== undefined && p.region && names.region[p.region]) v = base + " (" + names.region[p.region] + ")";
        else if (base !== undefined && !p.region && !p.script) v = base;
      }
    } else if (t === "region") v = names.region[code.toUpperCase()];
    else if (t === "script") v = names.script[code[0].toUpperCase() + code.slice(1).toLowerCase()];
    else if (t === "currency") v = names.currency[code.toUpperCase()];
    else if (t === "calendar") v = names.calendar[code.toLowerCase()];
    else v = names.dateTimeField[q.r.style][code];
    return v !== undefined ? v : q.r.fallback === "code" ? (t === "region" || t === "currency" ? code.toUpperCase() : code) : undefined;
  }
  methods(DisplayNames, "DisplayNames", 2, {
    resolvedOptions() { return copy(brand(this, DisplayNames, "Intl.DisplayNames.prototype.resolvedOptions").r); },
    of(code) { return nameOf(brand(this, DisplayNames, "Intl.DisplayNames.prototype.of"), code); }
  });

  // -------------------------------------------------------- durations --
  var DUNITS = ["years", "months", "weeks", "days", "hours", "minutes", "seconds", "milliseconds", "microseconds", "nanoseconds"];
  var DWORDS = ["long", "short", "narrow"];
  function DurationFormat() {
    if (!new.target) throw new TypeError("Constructor Intl.DurationFormat requires 'new'");
    var list = canon(arguments[0]);
    owner = "Intl.DurationFormat";
    var o = strict(arguments[1]), q = slots(this);
    matcher(o);
    var res = resolve(list, { __proto__: null, nu: keyword(o, "numberingSystem") });
    q.C = DurationFormat;
    q.d = res.data;
    q.tag = parse(res.locale).base;
    var r = q.r = { __proto__: null, locale: res.locale, numberingSystem: res.u.nu || res.data.numbers.nu };
    r.style = opt(o, "style", DWORDS.concat("digital"), "short");
    var prev = "", base = r.style;
    DUNITS.forEach(function (u, i) {
      var styles = i < 4 ? DWORDS : i < 7 ? DWORDS.concat("numeric", "2-digit") : DWORDS.concat("numeric");
      var st = opt(o, u, styles), dd = "always", sub = i > 6, after = /^(numeric|2-digit|fractional)$/.test(prev);
      if (st === undefined) {
        if (base === "digital") { if (i < 4 || i > 6) dd = "auto"; st = i < 4 ? "short" : "numeric"; }
        else if (after) { if (i !== 5 && i !== 6) dd = "auto"; st = "numeric"; }
        else { dd = "auto"; st = base; }
      }
      if (st === "numeric" && sub) { st = "fractional"; dd = "auto"; }
      var disp = opt(o, u + "Display", ["auto", "always"], dd);
      if (disp === "always" && st === "fractional" || prev === "fractional" && st !== "fractional" || after && prev !== "fractional" && !/^(numeric|2-digit|fractional)$/.test(st)) throw new RangeError("Invalid object : #<Object>");
      if (after && (i === 5 || i === 6)) st = "2-digit";
      r[u] = st;
      r[u + "Display"] = disp;
      prev = st;
    });
    var fd = num(o, "fractionalDigits", 0, 9, undefined);
    if (fd !== undefined) r.fractionalDigits = fd;
  }
  function temporal(C, m) { return new C("Temporal error: " + m); }
  // duration reads one: an object's fields or an ISO 8601 string's.
  function duration(v) {
    var d = { __proto__: null }, any = false, sign = 0, T = v && typeof v === "object" ? native.temporal(v) : null;
    if (T && T[0] === "Duration") {
      DUNITS.forEach(function (u, i) { d[u] = T[4][i]; sign = sign || Math.sign(T[4][i]); });
      d.sign = sign;
      return d;
    }
    if (typeof v === "string") {
      var m = /^([+-\u2212]?)P(?:(\d+)Y)?(?:(\d+)M)?(?:(\d+)W)?(?:(\d+)D)?(?:T(?=\d)(?:(\d+)(?:[.,](\d{1,9}))?H)?(?:(\d+)(?:[.,](\d{1,9}))?M)?(?:(\d+)(?:[.,](\d{1,9}))?S)?)?$/i.exec(v);
      if (!m || !/\d/.test(v) || m[7] !== undefined && (m[8] || m[10]) || m[9] !== undefined && m[10]) throw temporal(RangeError, "Invalid duration designator.");
      var ns = 0n;
      [[7, 3600n], [9, 60n], [11, 1n]].forEach(function (p) { if (m[p[0]]) ns += BigInt(m[p[0]].padEnd(9, "0")) * p[1]; });
      var g1 = m[1] && m[1] !== "+" ? -1 : 1;
      [m[2], m[3], m[4], m[5], m[6], m[8], m[10]].forEach(function (x, i) { d[DUNITS[i]] = Number(x || 0) * g1; });
      if (m[7]) { d.minutes = Number(ns / 60000000000n) * g1; ns %= 60000000000n; }
      if (m[7] || m[9]) { d.seconds = Number(ns / 1000000000n) * g1; ns %= 1000000000n; }
      d.milliseconds = Number(ns / 1000000n) * g1; d.microseconds = Number(ns / 1000n % 1000n) * g1; d.nanoseconds = Number(ns % 1000n) * g1;
    } else if (v === null || typeof v !== "object" && typeof v !== "function") throw temporal(TypeError, "Duration argument must be Duration or string.");
    else {
      DUNITS.slice().sort().forEach(function (u) {
        var x = v[u];
        if (x === undefined) return;
        any = true;
        x = Number(x);
        if (!Number.isInteger(x)) throw temporal(RangeError, "Expected finite integer.");
        d[u] = x + 0;
      });
      if (!any) throw temporal(TypeError, "Did not provide any valid Duration fields.");
    }
    var bad = false, secs = 0n;
    DUNITS.forEach(function (u, i) {
      var x = d[u] = d[u] || 0, g1 = Math.sign(x);
      if (g1 && sign && g1 !== sign || i < 3 && Math.abs(x) >= 4294967296) bad = true;
      sign = sign || g1;
      if (i > 2) secs += BigInt(x) * [86400000000000n, 3600000000000n, 60000000000n, 1000000000n, 1000000n, 1000n, 1n][i - 3];
    });
    if (secs < 0n) secs = -secs;
    if (bad || secs >= 9007199254740992000000000n) throw temporal(RangeError, "Duration was not valid.");
    d.sign = sign;
    return d;
  }
  // fraction: a unit's value with the smaller ones as its fraction, an
  // exact decimal.
  function fraction(d, i) {
    var ns = 0n, w = [1000000000n, 1000000n, 1000n, 1n];
    for (var k = i; k < 10; k++) ns += BigInt(d[DUNITS[k]]) * w[k - 6];
    var neg = ns < 0n, t = String(neg ? -ns : ns).padStart(10, "0"), at = [9, 6, 3][i - 6];
    return (neg ? "-" : "") + t.slice(0, t.length - at) + "." + t.slice(t.length - at);
  }
  function timeSep(D) {
    var t = D.patterns["timeStyle=medium"].t, i = t.findIndex(function (k) { return k[0] === "mm"; });
    return t[i - 1] === "." ? "." : ":";
  }
  function durationParts(q, v) {
    var r = q.r, d = duration(v), groups = [], signed = d.sign < 0, clock = null, D = q.d;
    for (var i = 0; i < 10; i++) {
      var u = DUNITS[i], st = r[u], unit = u.slice(0, -1), val = d[u], no = { __proto__: null, numberingSystem: r.numberingSystem }, last = false;
      if (st === "fractional") break;
      if (i > 5 && i < 9 && r[DUNITS[i + 1]] === "fractional") {
        val = fraction(d, i);
        last = true;
        no.maximumFractionDigits = r.fractionalDigits === undefined ? 9 : r.fractionalDigits;
        no.minimumFractionDigits = r.fractionalDigits === undefined ? 0 : r.fractionalDigits;
        no.roundingMode = "trunc";
      }
      var zero = Number(val) === 0;
      var need = u === "minutes" && clock && (r.secondsDisplay === "always" || d.seconds || d.milliseconds || d.microseconds || d.nanoseconds);
      if (!zero || r[u + "Display"] === "always" || need) {
        // Only the first shown has the duration's sign.
        if (signed) { if (zero) val = "-0"; signed = false; } else no.signDisplay = "never";
        var isClock = st === "numeric" || st === "2-digit";
        if (isClock) { no.useGrouping = false; if (st === "2-digit") no.minimumIntegerDigits = 2; }
        else { no.style = "unit"; no.unit = unit; no.unitDisplay = st; }
        var ps = new NumberFormat(q.tag, no).formatToParts(val).map(function (p) { return { type: p.type, value: p.value, unit: unit }; });
        if (clock) { clock.push({ type: "literal", value: timeSep(D.dates) }); clock.push.apply(clock, ps); }
        else {
          groups.push(ps);
          if (isClock) clock = ps;
        }
      }
      if (last) break;
    }
    var ls = r.style === "digital" ? "short" : r.style;
    var out = [], k = 0;
    new ListFormat(r.locale, { type: "unit", style: ls }).formatToParts(groups.map(String)).forEach(function (p) {
      if (p.type === "element") out = out.concat(groups[k++]);
      else out.push({ type: "literal", value: p.value });
    });
    return out;
  }
  methods(DurationFormat, "DurationFormat", 0, {
    resolvedOptions() {
      var o = copy(brand(this, DurationFormat, "Intl.DurationFormat.prototype.resolvedOptions").r);
      DUNITS.forEach(function (u) { if (o[u] === "fractional") o[u] = "numeric"; });
      return o;
    },
    format(durationLike) { return join(durationParts(brand(this, DurationFormat, "Intl.DurationFormat.prototype.format"), durationLike)); },
    formatToParts(durationLike) { return durationParts(brand(this, DurationFormat, "Intl.DurationFormat.prototype.formatToParts"), durationLike); }
  });

  var Intl = {};
  var ctors = [["DateTimeFormat", DateTimeFormat], ["NumberFormat", NumberFormat], ["Collator", Collator], ["PluralRules", PluralRules],
    ["RelativeTimeFormat", RelativeTimeFormat], ["ListFormat", ListFormat], ["Locale", Locale], ["DisplayNames", DisplayNames], ["Segmenter", Segmenter], ["DurationFormat", DurationFormat]];
  def(Intl, "getCanonicalLocales", { getCanonicalLocales(locales) { return canon(locales); } }.getCanonicalLocales);
  def(Intl, "supportedValuesOf", { supportedValuesOf(key) {
    var k = text(key);
    var en = data("en-US");
    if (k === "timeZone") return Array.from(native.zones(""));
    if (k === "calendar") return CALENDARS.slice();
    if (k === "numberingSystem") return Object.keys(NUMS);
    if (k === "currency") return Object.keys(en.numbers.currencies).sort();
    if (k === "unit") return UNITS.slice();
    if (k === "collation") return ["compat", "emoji", "eor", "phonebk", "pinyin", "searchjl", "stroke", "trad", "unihan", "zhuyin"];
    throw new RangeError("Invalid key : " + k);
  } }.supportedValuesOf);
  ctors.forEach(function (p) { def(Intl, p[0], p[1]); });
  Object.defineProperty(Intl, Symbol.toStringTag, { value: "Intl", configurable: true });
  def(g, "Intl", Intl);

  // The built-ins' locale methods, through it.
  var getTime = Date.prototype.getTime;
  function localDate(d, l, o, required, defaults) {
    var t = getTime.call(d);
    if (isNaN(t)) return "Invalid Date";
    var f = plainly(defaults, l, o, function () { return make(l, o, required, defaults); }), h = handle(f, t);
    return join(render(f, h.t, h.at));
  }
  native.temporalLocale(function (x, l, o) {
    var t = native.temporal(x), k = KINDS[t[0]];
    if (t[0] === "Duration") return new DurationFormat(l, o).format(x);
    if (t[0] === "ZonedDateTime") {
      var f = make(l, o, "any", "zoned", t[3]);
      if (t[2] !== "iso8601" && t[2] !== $(f).r.calendar) throw new RangeError("Mismatched calendars.");
      return join(render(f, $(f).t, fields(t[1], $(f).r.timeZone, $(f).r.calendar)));
    }
    var required = !k || t[0] === "PlainDateTime" ? "any" : t[0] === "PlainTime" ? "time" : "date";
    var df = make(l, o, required, required === "any" ? "all" : required), h = handle(df, x);
    return join(render(df, h.t, h.at));
  });
  def(Date.prototype, "toLocaleDateString", { toLocaleDateString() { return localDate(this, arguments[0], arguments[1], "date", "date"); } }.toLocaleDateString);
  def(Date.prototype, "toLocaleTimeString", { toLocaleTimeString() { return localDate(this, arguments[0], arguments[1], "time", "time"); } }.toLocaleTimeString);
  def(Date.prototype, "toLocaleString", { toLocaleString() { return localDate(this, arguments[0], arguments[1], "any", "all"); } }.toLocaleString);
  // Casing, where a language's differs from Unicode's own: Turkish's and
  // Azeri's dotless i, Lithuanian's dots kept, Greek capitals' accents.
  // (beside: none of the marks is above the letter, or a letter itself)
  function beside(marks) { return Array.from(marks).every(function (m) { var k = native.combining(m); return k !== 0 && k !== 230; }); }
  ["toLocaleLowerCase", "toLocaleUpperCase"].forEach(function (name, up) {
    var plainCase = String.prototype[up ? "toUpperCase" : "toLowerCase"];
    def(String.prototype, name, { [name]: function () {
      var l = arguments[0];
      if (this === null || this === undefined) throw new TypeError("String.prototype." + name + " called on null or undefined");
      var t = String(this), lang = canon(l === undefined ? undefined : l)[0];
      lang = lang === undefined ? USER[0] || "en" : lang;
      lang = lang.split("-")[0];
      if (lang === "tr" || lang === "az") {
        if (up) return plainCase.call(t.replace(/i/g, "\u0130"));
        t = t.replace(/I(\p{M}*?)\u0307/gu, function (all, mid) { return beside(mid) ? "i" + mid : all; });
        return plainCase.call(t.replace(/\u0130/g, "i").replace(/I/g, "\u0131"));
      }
      if (lang === "lt") {
        if (up) return plainCase.call(t.replace(/(\p{Soft_Dotted})(\p{M}*?)\u0307/gu, function (all, c, mid) { return beside(mid) ? c + mid : all; }));
        return plainCase.call(t.replace(/[\u00cc\u00cd\u0128]/g, function (c) { return "i\u0307" + { "\u00cc": "\u0300", "\u00cd": "\u0301", "\u0128": "\u0303" }[c]; })
          .replace(/([IJ\u012e])(\p{M}+)/gu, function (all, c, marks) {
            var above = Array.from(marks).find(function (m) { var k = native.combining(m); return k === 0 || k === 230; });
            return above && native.combining(above) === 230 ? c + "\u0307" + marks : all;
          }));
      }
      if (lang === "el" && up) {
        return plainCase.call(t.normalize("NFD").replace(/([\u03b1-\u03c9\u0391-\u03a9])([\u0300\u0301\u0313\u0314\u0342\u0345]*)(\u0308?)[\u0300\u0301\u0313\u0314\u0342\u0345]*/g, "$1$3").normalize("NFC"));
      }
      return plainCase.call(t);
    } }[name]);
  });
  // plainly is a formatter without options, kept: for a locale there are
  // no more than a few of.
  var KEPT = new Map();
  function plainly(name, l, o, make) {
    if (o !== undefined || l !== undefined && typeof l !== "string") return make();
    name += "/" + l;
    var f = KEPT.get(name);
    if (!f) {
      if (KEPT.size > 50) KEPT.clear();
      KEPT.set(name, f = make());
    }
    return f;
  }
  function localNumber(v, l, o) {
    var f = plainly("n", l, o, function () { return new NumberFormat(l, o); });
    return formatNumber(f, $(f), v);
  }
  var numberValue = Number.prototype.valueOf, bigintValue = BigInt.prototype.valueOf;
  function valueOf(f, v, C) {
    try { return f.call(v); } catch (e) { throw new TypeError(C + ".prototype.toLocaleString requires that 'this' be a " + C); }
  }
  def(Number.prototype, "toLocaleString", { toLocaleString() { return localNumber(valueOf(numberValue, this, "Number"), arguments[0], arguments[1]); } }.toLocaleString);
  def(BigInt.prototype, "toLocaleString", { toLocaleString() { return localNumber(valueOf(bigintValue, this, "BigInt"), arguments[0], arguments[1]); } }.toLocaleString);
  def(String.prototype, "localeCompare", { localeCompare(that) {
    if (this === null || this === undefined) throw new TypeError("String.prototype.localeCompare called on null or undefined");
    var a = text(this), b = text(that), l = arguments[1], o = arguments[2];
    return $(plainly("c", l, o, function () { return new Collator(l, o); })).cmp(a, b);
  } }.localeCompare);
})(globalThis);
