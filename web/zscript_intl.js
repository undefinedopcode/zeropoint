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
  // is o's, made if it has none; $(o) is one of Intl's, and throws for
  // anything else.
  class Slots extends (function (o) { return o; }) {
    #s = {};
    static has(o) { return o !== null && (typeof o === "object" || typeof o === "function") && #s in o; }
    static of(o) { return o.#s; }
  }
  var isIntl = Slots.has;
  function slots(o) { if (!isIntl(o)) new Slots(o); return Slots.of(o); }
  function $(o) {
    if (!isIntl(o)) throw new TypeError("Method called on incompatible receiver " + String(o));
    return Slots.of(o);
  }
  function def(o, name, v) {
    Object.defineProperty(o, name, { value: v, writable: true, configurable: true, enumerable: false });
  }
  var ALIASES = { iw: "he", in: "id", ji: "yi", jw: "jv", mo: "ro", tl: "fil" };
  function canonTag(x) {
    if (!/^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$/.test(x)) throw new RangeError("Invalid language tag: " + x);
    var p = x.toLowerCase().split("-"), ext = false;
    if (ALIASES[p[0]]) p[0] = ALIASES[p[0]];
    for (var i = 1; i < p.length; i++) {
      if (p[i].length === 1) ext = true;
      if (ext) continue;
      if (p[i].length === 2 && /^[a-z]+$/.test(p[i])) p[i] = p[i].toUpperCase();
      else if (p[i].length === 4 && /^[a-z]+$/.test(p[i])) p[i] = p[i][0].toUpperCase() + p[i].slice(1);
    }
    return p.join("-");
  }
  function canon(l) {
    if (l === undefined) return [];
    var list = typeof l === "string" || l instanceof Locale ? [l] : Array.prototype.slice.call(l);
    return list.map(function (x) { return canonTag(String(x instanceof Locale ? x.toString() : x)); });
  }
  // parse: a tag's language, script, region and -u- keywords.
  function parse(tag) {
    var p = tag.split("-"), t = { lang: p[0], script: "", region: "", u: {} }, i = 1;
    if (p[i] && p[i].length === 4) t.script = p[i++];
    if (p[i] && (p[i].length === 2 || /^\d{3}$/.test(p[i]))) t.region = p[i++];
    var u = p.indexOf("u");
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
      var d = DATA[loc] = {}, got = {};
      ["info", "dates", "ranges", "numbers", "relative", "lists", "names"].forEach(function (k) {
        Object.defineProperty(d, k, { get: function () {
          if (!(k in got)) got[k] = JSON.parse(native.data(loc, k) || "null");
          return got[k];
        } });
      });
    }
    return DATA[loc];
  }
  // resolve: the locale asked for (the first we have), or the user's, or
  // en-US: {locale (as asked, less extensions), data, u (its keywords)}.
  function resolve(locales) {
    var list = canon(locales), d;
    for (var i = 0; i < list.length; i++) {
      if ((d = dataLocale(list[i]))) { var t = parse(list[i]); return { locale: t.base, data: data(d), u: t.u }; }
    }
    for (i = 0; i < USER.length; i++) {
      try { if ((d = dataLocale(canonTag(USER[i])))) return { locale: parse(canonTag(USER[i])).base, data: data(d), u: {} }; } catch (e) {}
    }
    return { locale: "en-US", data: data("en-US"), u: {} };
  }
  function supported(l) { return canon(l).filter(function (x) { return dataLocale(x) !== ""; }); }
  var owner = "Intl"; // (the constructor reading options, for their messages)
  function opt(o, k, allowed, d) {
    var v = o && o[k] !== undefined ? o[k] : undefined;
    if (v === undefined) return d;
    if (typeof d === "boolean") return Boolean(v);
    v = String(v);
    if (allowed && allowed.indexOf(v) < 0) throw new RangeError("Value " + v + " out of range for " + owner + " options property " + k);
    return v;
  }
  function num(o, k, lo, hi, d) {
    var v = o && o[k] !== undefined ? Number(o[k]) : d;
    if (v === undefined) return undefined;
    if (isNaN(v) || v < lo || v > hi) throw new RangeError(k + " value is out of range.");
    return Math.floor(v);
  }
  function join(parts) { return parts.map(function (p) { return p.value; }).join(""); }
  function pad(n, w) { n = String(n); while (n.length < w) n = "0" + n; return n; }
  // localDigits: ASCII digits in s as the numbering system's.
  function localDigits(s, digits) {
    if (!digits || digits[0] === "0") return s;
    return String(s).replace(/[0-9]/g, function (c) { return digits[c.charCodeAt(0) - 48]; });
  }
  function digitsFor(res) {
    var nu = res.u.nu;
    return nu === "latn" ? null : res.data.numbers.digits;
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
  function million(o) { return o.i !== 0 && o.i % 1000000 === 0 && o.v === 0; }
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
  function NumberFormat(locales, o) {
    owner = "Intl.NumberFormat";
    if (!(this instanceof NumberFormat)) return new NumberFormat(locales, o);
    var res = resolve(locales), N = res.data.numbers;
    o = o || {};
    slots(this).d = res.data; slots(this).digits = digitsFor(res);
    slots(this).plural = pluralRule(res.locale, "cardinal");
    var r = slots(this).r = { locale: res.locale, numberingSystem: res.u.nu === "latn" ? "latn" : N.nu };
    r.style = opt(o, "style", ["decimal", "percent", "currency", "unit"], "decimal");
    var curD = 0;
    if (r.style === "currency") {
      if (!o.currency) throw new TypeError("Currency code is required with currency style.");
      r.currency = String(o.currency).toUpperCase();
      if (!/^[A-Z]{3}$/.test(r.currency)) throw new RangeError("Invalid currency code : " + o.currency);
      r.currencyDisplay = opt(o, "currencyDisplay", ["symbol", "narrowSymbol", "code", "name"], "symbol");
      r.currencySign = opt(o, "currencySign", ["standard", "accounting"], "standard");
      var c = N.currencies[r.currency];
      curD = c ? c.d : 2;
    }
    if (r.style === "unit") {
      if (!o.unit) throw new TypeError("Unit is required with unit style.");
      r.unit = String(o.unit);
      r.unitDisplay = opt(o, "unitDisplay", ["short", "narrow", "long"], "short");
    }
    if (r.style === "unit" && !r.unit.split("-per-").every(function (u, i, a) { return a.length < 3 && UNITS.indexOf(u) >= 0; })) throw new RangeError("Invalid unit argument for Intl.NumberFormat() '" + r.unit + "'");
    r.notation = opt(o, "notation", ["standard", "scientific", "engineering", "compact"], "standard");
    if (r.notation === "compact") r.compactDisplay = opt(o, "compactDisplay", ["short", "long"], "short");
    r.minimumIntegerDigits = num(o, "minimumIntegerDigits", 1, 21, 1);
    var minF = o.minimumFractionDigits, maxF = o.maximumFractionDigits, minS = o.minimumSignificantDigits, maxS = o.maximumSignificantDigits;
    var inc = num(o, "roundingIncrement", 1, 5000, 1);
    if (INCREMENTS.indexOf(inc) < 0) throw new RangeError("roundingIncrement value is out of range.");
    var mode = opt(o, "roundingMode", ["ceil", "floor", "expand", "trunc", "halfCeil", "halfFloor", "halfExpand", "halfTrunc", "halfEven"], "halfExpand");
    var priority = opt(o, "roundingPriority", ["auto", "morePrecision", "lessPrecision"], "auto");
    var zeros = opt(o, "trailingZeroDisplay", ["auto", "stripIfInteger"], "auto");
    var isCur = r.style === "currency" && r.notation === "standard";
    var defMin = isCur ? curD : 0, defMax = isCur ? curD : r.style === "percent" ? 0 : 3;
    var hasS = minS !== undefined || maxS !== undefined, hasF = minF !== undefined || maxF !== undefined;
    var needS = true, needF = true;
    if (priority === "auto") { needS = hasS; if (needS || !hasF && r.notation === "compact") needF = false; }
    if (needS && hasS) {
      r.minimumSignificantDigits = num(o, "minimumSignificantDigits", 1, 21, 1);
      r.maximumSignificantDigits = num(o, "maximumSignificantDigits", r.minimumSignificantDigits, 21, 21);
    } else if (needS) { r.minimumSignificantDigits = 1; r.maximumSignificantDigits = 21; }
    if (needF && hasF) {
      minF = num(o, "minimumFractionDigits", 0, 100, undefined);
      maxF = num(o, "maximumFractionDigits", 0, 100, undefined);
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
    }
    if (inc !== 1) {
      if (priority !== "auto" || needS) throw new TypeError("RoundingType is not fractionDigits");
      if (r.minimumFractionDigits !== r.maximumFractionDigits) throw new RangeError("maximumFractionDigits value is out of range.");
    }
    var ug = o.useGrouping;
    var ugDef = r.notation === "compact" ? "min2" : "auto";
    if (ug === undefined || ug === "true" || ug === "false") r.useGrouping = ugDef;
    else if (ug === true) r.useGrouping = "always";
    else if (!ug) r.useGrouping = false;
    else r.useGrouping = opt(o, "useGrouping", ["min2", "auto", "always"], ugDef);
    r.signDisplay = opt(o, "signDisplay", ["auto", "never", "always", "exceptZero", "negative"], "auto");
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
  NumberFormat.prototype.formatToParts = function (x) { return numberParts(this, decimal(x)); };
  // numberParts: x formatted; approx gives it an approximately sign.
  function numberParts(self, x, approx, plural) {
    var r = $(self).r, N = $(self).d.numbers, D = $(self).digits;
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
  NumberFormat.prototype.resolvedOptions = function () {
    var r = $(this).r, o = {};
    NUMBER_ORDER.forEach(function (k) { if (r[k] !== undefined) o[k] = r[k]; });
    return o;
  };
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
    var sep = $(f).d.numbers.range || "\u2013";
    var digit = function (t) { return /^(integer|fraction|group|decimal)$/.test(t.type); };
    if (!(p.every(digit) && q.every(digit)) && sep.trim() === sep) sep = " " + sep + " ";
    return src(head, "shared").concat(src(p, "startRange"), [{ type: "literal", value: sep, source: "shared" }], src(q, "endRange"), src(tail, "shared"));
  }
  NumberFormat.prototype.formatRange = function (a, b) { return join(rangeParts(this, a, b)); };
  NumberFormat.prototype.formatRangeToParts = function (a, b) { return rangeParts(this, a, b); };
  var formats = new WeakMap(); // (formatters' bound format functions)
  Object.defineProperty(NumberFormat.prototype, "format", {
    configurable: true,
    get: Object.getOwnPropertyDescriptor({ get format() {
      var f = this;
      if (!f || typeof f !== "object" || !isIntl(f) || !(f instanceof NumberFormat)) throw new TypeError("Method get Intl.NumberFormat.prototype.format called on incompatible receiver " + String(f));
      // (the same function each time, as the spec's [[BoundFormat]])
      if (!formats.has(f)) formats.set(f, (x) => join(f.formatToParts(x)));
      return formats.get(f);
    } }, "format").get
  });
  def(NumberFormat, "supportedLocalesOf", supported);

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
    var q = {}, need = true;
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
    if (!(this instanceof DateTimeFormat)) return new DateTimeFormat(arguments[0], arguments[1]);
    setup(this, arguments[0], arguments[1], "any", "date");
  }
  // make is a DateTimeFormat for a toLocaleString: what it needs, its
  // defaults, and a ZonedDateTime's zone.
  function make(locales, o, required, defaults, zone) {
    return setup(Object.create(DateTimeFormat.prototype), locales, o, required, defaults, zone);
  }
  function setup(f, locales, o, required, defaults, forZone) {
    owner = "Intl.DateTimeFormat";
    var res = resolve(locales), D = res.data.dates;
    if (o === null) throw new TypeError("Cannot convert undefined or null to object");
    o = o === undefined ? {} : Object(o);
    var h12 = o.hour12 !== undefined ? Boolean(o.hour12) : undefined;
    var hc = opt(o, "hourCycle", ["h11", "h12", "h23", "h24"]) || res.u.hc;
    if (o.timeZone !== undefined && forZone) throw new TypeError("Invalid option : timeZone");
    var zone = o.timeZone === undefined ? forZone || "" : String(o.timeZone);
    var info = tz(0, offsetZone(zone));
    if (!info) throw new RangeError("Invalid time zone specified: " + zone);
    if (/^(GMT|Etc\/UTC|Etc\/GMT)$/.test(info[8])) info[8] = "UTC";
    slots(f).d = res.data; slots(f).digits = digitsFor(res);
    // Thai dates count years from the Buddha (as Chrome's do).
    var cal = res.u.ca === "gregory" || !D.calendar ? "gregory" : D.calendar;
    slots(f).yoff = cal === "buddhist" ? 543 : 0;
    var r = slots(f).r = { locale: res.locale, calendar: cal, numberingSystem: res.u.nu === "latn" ? "latn" : res.data.numbers.nu, timeZone: info[8] };
    var vals = { weekday: ["narrow", "short", "long"], era: ["narrow", "short", "long"], year: ["numeric", "2-digit"],
      month: ["numeric", "2-digit", "narrow", "short", "long"], day: ["numeric", "2-digit"], dayPeriod: ["narrow", "short", "long"],
      hour: ["numeric", "2-digit"], minute: ["numeric", "2-digit"], second: ["numeric", "2-digit"] }, w = {};
    for (var k in vals) { var v = opt(o, k, vals[k]); if (v !== undefined) w[k] = v; }
    var fsd = num(o, "fractionalSecondDigits", 1, 3, undefined);
    if (fsd !== undefined) w.fractionalSecondDigits = fsd;
    var tzn = opt(o, "timeZoneName", ["short", "long", "shortOffset", "longOffset", "shortGeneric", "longGeneric"]);
    if (tzn) w.timeZoneName = tzn;
    var ds = opt(o, "dateStyle", ["full", "long", "medium", "short"]);
    var ts = opt(o, "timeStyle", ["full", "long", "medium", "short"]);
    var set = FIELDS.concat(["timeZoneName"]).filter(function (k) { return w[k] !== undefined; });
    if ((ds || ts) && set.length) throw new TypeError("Can't set option " + set[0] + " when " + (ds ? "dateStyle" : "timeStyle") + " is used");
    if (ts && required === "date" || ds && required === "time") throw new TypeError("Invalid option : " + (ts ? "timeStyle" : "dateStyle"));
    // The hour cycle: asked for, the locale's (-u-hc-), or its default.
    var dflt = D.hourCycle, defaultH12 = dflt === "h11" || dflt === "h12";
    if (h12 !== undefined) hc = h12 ? (dflt === "h11" ? "h11" : "h12") : (dflt === "h24" ? "h24" : "h23");
    slots(f).hc = hc = hc || dflt;
    // The pattern: Chrome's for these options, else its date and its
    // time patterns joined.
    slots(f).h12 = (hc === "h11" || hc === "h12") !== defaultH12 ? !defaultH12 : undefined;
    var q = ds || ts ? { dateStyle: ds, timeStyle: ts } : choose(w, required, defaults);
    slots(f).w = w;
    slots(f).instant = defaults === "date" && !ds && !ts ? choose(w, "any", "all") : q;
    if (q.hour !== undefined || ts) { r.hourCycle = hc; r.hour12 = hc === "h11" || hc === "h12"; }
    if (!ds && !ts) FIELDS.concat(["timeZoneName"]).forEach(function (k) { if (q[k] !== undefined) r[k] = q[k]; });
    if (ds) r.dateStyle = ds;
    if (ts) r.timeStyle = ts;
    slots(f).q = cycled(f, q);
    slots(f).t = pattern(D, $(f).q);
    return f;
  }
  // cycled is q with the hour cycle its pattern goes by, if it isn't the
  // locale's.
  function cycled(f, q) {
    var x = {};
    KEY_ORDER.forEach(function (k) { if (q[k] !== undefined) x[k] = q[k]; });
    if ($(f).h12 !== undefined && (q.hour !== undefined || q.timeStyle)) x.hour12 = $(f).h12;
    return x;
  }
  // shown is the fields a pattern shows, as options.
  var TOKENS = { E: ["weekday"], c: ["weekday"], G: ["era"], y: ["year", "numeric"], yy: ["year", "2-digit"], M: ["month", "numeric"], MM: ["month", "2-digit"], MMM: ["month"], LLL: ["month"],
    d: ["day", "numeric"], dd: ["day", "2-digit"], h: ["hour", "numeric"], hh: ["hour", "2-digit"], H: ["hour", "numeric"], HH: ["hour", "2-digit"], m: ["minute", "numeric"], mm: ["minute", "2-digit"],
    s: ["second", "numeric"], ss: ["second", "2-digit"], S: ["fractionalSecondDigits"], B: ["dayPeriod"] };
  function shown(tmpl, fields) {
    var q = {};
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
    var plans = $(f).plans || (slots(f).plans = {});
    if (plans[kind]) return plans[kind];
    var r = $(f).r, D = $(f).d.dates, k = KINDS[kind], q;
    if (kind === "Instant") q = $(f).instant;
    else if (r.dateStyle || r.timeStyle) {
      if (kind === "PlainTime" ? !r.timeStyle : kind !== "PlainDateTime" && !r.dateStyle) q = null;
      else if (kind === "PlainDate") q = { dateStyle: r.dateStyle };
      else if (kind === "PlainTime" || kind === "PlainDateTime") {
        q = { timeStyle: r.timeStyle };
        if (/^(full|long)$/.test(r.timeStyle)) q = shown(pattern(D, cycled(f, q)), CLOCK_FIELDS);
        if (kind === "PlainDateTime" && r.dateStyle) {
          var x = cycled(f, q), d = pattern(D, { dateStyle: r.dateStyle });
          return plans[kind] = { q: Object.assign({ dateStyle: r.dateStyle }, x), t: r.timeStyle ? glued(D, r.dateStyle, d, pattern(D, x)) : d };
        }
      } else q = shown(pattern(D, { dateStyle: r.dateStyle }), k.show);
    } else q = choose($(f).w, k.required, k.defaults, true);
    if (!q) throw new TypeError("Invalid argument for Temporal." + kind + ": the format has none of its fields");
    q = cycled(f, q);
    return plans[kind] = { q: q, t: pattern(D, q) };
  }
  // handle is HandleDateTimeValue: x's fields and how they show.
  function handle(f, x) {
    var T = x === undefined ? null : native.temporal(x);
    if (!T || T[0] === "Duration") return { q: $(f).q, t: $(f).t, at: fields(x, $(f).r.timeZone) };
    var kind = T[0], cal = T[2];
    if (kind === "ZonedDateTime") throw new TypeError("Temporal.ZonedDateTime not supported in DateTimeFormat methods. Use toLocaleString() instead.");
    if (cal && cal !== $(f).r.calendar && !(cal === "iso8601" && (kind === "PlainDate" || kind === "PlainDateTime")))
      throw new RangeError("Mismatched calendars.");
    var p = plan(f, kind);
    return { q: p.q, t: p.t, at: fields(T[1], kind === "Instant" ? $(f).r.timeZone : "UTC"), kind: kind };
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
      var q3 = Object.assign({}, q);
      if (q.minute) q3.minute = "2-digit";
      if (q.second) q3.second = "2-digit";
      if ((p = D.patterns[key(q3)])) return p.t;
    }
    if (q.hour12 !== undefined) {
      var q2 = Object.assign({}, q); delete q2.hour12;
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
    // Its date part, time part and zone, each as Chrome has it.
    var dq = {}, tq2 = {}, hasD = false, hasT = false;
    DATE_FIELDS.forEach(function (k) { if (q[k] !== undefined) { dq[k] = q[k]; hasD = true; } });
    if (q.dayPeriod !== undefined) { tq2.dayPeriod = q.dayPeriod; hasT = true; }
    ["hour", "minute", "second", "hour12"].forEach(function (k) { if (q[k] !== undefined) { tq2[k] = q[k]; hasT = hasT || k !== "hour12"; } });
    var d = hasD ? key(dq) === "era=" + dq.era ? [["G", dq.era]] : (D.patterns[key(dq)] || D.patterns[key(withoutEra(dq))] || { t: [] }).t : null;
    if (d && !(d[0] && d[0][0] === "G" && d.length === 1) && dq.era && !D.patterns[key(dq)]) d = d.concat([" ", ["G", dq.era]]);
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
    var out = d && t ? glued(D, q.weekday || q.month === "long" ? "long" : q.month === "short" ? "medium" : "short", d, t) : d || t || [];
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
  function withoutEra(q) { var x = Object.assign({}, q); delete x.era; return x; }
  function withoutH12(q) { var x = Object.assign({}, q); delete x.hour12; return x; }
  function glued(D, style, d, t) {
    var gl = D.glue[style] || D.glue.short || { dateFirst: true, lit: ", " };
    return gl.dateFirst ? d.concat([gl.lit], t) : t.concat([gl.lit], d);
  }
  function fields(d, zone) {
    var t = d === undefined ? Date.now() : Number(d);
    if (!(Math.abs(t) <= 864e13)) throw new RangeError("Invalid time value");
    var x = tz(t, zone);
    return { y: x[0], mo: x[1], d: x[2], h: x[3], mi: x[4], s: x[5], wd: x[6], abbr: x[7], zone: x[8], off: x[9], ms: ((t % 1000) + 1000) % 1000 };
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
  DateTimeFormat.prototype.formatToParts = function (date) {
    if (!this || !isIntl(this) || !(this instanceof DateTimeFormat)) throw new TypeError("Method Intl.DateTimeFormat.prototype.formatToParts called on incompatible receiver " + String(this));
    var h = handle(this, date);
    return render(this, h.t, h.at);
  };
  function render(dtf, tmpl, t) {
    var r = $(dtf).r, D = $(dtf).d.dates, dg = $(dtf).digits, parts = [];
    function push(type, v) { parts.push({ type: type, value: String(v) }); }
    function n(v) { return localDigits(String(v), dg); }
    var hc = $(dtf).hc, yr = t.y + $(dtf).yoff;
    tmpl.forEach(function (tk) {
      if (typeof tk === "string") { parts.push({ type: "literal", value: tk }); return; }
      switch (tk[0]) {
        case "E": push("weekday", D.days[tk[1]][t.wd]); break;
        case "c": push("weekday", D.daysAlone[tk[1]][t.wd]); break;
        case "G": push("era", D.eras[tk[1]][yr > 0 ? 1 : 0]); break;
        case "y": push("year", n(yr > 0 ? yr : 1 - yr)); break;
        case "yy": push("year", n(pad(((yr % 100) + 100) % 100, 2))); break;
        case "M": push("month", n(t.mo)); break;
        case "MM": push("month", n(pad(t.mo, 2))); break;
        case "MMM": push("month", D.months[tk[1]][t.mo - 1]); break;
        case "LLL": push("month", D.monthsAlone[tk[1]][t.mo - 1]); break;
        case "d": push("day", n(t.d)); break;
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
  DateTimeFormat.prototype.resolvedOptions = function () {
    var o = Object.assign({}, $(this).r);
    if (o.hourCycle === undefined) { delete o.hourCycle; delete o.hour12; }
    return o;
  };
  // A range: within a year (or a month), as Chrome shows such ranges
  // for these options; otherwise both ends in full.
  function isClock(tk) { return typeof tk !== "string" && /^[hHmsSBa]/.test(tk[0]); }
  function without(q, ks) { var r = {}; for (var k in q) if (ks.indexOf(k) < 0) r[k] = q[k]; return r; }
  // rangeParts2 is the range from x to y, as fields q (whose pattern is
  // t), as ICU does it: by the largest field the ends differ in, the
  // pattern Chrome has for that; or both in full; or one, when they
  // differ in nothing that shows.
  function rangeParts2(f, q, t, x, y) {
    var D = $(f).d.dates, R = $(f).d.ranges, r12 = $(f).hc === "h12" || $(f).hc === "h11";
    var part = function (tm, at, s) { return render(f, tm, at).map(function (p) { p.source = s; return p; }); };
    var ends = function (tm) { return part(tm, x, "startRange").concat([{ type: "literal", value: tm.some(isClock) ? R.sep : D.rangeSep, source: "shared" }], part(tm, y, "endRange")); };
    var by = function (g) {
      return part(g[0], x, "shared").concat(part(g[1], x, "startRange"), [{ type: "literal", value: g[2], source: "shared" }], part(g[3], y, "endRange"), part(g[4], x, "shared"));
    };
    var LEVELS = [["y", x.y !== y.y], ["M", x.mo !== y.mo], ["d", x.d !== y.d], ["a", r12 && x.h < 12 !== y.h < 12], ["h", x.h !== y.h], ["m", x.mi !== y.mi], ["s", x.s !== y.s], ["S", x.ms !== y.ms]];
    var diff = LEVELS.findIndex(function (l) { return l[1]; });
    // The smallest field that shows.
    var ts = q.timeStyle, low = q.fractionalSecondDigits ? 7 : q.second || ts && ts !== "short" ? 6 : q.minute || ts ? 5 : q.hour ? 4 : q.dayPeriod ? 3
      : q.day || q.weekday || q.dateStyle ? 2 : q.month ? 1 : 0;
    if (diff < 0 || diff > low) return part(t, x, "shared");
    if (diff === 7 && Math.floor(x.ms / Math.pow(10, 3 - q.fractionalSecondDigits)) === Math.floor(y.ms / Math.pow(10, 3 - q.fractionalSecondDigits))) return part(t, x, "shared");
    var dq = without(q, CLOCK_FIELDS.concat(["timeStyle", "hour12", "timeZoneName"])), tq = without(q, DATE_FIELDS.concat(["dateStyle"]));
    var hasD = Object.keys(dq).length > 0, hasT = low > 2, g, name = LEVELS[diff][0];
    // By the whole of it, when Chrome's is known (minutes are two digits).
    if (hasD && hasT && (g = R[key(q.minute ? Object.assign({}, q, { minute: "2-digit" }) : q)])) {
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
      var more = {}, any = false;
      ["year", "month", "day"].forEach(function (k, i) { if (!q[k] && (!hasD || i >= diff)) { more[k] = "numeric"; any = true; } });
      if (!any) return ends(t);
      dq = Object.assign({}, dq, more);
      if (ts === "medium" || ts === "short") {
        tq = Object.assign({ hour: "numeric", minute: "2-digit" }, ts === "medium" ? { second: "2-digit" } : {}, q.hour12 === undefined ? {} : { hour12: q.hour12 });
      } else if (ts || q.fractionalSecondDigits) return ends(glued(D, "short", pattern(D, dq), t));
      if (r12 && tq.hour) tq.hour = "numeric";
      if (hasD) return ends(glued(D, "short", pattern(D, dq), pattern(D, tq)));
      return ends(pattern(D, Object.assign({}, dq, tq)));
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
  DateTimeFormat.prototype.formatRangeToParts = function (a, b) {
    if (a === undefined || b === undefined) throw new TypeError("startDate or endDate cannot be undefined");
    var X = handle(this, a), Y = handle(this, b), x = X.at, y = Y.at, q = X.q;
    if (X.kind !== Y.kind) throw new TypeError("Invalid argument: the two aren't of the same type");
    // (literals side by side are one)
    var out = [];
    rangeParts2(this, q, X.t, x, y).forEach(function (p) {
      var l = out[out.length - 1];
      if (l && l.type === "literal" && p.type === "literal" && l.source === p.source) l.value += p.value;
      else if (p.type !== "literal" || p.value) out.push(p);
    });
    return out;
  };
  DateTimeFormat.prototype.formatRange = function (a, b) { return join(this.formatRangeToParts(a, b)); };
  Object.defineProperty(DateTimeFormat.prototype, "format", {
    configurable: true,
    get: Object.getOwnPropertyDescriptor({ get format() {
      var f = this;
      if (!f || typeof f !== "object" || !isIntl(f) || !(f instanceof DateTimeFormat)) throw new TypeError("Method get Intl.DateTimeFormat.prototype.format called on incompatible receiver " + String(f));
      if (!formats.has(f)) formats.set(f, (d) => join(f.formatToParts(d)));
      return formats.get(f);
    } }, "format").get
  });
  def(DateTimeFormat, "supportedLocalesOf", supported);

  // ---------------------------------------------------- relative times --
  var RUNITS = ["year", "quarter", "month", "week", "day", "hour", "minute", "second"];
  function RelativeTimeFormat(locales, o) {
    owner = "Intl.RelativeTimeFormat";
    if (!(this instanceof RelativeTimeFormat)) throw new TypeError("Constructor Intl.RelativeTimeFormat requires 'new'");
    var res = resolve(locales);
    slots(this).d = res.data;
    slots(this).r = { locale: res.locale, numberingSystem: res.u.nu === "latn" ? "latn" : res.data.numbers.nu, style: opt(o, "style", ["long", "short", "narrow"], "long"), numeric: opt(o, "numeric", ["always", "auto"], "always") };
    slots(this).nf = new NumberFormat(res.locale + (res.u.nu ? "-u-nu-" + res.u.nu : ""));
    slots(this).plural = pluralRule(res.locale, "cardinal");
  }
  RelativeTimeFormat.prototype.formatToParts = function (v, unit) {
    v = Number(v);
    if (!isFinite(v)) throw new RangeError("Invalid value");
    unit = String(unit).replace(/s$/, "");
    if (RUNITS.indexOf(unit) < 0) throw new RangeError("Invalid unit argument for format() '" + unit + "'");
    var r = $(this).r, R = $(this).d.relative;
    if (r.numeric === "auto" && Math.floor(v) === v && Math.abs(v) <= 2 && !(v === 0 && 1 / v < 0)) {
      var s = R.auto[unit][r.style][String(v)];
      if (s) return [{ type: "literal", value: s }];
    }
    var past = v < 0 || (v === 0 && 1 / v < 0), a = Math.abs(v);
    var n = $(this).nf.formatToParts(a).map(function (p) { p.unit = unit; return p; });
    var d = rounded(decimal(a), $($(this).nf).r);
    var cat = $(this).plural(operands(d.int + (d.frac ? "." + d.frac : "")));
    var byCat = R.units[unit][r.style][past ? "past" : "future"];
    var t = byCat[cat] || byCat.other, out = [];
    t.forEach(function (tk) {
      if (typeof tk === "string") out.push({ type: "literal", value: tk });
      else if (tk[0] === "#") out = out.concat(n);
    });
    return out;
  };
  RelativeTimeFormat.prototype.format = function (v, unit) { return join(this.formatToParts(v, unit)); };
  RelativeTimeFormat.prototype.resolvedOptions = function () { return Object.assign({}, $(this).r); };
  def(RelativeTimeFormat, "supportedLocalesOf", supported);

  // ----------------------------------------------------------- plurals --
  function PluralRules(locales, o) {
    owner = "Intl.PluralRules";
    if (!(this instanceof PluralRules)) throw new TypeError("Constructor Intl.PluralRules requires 'new'");
    var res = resolve(locales);
    var type = opt(o, "type", ["cardinal", "ordinal"], "cardinal");
    slots(this).r = { locale: res.locale, type: type, minimumIntegerDigits: 1, minimumFractionDigits: num(o, "minimumFractionDigits", 0, 100, 0), maximumFractionDigits: num(o, "maximumFractionDigits", 0, 100, 3),
      roundingIncrement: 1, roundingMode: "halfExpand", roundingPriority: "auto", trailingZeroDisplay: "auto" };
    if ($(this).r.maximumFractionDigits < $(this).r.minimumFractionDigits) $(this).r.maximumFractionDigits = $(this).r.minimumFractionDigits;
    $(this).r.pluralCategories = (res.data.info.plurals[type] || ["other"]).slice();
    slots(this).rule = pluralRule(res.locale, type);
  }
  PluralRules.prototype.select = function (n) {
    n = Number(n);
    if (!isFinite(n)) return "other";
    var d = rounded(decimal(n), $(this).r);
    return $(this).rule(operands(d.int + (d.frac ? "." + d.frac : "")));
  };
  PluralRules.prototype.selectRange = function (a, b) { return this.select(b); };
  PluralRules.prototype.resolvedOptions = function () { var o = Object.assign({}, $(this).r); o.pluralCategories = o.pluralCategories.slice(); return o; };
  def(PluralRules, "supportedLocalesOf", supported);

  // --------------------------------------------------------- collation --
  function Collator(locales, o) {
    owner = "Intl.Collator";
    if (!(this instanceof Collator)) return new Collator(locales, o);
    var res = resolve(locales);
    var usage = opt(o, "usage", ["sort", "search"], "sort");
    slots(this).r = { locale: res.locale, usage: usage, sensitivity: opt(o, "sensitivity", ["base", "accent", "case", "variant"], "variant"),
      ignorePunctuation: opt(o, "ignorePunctuation", null, false), collation: "default",
      numeric: o && o.numeric !== undefined ? Boolean(o.numeric) : res.u.kn === "true" || res.u.kn === "",
      caseFirst: opt(o, "caseFirst", ["upper", "lower", "false"], res.u.kf || "false") };
    var r = $(this).r;
    slots(this).cmp = native.collator(res.locale, r.sensitivity, r.numeric, o && o.caseFirst !== undefined || res.u.kf ? r.caseFirst : "", r.ignorePunctuation);
  }
  Object.defineProperty(Collator.prototype, "compare", {
    configurable: true,
    get: function () {
      var c = $(this).cmp;
      return function (a, b) { return c(String(a), String(b)); };
    }
  });
  Collator.prototype.resolvedOptions = function () { return Object.assign({}, $(this).r); };
  def(Collator, "supportedLocalesOf", supported);

  // ------------------------------------------------------------- lists --
  function ListFormat(locales, o) {
    owner = "Intl.ListFormat";
    if (!(this instanceof ListFormat)) throw new TypeError("Constructor Intl.ListFormat requires 'new'");
    var res = resolve(locales);
    slots(this).d = res.data;
    slots(this).r = { locale: res.locale, type: opt(o, "type", ["conjunction", "disjunction", "unit"], "conjunction"), style: opt(o, "style", ["long", "short", "narrow"], "long") };
  }
  ListFormat.prototype.formatToParts = function (list) {
    var items = [], r = $(this).r, L = $(this).d.lists[r.type + "/" + r.style], parts = [];
    for (var it of list || []) {
      if (typeof it !== "string") throw new TypeError("Iterable yielded " + it + " which is not a string");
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
  };
  ListFormat.prototype.format = function (list) { return join(this.formatToParts(list)); };
  ListFormat.prototype.resolvedOptions = function () { return Object.assign({}, $(this).r); };
  def(ListFormat, "supportedLocalesOf", supported);

  // -------------------------------------------------------- segmenting --
  function Segmenter(locales, o) {
    owner = "Intl.Segmenter";
    if (!(this instanceof Segmenter)) throw new TypeError("Constructor Intl.Segmenter requires 'new'");
    slots(this).r = { locale: resolve(locales).locale, granularity: opt(o, "granularity", ["grapheme", "word", "sentence"], "grapheme") };
  }
  Segmenter.prototype.segment = function (input) {
    var s = String(input), gr = $(this).r.granularity, segs = [], i, b;
    if (gr === "grapheme") {
      b = native.segment(s, "grapheme");
      for (i = 0; i < b.length; i++) segs.push({ segment: s.slice(b[i], i + 1 < b.length ? b[i + 1] : s.length), index: b[i] });
    } else if (gr === "word") {
      b = native.segment(s, "word");
      for (i = 0; i < b.length; i += 2) {
        segs.push({ segment: s.slice(b[i], i + 2 < b.length ? b[i + 2] : s.length), index: b[i], isWordLike: b[i + 1] === 1 });
      }
    } else {
      var re = /[^.!?。！？]*(?:[.!?。！？]+(?:\s+|$)|$)/g, m;
      while ((m = re.exec(s)) !== null) {
        if (m[0] === "") { re.lastIndex++; if (re.lastIndex > s.length) break; continue; }
        segs.push({ segment: m[0], index: m.index });
      }
    }
    segs.forEach(function (x) { x.input = s; });
    var res = {};
    res[Symbol.iterator] = function () { return segs[Symbol.iterator](); };
    res.containing = function (i) {
      i = Number(i) || 0;
      for (var k = 0; k < segs.length; k++) if (i >= segs[k].index && i < segs[k].index + segs[k].segment.length) return segs[k];
      return undefined;
    };
    return res;
  };
  Segmenter.prototype.resolvedOptions = function () { return Object.assign({}, $(this).r); };
  def(Segmenter, "supportedLocalesOf", supported);

  // ----------------------------------------------------- locales, names --
  var WEEKDAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
  function Locale(tag, o) {
    owner = "Intl.Locale";
    if (!(this instanceof Locale)) throw new TypeError("Constructor Intl.Locale requires 'new'");
    if (typeof tag !== "string" && (typeof tag !== "object" || tag === null)) throw new TypeError("First argument to Intl.Locale constructor can't be empty or missing");
    var c = canonTag(String(tag)), t = parse(c), pre = c.split(/-[a-z0-9]-/)[0].split("-").slice(1);
    var get = function (k, re, bad) {
      var v = o && o[k];
      if (v === undefined) return undefined;
      v = String(v);
      if (!re.test(v)) throw new RangeError("Incorrect locale information provided");
      return v;
    };
    var x = {
      language: get("language", /^([a-z]{2,3}|[a-z]{5,8})$/i) || t.lang,
      script: get("script", /^[a-z]{4}$/i) || t.script || undefined,
      region: get("region", /^([a-z]{2}|\d{3})$/i) || t.region || undefined,
      variants: get("variants", /^([a-z0-9]{5,8}|\d[a-z0-9]{3})(-([a-z0-9]{5,8}|\d[a-z0-9]{3}))*$/i) || pre.filter(function (p) { return /^([a-z0-9]{5,8}|\d[a-z0-9]{3})$/i.test(p); }).join("-") || undefined,
    };
    var type = /^[a-z0-9]{3,8}(-[a-z0-9]{3,8})*$/i, fw = o && o.firstDayOfWeek !== undefined ? String(o.firstDayOfWeek) : t.u.fw;
    if (/^[0-7]$/.test(fw)) fw = WEEKDAYS[(Number(fw) + 6) % 7];
    x.u = {
      ca: get("calendar", type) || t.u.ca, co: get("collation", type) || t.u.co, fw: fw || undefined,
      hc: opt(o, "hourCycle", ["h11", "h12", "h23", "h24"]) || t.u.hc, kf: opt(o, "caseFirst", ["upper", "lower", "false"]) || t.u.kf,
      kn: o && o.numeric !== undefined ? Boolean(o.numeric) : t.u.kn === "true", nu: get("numberingSystem", type) || t.u.nu,
    };
    x.baseName = canonTag([x.language, x.script, x.region, x.variants].filter(Boolean).join("-"));
    locales.set(this, x);
  }
  var locales = new WeakMap();
  function loc(l) { var x = l !== null && typeof l === "object" && locales.get(l); if (!x) throw new TypeError("Method Intl.Locale.prototype called on incompatible receiver " + String(l)); return x; }
  Locale.prototype.toString = function () {
    var x = loc(this), u = [];
    ["ca", "co", "fw", "hc", "kf", "kn", "nu"].forEach(function (k) { var v = x.u[k]; if (v) u.push(k + (v === true ? "" : "-" + v)); });
    return x.baseName + (u.length ? "-u-" + u.join("-") : "");
  };
  function localeData(l) { var d = dataLocale(loc(l).baseName); return d ? data(d) : null; }
  function relocated(l, base) { return new Locale(base + (/-u-.*/.exec(l.toString()) || [""])[0]); }
  Locale.prototype.maximize = function () {
    var x = loc(this), d = localeData(this);
    if (!d) return new Locale(this.toString());
    var m = parse(d.info.max);
    return relocated(this, [x.language, x.script || m.script, x.region || m.region, x.variants].filter(Boolean).join("-"));
  };
  Locale.prototype.minimize = function () {
    // The shortest that maximizes to the same.
    var x = loc(this.maximize()), want = x.baseName, l = x.language, self = this;
    var got = [[l], [l, x.region], [l, x.script]].map(function (p) { return p.concat(x.variants).filter(Boolean).join("-"); }).find(function (t) { return loc(new Locale(t).maximize()).baseName === want; });
    return relocated(this, got || want);
  };
  [["language"], ["script"], ["region"], ["variants"], ["baseName"], ["calendar", "ca"], ["caseFirst", "kf"], ["collation", "co"], ["firstDayOfWeek", "fw"], ["hourCycle", "hc"], ["numeric", "kn"], ["numberingSystem", "nu"]].forEach(function (p) {
    Object.defineProperty(Locale.prototype, p[0], { configurable: true, get: { ["get " + p[0]]: function () { var x = loc(this); return p[1] ? x.u[p[1]] : x[p[0]]; } }["get " + p[0]] });
  });
  Locale.prototype.getCalendars = function () { var u = loc(this).u, d = localeData(this), c = d && d.dates.calendar || "gregory"; return u.ca ? [u.ca] : c !== "gregory" ? [c, "gregory"] : /^ja/.test(loc(this).baseName) ? ["gregory", "japanese"] : ["gregory"]; };
  Locale.prototype.getCollations = function () { var u = loc(this).u; return u.co ? [u.co] : ["emoji", "eor"]; };
  Locale.prototype.getHourCycles = function () { var u = loc(this).u, d = localeData(this); return [u.hc || (d ? d.dates.hourCycle : "h12")]; };
  Locale.prototype.getNumberingSystems = function () { var u = loc(this).u, d = localeData(this); return [u.nu || (d ? d.numbers.nu : "latn")]; };
  Locale.prototype.getTimeZones = function () { var x = loc(this); return x.region ? Array.from(native.zones(x.region)).sort() : undefined; };
  Locale.prototype.getTextInfo = function () { var d = localeData(this); return { direction: d && d.info.dir || "ltr" }; };
  Locale.prototype.getWeekInfo = function () {
    var d = localeData(this), w = d && d.info.week, fw = WEEKDAYS.indexOf(loc(this).u.fw);
    return { firstDay: fw >= 0 ? fw + 1 : w ? w.firstDay : 7, weekend: w ? w.weekend.slice() : [6, 7] };
  };

  function DisplayNames(locales, o) {
    owner = "Intl.DisplayNames";
    if (!(this instanceof DisplayNames)) throw new TypeError("Constructor Intl.DisplayNames requires 'new'");
    var res = resolve(locales);
    if (!o || !o.type) throw new TypeError("Required option 'type' is missing");
    slots(this).d = res.data;
    slots(this).r = { locale: res.locale, style: opt(o, "style", ["long", "short", "narrow"], "long"), type: opt(o, "type", ["language", "region", "script", "currency", "calendar", "dateTimeField"]), fallback: opt(o, "fallback", ["code", "none"], "code") };
    var ld = opt(o, "languageDisplay", ["dialect", "standard"], "dialect");
    if ($(this).r.type === "language") $(this).r.languageDisplay = ld;
  }
  // What each type's codes look like.
  var CODES = { region: /^([a-z]{2}|\d{3})$/i, script: /^[a-z]{4}$/i, currency: /^[a-z]{3}$/i, calendar: /^[a-z0-9]{3,8}([-_][a-z0-9]{3,8})*$/i,
    dateTimeField: /^(era|year|quarter|month|weekOfYear|weekday|day|dayPeriod|hour|minute|second|timeZoneName)$/, language: /^[a-z]{2,8}(-[a-z0-9]{1,8})*$/i };
  DisplayNames.prototype.of = function (code) {
    code = String(code);
    var t = $(this).r.type, names = $(this).d.names, v;
    if (!CODES[t].test(code)) throw new RangeError("invalid_argument");
    if (t === "language") {
      var c = canonTag(code);
      if ($(this).r.languageDisplay === "dialect") v = names.language[c];
      if (v === undefined) {
        var p = parse(c), base = names.language[p.lang];
        if (base !== undefined && p.region && names.region[p.region]) v = base + " (" + names.region[p.region] + ")";
        else if (base !== undefined && !p.region && !p.script) v = base;
      }
    } else if (t === "region") v = names.region[code.toUpperCase()];
    else if (t === "script") v = names.script[code[0].toUpperCase() + code.slice(1).toLowerCase()];
    else if (t === "currency") v = names.currency[code.toUpperCase()];
    else if (t === "calendar") v = names.calendar[code.toLowerCase()];
    else v = names.dateTimeField[$(this).r.style][code];
    return v !== undefined ? v : $(this).r.fallback === "code" ? (t === "region" || t === "currency" ? code.toUpperCase() : code) : undefined;
  };
  DisplayNames.prototype.resolvedOptions = function () { return Object.assign({}, $(this).r); };
  def(DisplayNames, "supportedLocalesOf", supported);

  // -------------------------------------------------------- durations --
  var DUNITS = ["years", "months", "weeks", "days", "hours", "minutes", "seconds", "milliseconds", "microseconds", "nanoseconds"];
  var DWORDS = ["long", "short", "narrow"];
  function DurationFormat() {
    var locales = arguments[0], o = arguments[1];
    owner = "Intl.DurationFormat";
    if (!(this instanceof DurationFormat)) throw new TypeError("Constructor Intl.DurationFormat requires 'new'");
    var res = resolve(locales);
    if (o !== undefined && (o === null || typeof o !== "object" && typeof o !== "function")) throw new TypeError("Incorrect options information provided");
    var nu = o && o.numberingSystem;
    if (nu !== undefined && !/^[a-z0-9]{3,8}(-[a-z0-9]{3,8})*$/i.test(String(nu))) throw new RangeError("Invalid numberingSystem : " + nu);
    var r = slots(this).r = { locale: res.locale, numberingSystem: nu === "latn" || res.u.nu === "latn" ? "latn" : res.data.numbers.nu };
    slots(this).tag = res.locale + (r.numberingSystem === "latn" ? "-u-nu-latn" : "");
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
    var d = {}, any = false, sign = 0, T = v && typeof v === "object" ? native.temporal(v) : null;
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
  DurationFormat.prototype.formatToParts = function (v) {
    var self = this, r = $(this).r;
    if (!r) throw new TypeError("Method Intl.DurationFormat.prototype.formatToParts called on incompatible receiver " + String(this));
    var d = duration(v), groups = [], signed = d.sign < 0, clock = null, D = resolve($(this).tag).data;
    for (var i = 0; i < 10; i++) {
      var u = DUNITS[i], st = r[u], unit = u.slice(0, -1), val = d[u], no = { numberingSystem: r.numberingSystem }, last = false;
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
        var ps = new NumberFormat($(self).tag, no).formatToParts(val).map(function (p) { return { type: p.type, value: p.value, unit: unit }; });
        if (clock) { clock.push({ type: "literal", value: timeSep(D.dates) }); clock.push.apply(clock, ps); }
        else {
          groups.push(ps);
          if (isClock || i > 3 && i < 6 && /^(numeric|2-digit)$/.test(r[DUNITS[i + 1]])) clock = ps;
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
  };
  DurationFormat.prototype.format = function (v) { return join(this.formatToParts(v)); };
  DurationFormat.prototype.resolvedOptions = function () {
    var o = Object.assign({}, $(this).r);
    DUNITS.forEach(function (u) { if (o[u] === "fractional") o[u] = "numeric"; });
    return o;
  };
  ["resolvedOptions", "format", "formatToParts"].forEach(function (k) { var f = DurationFormat.prototype[k]; delete DurationFormat.prototype[k]; DurationFormat.prototype[k] = f; });
  def(DurationFormat, "supportedLocalesOf", supported);

  var Intl = {};
  var ctors = [["DateTimeFormat", DateTimeFormat], ["NumberFormat", NumberFormat], ["Collator", Collator], ["PluralRules", PluralRules],
    ["RelativeTimeFormat", RelativeTimeFormat], ["ListFormat", ListFormat], ["Locale", Locale], ["DisplayNames", DisplayNames], ["Segmenter", Segmenter], ["DurationFormat", DurationFormat]];
  def(Intl, "getCanonicalLocales", function (l) { return canon(l).filter(function (x, i, a) { return a.indexOf(x) === i; }); });
  def(Intl, "supportedValuesOf", function (k) {
    var en = data("en-US");
    if (k === "timeZone") return Array.from(native.zones(""));
    if (k === "calendar") return Object.keys(en.names.calendar).sort();
    if (k === "numberingSystem") return ["arab", "latn"].concat(AVAIL.map(function (l) { return data(l).numbers.nu; })).filter(function (x, i, a) { return a.indexOf(x) === i; }).sort();
    if (k === "currency") return Object.keys(en.numbers.currencies).sort();
    if (k === "unit") return UNITS.slice();
    if (k === "collation") return ["compat", "emoji", "eor", "phonebk", "pinyin", "searchjl", "stroke", "trad", "unihan", "zhuyin"];
    throw new RangeError("Invalid key : " + k);
  });
  ctors.forEach(function (p) { def(Intl, p[0], p[1]); });
  Object.defineProperty(Intl, Symbol.toStringTag, { value: "Intl", configurable: true });
  def(g, "Intl", Intl);

  // The built-ins' locale methods, through it.
  var getTime = Date.prototype.getTime;
  function localDate(d, l, o, required, defaults) {
    var t = getTime.call(d);
    if (isNaN(t)) return "Invalid Date";
    var f = make(l, o, required, defaults), h = handle(f, t);
    return join(render(f, h.t, h.at));
  }
  native.temporalLocale(function (x, l, o) {
    var t = native.temporal(x), k = KINDS[t[0]];
    if (t[0] === "Duration") return new DurationFormat(l, o).format(x);
    if (t[0] === "ZonedDateTime") {
      var f = make(l, o, "any", "zoned", t[3]);
      if (t[2] !== "iso8601" && t[2] !== $(f).r.calendar) throw new RangeError("Mismatched calendars.");
      return join(render(f, $(f).t, fields(t[1], $(f).r.timeZone)));
    }
    var required = !k || t[0] === "PlainDateTime" ? "any" : t[0] === "PlainTime" ? "time" : "date";
    var df = make(l, o, required, required === "any" ? "all" : required), h = handle(df, x);
    return join(render(df, h.t, h.at));
  });
  def(Date.prototype, "toLocaleDateString", function (l, o) { return localDate(this, l, o, "date", "date"); });
  def(Date.prototype, "toLocaleTimeString", function (l, o) { return localDate(this, l, o, "time", "time"); });
  def(Date.prototype, "toLocaleString", function (l, o) { return localDate(this, l, o, "any", "all"); });
  // Casing, where a language's differs from Unicode's own: Turkish's and
  // Azeri's dotless i, Lithuanian's dots kept, Greek capitals' accents.
  ["toLocaleLowerCase", "toLocaleUpperCase"].forEach(function (name, up) {
    var plainCase = String.prototype[up ? "toUpperCase" : "toLowerCase"];
    def(String.prototype, name, { [name]: function (l) {
      if (this === null || this === undefined) throw new TypeError("String.prototype." + name + " called on null or undefined");
      var t = String(this), lang = canon(l === undefined ? undefined : l)[0];
      lang = lang === undefined ? USER[0] || "en" : lang;
      lang = lang.split("-")[0];
      if (lang === "tr" || lang === "az") return plainCase.call(up ? t.replace(/i/g, "\u0130") : t.replace(/I\u0307/g, "i").replace(/\u0130/g, "i").replace(/I/g, "\u0131"));
      if (lang === "lt") {
        if (up) return plainCase.call(t.replace(/([ij\u012f])\u0307/g, "$1"));
        return plainCase.call(t.replace(/[\u00cc\u00cd\u0128]/g, function (c) { return "i\u0307" + { "\u00cc": "\u0300", "\u00cd": "\u0301", "\u0128": "\u0303" }[c]; })
          .replace(/([IJ\u012e])(?=[\u0300-\u036f])/g, "$1\u0307"));
      }
      if (lang === "el" && up) {
        return plainCase.call(t.normalize("NFD").replace(/([\u03b1-\u03c9\u0391-\u03a9])([\u0300\u0301\u0313\u0314\u0342\u0345]*)(\u0308?)[\u0300\u0301\u0313\u0314\u0342\u0345]*/g, "$1$3").normalize("NFC"));
      }
      return plainCase.call(t);
    } }[name]);
  });
  def(Number.prototype, "toLocaleString", function (l, o) { return new NumberFormat(l, o).format(this); });
  if (typeof BigInt !== "undefined") def(BigInt.prototype, "toLocaleString", function (l, o) { return new NumberFormat(l, o).format(this); });
  def(String.prototype, "localeCompare", function (that, l, o) { return new Collator(l, o).compare(this, that); });
})(globalThis);
