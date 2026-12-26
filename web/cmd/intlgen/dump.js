// Run in Chrome by intlgen: what zeropoint's Intl needs of each locale,
// read back from Chrome's own Intl (ICU's CLDR data), as templates: a
// formatToParts() of known values with the values replaced by what they
// stand for. The result goes in <html data-intl>.
(function () {
  var LOCALES = __LOCALES__;
  var REF = Date.UTC(2001, 1, 3, 4, 5, 6, 789); // Saturday 3 February 2001, 04:05:06.789 UTC
  var CURRENCIES = ["USD", "EUR", "GBP", "JPY", "CNY", "INR", "AUD", "CAD", "KRW", "BRL", "MXN", "CHF", "SEK", "RUB", "EGP", "PLN", "TRY", "HKD", "NZD"];
  var UNITS = ["byte", "kilobyte", "megabyte", "gigabyte", "terabyte", "bit", "kilobit", "megabit", "millisecond", "second", "minute", "hour", "day", "week", "month", "year",
    "meter", "kilometer", "centimeter", "millimeter", "mile", "foot", "inch", "kilogram", "gram", "pound", "liter", "milliliter", "percent", "celsius", "fahrenheit",
    "kilometer-per-hour", "mile-per-hour", "megabyte-per-second", "microsecond", "nanosecond", "acre", "degree", "fluid-ounce", "gallon", "gigabit", "hectare", "mile-scandinavian",
    "ounce", "petabyte", "stone", "terabit", "yard", "meter-per-second", "liter-per-kilometer", "mile-per-gallon"];
  var CALENDARS = ["buddhist", "chinese", "coptic", "dangi", "ethioaa", "ethiopic", "gregory", "hebrew", "indian", "islamic", "islamic-civil", "islamic-rgsa", "islamic-tbla", "islamic-umalqura", "iso8601", "japanese", "persian", "roc"];
  var DTFIELDS = ["era", "year", "quarter", "month", "weekOfYear", "weekday", "day", "dayPeriod", "hour", "minute", "second", "timeZoneName"];
  var RUNITS = ["year", "quarter", "month", "week", "day", "hour", "minute", "second"];
  var LANGS = ["en", "fr", "de", "es", "it", "pt", "ja", "zh", "ko", "ru", "ar", "hi", "nl", "pl", "sv", "tr", "uk", "he", "el", "cs", "da", "fi", "no", "nb", "hu", "ro", "th", "vi", "id", "ms", "fa", "bn", "ta", "en-US", "en-GB", "fr-CA", "pt-BR", "pt-PT", "es-MX", "zh-Hans", "zh-Hant"];
  var REGIONS = ["US", "GB", "AU", "CA", "NZ", "IE", "IN", "DE", "AT", "CH", "FR", "BE", "NL", "ES", "MX", "AR", "BR", "PT", "IT", "JP", "CN", "TW", "HK", "KR", "RU", "UA", "PL", "SE", "NO", "DK", "FI", "TR", "EG", "SA", "AE", "IL", "ZA", "NG", "KE", "SG", "MY", "ID", "TH", "VN", "PH", "GR", "CZ", "HU", "RO", "001", "150", "419"];
  var ZONES = ["America/New_York", "America/Chicago", "America/Denver", "America/Phoenix", "America/Los_Angeles", "America/Anchorage", "Pacific/Honolulu",
    "America/Toronto", "America/Vancouver", "America/Mexico_City", "America/Sao_Paulo", "Europe/London", "Europe/Dublin", "Europe/Lisbon", "Europe/Paris", "Europe/Berlin",
    "Europe/Madrid", "Europe/Rome", "Europe/Amsterdam", "Europe/Stockholm", "Europe/Warsaw", "Europe/Athens", "Europe/Istanbul", "Europe/Moscow", "Europe/Kyiv",
    "Africa/Cairo", "Asia/Jerusalem", "Asia/Dubai", "Asia/Kolkata", "Asia/Bangkok", "Asia/Jakarta", "Asia/Shanghai", "Asia/Hong_Kong", "Asia/Taipei", "Asia/Tokyo",
    "Asia/Seoul", "Asia/Singapore", "Australia/Perth", "Australia/Adelaide", "Australia/Brisbane", "Australia/Sydney", "Pacific/Auckland",
    "America/Bogota", "America/Lima", "America/Argentina/Buenos_Aires", "America/Santiago", "America/Caracas", "America/Halifax", "America/St_Johns",
    "Africa/Johannesburg", "Africa/Lagos", "Africa/Nairobi", "Asia/Karachi", "Asia/Manila", "Asia/Ho_Chi_Minh", "Asia/Riyadh", "Europe/Zurich", "Europe/Brussels",
    "Europe/Vienna", "Europe/Helsinki", "Europe/Oslo", "Europe/Copenhagen", "Europe/Prague", "Europe/Kiev"];
  var SCRIPTS = ["Latn", "Cyrl", "Arab", "Hans", "Hant", "Jpan", "Kore", "Deva", "Grek", "Hebr", "Thai"];

  // A part list as a template: literals kept, values given a token.
  function tmpl(parts, tok) {
    var out = [];
    parts.forEach(function (p) {
      if (p.type === "literal") {
        if (out.length && typeof out[out.length - 1] === "string") out[out.length - 1] += p.value;
        else out.push(p.value);
      } else out.push(tok(p));
    });
    return out;
  }
  function numberRun(parts) {
    // Integer, group, decimal and fraction parts become one "#".
    var out = [], inNum = false;
    parts.forEach(function (p) {
      if (p.type === "integer" || p.type === "group" || p.type === "decimal" || p.type === "fraction") {
        if (!inNum) out.push({ type: "#" });
        inNum = true;
      } else { inNum = false; out.push(p); }
    });
    return out;
  }
  function numTok(p) {
    switch (p.type) {
      case "#": return ["#"];
      case "minusSign": return ["-"];
      case "plusSign": return ["+"];
      case "percentSign": return ["%", p.value];
      case "currency": return [CUR_SYM.indexOf(p.value) >= 0 ? "¤" : p.value === "USD" ? "¤c" : "¤n"];
      case "unit": return ["u", p.value];
      case "compact": return ["c", p.value];
      default: return [p.type, p.value];
    }
  }

  var CUR_SYM = ["$"];
  function samples(loc, type) {
    // The smallest integers (and a decimal) of each plural category.
    var pr = new Intl.PluralRules(loc, { type: type }), out = {};
    for (var n = 0; n < 200; n++) { var c = pr.select(n); if (!(c in out)) out[c] = n; }
    [1.5, 0.5, 2.5, 1.1].forEach(function (n) { var c = pr.select(n); if (!(c in out)) out[c] = n; });
    return out;
  }

  function dates(loc) {
    var D = {};
    function dtf(o) { return new Intl.DateTimeFormat(loc, Object.assign({ timeZone: "UTC" }, o)); }
    function names(o, key, n, at) {
      var out = [];
      for (var i = 0; i < n; i++) {
        var p = dtf(o).formatToParts(at(i));
        out.push(p.filter(function (x) { return x.type === key; })[0].value);
      }
      return out;
    }
    var mon = function (i) { return Date.UTC(2001, i, 3); };
    var wd = function (i) { return Date.UTC(2001, 0, 7 + i); }; // 7 January 2001 is a Sunday
    D.months = {}; D.monthsAlone = {}; D.days = {}; D.daysAlone = {};
    ["long", "short", "narrow"].forEach(function (w) {
      D.months[w] = names({ month: w, day: "numeric" }, "month", 12, mon);
      D.monthsAlone[w] = names({ month: w }, "month", 12, mon);
      D.days[w] = names({ weekday: w, day: "numeric" }, "weekday", 7, wd);
      D.daysAlone[w] = names({ weekday: w }, "weekday", 7, wd);
    });
    D.eras = {};
    ["long", "short", "narrow"].forEach(function (w) {
      var f = dtf({ era: w, year: "numeric" });
      var bc = new Date(0); bc.setUTCFullYear(-5, 1, 3);
      D.eras[w] = [bc, REF].map(function (t) { return f.formatToParts(t).filter(function (x) { return x.type === "era"; })[0].value; });
    });
    var h12 = dtf({ hour: "numeric", hour12: true });
    D.ampm = [REF, REF + 12 * 3600e3].map(function (t) {
      var p = h12.formatToParts(t).filter(function (x) { return x.type === "dayPeriod"; })[0];
      return p ? p.value : "";
    });
    D.hourCycle = dtf({ hour: "numeric" }).resolvedOptions().hourCycle;
    D.calendar = dtf({}).resolvedOptions().calendar;
    // Flexible day periods ("in the morning"), by hour, where the
    // locale's 12-hour times use them.
    var per = [], flex = false, ts12 = dtf({ timeStyle: "short", hour12: true });
    for (var hh = 0; hh < 24; hh++) {
      var dp = ts12.formatToParts(Date.UTC(2001, 1, 3, hh, 30)).filter(function (x) { return x.type === "dayPeriod"; })[0];
      per.push(dp ? dp.value : "");
      if (dp && dp.value !== D.ampm[hh < 12 ? 0 : 1]) flex = true;
    }
    if (flex) D.periods = per;
    // What the dayPeriod option shows, by hour and width, and at noon.
    D.dayPeriods = {}; D.noon = {};
    ["long", "short", "narrow"].forEach(function (w) {
      var f = dtf({ hour: "numeric", minute: "numeric", dayPeriod: w, hour12: true }), alone = dtf({ dayPeriod: w });
      var at = function (h, m) {
        var t = Date.UTC(2001, 1, 3, h, m), x = f.formatToParts(t).concat(alone.formatToParts(t)).filter(function (x) { return x.type === "dayPeriod"; })[0];
        return x ? x.value : "";
      };
      D.dayPeriods[w] = Array.from({ length: 24 }, function (_, h) { return at(h, 30); });
      D.noon[w] = at(12, 0);
    });

    // Patterns: a template for each combination of options.
    function tok(o, f) {
      var hc = f.resolvedOptions().hourCycle;
      return function (p) {
        var v = p.value;
        switch (p.type) {
          case "weekday":
            var ww = o.weekday || "long";
            if (D.days[ww].indexOf(v) < 0 && D.daysAlone[ww].indexOf(v) < 0) {
              // A width other than asked.
              for (var wk in D.days) if (D.days[wk].indexOf(v) >= 0) return ["E", wk];
            }
            return D.days[o.weekday] && D.days[o.weekday].indexOf(v) >= 0 ? ["E", o.weekday || "long"] : ["c", o.weekday || "long"];
          case "era": return ["G", o.era || "short"];
          case "year": return [v.length === 2 && o.year !== "numeric" ? "yy" : "y"];
          case "month":
            if (/^\d+$/.test(localDigits(loc, v))) return [localDigits(loc, v).length === 2 ? "MM" : "M"];
            var w = o.month || (o.dateStyle === "medium" ? "short" : "long");
            if (["long", "short", "narrow"].indexOf(w) < 0) w = "long";
            if (D.months[w].indexOf(v) >= 0) return ["MMM", w];
            if (D.monthsAlone[w].indexOf(v) >= 0) return ["LLL", w];
            // A width other than asked: find it.
            for (var k in D.months) if (D.months[k].indexOf(v) >= 0) return ["MMM", k];
            for (k in D.monthsAlone) if (D.monthsAlone[k].indexOf(v) >= 0) return ["LLL", k];
            return ["?", v];
          case "day": return [localDigits(loc, v).length === 2 ? "dd" : "d"];
          case "hour": return [(hc === "h11" || hc === "h12" ? "h" : "H") + (localDigits(loc, v).length === 2 ? "h" : "").replace("h", hc === "h11" || hc === "h12" ? "h" : "H")];
          case "minute": return [localDigits(loc, v).length === 2 ? "mm" : "m"];
          case "second": return [localDigits(loc, v).length === 2 ? "ss" : "s"];
          case "fractionalSecond": return ["S", v.length];
          case "dayPeriod": return o.dayPeriod ? ["B", o.dayPeriod] : [p.value === D.ampm[0] || p.value === D.ampm[1] ? "a" : "B"];
          case "timeZoneName": return ["z", o.timeZoneName || (o.timeStyle === "full" ? "long" : "short")];
          case "relatedYear": return ["r"];
          case "yearName": return ["U"];
          default: return ["?", p.type + ":" + v];
        }
      };
    }
    function pattern(o) {
      var f = dtf(o);
      return { t: tmpl(f.formatToParts(REF), tok(o, f)), hc: f.resolvedOptions().hourCycle };
    }
    D.patterns = {};
    function add(o) { D.patterns[key(o)] = pattern(o); }
    var styles = ["full", "long", "medium", "short"];
    styles.forEach(function (d) {
      add({ dateStyle: d }); add({ timeStyle: d });
      [true, false].forEach(function (c) { add({ timeStyle: d, hour12: c }); });
      styles.forEach(function (t) {
        add({ dateStyle: d, timeStyle: t });
        [true, false].forEach(function (c) { add({ dateStyle: d, timeStyle: t, hour12: c }); });
      });
    });
    // What toLocaleString() and friends ask for.
    [undefined, true, false].forEach(function (c) {
      add(clean({ year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "numeric", second: "numeric", hour12: c }));
      add(clean({ hour: "numeric", minute: "numeric", second: "numeric", hour12: c }));
      add(clean({ year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "numeric", hour12: c }));
    });
    ["long", "short", "narrow"].forEach(function (w) {
      add({ dayPeriod: w });
      [undefined, true, false].forEach(function (c) {
        add(clean({ hour: "numeric", dayPeriod: w, hour12: c }));
        add(clean({ hour: "numeric", minute: "2-digit", dayPeriod: w, hour12: c }));
        add(clean({ hour: "numeric", minute: "2-digit", second: "2-digit", dayPeriod: w, hour12: c }));
      });
    });
    // Each style's date and time glue, from dateStyle X with timeStyle short.
    D.glue = {};
    styles.forEach(function (d) {
      var whole = D.patterns[key({ dateStyle: d, timeStyle: "short" })].t;
      var date = D.patterns[key({ dateStyle: d })].t, time = D.patterns[key({ timeStyle: "short" })].t;
      D.glue[d] = glue(whole, date, time);
    });
    var W = [undefined, "long", "short", "narrow"], Y = [undefined, "numeric", "2-digit"],
      M = [undefined, "numeric", "2-digit", "long", "short", "narrow"], Dd = [undefined, "numeric", "2-digit"];
    W.forEach(function (w) { Y.forEach(function (y) { M.forEach(function (m) { Dd.forEach(function (d) {
      if (!w && !y && !m && !d) return;
      add(clean({ weekday: w, year: y, month: m, day: d }));
    }); }); }); });
    var H = [undefined, "numeric", "2-digit"], times = [];
    H.forEach(function (h) { H.forEach(function (mi) { H.forEach(function (s) {
      if (!h && !mi && !s) return;
      [undefined, true, false].forEach(function (c) {
        var o = clean({ hour: h, minute: mi, second: s, hour12: h ? c : undefined });
        if (!h && c !== undefined) return;
        times.push(o); add(o);
      });
    }); }); });
    ["short", "long", "shortOffset", "longOffset"].forEach(function (z) {
      add({ hour: "numeric", timeZoneName: z });
      add({ hour: "numeric", minute: "2-digit", second: "2-digit", timeZoneName: z });
      add({ hour: "2-digit", minute: "2-digit", timeZoneName: z });
      add({ year: "numeric", month: "short", day: "numeric", hour: "numeric", minute: "2-digit", timeZoneName: z });
      add({ hour: "numeric", minute: "2-digit", timeZoneName: z });
      add({ year: "numeric", month: "numeric", day: "numeric", timeZoneName: z });
    });
    add({ hour: "numeric", minute: "2-digit", second: "2-digit", fractionalSecondDigits: 3 });
    add({ minute: "2-digit", second: "2-digit", fractionalSecondDigits: 3 });
    eraOpts().forEach(add);
    // Common mixes of a date and a time, whole (ICU has patterns for them).
    var mixD = [{ month: "short", day: "numeric" }, { month: "long", day: "numeric" }, { month: "numeric", day: "numeric" },
      { year: "numeric", month: "short", day: "numeric" }, { year: "numeric", month: "long", day: "numeric" },
      { year: "numeric", month: "numeric", day: "numeric" }, { year: "numeric", month: "2-digit", day: "2-digit" },
      { weekday: "short", month: "short", day: "numeric" }, { weekday: "long", month: "long", day: "numeric" },
      { weekday: "short", year: "numeric", month: "short", day: "numeric" }, { weekday: "long", year: "numeric", month: "long", day: "numeric" },
      { weekday: "short" }, { weekday: "long" }, { day: "numeric" }, { month: "short" }, { year: "numeric", month: "short" }];
    var mixT = [{ hour: "numeric", minute: "2-digit" }, { hour: "2-digit", minute: "2-digit" }, { hour: "numeric", minute: "2-digit", second: "2-digit" },
      { hour: "2-digit", minute: "2-digit", second: "2-digit" }, { hour: "numeric" }];
    mixD.forEach(function (d) { mixT.forEach(function (t) { [undefined, true, false].forEach(function (c) {
      add(clean(Object.assign({}, d, t, { hour12: c })));
    }); }); });
    // Dates and times with a zone (ZonedDateTime's toLocaleString, for one).
    ["short", "long"].forEach(function (z) {
      [undefined, true, false].forEach(function (c) {
        add(clean({ year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "numeric", second: "numeric", hour12: c, timeZoneName: z }));
      });
    });
    // Ranges, by the largest field the ends differ in (y, M, d; a, the
    // half of the day; h, m): what's before both, each end, what's
    // between and what's after. A section of its own (see below).
    var R = D.ranges = {}, R1 = Date.UTC(2001, 1, 3, 4, 5);
    var DAYS = [["y", Date.UTC(2002, 4, 6, 4, 5)], ["M", Date.UTC(2001, 4, 6, 4, 5)], ["d", Date.UTC(2001, 1, 7, 4, 5)]];
    var CLOCK = [["a", Date.UTC(2001, 1, 3, 17, 8)], ["h", Date.UTC(2001, 1, 3, 6, 8)], ["m", Date.UTC(2001, 1, 3, 4, 8)]];
    function range(o, ends) {
      var f = dtf(o), x = {};
      ends.forEach(function (pr) {
        var ps = f.formatRangeToParts(R1, pr[1]), start = [], end = [], lead = [], mid = [], tail = [], o2 = o;
        ps.forEach(function (q) {
          if (q.type === "timeZoneName" && (o.timeZoneName === "long" || o.timeStyle === "full") && q.value === "UTC") o2 = Object.assign({}, o, { timeZoneName: "short" });
          if (q.source === "startRange") start.push(q);
          else if (q.source === "endRange") end.push(q);
          else (!start.length ? lead : end.length ? tail : mid).push(q);
        });
        if (!start.length || !end.length) return;
        var t = tok(o2, f);
        x[pr[0]] = [tmpl(lead, t), tmpl(start, t), mid.map(function (q) { return q.value; }).join(""), tmpl(end, t), tmpl(tail, t)];
      });
      R[key(o)] = x;
    }
    styles.forEach(function (d) { range({ dateStyle: d }, DAYS); });
    eraOpts().forEach(function (o) { range(o, DAYS); });
    W.forEach(function (w) { Y.forEach(function (y) { M.forEach(function (m) { Dd.forEach(function (d) {
      if (w || y || m || d) range(clean({ weekday: w, year: y, month: m, day: d }), DAYS);
    }); }); }); });
    ["long", "short", "narrow"].forEach(function (w) {
    });
    ["numeric", "2-digit"].forEach(function (h) { [undefined, "2-digit"].forEach(function (mi) { [undefined, "short", "long"].forEach(function (z) {
      [undefined, true, false].forEach(function (c) { range(clean({ hour: h, minute: mi, hour12: c, timeZoneName: z }), CLOCK); });
    }); }); });
    var ALL = DAYS.concat(CLOCK.slice(0, 2));
    styles.forEach(function (d) { styles.forEach(function (t) { range({ dateStyle: d, timeStyle: t }, ALL); }); });
    mixD.forEach(function (d) {
      range(Object.assign({}, d, { hour: "numeric" }), ALL);
      range(Object.assign({}, d, { hour: "numeric", minute: "2-digit" }), ALL);
    });
    // A day's times: how they follow its date.
    (function () {
      var ps = dtf({ year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "2-digit" }).formatRangeToParts(R1, R1 + 7200e3);
      var isT = function (q) { return /^(hour|minute|dayPeriod)$/.test(q.type); }, isD = function (q) { return /^(year|month|day)$/.test(q.type); };
      var t0 = ps.findIndex(isT), d0 = ps.findIndex(isD), first = d0 < t0;
      var from = 0, to = ps.length;
      ps.forEach(function (q, i) { if (first ? isD(q) : isT(q)) from = i + 1; });
      for (var i = from; i < ps.length; i++) if (first ? isT(ps[i]) : isD(ps[i])) { to = i; break; }
      var lit = ps.slice(from, to).map(function (q) { return q.value; }).join("");
      // (less what ends the date, or the time, anyway)
      var own = D.patterns[key(first ? { year: "numeric", month: "numeric", day: "numeric" } : { hour: "numeric", minute: "2-digit" })].t;
      own = own[own.length - 1];
      if (typeof own === "string" && lit.indexOf(own) === 0) lit = lit.slice(own.length);
      R.glue = { dateFirst: first, lit: lit };
    })();
    // What's between two times (or dates with times) in full.
    R.sep = dtf({ year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "2-digit" }).formatRangeToParts(R1, DAYS[0][1])
      .filter(function (p) { return p.source === "shared"; }).map(function (p) { return p.value; }).join("");
    // The range separator.
    var rf = dtf({ year: "numeric", month: "numeric", day: "numeric" }).formatRangeToParts(REF, REF + 400 * 864e5);
    D.rangeSep = rf.filter(function (p) { return p.source === "shared"; }).map(function (p) { return p.value; }).join("");
    // GMT offsets: their pattern and zero ("GMT").
    var offs = {};
    ["shortOffset", "longOffset"].forEach(function (z) {
      offs[z] = ["Asia/Kolkata", "America/Los_Angeles", "UTC"].map(function (zone) {
        var p = new Intl.DateTimeFormat(loc, { timeZone: zone, timeZoneName: z }).formatToParts(REF);
        return p.filter(function (x) { return x.type === "timeZoneName"; })[0].value;
      });
    });
    D.offsets = offs;
    // Zones' names, by offset (standard and summer time, now and some time
    // ago): those that have any but their offset, and the ones named as
    // others are (zoneAlias).
    D.zones = {}; D.zoneAlias = {};
    var byNames = {};
    ZONES.concat(Intl.supportedValuesOf("timeZone")).forEach(function (zone) {
      if (D.zones[zone] || D.zoneAlias[zone]) return;
      var x = {}, named = false;
      var clock = new Intl.DateTimeFormat("en-US", { timeZone: zone, timeZoneName: "longOffset" });
      var fs = ["short", "long", "longOffset"].map(function (z) { return new Intl.DateTimeFormat(loc, { timeZone: zone, timeZoneName: z }); });
      function name(f, t) { return f.formatToParts(t).filter(function (q) { return q.type === "timeZoneName"; })[0].value; }
      [Date.UTC(2001, 0, 15), Date.UTC(2001, 6, 15), Date.UTC(2024, 0, 15), Date.UTC(2024, 6, 15)].forEach(function (t) {
        var m = /([+-])(\d\d):(\d\d)$/.exec(name(clock, t)), off = m ? (m[1] === "-" ? -1 : 1) * (m[2] * 60 + +m[3]) : 0;
        x[off] = { short: name(fs[0], t), long: name(fs[1], t) };
        if (x[off].long !== name(fs[2], t)) named = true;
      });
      if (!named && ZONES.indexOf(zone) < 0) return;
      var j = JSON.stringify(x);
      if (byNames[j] && ZONES.indexOf(zone) < 0) D.zoneAlias[zone] = byNames[j];
      else { D.zones[zone] = x; byNames[j] = byNames[j] || zone; }
    });
    D.utc = {};
    ["short", "long"].forEach(function (z) {
      var p = new Intl.DateTimeFormat(loc, { timeZone: "UTC", timeZoneName: z }).formatToParts(REF);
      D.utc[z] = p.filter(function (x) { return x.type === "timeZoneName"; })[0].value;
    });
    return D;
  }
  // The other calendars, each what differs from the locale's own: months'
  // and eras' names, and the dates' patterns and ranges, as indexes into
  // a table of templates (T), in the order of their keys (K).
  function calendars(loc, D) {
    var out = { T: [], K: [], C: {} }, seen = {}, sets = {};
    function id(x) { var j = JSON.stringify(x); if (!(j in seen)) { seen[j] = out.T.length; out.T.push(x); } return seen[j]; }
    // set is a list of indexes, shared by calendars that have the same.
    function set(l) { return id(l); }
    var W3 = ["long", "short", "narrow"], styles = ["full", "long", "medium", "short"];
    var W = [undefined, "long", "short", "narrow"], Y = [undefined, "numeric", "2-digit"],
      M = [undefined, "numeric", "2-digit", "long", "short", "narrow"], Dd = [undefined, "numeric", "2-digit"], opts = [];
    styles.forEach(function (d) { opts.push({ dateStyle: d }); });
    W.forEach(function (w) { Y.forEach(function (y) { M.forEach(function (m) { Dd.forEach(function (d) {
      if (w || y || m || d) opts.push(clean({ weekday: w, year: y, month: m, day: d }));
    }); }); }); });
    opts = opts.concat(eraOpts());
    styles.forEach(function (d) { styles.forEach(function (t) { opts.push({ dateStyle: d, timeStyle: t }); }); });
    [undefined, true, false].forEach(function (c) {
      ["numeric", undefined].forEach(function (s) { opts.push(clean({ year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "numeric", second: s, hour12: c })); });
    });
    var times = [{ timeStyle: "short" }, { timeStyle: "medium" }];
    [undefined, true, false].forEach(function (c) { ["numeric", "2-digit"].forEach(function (h) {
      times.push(clean({ hour: h, hour12: c }), clean({ hour: h, minute: "2-digit", hour12: c }), clean({ hour: h, minute: "2-digit", second: "2-digit", hour12: c }));
    }); });
    out.K = opts.map(key);
    CALENDARS.filter(function (c) { return c !== D.calendar; }).forEach(function (cal) {
      var tcal = { islamic: "islamic-tbla", "islamic-rgsa": "islamic-tbla" }[cal] || cal, C = out.C[cal] = {};
      function dtf(o) { return new Intl.DateTimeFormat(loc, Object.assign({ timeZone: "UTC", calendar: cal }, o)); }
      function at(o, off) { return Temporal.PlainDate.from(Object.assign({ calendar: tcal }, o)).toZonedDateTime("UTC").epochMilliseconds + (off || 0); }
      function part(ps, t) { var x = ps.filter(function (q) { return q.type === t; })[0]; return x ? x.value : ""; }
      var now = Temporal.PlainDate.from("2024-06-15").withCalendar(tcal).year, clock = 4 * 3600e3 + 5 * 60e3;
      var lunar = cal === "chinese" || cal === "dangi", hebrew = cal === "hebrew";
      if (cal === "japanese") now = 2024;
      // Months, by their codes' numbers; "L" for leap ones, "+" for
      // Adar in a leap year.
      var codes = {};
      for (var y = now - 3; y < now + 1; y++) {
        var d = Temporal.PlainDate.from({ year: y, month: 1, day: 3, calendar: tcal });
        for (var i = 1; i <= d.monthsInYear; i++) {
          var x = d.with({ month: i }), n = String(+x.monthCode.slice(1, 3));
          if (x.monthCode.length > 3) n += "L"; else if (hebrew && n === "6" && x.inLeapYear) n = "6+";
          if (lunar && /L/.test(n) && !codes.leap) codes.leap = [n, x];
          if (!(lunar && /L/.test(n)) && !codes[n]) codes[n] = x;
        }
      }
      var leap = codes.leap; delete codes.leap;
      var ms = function (x) { return x.toZonedDateTime("UTC").epochMilliseconds; };
      C.months = {}; C.monthsAlone = {}; C.monthsFull = {};
      W3.forEach(function (w) {
        [["months", { month: w, day: "numeric" }], ["monthsAlone", { month: w }], ["monthsFull", { year: "numeric", month: w, day: "numeric" }]].forEach(function (k) {
          var f = dtf(k[1]), r = {};
          for (var n in codes) r[n] = part(f.formatToParts(ms(codes[n])), "month");
          if (leap) {
            var v = part(f.formatToParts(ms(leap[1])), "month"), base = r[parseInt(leap[0], 10)];
            r.leap = v.indexOf(base) >= 0 ? v.replace(base, "{0}") : v;
          }
          C[k[0]][w] = r;
        });
      });
      if (leap) {
        var lv = localDigits(loc, part(dtf({ year: "numeric", month: "numeric", day: "numeric" }).formatToParts(ms(leap[1])), "month"));
        C.leap = /\d/.test(lv) ? lv.replace(/\d+/, "{0}") : C.months.narrow.leap;
        // The sixty years' names, from 1984.
        var fy = dtf({ year: "numeric", month: "long", day: "numeric" });
        C.years = Array.from({ length: 60 }, function (_, i) { return part(fy.formatToParts(Date.UTC(1984 + i, 6, 1)), "yearName"); });
      }
      // Eras.
      var ERAS = { japanese: { reiwa: [2024], heisei: [2000], showa: [1960], taisho: [1920], meiji: [1890] }, roc: { roc: [2000], broc: [1900] }, gregory: { ce: [2000], bce: [-10] },
        ethiopic: { am: [2000], aa: [-10] } }[cal] || { "": [2000] };
      C.eras = {};
      W3.forEach(function (w) {
        var f = dtf({ era: w, year: "numeric" }), r = C.eras[w] = {};
        for (var e in ERAS) { var t = new Date(0); t.setUTCFullYear(ERAS[e][0], 5, 15); r[e] = part(f.formatToParts(t), "era"); }
        if (cal === "japanese") {
          var g = new Intl.DateTimeFormat(loc, { timeZone: "UTC", calendar: "gregory", era: w, year: "numeric" });
          r.ce = part(g.formatToParts(0), "era"); r.bce = part(g.formatToParts(new Date(Date.UTC(-10, 5, 5))), "era");
        }
      });
      // Weekdays' and the day's parts' names, where they're its own.
      [["days", { day: "numeric" }], ["daysAlone", {}]].forEach(function (k) {
        var x = {};
        W3.forEach(function (w) {
          var f = dtf(Object.assign({ weekday: w }, k[1]));
          x[w] = Array.from({ length: 7 }, function (_, i) { return part(f.formatToParts(Date.UTC(2001, 0, 7 + i)), "weekday"); });
        });
        if (JSON.stringify(x) !== JSON.stringify(D[k[0]])) C[k[0]] = x;
      });
      var ts12 = dtf({ timeStyle: "short", dateStyle: "medium", hour12: true });
      var per = Array.from({ length: 24 }, function (_, h) { return part(ts12.formatToParts(Date.UTC(2001, 1, 3, h, 30)), "dayPeriod"); });
      if (JSON.stringify(per) !== JSON.stringify(D.periods || D.ampm.map(function (a) { return Array(12).fill(a); }).flat())) C.periods = per;
      // (a year, a month and a day of one digit, but for the year)
      var base = Temporal.PlainDate.from(cal === "japanese" ? { year: 2024, month: 2, day: 3, calendar: tcal } : { year: now, month: 2, day: 3, calendar: tcal });
      var R1 = ms(base) + clock, first = cal === "japanese" ? Date.UTC(2019, 5, 3) : 0;
      function tok(o, f) {
        var hc = f.resolvedOptions().hourCycle;
        return function (p) {
          var v = p.value, a = localDigits(loc, v), num = /^\d+$/.test(a);
          // (Chinese numerals: as digits, or as the days are counted)
          var alt = num ? null : /^[\u521d\u5eff\u5341]/.test(v) && p.type === "day" ? "hanidays" : /^[\u3007\u4e00\u4e8c\u4e09\u56db\u4e94\u516d\u4e03\u516b\u4e5d]+$/.test(v) ? "hanidec" : null;
          switch (p.type) {
            case "weekday":
              if (num) return ["e"]; // (Korean ranges, by number)
              var ws = [o.weekday || "long", "long", "short", "narrow"], i;
              for (i = 0; i < 4; i++) if ((C.days || D.days)[ws[i]].indexOf(v) >= 0) return ["E", ws[i]];
              for (i = 0; i < 4; i++) if ((C.daysAlone || D.daysAlone)[ws[i]].indexOf(v) >= 0) return ["c", ws[i]];
              return ["?", v];
            case "era":
              var es = [o.era || "short", "short", "long", "narrow"];
              for (i = 0; i < 4; i++) for (var e in C.eras[es[i]]) if (C.eras[es[i]][e] === v) return ["G", es[i]];
              return ["G", o.era || "short"];
            case "year":
              if (first && num && a.length < 3) return a.length === 2 ? ["yy"] : f.formatToParts(first).some(function (q) { return q.type === "year" && q.value === "\u5143"; }) ? ["y", "jpan"] : ["y"];
              return alt ? ["y", alt] : [a.length === 2 && (o.year === "2-digit" || !lunar) ? "yy" : "y"];
            case "relatedYear": return alt ? ["r", alt] : ["r"];
            case "yearName": return ["U"];
            case "month":
              if (num && C.months[o.month] && C[o.day ? "months" : "monthsAlone"][o.month][2] === v) return [o.day ? "MMM" : "LLL", o.month];
              if (num) return [a.length === 2 ? "MM" : "M"];
              var mw = [o.month || (o.dateStyle === "medium" ? "short" : "long"), "long", "short", "narrow"];
              for (i = 0; i < 4; i++) if (C.months[mw[i]]) for (var n in C.months[mw[i]]) if (C.months[mw[i]][n] === v) return ["MMM", mw[i]];
              for (i = 0; i < 4; i++) if (C.monthsAlone[mw[i]]) for (n in C.monthsAlone[mw[i]]) if (C.monthsAlone[mw[i]][n] === v) return ["LLL", mw[i]];
              for (i = 0; i < 4; i++) if (C.monthsFull[mw[i]]) for (n in C.monthsFull[mw[i]]) if (C.monthsFull[mw[i]][n] === v) return ["MMF", mw[i]];
              return ["?", v];
            case "day": return alt ? ["d", alt] : [a.length === 2 ? "dd" : "d"];
            case "hour": var h = hc === "h11" || hc === "h12" ? "h" : "H"; return [a.length === 2 ? h + h : h];
            case "minute": return [a.length === 2 ? "mm" : "m"];
            case "second": return [a.length === 2 ? "ss" : "s"];
            case "dayPeriod": return [v === D.ampm[0] || v === D.ampm[1] ? "a" : "B"];
            case "timeZoneName": return ["z", o.timeStyle === "full" ? "long" : "short"];
            default: return ["?", p.type + ":" + v];
          }
        };
      }
      C.p = set(opts.map(function (o) { var f = dtf(o); return id(tmpl(f.formatToParts(R1), tok(o, f))); }));
      var later = [["y", base.add({ years: 1, months: 4, days: 3 })], ["M", base.add({ months: 4, days: 3 })], ["d", base.add({ days: 4 })]].map(function (q) { return [q[0], ms(q[1]) + clock]; });
      C.r = set(opts.map(function (o) {
        var f = dtf(o), x = {}, t = tok(o, f);
        later.forEach(function (pr) {
          var start = [], end = [], lead = [], mid = [], tail = [];
          f.formatRangeToParts(R1, pr[1]).forEach(function (q) {
            if (q.source === "startRange") start.push(q);
            else if (q.source === "endRange") end.push(q);
            else (!start.length ? lead : end.length ? tail : mid).push(q);
          });
          if (start.length && end.length) x[pr[0]] = [id(tmpl(lead, t)), id(tmpl(start, t)), id(mid.map(function (q) { return q.value; }).join("")), id(tmpl(end, t)), id(tmpl(tail, t))];
        });
        return id(x);
      }));
      // Its times, where they aren't the locale's usual.
      C.times = {};
      times.forEach(function (o) {
        var f = dtf(o), t = tmpl(f.formatToParts(R1), tok(o, f)), k = key(o);
        if (D.patterns[k] && JSON.stringify(D.patterns[k].t) !== JSON.stringify(t)) C.times[k] = t;
      });
      C.sep = dtf({ year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "2-digit" }).formatRangeToParts(R1, later[0][1])
        .filter(function (p) { return p.source === "shared"; }).map(function (p) { return p.value; }).join("");
      C.glue = {};
      styles.forEach(function (d) {
        var o = { dateStyle: d, timeStyle: "short" }, f = dtf(o), whole = tmpl(f.formatToParts(R1), tok(o, f));
        var g = glue(whole, out.T[out.T[C.p][styles.indexOf(d)]], C.times["timeStyle=short"] || D.patterns["timeStyle=short"].t);
        if (g && JSON.stringify(g) !== JSON.stringify(D.glue[d])) C.glue[d] = g;
      });
    });
    return out;
  }
  // eraOpts are the combinations with an era.
  function eraOpts() {
    var out = [];
    ["long", "short", "narrow"].forEach(function (w) {
      out.push({ era: w, year: "numeric" }, { era: w, year: "numeric", month: "2-digit", day: "2-digit" }, { weekday: "long", era: w, year: "numeric", month: "long", day: "numeric" },
        { weekday: "short", era: w, year: "numeric", month: "short", day: "numeric" });
      ["numeric", "2-digit", "long", "short"].forEach(function (m) { out.push({ era: w, year: "numeric", month: m }); });
      ["numeric", "long", "short"].forEach(function (m) { out.push({ era: w, year: "numeric", month: m, day: "numeric" }); });
    });
    return out;
  }
  function clean(o) { var r = {}; for (var k in o) if (o[k] !== undefined) r[k] = o[k]; return r; }
  function key(o) {
    return ["dateStyle", "timeStyle", "weekday", "era", "year", "month", "day", "dayPeriod", "hour", "minute", "second", "fractionalSecondDigits", "hour12", "timeZoneName"]
      .filter(function (k) { return o[k] !== undefined; }).map(function (k) { return k + "=" + o[k]; }).join(",");
  }
  function glue(whole, date, time) {
    // whole is date, a literal, time (or time first): the literal, and the order.
    // (a literal at the date's or the time's edge runs into it)
    function after(whole, x) {
      for (var i = 0; i < x.length; i++) {
        if (JSON.stringify(whole[i]) === JSON.stringify(x[i])) continue;
        if (i < x.length - 1 || typeof x[i] !== "string" || typeof whole[i] !== "string" || whole[i].indexOf(x[i]) !== 0) return null;
        return [whole[i].slice(x[i].length)].concat(whole.slice(i + 1));
      }
      return whole.slice(x.length);
    }
    function back(x) { return x.map(function (t) { return typeof t === "string" ? Array.from(t).reverse().join("") : t; }).reverse(); }
    for (var k = 0; k < 2; k++) {
      var rest = after(whole, k ? time : date);
      if (rest) rest = after(back(rest), back(k ? date : time));
      if (rest && rest.length < 2 && (!rest.length || typeof rest[0] === "string")) return { dateFirst: !k, lit: rest.length ? back(rest)[0] : "" };
    }
    return null;
  }
  var DIGITS = {};
  function localDigits(loc, s) {
    // s with the locale's digits made ASCII.
    var d = DIGITS[loc];
    if (!d) {
      d = DIGITS[loc] = new Intl.NumberFormat(loc, { useGrouping: false }).format(1234567890).split("");
      d = DIGITS[loc] = [d[9], d[0], d[1], d[2], d[3], d[4], d[5], d[6], d[7], d[8]];
    }
    return Array.from(s).map(function (c) { var i = d.indexOf(c); return i >= 0 ? String(i) : c; }).join("");
  }

  function numbers(loc, signs) {
    var N = {};
    var nf = new Intl.NumberFormat(loc, { maximumFractionDigits: 3 });
    var p = nf.formatToParts(-1234567.891);
    function first(ps, t) { var x = ps.filter(function (q) { return q.type === t; })[0]; return x ? x.value : ""; }
    var cp = new Intl.NumberFormat(loc, { style: "currency", currency: "USD" }).formatToParts(1234567.5);
    N.currencyGroup = first(cp, "group"); N.currencyDecimal = first(cp, "decimal");
    N.group = first(p, "group"); N.decimal = first(p, "decimal"); N.minus = first(p, "minusSign");
    N.plus = first(new Intl.NumberFormat(loc, { signDisplay: "always" }).formatToParts(1), "plusSign");
    N.digits = new Intl.NumberFormat(loc, { useGrouping: false }).format(1234567890).split("");
    N.digits = [N.digits[9]].concat(N.digits.slice(0, 9));
    N.nu = nf.resolvedOptions().numberingSystem;
    var ints = new Intl.NumberFormat(loc).formatToParts(1234567890).filter(function (q) { return q.type === "integer"; }).map(function (q) { return q.value.length; });
    N.primary = ints[ints.length - 1]; N.secondary = ints.length > 2 ? ints[ints.length - 2] : N.primary;
    N.minGroup = new Intl.NumberFormat(loc).formatToParts(1234).some(function (q) { return q.type === "group"; }) ? 1 : 2;
    N.nan = new Intl.NumberFormat(loc).format(NaN); N.inf = new Intl.NumberFormat(loc).format(Infinity);
    N.exp = first(new Intl.NumberFormat(loc, { notation: "scientific" }).formatToParts(1234), "exponentSeparator");
    function t(o, v) { return tmpl(numberRun(new Intl.NumberFormat(loc, o).formatToParts(v)), numTok); }
    // The signs and patterns of the other numbering systems that have
    // their own: Arabic's two, and Latin's where the locale's is one.
    N.sys = {};
    if (loc.indexOf("-u-") < 0) ["arab", "arabext", "latn"].forEach(function (nu) {
      if (nu === N.nu) return;
      var x = numbers(loc + "-u-nu-" + nu, true), y = N.sys[nu] = {};
      ["currencyGroup", "currencyDecimal", "group", "decimal", "minus", "plus", "nan", "exp", "decimalT", "percentT", "currencyT"].forEach(function (k) { y[k] = x[k]; });
    });
    N.decimalT = [t({}, 1.5), t({}, -1.5)];
    N.percentT = [t({ style: "percent" }, 0.5), t({ style: "percent" }, -0.5)];
    N.sci = t({ notation: "scientific" }, 1234);
    CUR_SYM = ["symbol", "narrowSymbol"].map(function (d) { return first(new Intl.NumberFormat(loc, { style: "currency", currency: "USD", currencyDisplay: d }).formatToParts(1), "currency"); });
    N.currencyT = {};
    ["symbol", "narrowSymbol", "code", "name"].forEach(function (d) {
      ["standard", "accounting"].forEach(function (s) {
        var o = { style: "currency", currency: "USD", currencyDisplay: d, currencySign: s };
        N.currencyT[d + "/" + s] = [t(o, 1234.5), t(o, -1234.5)];
      });
    });
    if (signs) return N;
    var cats = samples(loc, "cardinal");
    N.currencies = {};
    CURRENCIES.forEach(function (c) {
      var x = { s: first(new Intl.NumberFormat(loc, { style: "currency", currency: c }).formatToParts(1), "currency"),
        n: first(new Intl.NumberFormat(loc, { style: "currency", currency: c, currencyDisplay: "narrowSymbol" }).formatToParts(1), "currency"),
        d: new Intl.NumberFormat(loc, { style: "currency", currency: c }).resolvedOptions().maximumFractionDigits, names: {} };
      for (var k in cats) {
        var cs = new Intl.NumberFormat(loc, { style: "currency", currency: c, currencyDisplay: "name" }).formatToParts(cats[k]).filter(function (q) { return q.type === "currency"; });
        x.names[k] = cs.length ? cs[cs.length - 1].value : "";
      }
      N.currencies[c] = x;
    });
    // Compact: each power of ten's template (and divisor), by plural category.
    N.compact = {};
    var pr = new Intl.PluralRules(loc);
    ["short", "long"].forEach(function (cd) {
      var f = new Intl.NumberFormat(loc, { notation: "compact", compactDisplay: cd, maximumFractionDigits: 0 }), ks = [];
      for (var k = 3; k <= 14; k++) {
        var byCat = {}, div = 1;
        var tryN = function (n) {
          var ps = f.formatToParts(n), ints = ps.filter(function (q) { return q.type === "integer" || q.type === "group"; }).map(function (q) { return q.type === "group" ? "" : q.value; }).join("");
          var v = Number(localDigits(loc, ints));
          if (!ints) { if (!("1" in byCat)) byCat["1"] = tmpl(numberRun(ps), numTok); return; }
          if (!v) return;
          if (div === 1) div = Math.round(n / v);
          var c = pr.select(v);
          if (!(c in byCat)) byCat[c] = tmpl(numberRun(ps), numTok);
        };
        for (var m = 1; m <= 9; m++) tryN(m * Math.pow(10, k));
        for (m = 10; m <= 99; m++) tryN(m * Math.pow(10, k - 1));
        // Decimals ("1.5K"): their category, when it's another.
        var f1 = new Intl.NumberFormat(loc, { notation: "compact", compactDisplay: cd, maximumFractionDigits: 1 });
        [15, 25, 12].forEach(function (m) {
          var n = m * Math.pow(10, k - 1), ps = f1.formatToParts(n);
          var dec = ps.some(function (q) { return q.type === "fraction"; });
          if (!dec) return;
          var c = pr.select(m / 10);
          if (!(c in byCat)) byCat[c] = tmpl(numberRun(ps), numTok);
        });
        ks.push({ div: div, t: byCat });
      }
      N.compact[cd] = ks;
    });
    var rg = new Intl.NumberFormat(loc).formatRangeToParts(1, 5).filter(function (p) { return p.source === "shared"; });
    N.range = rg.map(function (p) { return p.value; }).join("");
    N.approx = first(new Intl.NumberFormat(loc).formatRangeToParts(1, 1), "approximatelySign");
    N.units = {};
    UNITS.forEach(function (u) {
      var x = {};
      ["long", "short", "narrow"].forEach(function (d) {
        var byCat = {};
        for (var k in cats) byCat[k] = tmpl(numberRun(new Intl.NumberFormat(loc, { style: "unit", unit: u, unitDisplay: d }).formatToParts(cats[k])), numTok);
        x[d] = byCat;
      });
      N.units[u] = x;
    });
    return N;
  }

  function relative(loc) {
    var R = { units: {}, auto: {} }, cats = samples(loc, "cardinal");
    RUNITS.forEach(function (u) {
      var byStyle = {}, autos = {};
      ["long", "short", "narrow"].forEach(function (s) {
        var f = new Intl.RelativeTimeFormat(loc, { style: s }), fa = new Intl.RelativeTimeFormat(loc, { style: s, numeric: "auto" }), x = { past: {}, future: {} };
        for (var k in cats) {
          x.past[k] = tmpl(numberRun(f.formatToParts(-cats[k], u)), numTok);
          x.future[k] = tmpl(numberRun(f.formatToParts(cats[k], u)), numTok);
        }
        byStyle[s] = x;
        var a = {};
        [-2, -1, 0, 1, 2].forEach(function (v) {
          var s1 = fa.format(v, u), s2 = f.format(v, u);
          if (s1 !== s2) a[v] = s1;
        });
        autos[s] = a;
      });
      R.units[u] = byStyle; R.auto[u] = autos;
    });
    return R;
  }

  function lists(loc) {
    var L = {};
    ["conjunction", "disjunction", "unit"].forEach(function (type) {
      ["long", "short", "narrow"].forEach(function (style) {
        var f = new Intl.ListFormat(loc, { type: type, style: style });
        function lits(n) { return f.formatToParts(["A", "B", "C", "D"].slice(0, n)).filter(function (p) { return p.type === "literal"; }).map(function (p) { return p.value; }); }
        var two = lits(2), three = lits(3), four = lits(4);
        L[type + "/" + style] = { two: two[0], start: four[0], middle: four[1], end: four[2], end3: three[1] };
      });
    });
    return L;
  }

  function names(loc) {
    var out = { language: {}, region: {}, script: {}, currency: {} };
    var dn = function (type) { return new Intl.DisplayNames(loc, { type: type }); };
    LANGS.forEach(function (l) { try { out.language[l] = dn("language").of(l); } catch (e) {} });
    REGIONS.forEach(function (r) { try { out.region[r] = dn("region").of(r); } catch (e) {} });
    SCRIPTS.forEach(function (s) { try { out.script[s] = dn("script").of(s); } catch (e) {} });
    CURRENCIES.forEach(function (c) { try { out.currency[c] = dn("currency").of(c); } catch (e) {} });
    out.calendar = {}; out.dateTimeField = {};
    CALENDARS.forEach(function (c) { try { out.calendar[c] = dn("calendar").of(c); } catch (e) {} });
    ["long", "short", "narrow"].forEach(function (w) {
      var f = new Intl.DisplayNames(loc, { type: "dateTimeField", style: w }), x = out.dateTimeField[w] = {};
      DTFIELDS.forEach(function (k) { x[k] = f.of(k); });
    });
    return out;
  }

  function info(loc) {
    var l = new Intl.Locale(loc), wi = l.getWeekInfo ? l.getWeekInfo() : l.weekInfo, ti = l.getTextInfo ? l.getTextInfo() : l.textInfo;
    var max = l.maximize();
    return { collations: l.getCollations(), collation: new Intl.Collator(loc).resolvedOptions().collation, week: wi, dir: ti && ti.direction, max: max.toString(),
      plurals: { cardinal: new Intl.PluralRules(loc).resolvedOptions().pluralCategories, ordinal: new Intl.PluralRules(loc, { type: "ordinal" }).resolvedOptions().pluralCategories } };
  }

  var out = {};
  LOCALES.forEach(function (loc) {
    var d = dates(loc), ranges = d.ranges;
    delete d.ranges;
    out[loc] = { calendars: calendars(loc, d), info: info(loc), dates: d, ranges: ranges, numbers: numbers(loc), relative: relative(loc), lists: lists(loc), names: names(loc) };
  });
  document.documentElement.setAttribute("data-intl", JSON.stringify(out));
})();
