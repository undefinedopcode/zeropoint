// Intl, for English (en-US): what pages ask of it most (dates and times,
// numbers, relative times, plurals, lists, collation and segmenting),
// formatted as Chrome formats them for en-US. Other locales get en-US.
// Time zones go through the engine (__tz, Go's zone database).
(function (g) {
  "use strict";
  if (g.Intl) return;
  var tz = g.__tz;
  delete g.__tz;

  var LOCALE = "en-US";
  function def(o, name, v) {
    Object.defineProperty(o, name, { value: v, writable: true, configurable: true, enumerable: false });
  }
  function canon(l) {
    if (l === undefined) return [];
    var list = typeof l === "string" ? [l] : Array.prototype.slice.call(l);
    return list.map(function (x) {
      x = String(x instanceof Locale ? x.toString() : x);
      if (!/^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$/.test(x)) throw new RangeError("Incorrect locale information provided");
      var p = x.split("-");
      p[0] = p[0].toLowerCase();
      for (var i = 1; i < p.length; i++) {
        if (p[i].length === 2) p[i] = p[i].toUpperCase();
        else if (p[i].length === 4) p[i] = p[i][0].toUpperCase() + p[i].slice(1).toLowerCase();
      }
      return p.join("-");
    });
  }
  function supported(l) { return canon(l).filter(function (x) { return /^en(-|$)/.test(x); }); }
  function opt(o, k, allowed, d) {
    var v = o && o[k] !== undefined ? o[k] : undefined;
    if (v === undefined) return d;
    if (typeof d === "boolean") return Boolean(v);
    v = String(v);
    if (allowed && allowed.indexOf(v) < 0) throw new RangeError("Value " + v + " out of range for " + k);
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

  // ----------------------------------------------------------- numbers --
  var CURRENCIES = { USD: "$", EUR: "€", GBP: "£", JPY: "¥", CNY: "CN¥", INR: "₹", AUD: "A$", CAD: "CA$", KRW: "₩", BRL: "R$", MXN: "MX$" };
  var ZERO_DECIMALS = { JPY: 1, KRW: 1 };
  var UNITS = {
    short: { byte: "byte", kilobyte: "kB", megabyte: "MB", gigabyte: "GB", terabyte: "TB", bit: "bit", second: "sec", minute: "min", hour: "hr", day: ["day", "days"], week: ["wk", "wks"], month: ["mth", "mths"], year: ["yr", "yrs"], millisecond: "ms", meter: "m", kilometer: "km", percent: "%", celsius: "°C", fahrenheit: "°F" },
    narrow: { byte: "B", kilobyte: "kB", megabyte: "MB", gigabyte: "GB", terabyte: "TB", second: "s", minute: "m", hour: "h", day: "d", week: "w", month: "m", year: "y", millisecond: "ms", meter: "m", kilometer: "km", percent: "%", celsius: "°C", fahrenheit: "°" }
  };

  function NumberFormat(locales, o) {
    if (!(this instanceof NumberFormat)) return new NumberFormat(locales, o);
    canon(locales);
    o = o || {};
    var r = this._r = { locale: LOCALE, numberingSystem: "latn" };
    r.style = opt(o, "style", ["decimal", "percent", "currency", "unit"], "decimal");
    if (r.style === "currency") {
      if (!o.currency) throw new TypeError("Currency code is required with currency style.");
      r.currency = String(o.currency).toUpperCase();
      r.currencyDisplay = opt(o, "currencyDisplay", ["symbol", "narrowSymbol", "code", "name"], "symbol");
      r.currencySign = opt(o, "currencySign", ["standard", "accounting"], "standard");
    }
    if (r.style === "unit") {
      if (!o.unit) throw new TypeError("Unit is required with unit style.");
      r.unit = String(o.unit);
      r.unitDisplay = opt(o, "unitDisplay", ["short", "narrow", "long"], "short");
    }
    r.notation = opt(o, "notation", ["standard", "scientific", "engineering", "compact"], "standard");
    if (r.notation === "compact") r.compactDisplay = opt(o, "compactDisplay", ["short", "long"], "short");
    var curD = r.style === "currency" ? (ZERO_DECIMALS[r.currency] ? 0 : 2) : 0;
    r.minimumIntegerDigits = num(o, "minimumIntegerDigits", 1, 21, 1);
    var minF = num(o, "minimumFractionDigits", 0, 100, undefined);
    var maxF = num(o, "maximumFractionDigits", 0, 100, undefined);
    var defMax = r.style === "currency" ? Math.max(curD, minF || 0) : r.style === "percent" ? Math.max(0, minF || 0) : Math.max(3, minF || 0);
    r.minimumFractionDigits = minF !== undefined ? minF : Math.min(curD, maxF !== undefined ? maxF : curD);
    r.maximumFractionDigits = maxF !== undefined ? Math.max(maxF, r.minimumFractionDigits) : Math.max(defMax, r.minimumFractionDigits);
    if (minF !== undefined && maxF !== undefined && minF > maxF) throw new RangeError("maximumFractionDigits value is out of range.");
    if (o.minimumSignificantDigits !== undefined || o.maximumSignificantDigits !== undefined) {
      r.minimumSignificantDigits = num(o, "minimumSignificantDigits", 1, 21, 1);
      r.maximumSignificantDigits = num(o, "maximumSignificantDigits", r.minimumSignificantDigits, 21, 21);
    }
    var ug = o.useGrouping;
    r.useGrouping = ug === undefined ? (r.notation === "compact" ? "min2" : "auto") : ug === false || ug === "false" ? false : String(ug === true ? "always" : ug);
    r.signDisplay = opt(o, "signDisplay", ["auto", "never", "always", "exceptZero", "negative"], "auto");
    r.roundingMode = "halfExpand";
  }
  function group(s, mode) {
    if (mode === false || (mode === "min2" && s.length < 5)) return [s];
    var out = [];
    while (s.length > 3) { out.unshift(s.slice(-3)); s = s.slice(0, -3); }
    out.unshift(s);
    return out;
  }
  function digits(x, r, compact) {
    // x ≥ 0: integer and fraction digit strings.
    var s;
    if (compact && r.minimumSignificantDigits === undefined && r._maxFset !== true) {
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
  NumberFormat.prototype.formatToParts = function (x) {
    var r = this._r, parts = [];
    x = typeof x === "bigint" ? Number(x) : Number(x);
    function push(t, v) { parts.push({ type: t, value: v }); }
    var neg = x < 0 || (x === 0 && 1 / x < 0);
    var a = Math.abs(x);
    if (r.style === "percent") a *= 100;
    var sign = "";
    if (isNaN(x)) neg = false;
    switch (r.signDisplay) {
      case "auto": sign = neg ? "-" : ""; break;
      case "negative": sign = neg && a !== 0 ? "-" : ""; break;
      case "always": sign = neg ? "-" : "+"; break;
      case "exceptZero": sign = a === 0 ? "" : neg ? "-" : "+"; break;
    }
    if (sign) push(sign === "-" ? "minusSign" : "plusSign", sign);
    var cur = "";
    if (r.style === "currency") {
      cur = r.currencyDisplay === "code" ? r.currency + " " : r.currencyDisplay === "name" ? "" : (CURRENCIES[r.currency] || r.currency + " ");
      if (r.currencyDisplay === "narrowSymbol" && CURRENCIES[r.currency]) cur = CURRENCIES[r.currency].replace(/^[A-Z]+/, "");
      if (cur) push("currency", cur.replace(" ", "")), cur.indexOf(" ") >= 0 && push("literal", " ");
    }
    if (isNaN(x)) push("nan", "NaN");
    else if (!isFinite(a)) push("infinity", "∞");
    else {
      var suffix = "", exp = 0;
      if (r.notation === "compact" && a >= 1000) {
        var names = r.compactDisplay === "long" ? [" thousand", " million", " billion", " trillion"] : ["K", "M", "B", "T"];
        var k = Math.min(Math.floor(Math.log10(a) / 3), 4);
        var scaled = a / Math.pow(1000, k);
        if (Number(scaled.toPrecision(2)) >= 1000 && k < 4) { k++; scaled = a / Math.pow(1000, k); }
        a = scaled; suffix = names[k - 1];
      } else if (r.notation === "scientific" || r.notation === "engineering") {
        if (a !== 0) {
          exp = Math.floor(Math.log10(a));
          if (r.notation === "engineering") exp -= ((exp % 3) + 3) % 3;
          a = a / Math.pow(10, exp);
        }
      }
      var d = digits(a, r, r.notation === "compact");
      var gs = group(d.int, r.useGrouping === "auto" || r.useGrouping === "always" ? "always" : r.useGrouping);
      gs.forEach(function (gp, i) { if (i) push("group", ","); push("integer", gp); });
      if (d.frac) { push("decimal", "."); push("fraction", d.frac); }
      if (suffix) { if (suffix[0] === " ") push("literal", " "); push("compact", suffix.trim()); }
      if (r.notation === "scientific" || r.notation === "engineering") {
        push("exponentSeparator", "E");
        if (exp < 0) push("exponentMinusSign", "-");
        push("exponentInteger", String(Math.abs(exp)));
      }
    }
    if (r.style === "percent") push("percentSign", "%");
    if (r.style === "currency" && r.currencyDisplay === "name") {
      push("literal", " ");
      push("currency", r.currency === "USD" ? (a === 1 ? "US dollar" : "US dollars") : r.currency);
    }
    if (r.style === "unit") {
      var u = r.unit, label;
      if (r.unitDisplay === "long") label = " " + u.replace(/-/g, " ") + (a === 1 ? "" : "s");
      else {
        label = (UNITS[r.unitDisplay] || UNITS.short)[u];
        if (Array.isArray(label)) label = a === 1 ? label[0] : label[1];
        if (label === undefined) label = u;
        label = (label === "%" || r.unitDisplay === "narrow" && label.length <= 2 ? "" : " ") + label;
      }
      if (label[0] === " ") push("literal", " ");
      push("unit", label.trim());
    }
    return parts;
  };
  NumberFormat.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  NumberFormat.prototype.formatRange = function (a, b) { return this.format(a) + "–" + this.format(b); };
  Object.defineProperty(NumberFormat.prototype, "format", {
    configurable: true,
    get: function () { var f = this; return function (x) { return join(f.formatToParts(x)); }; }
  });
  def(NumberFormat, "supportedLocalesOf", supported);

  // ------------------------------------------------------------- dates --
  var MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
  var DAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
  var FIELDS = ["weekday", "era", "year", "month", "day", "dayPeriod", "hour", "minute", "second", "fractionalSecondDigits"];

  function DateTimeFormat(locales, o, defaults) {
    if (!(this instanceof DateTimeFormat)) return new DateTimeFormat(locales, o);
    canon(locales);
    o = Object.assign({}, o || {});
    var zone = o.timeZone === undefined ? "" : String(o.timeZone);
    var info = tz(0, zone);
    if (!info) throw new RangeError("Invalid time zone specified: " + zone);
    var r = this._r = { locale: LOCALE, calendar: "gregory", numberingSystem: "latn", timeZone: info[8] };
    var ds = opt(o, "dateStyle", ["full", "long", "medium", "short"]);
    var ts = opt(o, "timeStyle", ["full", "long", "medium", "short"]);
    var any = ds || ts || FIELDS.some(function (k) { return o[k] !== undefined; }) || o.timeZoneName !== undefined;
    if (!any) {
      if (defaults === "time" || defaults === "all") o.hour = o.minute = o.second = "numeric";
      if (defaults !== "time") o.year = o.month = o.day = "numeric";
    }
    if (ds) {
      r.dateStyle = ds;
      if (ds === "full") o.weekday = "long";
      o.year = ds === "short" ? "2-digit" : "numeric";
      o.month = ds === "short" ? "numeric" : ds === "medium" ? "short" : "long";
      o.day = "numeric";
    }
    if (ts) {
      r.timeStyle = ts;
      o.hour = "numeric"; o.minute = "2-digit";
      if (ts !== "short") o.second = "2-digit";
      if (ts === "full") o.timeZoneName = "long";
      if (ts === "long") o.timeZoneName = "short";
    }
    this._join = ds && ts && (ds === "full" || ds === "long") ? " at " : ", ";
    var vals = { weekday: ["narrow", "short", "long"], era: ["narrow", "short", "long"], year: ["numeric", "2-digit"],
      month: ["numeric", "2-digit", "narrow", "short", "long"], day: ["numeric", "2-digit"], hour: ["numeric", "2-digit"],
      minute: ["numeric", "2-digit"], second: ["numeric", "2-digit"], dayPeriod: ["narrow", "short", "long"] };
    for (var k in vals) { var v = opt(o, k, vals[k]); if (v !== undefined) r[k] = v; }
    if (o.fractionalSecondDigits !== undefined) r.fractionalSecondDigits = num(o, "fractionalSecondDigits", 1, 3, undefined);
    var tzn = opt(o, "timeZoneName", ["short", "long", "shortOffset", "longOffset", "shortGeneric", "longGeneric"]);
    if (tzn) r.timeZoneName = tzn;
    if (r.hour !== undefined) {
      var hc = opt(o, "hourCycle", ["h11", "h12", "h23", "h24"]);
      var h12 = o.hour12 !== undefined ? Boolean(o.hour12) : hc ? hc === "h11" || hc === "h12" : true;
      r.hour12 = h12;
      r.hourCycle = h12 ? "h12" : "h23";
    }
  }
  function fields(d, zone) {
    var t = d === undefined ? Date.now() : typeof d === "number" ? d : Number(d instanceof Date ? d.getTime() : new Date(d).getTime());
    if (isNaN(t)) throw new RangeError("Invalid time value");
    var x = tz(t, zone);
    return { y: x[0], mo: x[1], d: x[2], h: x[3], mi: x[4], s: x[5], wd: x[6], abbr: x[7], zone: x[8], off: x[9], ms: ((t % 1000) + 1000) % 1000 };
  }
  DateTimeFormat.prototype.formatToParts = function (date) {
    var r = this._r, t = fields(date, r.timeZone), parts = [];
    function push(type, v) { parts.push({ type: type, value: String(v) }); }
    function lit(v) { parts.push({ type: "literal", value: v }); }
    var textMonth = r.month === "short" || r.month === "long" || r.month === "narrow";
    var monthName = r.month === "long" ? MONTHS[t.mo - 1] : r.month === "short" ? MONTHS[t.mo - 1].slice(0, 3) : r.month === "narrow" ? MONTHS[t.mo - 1][0] : r.month === "2-digit" ? pad(t.mo, 2) : String(t.mo);
    var day = r.day === "2-digit" ? pad(t.d, 2) : String(t.d);
    var year = r.year === "2-digit" ? pad(t.y % 100, 2) : String(t.y);
    var wd = r.weekday === "long" ? DAYS[t.wd] : r.weekday === "short" ? DAYS[t.wd].slice(0, 3) : r.weekday === "narrow" ? DAYS[t.wd][0] : "";
    var hasDate = r.weekday || r.year || r.month || r.day;
    if (textMonth) {
      if (wd) { push("weekday", wd); if (r.month || r.day || r.year) lit(", "); }
      push("month", monthName);
      if (r.day) { lit(" "); push("day", day); }
      if (r.year) { lit(r.day ? ", " : " "); push("year", year); }
    } else {
      if (wd) { push("weekday", wd); if (r.month || r.day || r.year) lit(", "); }
      var seq = [];
      if (r.month) seq.push(["month", monthName]);
      if (r.day) seq.push(["day", day]);
      if (r.year) seq.push(["year", year]);
      seq.forEach(function (s, i) { if (i) lit("/"); push(s[0], s[1]); });
    }
    if (r.era) { lit(" "); push("era", t.y > 0 ? "AD" : "BC"); }
    if (r.hour || r.minute || r.second) {
      if (hasDate) lit(this._join);
      if (r.hour) {
        var h = r.hour12 ? (t.h % 12 || 12) : t.h;
        push("hour", r.hour === "2-digit" || (!r.hour12 && (r.minute || r.second)) ? pad(h, 2) : String(h));
      }
      if (r.minute) { if (r.hour) lit(":"); push("minute", r.hour ? pad(t.mi, 2) : r.minute === "2-digit" ? pad(t.mi, 2) : String(t.mi)); }
      if (r.second) { if (r.hour || r.minute) lit(":"); push("second", r.hour || r.minute ? pad(t.s, 2) : r.second === "2-digit" ? pad(t.s, 2) : String(t.s)); }
      if (r.fractionalSecondDigits) { lit("."); push("fractionalSecond", pad(t.ms, 3).slice(0, r.fractionalSecondDigits)); }
      if (r.hour && r.hour12) { lit(" "); push("dayPeriod", t.h < 12 ? "AM" : "PM"); }
    } else if (r.fractionalSecondDigits) {
      push("fractionalSecond", pad(t.ms, 3).slice(0, r.fractionalSecondDigits));
    }
    if (r.timeZoneName) {
      lit(" ");
      var name = t.abbr;
      if (r.timeZoneName === "shortOffset" || r.timeZoneName === "longOffset" || /^[+-]/.test(name)) {
        var off = t.off, sg = off < 0 ? "-" : "+";
        off = Math.abs(off);
        name = off === 0 ? "GMT" : r.timeZoneName === "longOffset" ? "GMT" + sg + pad(Math.floor(off / 60), 2) + ":" + pad(off % 60, 2) : "GMT" + sg + Math.floor(off / 60) + (off % 60 ? ":" + pad(off % 60, 2) : "");
      } else if (r.timeZoneName === "long" && (t.zone === "UTC" || t.zone === "Etc/UTC")) {
        name = "Coordinated Universal Time";
      }
      push("timeZoneName", name);
    }
    return parts;
  };
  DateTimeFormat.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  DateTimeFormat.prototype.formatRange = function (a, b) { return this.format(a) + " – " + this.format(b); };
  DateTimeFormat.prototype.formatRangeToParts = function (a, b) {
    return this.formatToParts(a).map(function (p) { p.source = "startRange"; return p; })
      .concat([{ type: "literal", value: " – ", source: "shared" }])
      .concat(this.formatToParts(b).map(function (p) { p.source = "endRange"; return p; }));
  };
  Object.defineProperty(DateTimeFormat.prototype, "format", {
    configurable: true,
    get: function () { var f = this; return function (d) { return join(f.formatToParts(d)); }; }
  });
  def(DateTimeFormat, "supportedLocalesOf", supported);

  // ---------------------------------------------------- relative times --
  var RUNITS = ["year", "quarter", "month", "week", "day", "hour", "minute", "second"];
  var RSHORT = { year: "yr.", quarter: "qtr.", month: "mo.", week: "wk.", day: ["day", "days"], hour: "hr.", minute: "min.", second: "sec." };
  var RNARROW = { year: "y", quarter: "q", month: "mo", week: "w", day: "d", hour: "h", minute: "m", second: "s" };
  var RAUTO = {
    year: ["last year", "this year", "next year"], quarter: ["last quarter", "this quarter", "next quarter"],
    month: ["last month", "this month", "next month"], week: ["last week", "this week", "next week"],
    day: ["yesterday", "today", "tomorrow"], hour: [null, "this hour", null], minute: [null, "this minute", null], second: [null, "now", null]
  };
  function RelativeTimeFormat(locales, o) {
    if (!(this instanceof RelativeTimeFormat)) throw new TypeError("Constructor Intl.RelativeTimeFormat requires 'new'");
    canon(locales);
    this._r = { locale: LOCALE, numberingSystem: "latn", style: opt(o, "style", ["long", "short", "narrow"], "long"), numeric: opt(o, "numeric", ["always", "auto"], "always") };
    this._nf = new NumberFormat(LOCALE);
  }
  RelativeTimeFormat.prototype.formatToParts = function (v, unit) {
    v = Number(v);
    if (!isFinite(v)) throw new RangeError("Invalid value");
    unit = String(unit).replace(/s$/, "");
    if (RUNITS.indexOf(unit) < 0) throw new RangeError("Invalid unit argument for format() '" + unit + "'");
    var r = this._r;
    if (r.numeric === "auto" && (v === -1 || v === 0 || v === 1) && !(v === 0 && 1 / v < 0 && unit !== "second")) {
      var s = RAUTO[unit][v + 1];
      if (s) return [{ type: "literal", value: s }];
    }
    var past = v < 0 || (v === 0 && 1 / v < 0), a = Math.abs(v);
    var n = this._nf.formatToParts(a).map(function (p) { p.unit = unit; return p; });
    var label;
    if (r.style === "narrow") label = RNARROW[unit];
    else if (r.style === "short") { label = RSHORT[unit]; if (Array.isArray(label)) label = a === 1 ? label[0] : label[1]; }
    else label = unit + (a === 1 ? "" : "s");
    var sep = r.style === "narrow" ? "" : " ";
    if (r.style === "narrow" && (unit === "month" || unit === "quarter")) sep = "";
    return past
      ? n.concat([{ type: "literal", value: sep + label + " ago" }])
      : [{ type: "literal", value: "in " }].concat(n, [{ type: "literal", value: sep + label }]);
  };
  RelativeTimeFormat.prototype.format = function (v, unit) { return join(this.formatToParts(v, unit)); };
  RelativeTimeFormat.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  def(RelativeTimeFormat, "supportedLocalesOf", supported);

  // ----------------------------------------------------------- plurals --
  function PluralRules(locales, o) {
    if (!(this instanceof PluralRules)) throw new TypeError("Constructor Intl.PluralRules requires 'new'");
    canon(locales);
    this._r = { locale: LOCALE, type: opt(o, "type", ["cardinal", "ordinal"], "cardinal"), minimumIntegerDigits: 1, minimumFractionDigits: num(o, "minimumFractionDigits", 0, 100, 0), maximumFractionDigits: num(o, "maximumFractionDigits", 0, 100, 3) };
    this._r.pluralCategories = this._r.type === "ordinal" ? ["few", "one", "two", "other"] : ["one", "other"];
  }
  PluralRules.prototype.select = function (n) {
    n = Number(n);
    if (this._r.type === "ordinal") {
      var a = Math.abs(n), t = a % 10, h = a % 100;
      if (t === 1 && h !== 11) return "one";
      if (t === 2 && h !== 12) return "two";
      if (t === 3 && h !== 13) return "few";
      return "other";
    }
    return Math.abs(n) === 1 && this._r.minimumFractionDigits === 0 ? "one" : "other";
  };
  PluralRules.prototype.selectRange = function (a, b) { return this.select(b); };
  PluralRules.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  def(PluralRules, "supportedLocalesOf", supported);

  // --------------------------------------------------------- collation --
  function Collator(locales, o) {
    if (!(this instanceof Collator)) return new Collator(locales, o);
    canon(locales);
    this._r = { locale: LOCALE, usage: opt(o, "usage", ["sort", "search"], "sort"), sensitivity: opt(o, "sensitivity", ["base", "accent", "case", "variant"], "variant"),
      ignorePunctuation: opt(o, "ignorePunctuation", null, false), collation: "default", numeric: opt(o, "numeric", null, false), caseFirst: opt(o, "caseFirst", ["upper", "lower", "false"], "false") };
  }
  function fold(s, sens) {
    s = String(s);
    if (sens === "base" || sens === "accent") s = s.toLowerCase();
    if (sens === "base" || sens === "case") s = s.normalize("NFD").replace(/[̀-ͯ]/g, "");
    return s;
  }
  function cmpStr(a, b, numeric) {
    if (numeric) {
      var re = /(\d+|\D+)/g, x = a.match(re) || [], y = b.match(re) || [];
      for (var i = 0; i < Math.min(x.length, y.length); i++) {
        var p = x[i], q = y[i];
        if (/^\d/.test(p) && /^\d/.test(q)) { var d = Number(p) - Number(q); if (d) return d < 0 ? -1 : 1; continue; }
        var c = cmpStr(p, q, false);
        if (c) return c;
      }
      return x.length === y.length ? 0 : x.length < y.length ? -1 : 1;
    }
    var la = a.toLowerCase(), lb = b.toLowerCase();
    if (la !== lb) return la < lb ? -1 : 1;
    return a === b ? 0 : a > b ? -1 : 1; // lowercase first, as ICU's root
  }
  Object.defineProperty(Collator.prototype, "compare", {
    configurable: true,
    get: function () {
      var r = this._r;
      return function (a, b) {
        a = fold(a, r.sensitivity); b = fold(b, r.sensitivity);
        if (r.ignorePunctuation) { a = a.replace(/[\s\p{P}]/gu, ""); b = b.replace(/[\s\p{P}]/gu, ""); }
        return cmpStr(a, b, r.numeric);
      };
    }
  });
  Collator.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  def(Collator, "supportedLocalesOf", supported);

  // ------------------------------------------------------------- lists --
  function ListFormat(locales, o) {
    if (!(this instanceof ListFormat)) throw new TypeError("Constructor Intl.ListFormat requires 'new'");
    canon(locales);
    this._r = { locale: LOCALE, type: opt(o, "type", ["conjunction", "disjunction", "unit"], "conjunction"), style: opt(o, "style", ["long", "short", "narrow"], "long") };
  }
  ListFormat.prototype.formatToParts = function (list) {
    var items = Array.from(list || [], String), r = this._r, parts = [];
    var word = r.type === "disjunction" ? "or" : r.style === "long" ? "and" : r.style === "short" ? "&" : "";
    items.forEach(function (it, i) {
      if (i) {
        var last = i === items.length - 1, sep;
        if (r.type === "unit") sep = r.style === "narrow" ? " " : ", ";
        else if (!last) sep = ", ";
        else if (!word) sep = ", ";
        else sep = items.length === 2 ? " " + word + " " : ", " + word + " ";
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
    if (!(this instanceof Segmenter)) throw new TypeError("Constructor Intl.Segmenter requires 'new'");
    canon(locales);
    this._r = { locale: LOCALE, granularity: opt(o, "granularity", ["grapheme", "word", "sentence"], "grapheme") };
  }
  function graphemes(s) {
    var out = [], cps = Array.from(s), i = 0, idx = 0;
    while (i < cps.length) {
      var seg = cps[i++];
      while (i < cps.length) {
        var c = cps[i], code = c.codePointAt(0), prev = seg.codePointAt(seg.length - 1);
        if ((code >= 0x300 && code <= 0x36f) || code === 0xfe0f || code === 0x200d || prev === 0x200d ||
          (code >= 0x1f3fb && code <= 0x1f3ff) || (code >= 0xe0020 && code <= 0xe007f) ||
          (code >= 0x1f1e6 && code <= 0x1f1ff && prev >= 0x1f1e6 && prev <= 0x1f1ff && Array.from(seg).length === 1) ||
          (prev === 13 && code === 10)) {
          seg += c; i++;
        } else break;
      }
      out.push({ segment: seg, index: idx });
      idx += seg.length;
    }
    return out;
  }
  Segmenter.prototype.segment = function (input) {
    var s = String(input), gr = this._r.granularity, segs;
    if (gr === "grapheme") segs = graphemes(s);
    else {
      var re = gr === "word" ? /[\p{L}\p{N}_'’]+|\s+|[^\p{L}\p{N}_\s]/gu : /[^.!?]*(?:[.!?]+(?:\s+|$)|$)/g, m;
      segs = [];
      while ((m = re.exec(s)) !== null) {
        if (m[0] === "") { re.lastIndex++; if (re.lastIndex > s.length) break; continue; }
        var seg = { segment: m[0], index: m.index };
        if (gr === "word") seg.isWordLike = /[\p{L}\p{N}]/u.test(m[0]);
        segs.push(seg);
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
    if (!(this instanceof Locale)) throw new TypeError("Constructor Intl.Locale requires 'new'");
    var t = canon(String(tag))[0], p = t.split("-");
    this.language = p[0];
    this.script = p.filter(function (x) { return x.length === 4; })[0];
    this.region = (o && o.region) || p.filter(function (x) { return x.length === 2 && x === x.toUpperCase() || /^\d{3}$/.test(x); })[0];
    this.baseName = [this.language, this.script, this.region].filter(Boolean).join("-");
    this.calendar = o && o.calendar; this.hourCycle = o && o.hourCycle;
  }
  Locale.prototype.toString = function () { return this.baseName; };
  Locale.prototype.maximize = function () { return this.language === "en" && !this.region ? new Locale("en-Latn-US") : this; };
  Locale.prototype.minimize = function () { return new Locale(this.language); };
  Locale.prototype.getWeekInfo = function () { return { firstDay: 7, weekend: [6, 7], minimalDays: 1 }; };
  Locale.prototype.getTextInfo = function () { return { direction: "ltr" }; };

  var LANGS = { en: "English", fr: "French", de: "German", es: "Spanish", it: "Italian", pt: "Portuguese", ja: "Japanese", zh: "Chinese", ko: "Korean", ru: "Russian", ar: "Arabic", hi: "Hindi", nl: "Dutch" };
  var REGIONS = { US: "United States", GB: "United Kingdom", AU: "Australia", CA: "Canada", DE: "Germany", FR: "France", JP: "Japan", CN: "China", IN: "India", NZ: "New Zealand" };
  function DisplayNames(locales, o) {
    if (!(this instanceof DisplayNames)) throw new TypeError("Constructor Intl.DisplayNames requires 'new'");
    canon(locales);
    if (!o || !o.type) throw new TypeError("Required option 'type' is missing");
    this._r = { locale: LOCALE, style: opt(o, "style", ["long", "short", "narrow"], "long"), type: opt(o, "type", ["language", "region", "script", "currency", "calendar", "dateTimeField"]), fallback: opt(o, "fallback", ["code", "none"], "code") };
  }
  DisplayNames.prototype.of = function (code) {
    code = String(code);
    var t = this._r.type, v;
    if (t === "language") v = LANGS[code.split("-")[0]];
    else if (t === "region") v = REGIONS[code.toUpperCase()];
    else if (t === "currency" && code.toUpperCase() === "USD") v = "US Dollar";
    return v !== undefined ? v : this._r.fallback === "code" ? code : undefined;
  };
  DisplayNames.prototype.resolvedOptions = function () { return Object.assign({}, this._r); };
  def(DisplayNames, "supportedLocalesOf", supported);

  var Intl = {};
  [["NumberFormat", NumberFormat], ["DateTimeFormat", DateTimeFormat], ["RelativeTimeFormat", RelativeTimeFormat],
    ["PluralRules", PluralRules], ["Collator", Collator], ["ListFormat", ListFormat], ["Segmenter", Segmenter],
    ["Locale", Locale], ["DisplayNames", DisplayNames]].forEach(function (p) { def(Intl, p[0], p[1]); });
  def(Intl, "getCanonicalLocales", function (l) { return canon(l).filter(function (x, i, a) { return a.indexOf(x) === i; }); });
  def(Intl, "supportedValuesOf", function (k) {
    if (k === "timeZone") return ["UTC"];
    if (k === "calendar") return ["gregory"];
    if (k === "numberingSystem") return ["latn"];
    if (k === "currency") return Object.keys(CURRENCIES).sort();
    if (k === "unit") return Object.keys(UNITS.short).sort();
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
