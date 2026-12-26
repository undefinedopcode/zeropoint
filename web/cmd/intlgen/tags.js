// Run in Chrome by intlgen -tags: what locales' tags are canonicalized
// to, and their likely subtags (CLDR's supplemental data), found by
// asking about every language, script, region and subdivision there
// could be. __LOCALES__ isn't used.
(function () {
  var A = "abcdefghijklmnopqrstuvwxyz".split(""), N = "0123456789".split("");
  function can(t) { try { return Intl.getCanonicalLocales(t)[0]; } catch (e) { return ""; } }
  function max(t) { return new Intl.Locale(t).maximize().toString(); }
  var out = {}, langs = [], regions = [], scripts = [];
  A.forEach(function (a) { A.forEach(function (b) {
    langs.push(a + b); regions.push((a + b).toUpperCase());
    A.forEach(function (c) { langs.push(a + b + c); A.forEach(function (d) { scripts.push(a.toUpperCase() + b + c + d); }); });
  }); });
  for (var i = 0; i < 1000; i++) regions.push(String(i).padStart(3, "0"));

  // Aliases: of languages (which can bring a script or a region along),
  // scripts and regions; regions with more than one successor go by the
  // language's likely region (among: split's).
  var good = [];
  out.languages = {}; out.scripts = {}; out.regions = {}; out.split = {};
  langs.forEach(function (l) { var c = can(l); if (c === l) good.push(l); else out.languages[l] = c; });
  scripts.forEach(function (s) { var c = can("und-" + s).slice(4); if (c !== s) out.scripts[s] = c; });
  var live = regions.filter(function (r) {
    var c = can("und-" + r).slice(4);
    if (c !== r) out.regions[r] = c;
    return c === r;
  });
  Object.keys(out.regions).forEach(function (r) {
    var to = [out.regions[r]];
    good.forEach(function (l) { var c = can(l + "-" + r).split("-").pop(); if (l !== "sgn" && to.indexOf(c) < 0) to.push(c); });
    if (to.length > 1) out.split[r] = to;
  });
  // (numbered regions have no subdivisions, and next to no scripts)
  var lettered = live.filter(function (r) { return /^[A-Z]/.test(r); });
  // Tags with variants (or a region) that have become others.
  var VARIANTS = ["1606nict", "1694acad", "1901", "1959acad", "1994", "1996", "abl1943", "alalc97", "aluku", "arevela", "arevmda", "arkaika", "asante", "auvern", "baku1926", "balanka",
    "barla", "basiceng", "bauddha", "biscayan", "biske", "bohoric", "bokmal", "boont", "bornholm", "cisaup", "colb1945", "cornu", "creiss", "dajnko", "ekavsk", "emodeng", "fonipa", "fonkirsh",
    "fonnapa", "fonupa", "fonxsamp", "gascon", "gaulish", "grclass", "grital", "grmistr", "guoyu", "hakka", "hanoi", "hepburn", "heploc", "hognorsk", "hsistemo", "huett", "ijekavsk", "itihasa",
    "jauer", "jyutping", "kkcor", "kociewie", "kscor", "laukika", "lemosin", "lengadoc", "lipaw", "lojban", "luna1918", "mdcegyp", "mdctrans", "metelko", "monoton", "ndyuka", "nedis", "newfound",
    "nicard", "njiva", "nulik", "nynorsk", "osojs", "oxendict", "pahawh2", "pahawh3", "pahawh4", "pamaka", "peano", "petr1708", "pinyin", "polyton", "polytoni", "posix", "provenc", "puter", "revised",
    "rigik", "rozaj", "rumgr", "saaho", "scotland", "scouse", "simple", "solba", "sotav", "spanglis", "surmiran", "sursilv", "sutsilv", "tarask", "tongyong", "tunumiit", "uccor", "ucrcor", "ulster",
    "unifon", "vaidika", "valencia", "vallader", "vecdruka", "vivaraup", "wadegile", "xiang", "xsistemo"];
  out.variants = {}; out.tags = {};
  // (to nothing, to a script, or posix to a keyword)
  VARIANTS.forEach(function (v) { var c = can("und-" + v).slice(4); if (c !== v) out.variants[v] = c; });
  out.longer = {}; // (Chrome's names for these only change within longer tags)
  good.forEach(function (l) { var c = can(l + "-ZZ").split("-")[0]; if (c !== l) out.longer[l] = c; });
  good.forEach(function (l) { if (!out.longer[l]) VARIANTS.forEach(function (v) {
    var c = can(l + "-" + v);
    if (c.indexOf(l + "-") !== 0 && (c !== l || !(v in out.variants))) out.tags[l + "-" + v] = c;
  }); });
  live.forEach(function (r) { var c = can("sgn-" + r); if (c !== "sgn-" + r) out.tags["sgn-" + r] = c; });

  // Values of -u- keys: subdivisions, time zones and what else has aliases.
  out.values = { sd: {}, tz: {} }; // (rg has sd's)
  lettered.forEach(function (r) {
    r = r.toLowerCase();
    var two = A.concat(N), more = [""].concat(two);
    two.forEach(function (a) { more.forEach(function (b) { more.forEach(function (c) {
      if (!b && c) return;
      var v = r + a + b + c;
      if (v.length < 3) return;
      var s = can("und-u-sd-" + v).slice(9);
      if (s !== v) out.values.sd[v] = s;
    }); }); });
  });
  A.forEach(function (a) { A.forEach(function (b) { A.forEach(function (c) { A.forEach(function (d) { A.forEach(function (e) {
    var v = a + b + c + d + e, z = can("und-u-tz-" + v).slice(9);
    if (z !== v) out.values.tz[v] = z;
  }); }); }); }); });
  var words = {};
  Intl.supportedValuesOf("timeZone").concat(["Cuba", "Egypt", "Eire", "EST", "EST5EDT", "CST6CDT", "MST7MDT", "PST8PDT", "HST", "MST", "GMT", "GMT0", "Greenwich", "Hongkong", "Iceland", "Iran", "Israel", "Jamaica",
    "Japan", "Kwajalein", "Libya", "Navajo", "NZ", "NZ-CHAT", "Poland", "Portugal", "PRC", "ROC", "ROK", "Singapore", "Turkey", "UCT", "Universal", "UTC", "W-SU", "Zulu", "CET", "MET", "EET", "WET"])
    .forEach(function (z) { z.toLowerCase().split(/[^a-z0-9]+/).forEach(function (w) { if (/^[a-z0-9]{3,8}$/.test(w)) words[w] = 1; }); });
  Object.keys(words).forEach(function (v) { var z = can("und-u-tz-" + v).slice(9); if (z !== v) out.values.tz[v] = z; });
  var KEYS = ["ca", "cf", "co", "cu", "dx", "em", "fw", "hc", "ka", "kb", "kc", "kf", "kh", "kk", "kn", "kr", "ks", "kv", "lb", "lw", "ms", "mu", "nu", "ss", "va", "vt"];
  var WORDS = ["yes", "primary", "secondary", "tertiary", "quaternary", "quarternary", "identical", "imperial", "uksystem", "ussystem", "metric", "islamicc", "ethiopic-amete-alem", "gregorian", "gregory",
    "dictionary", "phonebook", "traditional", "gb2312han", "big5han", "non-ignorable", "shifted", "posix", "standard", "search", "names", "arabic", "japanese", "saaho", "ducet"];
  KEYS.forEach(function (k) { WORDS.forEach(function (w) {
    var c = can("und-u-" + k + "-" + w).slice(6), want = k + "-" + w;
    if (c && c !== want) (out.values[k] = out.values[k] || {})[w] = c.slice(3);
  }); });
  out.tvalues = {};
  ["m0", "s0", "d0", "i0", "k0", "t0", "h0", "x0"].forEach(function (k) { WORDS.concat(["prprname", "buckwalt", "hybrid"]).forEach(function (w) {
    var c = can("und-t-" + k + "-" + w).slice(6), want = k + "-" + w;
    if (c && c !== want) (out.tvalues[k] = out.tvalues[k] || {})[w] = c.slice(3);
  }); });

  // Likely subtags. likely: languages by their script and region;
  // byScript, byRegion: for a language with one, where it isn't its
  // likely one with the other; und*: the language by script and region.
  var L = {}, group = {};
  good.forEach(function (l) {
    if (l === "und") return;
    var m = max(l);
    if (m === l) return;
    var p = m.split("-");
    L[l] = p;
    (group[p[1] + "-" + p[2]] = group[p[1] + "-" + p[2]] || []).push(l);
  });
  out.likely = {};
  for (var g in group) out.likely[g] = group[g].join(" ");
  out.undScript = {}; out.undRegion = {}; out.undBoth = {};
  var used = {};
  for (var l in L) used[L[l][1]] = 1;
  scripts.forEach(function (s) {
    var m = max("und-" + s).split("-");
    if (m[0] !== "en" || m[2] !== "US") { out.undScript[s] = m[0] + "-" + m[2]; used[s] = 1; }
  });
  live.forEach(function (r) {
    var m = max("und-" + r).split("-");
    if (m.length === 3 && (m[0] !== "en" || m[1] !== "Latn")) out.undRegion[r] = m[0] + "-" + m[1];
    if (m.length !== 3) out.undRegion[r] = "";
  });
  var S = Object.keys(used).sort();
  S.forEach(function (s) { lettered.concat(["001", "150", "419"]).forEach(function (r) {
    var m = max("und-" + s + "-" + r).split("-")[0];
    if (m !== (out.undScript[s] || "en-US").split("-")[0]) out.undBoth[s + "-" + r] = m;
  }); });
  out.byScript = {}; out.byRegion = {};
  var near = lettered.concat(["001", "150", "419"]);
  for (l in L) {
    S.forEach(function (s) { var m = max(l + "-" + s).split("-"); if (m[2] !== L[l][2]) out.byScript[l + "-" + s] = m[2] || ""; });
    near.forEach(function (r) { var m = max(l + "-" + r).split("-"); if (m[1] !== L[l][1]) out.byRegion[l + "-" + r] = m[1]; });
  }
  document.documentElement.setAttribute("data-intl", JSON.stringify(out));
})();
