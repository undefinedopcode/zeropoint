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
      ["info", "dates", "numbers", "relative", "lists", "names"].forEach(function (k) {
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
  function NumberFormat(locales, o) {
    owner = "Intl.NumberFormat";
    if (!(this instanceof NumberFormat)) return new NumberFormat(locales, o);
    var res = resolve(locales), N = res.data.numbers;
    o = o || {};
    this._d = res.data; this._digits = digitsFor(res);
    this._plural = pluralRule(res.locale, "cardinal");
    var r = this._r = { locale: res.locale, numberingSystem: res.u.nu === "latn" ? "latn" : N.nu };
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
    r.notation = opt(o, "notation", ["standard", "scientific", "engineering", "compact"], "standard");
    if (r.notation === "compact") r.compactDisplay = opt(o, "compactDisplay", ["short", "long"], "short");
    r.minimumIntegerDigits = num(o, "minimumIntegerDigits", 1, 21, 1);
    var minF = num(o, "minimumFractionDigits", 0, 100, undefined);
    var maxF = num(o, "maximumFractionDigits", 0, 100, undefined);
    var defMax = r.style === "currency" ? Math.max(curD, minF || 0) : r.style === "percent" ? Math.max(0, minF || 0) : Math.max(3, minF || 0);
    r.minimumFractionDigits = minF !== undefined ? minF : Math.min(curD, maxF !== undefined ? maxF : curD);
    r.maximumFractionDigits = maxF !== undefined ? Math.max(maxF, r.minimumFractionDigits) : Math.max(defMax, r.minimumFractionDigits);
    if (minF !== undefined && maxF !== undefined && minF > maxF) throw new RangeError("maximumFractionDigits value is out of range.");
    this._fracSet = minF !== undefined || maxF !== undefined;
    if (o.minimumSignificantDigits !== undefined || o.maximumSignificantDigits !== undefined) {
      r.minimumSignificantDigits = num(o, "minimumSignificantDigits", 1, 21, 1);
      r.maximumSignificantDigits = num(o, "maximumSignificantDigits", r.minimumSignificantDigits, 21, 21);
    }
    var ug = o.useGrouping;
    r.useGrouping = ug === undefined ? (r.notation === "compact" ? "min2" : "auto") : ug === false || ug === "false" ? false : String(ug === true ? "always" : ug);
    r.signDisplay = opt(o, "signDisplay", ["auto", "never", "always", "exceptZero", "negative"], "auto");
    r.roundingMode = "halfExpand";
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
  function digits(x, r, compact) {
    // x ≥ 0: integer and fraction digit strings.
    var s;
    if (compact) {
      s = x >= 100 || x === 0 ? Math.round(x).toFixed(0) : String(Number(x.toPrecision(2)));
      if (s.indexOf("e") >= 0) s = Number(s).toFixed(0);
    } else if (r.maximumSignificantDigits !== undefined) {
      // The shortest digits (toFixed(20) would show 8.8 as 8.80000000000000071054).
      var v = x === 0 ? 0 : Number(x.toPrecision(r.maximumSignificantDigits));
      s = String(v);
      if (s.indexOf("e") >= 0) s = v < 1 ? v.toFixed(20) : BigInt(v).toString();
      if (s.indexOf(".") >= 0) s = s.replace(/\.?0+$/, "");
      var sig = s.replace(".", "").replace(/^0+/, "").length;
      if (sig < r.minimumSignificantDigits) {
        var need = r.minimumSignificantDigits - sig;
        s += (s.indexOf(".") < 0 ? "." : "") + pad("", need).replace(/ /g, "0");
      }
    } else {
      s = x < 1e21 ? (Math.round(x * Math.pow(10, Math.min(r.maximumFractionDigits, 20))) / Math.pow(10, Math.min(r.maximumFractionDigits, 20))).toFixed(Math.min(r.maximumFractionDigits, 100)) : String(x);
      if (s.indexOf(".") >= 0) {
        var i = s.indexOf("."), f = s.slice(i + 1);
        while (f.length > r.minimumFractionDigits && f[f.length - 1] === "0") f = f.slice(0, -1);
        s = s.slice(0, i) + (f ? "." + f : "");
      }
    }
    var p = s.split(".");
    return { int: pad(p[0], r.minimumIntegerDigits), frac: p[1] || "" };
  }
  // compactEntry: the compact pattern for a ≥ 1000 ({div, t}), or null.
  function compactEntry(N, display, a) {
    var ks = N.compact[display] || N.compact.short, k = Math.floor(Math.log10(a)) - 3;
    if (k < 0) return null;
    var e = ks[Math.min(k, ks.length - 1)];
    return e && e.div > 1 ? e : null;
  }
  NumberFormat.prototype.formatToParts = function (x) {
    var r = this._r, N = this._d.numbers, D = this._digits, self = this;
    x = Number(x);
    var neg = x < 0 || (x === 0 && 1 / x < 0);
    var a = Math.abs(x);
    if (r.style === "percent") a *= 100;
    if (isNaN(x)) neg = false;

    // The number itself: its digits, group and decimal separators, and
    // a compact form's pattern or an exponent.
    var core = [], compact = null, exp = 0, shown = a;
    function push(list, t, v) { list.push({ type: t, value: v }); }
    if (isNaN(x)) push(core, "nan", N.nan);
    else if (!isFinite(a)) push(core, "infinity", N.inf);
    else {
      var useCompact = r.notation === "compact" && r.minimumSignificantDigits === undefined && !this._fracSet;
      if (r.notation === "compact" && a >= 1000) {
        compact = compactEntry(N, r.compactDisplay, a);
        if (compact) {
          var scaled = a / compact.div;
          var rounded = useCompact ? Number(digits(scaled, r, true).int + "." + digits(scaled, r, true).frac) : scaled;
          var next = compactEntry(N, r.compactDisplay, rounded * compact.div);
          if (next && next !== compact) { compact = next; scaled = a / compact.div; }
          a = scaled;
        }
      } else if (r.notation === "scientific" || r.notation === "engineering") {
        if (a !== 0) {
          exp = Math.floor(Math.log10(a));
          if (r.notation === "engineering") exp -= ((exp % 3) + 3) % 3;
          a = a / Math.pow(10, exp);
        }
      }
      var d = digits(a, r, useCompact && r.notation === "compact");
      shown = Number(d.int + (d.frac ? "." + d.frac : ""));
      var gs = group(d.int, r.useGrouping === "auto" ? "auto" : r.useGrouping, N);
      var isCur = r.style === "currency";
      gs.forEach(function (gp, i) { if (i) push(core, "group", isCur ? N.currencyGroup : N.group); push(core, "integer", localDigits(gp, D)); });
      if (d.frac) { push(core, "decimal", isCur ? N.currencyDecimal : N.decimal); push(core, "fraction", localDigits(d.frac, D)); }
      if (r.notation === "scientific" || r.notation === "engineering") {
        push(core, "exponentSeparator", N.exp);
        if (exp < 0) push(core, "exponentMinusSign", N.minus);
        push(core, "exponentInteger", localDigits(String(Math.abs(exp)), D));
      }
    }
    var zero = shown === 0;
    var sign = "";
    switch (r.signDisplay) {
      case "auto": sign = neg ? "-" : ""; break;
      case "negative": sign = neg && !zero ? "-" : ""; break;
      case "always": sign = neg ? "-" : "+"; break;
      case "exceptZero": sign = zero ? "" : neg ? "-" : "+"; break;
    }
    var cat = this._plural(operands(d ? d.int.replace(/^0+(?=\d)/, "") + (d.frac ? "." + d.frac : "") : "0"));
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
    return out;
  };
  NumberFormat.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  NumberFormat.prototype.formatRange = function (a, b) { return this.format(a) + "–" + this.format(b); };
  var formats = new WeakMap(); // (formatters' bound format functions)
  Object.defineProperty(NumberFormat.prototype, "format", {
    configurable: true,
    get: Object.getOwnPropertyDescriptor({ get format() {
      var f = this;
      if (!f || typeof f !== "object" || !f._r || !(f instanceof NumberFormat)) throw new TypeError("Method get Intl.NumberFormat.prototype.format called on incompatible receiver " + String(f));
      // (the same function each time, as the spec's [[BoundFormat]])
      if (!formats.has(f)) formats.set(f, (x) => join(f.formatToParts(typeof x === "bigint" ? Number(x) : x)));
      return formats.get(f);
    } }, "format").get
  });
  def(NumberFormat, "supportedLocalesOf", supported);

  // ------------------------------------------------------------- dates --
  var DATE_FIELDS = ["weekday", "era", "year", "month", "day"], TIME_FIELDS = ["hour", "minute", "second", "fractionalSecondDigits"];
  var FIELDS = DATE_FIELDS.concat(["dayPeriod"], TIME_FIELDS);
  var KEY_ORDER = ["dateStyle", "timeStyle", "weekday", "era", "year", "month", "day", "hour", "minute", "second", "fractionalSecondDigits", "hour12", "timeZoneName"];
  function key(o) {
    return KEY_ORDER.filter(function (k) { return o[k] !== undefined; }).map(function (k) { return k + "=" + o[k]; }).join(",");
  }

  function DateTimeFormat(locales, o, defaults) {
    owner = "Intl.DateTimeFormat";
    if (!(this instanceof DateTimeFormat)) return new DateTimeFormat(locales, o);
    var res = resolve(locales), D = res.data.dates;
    o = Object.assign({}, o || {});
    var zone = o.timeZone === undefined ? "" : String(o.timeZone);
    var info = tz(0, zone);
    if (!info) throw new RangeError("Invalid time zone specified: " + zone);
    this._d = res.data; this._digits = digitsFor(res);
    // Thai dates count years from the Buddha (as Chrome's do).
    var cal = res.u.ca === "gregory" || !D.calendar ? "gregory" : D.calendar;
    this._yoff = cal === "buddhist" ? 543 : 0;
    var r = this._r = { locale: res.locale, calendar: cal, numberingSystem: res.u.nu === "latn" ? "latn" : res.data.numbers.nu, timeZone: info[8] };
    var ds = opt(o, "dateStyle", ["full", "long", "medium", "short"]);
    var ts = opt(o, "timeStyle", ["full", "long", "medium", "short"]);
    var anyField = FIELDS.some(function (k) { return o[k] !== undefined; }) || o.timeZoneName !== undefined;
    if ((ds || ts) && anyField) throw new TypeError("Can't set option " + FIELDS.concat(["timeZoneName"]).filter(function (k) { return o[k] !== undefined; })[0] + " when " + (ds ? "dateStyle" : "timeStyle") + " is used");
    if (!ds && !ts && !anyField) {
      if (defaults === "time" || defaults === "all") o.hour = o.minute = o.second = "numeric";
      if (defaults !== "time") o.year = o.month = o.day = "numeric";
    }
    if (ds) r.dateStyle = ds;
    if (ts) r.timeStyle = ts;
    var vals = { weekday: ["narrow", "short", "long"], era: ["narrow", "short", "long"], year: ["numeric", "2-digit"],
      month: ["numeric", "2-digit", "narrow", "short", "long"], day: ["numeric", "2-digit"], hour: ["numeric", "2-digit"],
      minute: ["numeric", "2-digit"], second: ["numeric", "2-digit"], dayPeriod: ["narrow", "short", "long"] };
    for (var k in vals) { var v = opt(o, k, vals[k]); if (v !== undefined) r[k] = v; }
    if (o.fractionalSecondDigits !== undefined) r.fractionalSecondDigits = num(o, "fractionalSecondDigits", 1, 3, undefined);
    var tzn = opt(o, "timeZoneName", ["short", "long", "shortOffset", "longOffset", "shortGeneric", "longGeneric"]);
    if (tzn) r.timeZoneName = tzn;
    // The hour cycle: asked for, the locale's (-u-hc-), or its default.
    var hc = opt(o, "hourCycle", ["h11", "h12", "h23", "h24"]) || res.u.hc;
    var h12 = o.hour12 !== undefined ? Boolean(o.hour12) : undefined;
    var dflt = D.hourCycle;
    if (h12 !== undefined) hc = h12 ? (dflt === "h11" ? "h11" : "h12") : (dflt === "h24" ? "h24" : "h23");
    if (!hc) hc = dflt;
    if (r.hour !== undefined || ts) { r.hourCycle = hc; r.hour12 = hc === "h11" || hc === "h12"; }
    var defaultH12 = dflt === "h11" || dflt === "h12";
    // The pattern: Chrome's for these options, else its date and its
    // time patterns joined.
    var q = {};
    KEY_ORDER.forEach(function (k) { if (r[k] !== undefined) q[k] = r[k]; });
    delete q.hour12;
    if (r.hour !== undefined && r.hour12 !== defaultH12) q.hour12 = r.hour12;
    if (ts && r.hour12 !== defaultH12) q.hour12 = r.hour12;
    this._q = q;
    this._t = pattern(D, q);
  }
  function pattern(D, q) {
    var p = D.patterns[key(q)];
    if (p) return p.t;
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
    ["hour", "minute", "second", "hour12"].forEach(function (k) { if (q[k] !== undefined) { tq2[k] = q[k]; hasT = hasT || k !== "hour12"; } });
    var d = hasD ? (D.patterns[key(dq)] || D.patterns[key(withoutEra(dq))] || { t: [] }).t : null;
    if (d && dq.era && !D.patterns[key(dq)]) d = d.concat([" ", ["G", dq.era]]);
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
    var t = d === undefined ? Date.now() : typeof d === "number" ? d : Number(d instanceof Date ? d.getTime() : new Date(d).getTime());
    if (isNaN(t)) throw new RangeError("Invalid time value");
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
    if (/^(UTC|Etc\/UTC|Etc\/GMT|GMT)$/.test(t.zone)) return D.utc[long ? "long" : "short"];
    var z = D.zones[t.zone], n = z && z[t.off];
    if (n) return n[long ? "long" : "short"];
    return offsetName(D, t.off, long, digits);
  }
  DateTimeFormat.prototype.formatToParts = function (date) {
    return this._render(this._t, fields(date, this._r.timeZone));
  };
  DateTimeFormat.prototype._render = function (tmpl, t) {
    var r = this._r, D = this._d.dates, dg = this._digits, parts = [];
    function push(type, v) { parts.push({ type: type, value: String(v) }); }
    function n(v) { return localDigits(String(v), dg); }
    var hc = r.hourCycle || D.hourCycle, yr = t.y + this._yoff;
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
          var h = hc === "h11" ? t.h % 12 : hc === "h12" ? (t.h % 12 || 12) : hc === "h24" ? (t.h || 24) : t.h;
          push("hour", n(tk[0].length === 2 ? pad(h, 2) : h));
          break;
        case "m": push("minute", n(t.mi)); break;
        case "mm": push("minute", n(pad(t.mi, 2))); break;
        case "s": push("second", n(t.s)); break;
        case "ss": push("second", n(pad(t.s, 2))); break;
        case "S": push("fractionalSecond", n(pad(t.ms, 3).slice(0, tk[1]))); break;
        case "a": push("dayPeriod", D.ampm[t.h < 12 ? 0 : 1]); break;
        case "B": push("dayPeriod", D.periods ? D.periods[t.h] : D.ampm[t.h < 12 ? 0 : 1]); break;
        case "z": push("timeZoneName", zoneName(D, t, r.timeZoneName || tk[1], dg)); break;
      }
    });
    return parts;
  };
  DateTimeFormat.prototype.resolvedOptions = function () {
    var o = Object.assign({}, this._r);
    if (o.hourCycle === undefined) { delete o.hourCycle; delete o.hour12; }
    return o;
  };
  // A range: within a year (or a month), as Chrome shows such ranges
  // for these options; otherwise both ends in full.
  DateTimeFormat.prototype.formatRangeToParts = function (a, b) {
    var x = fields(a, this._r.timeZone), y = fields(b, this._r.timeZone), self = this;
    function src(ps, s) { return ps.map(function (p) { p.source = s; return p; }); }
    var whole = this.formatToParts(a), whole2 = this.formatToParts(b);
    if (join(whole) === join(whole2)) return src(whole, "shared");
    var rg = this._d.dates.ranges[key(this._q)], hasTime = this._q.hour || this._q.minute || this._q.second || this._q.timeStyle;
    var p = rg && !hasTime ? rg[x.y !== y.y ? "y" : x.mo !== y.mo ? "M" : "d"] : null;
    if (p) {
      return src(this._render(p.lead, x), "shared").concat(src(this._render(p.start, x), "startRange"),
        [{ type: "literal", value: p.sep, source: "shared" }], src(this._render(p.end, y), "endRange"), src(this._render(p.tail, x), "shared"));
    }
    return src(whole, "startRange").concat([{ type: "literal", value: this._d.dates.rangeSep, source: "shared" }], src(whole2, "endRange"));
  };
  DateTimeFormat.prototype.formatRange = function (a, b) { return join(this.formatRangeToParts(a, b)); };
  Object.defineProperty(DateTimeFormat.prototype, "format", {
    configurable: true,
    get: Object.getOwnPropertyDescriptor({ get format() {
      var f = this;
      if (!f || typeof f !== "object" || !f._r || !(f instanceof DateTimeFormat)) throw new TypeError("Method get Intl.DateTimeFormat.prototype.format called on incompatible receiver " + String(f));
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
    this._d = res.data;
    this._r = { locale: res.locale, numberingSystem: res.u.nu === "latn" ? "latn" : res.data.numbers.nu, style: opt(o, "style", ["long", "short", "narrow"], "long"), numeric: opt(o, "numeric", ["always", "auto"], "always") };
    this._nf = new NumberFormat(res.locale + (res.u.nu ? "-u-nu-" + res.u.nu : ""));
    this._plural = pluralRule(res.locale, "cardinal");
  }
  RelativeTimeFormat.prototype.formatToParts = function (v, unit) {
    v = Number(v);
    if (!isFinite(v)) throw new RangeError("Invalid value");
    unit = String(unit).replace(/s$/, "");
    if (RUNITS.indexOf(unit) < 0) throw new RangeError("Invalid unit argument for format() '" + unit + "'");
    var r = this._r, R = this._d.relative;
    if (r.numeric === "auto" && Math.floor(v) === v && Math.abs(v) <= 2 && !(v === 0 && 1 / v < 0)) {
      var s = R.auto[unit][r.style][String(v)];
      if (s) return [{ type: "literal", value: s }];
    }
    var past = v < 0 || (v === 0 && 1 / v < 0), a = Math.abs(v);
    var n = this._nf.formatToParts(a).map(function (p) { p.unit = unit; return p; });
    var d = digits(a, this._nf._r, false);
    var cat = this._plural(operands(d.int + (d.frac ? "." + d.frac : "")));
    var byCat = R.units[unit][r.style][past ? "past" : "future"];
    var t = byCat[cat] || byCat.other, out = [];
    t.forEach(function (tk) {
      if (typeof tk === "string") out.push({ type: "literal", value: tk });
      else if (tk[0] === "#") out = out.concat(n);
    });
    return out;
  };
  RelativeTimeFormat.prototype.format = function (v, unit) { return join(this.formatToParts(v, unit)); };
  RelativeTimeFormat.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  def(RelativeTimeFormat, "supportedLocalesOf", supported);

  // ----------------------------------------------------------- plurals --
  function PluralRules(locales, o) {
    owner = "Intl.PluralRules";
    if (!(this instanceof PluralRules)) throw new TypeError("Constructor Intl.PluralRules requires 'new'");
    var res = resolve(locales);
    var type = opt(o, "type", ["cardinal", "ordinal"], "cardinal");
    this._r = { locale: res.locale, type: type, minimumIntegerDigits: 1, minimumFractionDigits: num(o, "minimumFractionDigits", 0, 100, 0), maximumFractionDigits: num(o, "maximumFractionDigits", 0, 100, 3) };
    if (this._r.maximumFractionDigits < this._r.minimumFractionDigits) this._r.maximumFractionDigits = this._r.minimumFractionDigits;
    this._r.pluralCategories = (res.data.info.plurals[type] || ["other"]).slice();
    this._rule = pluralRule(res.locale, type);
  }
  PluralRules.prototype.select = function (n) {
    n = Number(n);
    if (!isFinite(n)) return "other";
    var d = digits(Math.abs(n), this._r, false);
    return this._rule(operands(d.int.replace(/^0+(?=\d)/, "") + (d.frac ? "." + d.frac : "")));
  };
  PluralRules.prototype.selectRange = function (a, b) { return this.select(b); };
  PluralRules.prototype.resolvedOptions = function () { var o = Object.assign({}, this._r); o.pluralCategories = o.pluralCategories.slice(); return o; };
  def(PluralRules, "supportedLocalesOf", supported);

  // --------------------------------------------------------- collation --
  function Collator(locales, o) {
    owner = "Intl.Collator";
    if (!(this instanceof Collator)) return new Collator(locales, o);
    var res = resolve(locales);
    var usage = opt(o, "usage", ["sort", "search"], "sort");
    this._r = { locale: res.locale, usage: usage, sensitivity: opt(o, "sensitivity", ["base", "accent", "case", "variant"], "variant"),
      ignorePunctuation: opt(o, "ignorePunctuation", null, false), collation: "default",
      numeric: o && o.numeric !== undefined ? Boolean(o.numeric) : res.u.kn === "true" || res.u.kn === "",
      caseFirst: opt(o, "caseFirst", ["upper", "lower", "false"], res.u.kf || "false") };
    var r = this._r;
    this._cmp = native.collator(res.locale, r.sensitivity, r.numeric, o && o.caseFirst !== undefined || res.u.kf ? r.caseFirst : "", r.ignorePunctuation);
  }
  Object.defineProperty(Collator.prototype, "compare", {
    configurable: true,
    get: function () {
      var c = this._cmp;
      return function (a, b) { return c(String(a), String(b)); };
    }
  });
  Collator.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  def(Collator, "supportedLocalesOf", supported);

  // ------------------------------------------------------------- lists --
  function ListFormat(locales, o) {
    owner = "Intl.ListFormat";
    if (!(this instanceof ListFormat)) throw new TypeError("Constructor Intl.ListFormat requires 'new'");
    var res = resolve(locales);
    this._d = res.data;
    this._r = { locale: res.locale, type: opt(o, "type", ["conjunction", "disjunction", "unit"], "conjunction"), style: opt(o, "style", ["long", "short", "narrow"], "long") };
  }
  ListFormat.prototype.formatToParts = function (list) {
    var items = [], r = this._r, L = this._d.lists[r.type + "/" + r.style], parts = [];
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
  ListFormat.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  def(ListFormat, "supportedLocalesOf", supported);

  // -------------------------------------------------------- segmenting --
  function Segmenter(locales, o) {
    owner = "Intl.Segmenter";
    if (!(this instanceof Segmenter)) throw new TypeError("Constructor Intl.Segmenter requires 'new'");
    this._r = { locale: resolve(locales).locale, granularity: opt(o, "granularity", ["grapheme", "word", "sentence"], "grapheme") };
  }
  Segmenter.prototype.segment = function (input) {
    var s = String(input), gr = this._r.granularity, segs = [], i, b;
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
  Segmenter.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  def(Segmenter, "supportedLocalesOf", supported);

  // ----------------------------------------------------- locales, names --
  function Locale(tag, o) {
    owner = "Intl.Locale";
    if (!(this instanceof Locale)) throw new TypeError("Constructor Intl.Locale requires 'new'");
    var t = parse(canonTag(String(tag)));
    this.language = (o && o.language) || t.lang;
    this.script = (o && o.script) || t.script || undefined;
    this.region = (o && o.region) || t.region || undefined;
    this.baseName = [this.language, this.script, this.region].filter(Boolean).join("-");
    this.calendar = (o && o.calendar) || t.u.ca;
    this.hourCycle = (o && o.hourCycle) || t.u.hc;
    this.numberingSystem = (o && o.numberingSystem) || t.u.nu;
    this.caseFirst = (o && o.caseFirst) || t.u.kf;
    this.numeric = o && o.numeric !== undefined ? Boolean(o.numeric) : t.u.kn === "true";
  }
  Locale.prototype.toString = function () {
    var u = [];
    if (this.calendar) u.push("ca-" + this.calendar);
    if (this.hourCycle) u.push("hc-" + this.hourCycle);
    if (this.caseFirst) u.push("kf-" + this.caseFirst);
    if (this.numeric) u.push("kn");
    if (this.numberingSystem) u.push("nu-" + this.numberingSystem);
    return this.baseName + (u.length ? "-u-" + u.join("-") : "");
  };
  function localeData(l) { var d = dataLocale(l.baseName); return d ? data(d) : null; }
  Locale.prototype.maximize = function () {
    var d = localeData(this);
    if (!d) return new Locale(this.toString());
    var m = parse(d.info.max);
    return new Locale([this.language, this.script || m.script, this.region || m.region].filter(Boolean).join("-"));
  };
  Locale.prototype.minimize = function () { return new Locale(this.language); };
  Locale.prototype.getWeekInfo = function () { var d = localeData(this); return d && d.info.week ? Object.assign({ minimalDays: 1 }, d.info.week) : { firstDay: 7, weekend: [6, 7], minimalDays: 1 }; };
  Locale.prototype.getTextInfo = function () { var d = localeData(this); return { direction: d && d.info.dir || "ltr" }; };
  Locale.prototype.getHourCycles = function () { var d = localeData(this); return [this.hourCycle || (d ? d.dates.hourCycle : "h12")]; };
  Locale.prototype.getCalendars = function () { return [this.calendar || "gregory"]; };
  Locale.prototype.getNumberingSystems = function () { var d = localeData(this); return [this.numberingSystem || (d ? d.numbers.nu : "latn")]; };
  ["weekInfo", "textInfo", "hourCycles", "calendars", "numberingSystems"].forEach(function (k) {
    Object.defineProperty(Locale.prototype, k, { configurable: true, get: function () { return this["get" + k[0].toUpperCase() + k.slice(1)](); } });
  });

  function DisplayNames(locales, o) {
    owner = "Intl.DisplayNames";
    if (!(this instanceof DisplayNames)) throw new TypeError("Constructor Intl.DisplayNames requires 'new'");
    var res = resolve(locales);
    if (!o || !o.type) throw new TypeError("Required option 'type' is missing");
    this._d = res.data;
    this._r = { locale: res.locale, style: opt(o, "style", ["long", "short", "narrow"], "long"), type: opt(o, "type", ["language", "region", "script", "currency", "calendar", "dateTimeField"]), fallback: opt(o, "fallback", ["code", "none"], "code") };
  }
  DisplayNames.prototype.of = function (code) {
    code = String(code);
    var t = this._r.type, names = this._d.names, v;
    if (t === "language") {
      var c = canonTag(code);
      v = names.language[c];
      if (v === undefined) {
        var p = parse(c), base = names.language[p.lang];
        if (base !== undefined && p.region && names.region[p.region]) v = base + " (" + names.region[p.region] + ")";
        else if (base !== undefined && !p.region && !p.script) v = base;
      }
    } else if (t === "region") v = names.region[code.toUpperCase()];
    else if (t === "script") v = names.script[code[0].toUpperCase() + code.slice(1).toLowerCase()];
    else if (t === "currency") v = names.currency[code.toUpperCase()];
    return v !== undefined ? v : this._r.fallback === "code" ? (t === "region" || t === "currency" ? code.toUpperCase() : code) : undefined;
  };
  DisplayNames.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  def(DisplayNames, "supportedLocalesOf", supported);

  var Intl = {};
  [["NumberFormat", NumberFormat], ["DateTimeFormat", DateTimeFormat], ["RelativeTimeFormat", RelativeTimeFormat],
    ["PluralRules", PluralRules], ["Collator", Collator], ["ListFormat", ListFormat], ["Segmenter", Segmenter],
    ["Locale", Locale], ["DisplayNames", DisplayNames]].forEach(function (p) { def(Intl, p[0], p[1]); });
  def(Intl, "getCanonicalLocales", function (l) { return canon(l).filter(function (x, i, a) { return a.indexOf(x) === i; }); });
  def(Intl, "supportedValuesOf", function (k) {
    var en = data("en-US");
    if (k === "timeZone") return Object.keys(en.dates.zones).concat(["UTC"]).sort();
    if (k === "calendar") return ["gregory"];
    if (k === "numberingSystem") return ["arab", "latn"].concat(AVAIL.map(function (l) { return data(l).numbers.nu; })).filter(function (x, i, a) { return a.indexOf(x) === i; }).sort();
    if (k === "currency") return Object.keys(en.numbers.currencies).sort();
    if (k === "unit") return Object.keys(en.numbers.units).sort();
    if (k === "collation") return ["default"];
    throw new RangeError("Invalid key : " + k);
  });
  Object.defineProperty(Intl, Symbol.toStringTag, { value: "Intl", configurable: true });
  def(g, "Intl", Intl);

  // The built-ins' locale methods, through it.
  def(Date.prototype, "toLocaleDateString", function (l, o) { return new DateTimeFormat(l, o, "date").format(this); });
  def(Date.prototype, "toLocaleTimeString", function (l, o) { return new DateTimeFormat(l, o, "time").format(this); });
  def(Date.prototype, "toLocaleString", function (l, o) { return new DateTimeFormat(l, o, "all").format(this); });
  def(Number.prototype, "toLocaleString", function (l, o) { return new NumberFormat(l, o).format(this); });
  if (typeof BigInt !== "undefined") def(BigInt.prototype, "toLocaleString", function (l, o) { return new NumberFormat(l, o).format(this); });
  def(String.prototype, "localeCompare", function (that, l, o) { return new Collator(l, o).compare(this, that); });
})(globalThis);
