// The parts of a browser's globals made in JS, over the engine's host
// functions (__host): fetch, XMLHttpRequest, URL, TextEncoder and the
// like. Run once per page, before its scripts.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  // The global of o's realm when that's another window's (else
  // undefined): a method called on another window's object runs that
  // window's own, so what it makes is that realm's (the relevant realm).
  function otherRealm(o) { return host.relevantGlobal ? host.relevantGlobal(o) : undefined; }
  // Brand checks that hold for another same-origin window's objects too
  // (instanceof is this window's interfaces only).
  var abByteLength = Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, "byteLength").get;
  function isArrayBuffer(x) { try { abByteLength.call(x); return true; } catch (e) { return false; } }
  // An interface's attributes, as accessors on its prototype over the
  // object's private slot (ro read-only, rw read-write), as WebIDL makes
  // them: nothing of the object's own among its keys.
  var $$slot = host.priv("slot");
  function slots(C, ro, rw) {
    function acc(k, w) {
      function st(o, set) { var s = o == null ? undefined : o[$$slot]; if (!s || !set && !(k in s)) throw new TypeError("Illegal invocation"); return s; }
      var d = { get: { ["get " + k]: function () { return st(this)[k]; } }["get " + k], enumerable: true, configurable: true };
      if (w) d.set = { ["set " + k]: function (v) { st(this, true)[k] = v; } }["set " + k];
      Object.defineProperty(C.prototype, k, d);
    }
    ro.forEach(function (k) { acc(k, false); });
    (rw || []).forEach(function (k) { acc(k, true); });
  }
  // The prelude's own state on its objects: private symbols, never
  // among the objects' keys (a page would see "_list" and the like).
  var $$apply = host.priv("apply"), $$base = host.priv("base"), $$body = host.priv("body"), $$buf = host.priv("buf"), $$cb = host.priv("cb"), $$changed = host.priv("changed"), $$closed = host.priv("closed"), $$contents = host.priv("contents"), $$disabled = host.priv("disabled"), $$fire = host.priv("fire"), $$flush = host.priv("flush"), $$frames = host.priv("frames"), $$gen = host.priv("gen"), $$h = host.priv("h"), $$headers = host.priv("headers"), $$href = host.priv("href"), $$list = host.priv("list"), $$map = host.priv("map"), $$method = host.priv("method"), $$mime = host.priv("mime"), $$onmessage = host.priv("onmessage"), $$other = host.priv("other"), $$owner = host.priv("owner"), $$query = host.priv("query"), $$queue = host.priv("queue"), $$rej = host.priv("rej"), $$replace = host.priv("replace"), $$reply = host.priv("reply"), $$res = host.priv("res"), $$reset = host.priv("reset"), $$resolve = host.priv("resolve"), $$scheduled = host.priv("scheduled"), $$search = host.priv("search"), $$sent = host.priv("sent"), $$special = host.priv("special"), $$started = host.priv("started"), $$state = host.priv("state"), $$sync = host.priv("sync"), $$take = host.priv("take"), $$targets = host.priv("targets"), $$text = host.priv("text"), $$timing = host.priv("timing"), $$url = host.priv("url"), $$stream = host.priv("stream"), $$used = host.priv("used"), $$none = host.priv("none");

  function def(o, name, v) {
    // A built-in's name is its property's, as for the engine's own.
    if (typeof v === "function" && !v.name && typeof name === "string") Object.defineProperty(v, "name", { value: name, configurable: true });
    Object.defineProperty(o, name, { value: v, writable: true, configurable: true, enumerable: false });
  }

  // ---------------------------------------------- what the engine lacks --
  if (typeof Array.fromAsync !== "function") {
    def(Array, "fromAsync", async function fromAsync(items, map, self) {
      var out = [], i = 0;
      if (items != null && (items[Symbol.asyncIterator] || items[Symbol.iterator])) {
        for await (var v of items) out.push(map ? await map.call(self, v, i++) : v);
      } else {
        var o = Object(items), n = Math.min(Number(o.length) || 0, Number.MAX_SAFE_INTEGER);
        for (; i < n; i++) { var w = await o[i]; out.push(map ? await map.call(self, w, i) : w); }
      }
      return out;
    });
  }

  // ------------------------------------------------------- microtasks --
  def(g, "queueMicrotask", function (f) { Promise.resolve().then(f); });
  def(g, "requestIdleCallback", function (f) {
    return g.setTimeout(function () { f({ didTimeout: false, timeRemaining: function () { return 10; } }); }, 1);
  });
  def(g, "cancelIdleCallback", function (id) { g.clearTimeout(id); });
  def(g, "reportError", function (err) {
    var ev;
    try {
      ev = new g.ErrorEvent("error", { cancelable: true });
      ev.message = err && err.message !== undefined ? String(err.message) : String(err);
      ev.error = err;
    } catch (e) { ev = null; }
    if (!ev || g.dispatchEvent(ev)) console.error("Uncaught " + (err && err.stack ? err.stack : err));
  });
  // ElementInternals: form-associated custom elements' (values and
  // validity aren't part of forms here) and custom states.
  def(g.HTMLElement.prototype, "attachInternals", function () {
    var el = this, states = new Set();
    var i = {
      states: states, form: null, labels: [], willValidate: false, validationMessage: "",
      validity: { valid: true },
      setFormValue: function () {}, setValidity: function () {},
      checkValidity: function () { return true; }, reportValidity: function () { return true; }
    };
    Object.defineProperty(i, "shadowRoot", { get: function () { return el.shadowRoot; } });
    return i;
  });

  // ------------------------------------------------- XMLSerializer --
  // A node as XML (DOM Parsing's algorithm, without its well-formedness
  // checks): HTML elements lowercase, in their namespace, void ones
  // closed; a namespace declared where it changes.
  var HTMLNS = "http://www.w3.org/1999/xhtml";
  var voids = /^(area|base|br|col|embed|hr|img|input|link|meta|source|track|wbr|basefont|bgsound|frame|keygen|param)$/;
  function xmlEsc(s, attr) {
    s = String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
    return attr ? s.replace(/"/g, "&quot;").replace(/\t/g, "&#x9;").replace(/\n/g, "&#xA;").replace(/\r/g, "&#xD;") : s;
  }
  function xmlOf(n, ns, out) {
    switch (n.nodeType) {
      case 1: {
        var nns = n.namespaceURI || null, html = nns === HTMLNS;
        var tag = html ? n.localName : n.tagName;
        out.push("<" + tag);
        var declared = false, attrs = n.attributes || [];
        for (var i = 0; i < attrs.length; i++) if (attrs[i].name === "xmlns") declared = true;
        if (nns !== ns && !declared) out.push(' xmlns="' + xmlEsc(nns || "", true) + '"');
        for (var j = 0; j < attrs.length; j++) out.push(" " + attrs[j].name + '="' + xmlEsc(attrs[j].value, true) + '"');
        var kids = n.localName === "template" && html && n.content ? n.content.childNodes : n.childNodes;
        if (!kids.length && (!html || voids.test(tag))) { out.push(html ? " />" : "/>"); return; }
        out.push(">");
        if (!(html && voids.test(tag))) for (var k = 0; k < kids.length; k++) xmlOf(kids[k], nns, out);
        out.push("</" + tag + ">");
        return;
      }
      case 3: out.push(xmlEsc(n.data)); return;
      case 4: out.push("<![CDATA[" + n.data + "]]>"); return;
      case 7: out.push("<?" + n.target + " " + n.data + "?>"); return;
      case 8: out.push("<!--" + n.data + "-->"); return;
      case 10:
        out.push("<!DOCTYPE " + n.name + (n.publicId ? ' PUBLIC "' + n.publicId + '"' : n.systemId ? " SYSTEM" : "") +
          (n.systemId ? ' "' + n.systemId + '"' : "") + ">");
        return;
      case 9: case 11:
        for (var c = n.firstChild; c; c = c.nextSibling) xmlOf(c, ns, out);
        return;
    }
  }
  function XMLSerializer() {
    if (!(this instanceof XMLSerializer)) throw new TypeError("Failed to construct 'XMLSerializer': Please use the 'new' operator");
  }
  XMLSerializer.prototype.serializeToString = function (node) {
    if (!node || typeof node.nodeType !== "number") throw new TypeError("Failed to execute 'serializeToString' on 'XMLSerializer': parameter 1 is not of type 'Node'.");
    var out = [];
    xmlOf(node, null, out);
    return out.join("");
  };
  def(g, "XMLSerializer", XMLSerializer);

  // ------------------------------------------- constructable sheets --
  // CSSStyleSheet as scripts make them, for adoptedStyleSheets: their
  // rules kept as text, which documents and shadow roots that adopt them
  // are styled with (sent again whenever a sheet or the list changes).
  function splitRules(text) {
    var out = [], depth = 0, start = 0, q = null;
    for (var i = 0; i < text.length; i++) {
      var c = text[i];
      if (q) { if (c === "\\") i++; else if (c === q) q = null; continue; }
      if (c === '"' || c === "'") q = c;
      else if (c === "/" && text[i + 1] === "*") { var e = text.indexOf("*/", i + 2); i = e < 0 ? text.length : e + 1; }
      else if (c === "{") depth++;
      else if (c === "}" && depth > 0 && --depth === 0) { out.push(text.slice(start, i + 1).trim()); start = i + 1; }
      else if (c === ";" && depth === 0) { var r = text.slice(start, i + 1).trim(); if (r.charAt(0) === "@") out.push(r); start = i + 1; }
    }
    return out.filter(function (r) { return r; });
  }
  // Rules, of the kinds CSSOM has (scripts test them with instanceof
  // and type): kept as their text, the parts scripts read made from it.
  function CSSRule() { throw new TypeError("Illegal constructor"); }
  var ruleTypes = { STYLE_RULE: 1, CHARSET_RULE: 2, IMPORT_RULE: 3, MEDIA_RULE: 4, FONT_FACE_RULE: 5, PAGE_RULE: 6,
    KEYFRAMES_RULE: 7, KEYFRAME_RULE: 8, MARGIN_RULE: 9, NAMESPACE_RULE: 10, COUNTER_STYLE_RULE: 11, SUPPORTS_RULE: 12, FONT_FEATURE_VALUES_RULE: 14 };
  Object.keys(ruleTypes).forEach(function (k) { def(CSSRule, k, ruleTypes[k]); def(CSSRule.prototype, k, ruleTypes[k]); });
  CSSRule.prototype.parentRule = null;
  function ruleKind(name, type, base) {
    var C = function () { throw new TypeError("Illegal constructor"); };
    Object.defineProperty(C, "name", { value: name });
    C.prototype = Object.create((base || CSSRule).prototype, { constructor: { value: C, writable: true, configurable: true } });
    def(C.prototype, "type", type);
    def(g, name, C);
    return C;
  }
  var CSSStyleRule = ruleKind("CSSStyleRule", 1), CSSGroupingRule = ruleKind("CSSGroupingRule", 0),
    CSSConditionRule = ruleKind("CSSConditionRule", 0, CSSGroupingRule),
    CSSMediaRule = ruleKind("CSSMediaRule", 4, CSSConditionRule), CSSSupportsRule = ruleKind("CSSSupportsRule", 12, CSSConditionRule),
    CSSImportRule = ruleKind("CSSImportRule", 3), CSSFontFaceRule = ruleKind("CSSFontFaceRule", 5), CSSPageRule = ruleKind("CSSPageRule", 6),
    CSSKeyframesRule = ruleKind("CSSKeyframesRule", 7), CSSKeyframeRule = ruleKind("CSSKeyframeRule", 8),
    CSSNamespaceRule = ruleKind("CSSNamespaceRule", 10), CSSLayerBlockRule = ruleKind("CSSLayerBlockRule", 0, CSSGroupingRule),
    CSSLayerStatementRule = ruleKind("CSSLayerStatementRule", 0), CSSContainerRule = ruleKind("CSSContainerRule", 0, CSSConditionRule);
  // ruleStyle is a rule's declarations as a CSSStyleDeclaration-like
  // object (read only: changes to it don't restyle the page).
  function ruleStyle(body) {
    var st = { cssText: body.trim(), length: 0 }, names = [], vals = {};
    body.split(";").forEach(function (d) {
      var i = d.indexOf(":");
      if (i < 0) return;
      var k = d.slice(0, i).trim().toLowerCase(), v = d.slice(i + 1).trim();
      if (!k) return;
      if (!(k in vals)) names.push(k);
      vals[k] = v;
    });
    names.forEach(function (k, i) { st[i] = k; });
    st.length = names.length;
    st.item = function (i) { return names[i] || ""; };
    st.getPropertyValue = function (k) { var v = vals[String(k).toLowerCase()] || ""; return v.replace(/\s*!important$/i, ""); };
    st.getPropertyPriority = function (k) { return /!important$/i.test(vals[String(k).toLowerCase()] || "") ? "important" : ""; };
    // (changes are the rule's to read back; they don't restyle the page)
    st.setProperty = function (k, v, prio) {
      k = String(k); if (!/^--/.test(k)) k = k.toLowerCase();
      v = v === null ? "" : String(v);
      v = v.trim();
      if (v !== "" && !/^--/.test(k) && host.cssSupports && host.cssSupports(k, "initial") && !host.cssSupports(k, v)) return;
      if (v === "") { if (k in vals) { delete vals[k]; names.splice(names.indexOf(k), 1); } }
      else { if (!(k in vals)) names.push(k); vals[k] = String(prio).toLowerCase() === "important" ? v + " !important" : v; }
      for (var i = 0; i < Math.max(names.length, st.length); i++) { if (i < names.length) st[i] = names[i]; else delete st[i]; }
      st.length = names.length;
      st.cssText = names.map(function (n) { return n + ": " + vals[n] + ";"; }).join(" ");
    };
    st.removeProperty = function (k) { return st.getPropertyValue(k); };
    return st;
  }
  function makeRule(text, sheet, parent) {
    var at = /^@([-\w]+)\s*/.exec(text), open = text.indexOf("{"), r;
    var head = (open < 0 ? text : text.slice(0, open)).trim(), body = open < 0 ? "" : text.slice(open + 1, text.lastIndexOf("}"));
    var name = at ? at[1].toLowerCase().replace(/^-\w+-(?=keyframes$)/, "") : "";
    var prelude = at ? head.slice(at[0].length).replace(/;$/, "").trim() : head;
    var nested = function (rule) {
      rule.cssRules = splitRules(body).map(function (t) { return makeRule(t, sheet, rule); });
      rule.insertRule = function (t, i) { i = i === undefined ? 0 : Number(i); rule.cssRules.splice(i, 0, makeRule(String(t).trim(), sheet, rule)); return i; };
      rule.deleteRule = function (i) { rule.cssRules.splice(i, 1); };
    };
    switch (name) {
      case "": r = Object.create(CSSStyleRule.prototype); r.selectorText = prelude; r.style = ruleStyle(body); break;
      case "media": r = Object.create(CSSMediaRule.prototype); r.conditionText = prelude; r.media = { mediaText: prelude, length: prelude ? prelude.split(",").length : 0 }; nested(r); break;
      case "supports": r = Object.create(CSSSupportsRule.prototype); r.conditionText = prelude; nested(r); break;
      case "container": r = Object.create(CSSContainerRule.prototype); r.conditionText = prelude; nested(r); break;
      case "layer": r = Object.create(open < 0 ? CSSLayerStatementRule.prototype : CSSLayerBlockRule.prototype); r.name = prelude; if (open < 0) r.nameList = prelude.split(",").map(function (s) { return s.trim(); }); else nested(r); break;
      case "import": r = Object.create(CSSImportRule.prototype); r.href = (/^(?:url\()?\s*["']?([^"')\s]*)/.exec(prelude) || [])[1] || ""; r.media = { mediaText: "" }; r.styleSheet = null; break;
      case "font-face": r = Object.create(CSSFontFaceRule.prototype); r.style = ruleStyle(body); break;
      case "page": r = Object.create(CSSPageRule.prototype); r.selectorText = prelude; r.style = ruleStyle(body); break;
      case "keyframes":
        r = Object.create(CSSKeyframesRule.prototype); r.name = prelude;
        r.cssRules = splitRules(body).map(function (t) { var k = Object.create(CSSKeyframeRule.prototype), o = t.indexOf("{"); k.keyText = t.slice(0, o).trim(); k.style = ruleStyle(t.slice(o + 1, t.lastIndexOf("}"))); k.cssText = t; k.parentStyleSheet = sheet; k.parentRule = r; return k; });
        r.findRule = function (key) { for (var i = r.cssRules.length - 1; i >= 0; i--) if (r.cssRules[i].keyText === key) return r.cssRules[i]; return null; };
        break;
      case "namespace": r = Object.create(CSSNamespaceRule.prototype); r.prefix = ""; r.namespaceURI = prelude.replace(/^url\(|\)$|["']/g, ""); break;
      default: r = Object.create(CSSRule.prototype); def(r, "type", 0);
    }
    r.cssText = text;
    r.parentStyleSheet = sheet;
    r.parentRule = parent || null;
    return r;
  }
  var owners = new WeakMap(); // sheet → Set of owners (document, shadow roots)
  var adoptedOf = new WeakMap(); // owner → its adoptedStyleSheets (a Proxy)
  function sheetText(sh) {
    var t = sh.cssRules.map(function (r) { return r.cssText; }).join("\n");
    var m = typeof sh.media === "string" ? sh.media : (sh.media && sh.media.mediaText) || "";
    return m ? "@media " + m + " {\n" + t + "\n}" : t;
  }
  function sync(owner) {
    var list = adoptedOf.get(owner) || [];
    host.adopt(owner, list.filter(function (s) { return s && !s.disabled; }).map(sheetText));
  }
  function changed(sh) {
    if (sh[$$owner]) { // a <style>'s
      host.styleSheet(sh[$$owner], sh[$$base], sh[$$disabled] ? "" : sh.cssRules.map(function (r) { return r.cssText; }).join("\n"));
      return;
    }
    var os = owners.get(sh);
    if (os) os.forEach(sync);
  }
  function CSSStyleSheet(opts) {
    if (!(this instanceof CSSStyleSheet)) throw new TypeError("Failed to construct 'CSSStyleSheet': Please use the 'new' operator");
    opts = opts || {};
    this.cssRules = [];
    this[$$disabled] = Boolean(opts.disabled);
    this.media = opts.media || "";
    this.href = null;
    this.ownerNode = null;
    this.type = "text/css";
  }
  Object.defineProperty(CSSStyleSheet.prototype, "disabled", {
    get: function () { return this[$$disabled]; }, set: function (v) { this[$$disabled] = Boolean(v); changed(this); }
  });
  CSSStyleSheet.prototype.replaceSync = function (text) {
    var self = this;
    this.cssRules = splitRules(String(text)).filter(function (r) { return !/^@import/i.test(r); }).map(function (r) { return makeRule(r, self); });
    changed(this);
  };
  CSSStyleSheet.prototype.replace = function (text) {
    try { this.replaceSync(text); return Promise.resolve(this); } catch (e) { return Promise.reject(e); }
  };
  CSSStyleSheet.prototype.insertRule = function (rule, index) {
    index = index === undefined ? 0 : Number(index);
    if (index < 0 || index > this.cssRules.length) throw new DOMException("The index provided is outside the list.", "IndexSizeError");
    this.cssRules.splice(index, 0, makeRule(String(rule).trim(), this));
    changed(this);
    return index;
  };
  CSSStyleSheet.prototype.deleteRule = function (index) {
    if (index < 0 || index >= this.cssRules.length) throw new DOMException("The index provided is outside the list.", "IndexSizeError");
    this.cssRules.splice(index, 1);
    changed(this);
  };
  Object.defineProperty(CSSStyleSheet.prototype, "rules", { get: function () { return this.cssRules; } });
  CSSStyleSheet.prototype.addRule = function (sel, style, index) { return this.insertRule(sel + " { " + style + " }", index === undefined ? this.cssRules.length : index); };
  CSSStyleSheet.prototype.removeRule = function (index) { this.deleteRule(index || 0); };
  def(g, "CSSStyleSheet", CSSStyleSheet);
  def(g, "StyleSheet", CSSStyleSheet);
  def(g, "CSSRule", CSSRule);
  // adoptedStyleSheets: an array that tells the engine when it changes
  // (assigned anew, or pushed to as ObservableArray allows).
  function adoptedList(owner) {
    var list = adoptedOf.get(owner);
    if (list) return list;
    var arr = [];
    function track(old) {
      old.forEach(function (s) { var o = owners.get(s); if (o) o.delete(owner); });
      arr.forEach(function (s) {
        if (!(s instanceof CSSStyleSheet)) throw new TypeError("Failed to set 'adoptedStyleSheets': not a CSSStyleSheet");
        var o = owners.get(s); if (!o) owners.set(s, o = new Set()); o.add(owner);
      });
      sync(owner);
    }
    list = new Proxy(arr, {
      set: function (t, k, v) { var old = t.slice(); t[k] = v; if (k !== "length" || v < old.length) track(old); return true; },
      deleteProperty: function (t, k) { var old = t.slice(); delete t[k]; track(old); return true; },
    });
    list[$$replace] = function (v) { var old = arr.slice(); arr.length = 0; Array.prototype.push.apply(arr, Array.prototype.slice.call(v)); track(old); };
    Object.defineProperty(list, $$replace, { enumerable: false });
    adoptedOf.set(owner, list);
    return list;
  }
  var adoptedProp = {
    configurable: true, enumerable: true,
    get: function () { return adoptedList(this); },
    set: function (v) { adoptedList(this)[$$replace](v); },
  };
  if (g.ShadowRoot && g.ShadowRoot.prototype) Object.defineProperty(g.ShadowRoot.prototype, "adoptedStyleSheets", adoptedProp);
  // On Document.prototype, where feature checks look (Lit's).
  if (g.Document && g.Document.prototype) Object.defineProperty(g.Document.prototype, "adoptedStyleSheets", adoptedProp);
  else if (g.document) Object.defineProperty(g.document, "adoptedStyleSheets", adoptedProp);

  // <style> and <link rel=stylesheet>'s sheets, and document.styleSheets.
  // A <style>'s rules are its text's, until a script changes them
  // (CSS-in-JS libraries insertRule each rule): the engine then styles
  // with the sheet's, while the element's text stays as it was.
  var elSheets = new WeakMap(); // element → its sheet
  function ownSheet(el, base, rules) {
    var sh = Object.create(CSSStyleSheet.prototype);
    CSSStyleSheet.call(sh);
    sh.ownerNode = el;
    sh.media = el.getAttribute("media") || "";
    sh.title = el.getAttribute("title");
    sh[$$owner] = el;
    sh[$$base] = base;
    // Its rules made when first asked for: pages go through all their
    // sheets (document.styleSheets) for other things, and a big page's
    // hundreds of sheets made into rules each time one comes took
    // seconds.
    var own = function (v) {
      Object.defineProperty(sh, "cssRules", { configurable: true, enumerable: true, writable: true, value: v });
      return v;
    };
    Object.defineProperty(sh, "cssRules", {
      configurable: true, enumerable: true,
      get: function () { return own(rules(sh)); },
      set: own,
    });
    return sh;
  }
  function sheetOf(el) {
    if (!el.isConnected) return null;
    var c = elSheets.get(el);
    if (el.localName === "style") {
      var text = el.textContent;
      if (c && c[$$base] === text) return c;
      c = ownSheet(el, text, function (sh) {
        return splitRules(text).map(function (r) { return makeRule(r, sh); });
      });
    } else {
      var rel = " " + (el.getAttribute("rel") || "").toLowerCase() + " ";
      if (rel.indexOf(" stylesheet ") < 0) return null;
      if (c && c[$$href] === el.href) return c;
      c = ownSheet(el, null, function () { return []; }); // its rules aren't kept
      c[$$owner] = null;
      c[$$href] = c.href = el.href;
    }
    elSheets.set(el, c);
    return c;
  }
  var sheetProp = { configurable: true, enumerable: true, get: function () { return sheetOf(this); } };
  if (g.HTMLStyleElement) Object.defineProperty(g.HTMLStyleElement.prototype, "sheet", sheetProp);
  if (g.HTMLLinkElement) Object.defineProperty(g.HTMLLinkElement.prototype, "sheet", sheetProp);
  var styleSheetsProp = {
    configurable: true, enumerable: true,
    get: function () {
      var out = [];
      Array.prototype.forEach.call(this.querySelectorAll("style, link"), function (el) {
        var sh = sheetOf(el);
        if (sh) out.push(sh);
      });
      def(out, "item", function (i) { return out[i] || null; });
      return out;
    },
  };
  if (g.Document && g.Document.prototype) Object.defineProperty(g.Document.prototype, "styleSheets", styleSheetsProp);
  else if (g.document) Object.defineProperty(g.document, "styleSheets", styleSheetsProp);
  if (g.ShadowRoot && g.ShadowRoot.prototype) Object.defineProperty(g.ShadowRoot.prototype, "styleSheets", styleSheetsProp);

  // ------------------------------------- interfaces' own properties --
  // Form and media properties are on the shared HTMLElement prototype;
  // the interfaces that have them by the spec get them as their own too,
  // where libraries look for the native setter (Radix and React read
  // Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value")).
  var ownProps = {
    HTMLInputElement: "value defaultValue checked defaultChecked indeterminate type name disabled required readOnly placeholder " +
      "min max step multiple files form labels selectionStart selectionEnd selectionDirection valueAsNumber valueAsDate " +
      "validity validationMessage willValidate select setSelectionRange setRangeText checkValidity reportValidity " +
      "setCustomValidity src alt accept autocomplete maxLength minLength pattern size width height list",
    HTMLSelectElement: "value type name disabled required multiple size length options selectedOptions selectedIndex form " +
      "labels add remove item namedItem validity validationMessage willValidate checkValidity reportValidity setCustomValidity",
    HTMLTextAreaElement: "value defaultValue type name disabled required readOnly placeholder rows cols wrap maxLength minLength " +
      "form labels selectionStart selectionEnd selectionDirection select setSelectionRange setRangeText textLength validity " +
      "validationMessage willValidate checkValidity reportValidity setCustomValidity",
    HTMLOptionElement: "value text label selected defaultSelected disabled index form",
    HTMLButtonElement: "value type name disabled form labels validity validationMessage willValidate checkValidity reportValidity setCustomValidity",
    HTMLFormElement: "elements length acceptCharset action method enctype target name noValidate submit requestSubmit reset checkValidity reportValidity",
    HTMLImageElement: "src srcset sizes alt width height naturalWidth naturalHeight complete currentSrc decoding loading crossOrigin useMap isMap",
    HTMLAnchorElement: "href target download rel hreflang type text protocol host hostname port pathname search hash origin username password",
    HTMLTableElement: "rows tBodies tHead tFoot caption",
    HTMLTableSectionElement: "rows",
    HTMLTableRowElement: "cells rowIndex sectionRowIndex",
    HTMLTableCellElement: "cellIndex colSpan rowSpan",
  };
  Object.keys(ownProps).forEach(function (iface) {
    var C = g[iface];
    if (!C || !C.prototype) return;
    ownProps[iface].split(" ").forEach(function (k) {
      if (Object.prototype.hasOwnProperty.call(C.prototype, k)) return;
      for (var p = Object.getPrototypeOf(C.prototype); p; p = Object.getPrototypeOf(p)) {
        var d = Object.getOwnPropertyDescriptor(p, k);
        if (d) { Object.defineProperty(C.prototype, k, d); return; }
      }
    });
  });

  // ---------------------------------------------------------- tables --
  // Adding and taking away rows, cells and sections (the collections
  // themselves are the engine's: zscripttable.go).
  (function () {
    function outOfRange(i) {
      return new DOMException("The index provided (" + i + ") is outside the range.", "IndexSizeError");
    }
    function index(i) { return i === undefined ? -1 : Math.trunc(Number(i)) || 0; }
    function insertRow(i) {
      i = index(i);
      var rows = this.rows, n = rows.length;
      if (i < -1 || i > n) throw outOfRange(i);
      var tr = this.ownerDocument.createElement("tr");
      if (this.localName !== "table") {
        this.insertBefore(tr, i === -1 || i === n ? null : rows[i]);
      } else if (n === 0) {
        var bodies = this.tBodies;
        (bodies.length ? bodies[bodies.length - 1] : this.appendChild(this.ownerDocument.createElement("tbody"))).appendChild(tr);
      } else if (i === -1 || i === n) {
        rows[n - 1].parentNode.appendChild(tr);
      } else {
        rows[i].parentNode.insertBefore(tr, rows[i]);
      }
      return tr;
    }
    function deleteRow(i) {
      i = index(i);
      var rows = this.rows, n = rows.length;
      if (i === -1) { if (n) rows[n - 1].remove(); return; }
      if (i < 0 || i >= n) throw outOfRange(i);
      rows[i].remove();
    }
    var T = g.HTMLTableElement && g.HTMLTableElement.prototype;
    var S = g.HTMLTableSectionElement && g.HTMLTableSectionElement.prototype;
    var R = g.HTMLTableRowElement && g.HTMLTableRowElement.prototype;
    if (T) {
      def(T, "insertRow", insertRow);
      def(T, "deleteRow", deleteRow);
      def(T, "createTBody", function createTBody() {
        var b = this.ownerDocument.createElement("tbody"), bodies = this.tBodies, last = bodies[bodies.length - 1];
        this.insertBefore(b, last ? last.nextSibling : null);
        return b;
      });
      [["tHead", "thead", "createTHead", "deleteTHead"], ["tFoot", "tfoot", "createTFoot", "deleteTFoot"],
        ["caption", "caption", "createCaption", "deleteCaption"]].forEach(function (s) {
        def(T, s[2], function () {
          var x = this[s[0]];
          if (x) return x;
          x = this.ownerDocument.createElement(s[1]);
          // A caption first, a thead after any caption and colgroups, a
          // tfoot last.
          var before = null;
          if (s[1] === "caption") before = this.firstChild;
          else if (s[1] === "thead") {
            for (before = this.firstElementChild; before && (before.localName === "caption" || before.localName === "colgroup");) before = before.nextElementSibling;
          }
          this.insertBefore(x, before);
          return x;
        });
        def(T, s[3], function () { var x = this[s[0]]; if (x) x.remove(); });
      });
    }
    if (S) {
      def(S, "insertRow", insertRow);
      def(S, "deleteRow", deleteRow);
    }
    if (R) {
      def(R, "insertCell", function insertCell(i) {
        i = index(i);
        var cells = this.cells, n = cells.length;
        if (i < -1 || i > n) throw outOfRange(i);
        var td = this.ownerDocument.createElement("td");
        this.insertBefore(td, i === -1 || i === n ? null : cells[i]);
        return td;
      });
      def(R, "deleteCell", function deleteCell(i) {
        i = index(i);
        var cells = this.cells, n = cells.length;
        if (i === -1) { if (n) cells[n - 1].remove(); return; }
        if (i < 0 || i >= n) throw outOfRange(i);
        cells[i].remove();
      });
    }
  })();

  // ------------------------------------------ Image, Audio, Option --
  // Named constructors that make elements.
  function Image(width, height) {
    var i = g.document.createElement("img");
    if (width !== undefined) i.setAttribute("width", String(width >>> 0));
    if (height !== undefined) i.setAttribute("height", String(height >>> 0));
    return i;
  }
  function Audio(src) {
    var a = g.document.createElement("audio");
    a.setAttribute("preload", "auto");
    if (src !== undefined) a.setAttribute("src", String(src));
    return a;
  }
  function Option(text, value, defaultSelected, selected) {
    var o = g.document.createElement("option");
    if (text !== undefined) o.textContent = String(text);
    if (value !== undefined) o.setAttribute("value", String(value));
    if (defaultSelected) o.setAttribute("selected", "");
    if (selected) o.selected = true;
    return o;
  }
  [[Image, "HTMLImageElement"], [Audio, "HTMLAudioElement"], [Option, "HTMLOptionElement"]].forEach(function (p) {
    if (g[p[1]]) Object.defineProperty(p[0], "prototype", { value: g[p[1]].prototype, writable: false });
    def(g, p[0].name, p[0]);
  });
  // select.add(option, before) and select.remove(index) (remove() with
  // no index is the element's).
  if (g.HTMLSelectElement) {
    def(g.HTMLSelectElement.prototype, "add", function add(el, before) {
      if (before === null || before === undefined) { this.appendChild(el); return; }
      if (typeof before === "number") before = this.options[before];
      else if (!this.contains(before)) throw new DOMException("The node before which the new node is to be inserted is not a child of this node.", "NotFoundError");
      if (!before) { this.appendChild(el); return; }
      before.parentNode.insertBefore(el, before);
    });
    var elRemove = g.Element.prototype.remove;
    def(g.HTMLSelectElement.prototype, "remove", function remove(i) {
      if (arguments.length === 0) return elRemove.call(this);
      var o = this.options[i | 0];
      if (o) o.remove();
    });
  }
  // decode: once it's loaded.
  if (g.HTMLImageElement) def(g.HTMLImageElement.prototype, "decode", function decode() {
    var img = this;
    return new Promise(function (resolve, reject) {
      var fail = function () { reject(new DOMException("The source image cannot be decoded.", "EncodingError")); };
      if (img.complete) return img.naturalWidth > 0 ? resolve() : fail();
      img.addEventListener("load", function () { resolve(); }, { once: true });
      img.addEventListener("error", fail, { once: true });
    });
  });

  // ------------------------------------------------- HTMLMediaElement --
  // <video> and <audio> as a browser has them when it can't play what
  // they're given: load() looks, finds nothing it supports, and says so
  // (error code 4, an "error" event); play() rejects; canPlayType says
  // "". Players then show their own message rather than failing on a
  // missing method, and pages that only check for them carry on.
  (function () {
    var V = g.HTMLVideoElement, A = g.HTMLAudioElement;
    if (!V || !A) return;
    function TimeRanges() { throw new TypeError("Illegal constructor"); }
    def(TimeRanges.prototype, "start", function start(i) { throw new DOMException("The index provided (" + i + ") is greater than or equal to the maximum bound (0).", "IndexSizeError"); });
    def(TimeRanges.prototype, "end", function end(i) { throw new DOMException("The index provided (" + i + ") is greater than or equal to the maximum bound (0).", "IndexSizeError"); });
    Object.defineProperty(TimeRanges.prototype, "length", { get: function () { return 0; }, configurable: true });
    function noRanges() { return Object.create(TimeRanges.prototype); }
    def(g, "TimeRanges", TimeRanges);
    var mediaErrors = { MEDIA_ERR_ABORTED: 1, MEDIA_ERR_NETWORK: 2, MEDIA_ERR_DECODE: 3, MEDIA_ERR_SRC_NOT_SUPPORTED: 4 };
    function MediaError() { throw new TypeError("Illegal constructor"); }
    Object.keys(mediaErrors).forEach(function (k) {
      Object.defineProperty(MediaError, k, { value: mediaErrors[k], enumerable: true });
      Object.defineProperty(MediaError.prototype, k, { value: mediaErrors[k], enumerable: true });
    });
    function mediaError(code, msg) {
      var e = Object.create(MediaError.prototype);
      Object.defineProperties(e, { code: { value: code, enumerable: true }, message: { value: msg, enumerable: true } });
      return e;
    }
    def(g, "MediaError", MediaError);
    // Track lists: always empty.
    function trackList() {
      var l = new EventTarget();
      Object.defineProperty(l, "length", { value: 0 });
      def(l, "getTrackById", function () { return null; });
      l.onchange = l.onaddtrack = l.onremovetrack = null;
      return l;
    }

    function HTMLMediaElement() { throw new TypeError("Illegal constructor"); }
    HTMLMediaElement.prototype = Object.create(Object.getPrototypeOf(V.prototype), { constructor: { value: HTMLMediaElement, writable: true, configurable: true } });
    Object.setPrototypeOf(V.prototype, HTMLMediaElement.prototype);
    Object.setPrototypeOf(A.prototype, HTMLMediaElement.prototype);
    def(g, "HTMLMediaElement", HTMLMediaElement);
    var M = HTMLMediaElement.prototype;
    var consts = { NETWORK_EMPTY: 0, NETWORK_IDLE: 1, NETWORK_LOADING: 2, NETWORK_NO_SOURCE: 3,
      HAVE_NOTHING: 0, HAVE_METADATA: 1, HAVE_CURRENT_DATA: 2, HAVE_FUTURE_DATA: 3, HAVE_ENOUGH_DATA: 4 };
    Object.keys(consts).forEach(function (k) {
      Object.defineProperty(HTMLMediaElement, k, { value: consts[k], enumerable: true });
      Object.defineProperty(M, k, { value: consts[k], enumerable: true });
    });

    // Each element's state, kept off the element.
    var states = new WeakMap();
    function st(el) {
      var s = states.get(el);
      if (!s) {
        s = { network: 0, error: null, muted: el.hasAttribute("muted"), volume: 1, rate: 1, defaultRate: 1, time: 0,
          srcObject: null, gen: 0, text: null, audio: null, video: null };
        states.set(el, s);
      }
      return s;
    }
    function fire(el, type) { el.dispatchEvent(new Event(type)); }
    function ro(name, get) { Object.defineProperty(M, name, { get: get, configurable: true, enumerable: true }); }
    function rw(name, get, set) { Object.defineProperty(M, name, { get: get, set: set, configurable: true, enumerable: true }); }

    ro("networkState", function () { return st(this).network; });
    ro("readyState", function () { return 0; });
    ro("error", function () { return st(this).error; });
    ro("currentSrc", function () { return ""; });
    ro("duration", function () { return NaN; });
    ro("paused", function () { return true; });
    ro("ended", function () { return false; });
    ro("seeking", function () { return false; });
    ro("buffered", noRanges);
    ro("played", noRanges);
    ro("seekable", noRanges);
    ro("textTracks", function () { var s = st(this); return s.text || (s.text = trackList()); });
    ro("audioTracks", function () { var s = st(this); return s.audio || (s.audio = trackList()); });
    ro("videoTracks", function () { var s = st(this); return s.video || (s.video = trackList()); });
    ro("sinkId", function () { return ""; });
    rw("currentTime", function () { return st(this).time; }, function (v) { st(this).time = +v || 0; });
    rw("volume", function () { return st(this).volume; }, function (v) {
      v = +v;
      if (!(v >= 0 && v <= 1)) throw new DOMException("The volume provided (" + v + ") is outside the range [0, 1].", "IndexSizeError");
      var s = st(this);
      if (s.volume !== v) { s.volume = v; fire(this, "volumechange"); }
    });
    rw("muted", function () { return st(this).muted; }, function (v) {
      var s = st(this);
      if (s.muted !== !!v) { s.muted = !!v; fire(this, "volumechange"); }
    });
    rw("defaultMuted", function () { return this.hasAttribute("muted"); }, function (v) {
      if (v) this.setAttribute("muted", ""); else this.removeAttribute("muted");
    });
    rw("playbackRate", function () { return st(this).rate; }, function (v) {
      var s = st(this);
      if (s.rate !== +v) { s.rate = +v; fire(this, "ratechange"); }
    });
    rw("defaultPlaybackRate", function () { return st(this).defaultRate; }, function (v) {
      var s = st(this);
      if (s.defaultRate !== +v) { s.defaultRate = +v; fire(this, "ratechange"); }
    });
    rw("preservesPitch", function () { return true; }, function () {});
    rw("srcObject", function () { return st(this).srcObject; }, function (v) { st(this).srcObject = v; this.load(); });
    rw("preload", function () {
      var v = (this.getAttribute("preload") || "").toLowerCase();
      return v === "none" || v === "metadata" || v === "auto" ? v : v === "" && this.hasAttribute("preload") ? "auto" : "metadata";
    }, function (v) { this.setAttribute("preload", String(v)); });
    rw("crossOrigin", function () {
      var v = this.getAttribute("crossorigin");
      return v === null ? null : v.toLowerCase() === "use-credentials" ? "use-credentials" : "anonymous";
    }, function (v) { if (v === null) this.removeAttribute("crossorigin"); else this.setAttribute("crossorigin", String(v)); });

    // load: look for a source (src, srcObject or a <source> child); none
    // can be played here, so the error comes a task later, as it would.
    def(M, "load", function load() {
      var el = this, s = st(el), gen = ++s.gen;
      var had = s.network !== 0;
      s.error = null;
      s.time = 0;
      if (had) { s.network = 0; fire(el, "emptied"); }
      var sources = Array.prototype.filter.call(el.children, function (k) { return k.localName === "source"; });
      if (!el.hasAttribute("src") && !s.srcObject && !sources.length) return;
      s.network = 2;
      g.setTimeout(function () {
        if (s.gen !== gen) return;
        fire(el, "loadstart");
        if (s.gen !== gen) return;
        s.error = mediaError(4, "MEDIA_ELEMENT_ERROR: Format error");
        s.network = 3;
        if (el.hasAttribute("src") || s.srcObject) fire(el, "error");
        else sources.forEach(function (src) { if (src.parentNode === el) fire(src, "error"); });
      }, 0);
    });
    def(M, "play", function play() {
      var el = this, s = st(el);
      if (s.network === 0) el.load();
      return Promise.reject(new DOMException(s.error ? "The element has no supported sources." :
        "Failed to load because no supported source was found.", "NotSupportedError"));
    });
    def(M, "pause", function pause() { if (st(this).network === 0) this.load(); });
    def(M, "canPlayType", function canPlayType() { return ""; });
    def(M, "fastSeek", function fastSeek(t) { this.currentTime = t; });
    def(M, "getStartDate", function getStartDate() { return new Date(NaN); });
    def(M, "addTextTrack", function addTextTrack(kind, label, language) {
      var t = new EventTarget();
      t.kind = String(kind); t.label = label === undefined ? "" : String(label);
      t.language = language === undefined ? "" : String(language);
      t.id = ""; t.mode = "hidden"; t.cues = null; t.activeCues = null; t.oncuechange = null;
      def(t, "addCue", function () {}); def(t, "removeCue", function () {});
      return t;
    });
    def(M, "setSinkId", function setSinkId() { return Promise.reject(new DOMException("Audio output devices are not supported", "NotSupportedError")); });
    def(M, "setMediaKeys", function setMediaKeys() { return Promise.reject(new DOMException("Encrypted media is not supported", "NotSupportedError")); });
    ro("mediaKeys", function () { return null; });
    def(M, "captureStream", function captureStream() { throw new DOMException("Media capture is not supported", "NotSupportedError"); });
    ["abort", "canplay", "canplaythrough", "durationchange", "emptied", "ended", "loadeddata", "loadedmetadata",
      "loadstart", "pause", "play", "playing", "progress", "ratechange", "seeked", "seeking", "stalled", "suspend",
      "timeupdate", "volumechange", "waiting", "encrypted", "waitingforkey"].forEach(function (t) {
      var key = "on" + t, slot = "__on" + t;
      if (key in M) return;
      Object.defineProperty(M, key, {
        configurable: true, enumerable: true,
        get: function () { return this[slot] || null; },
        set: function (f) {
          if (this[slot]) this.removeEventListener(t, this[slot]);
          this[slot] = typeof f === "function" ? f : null;
          if (this[slot]) this.addEventListener(t, this[slot]);
        },
      });
    });
    // Setting src (the property or the attribute through it) loads.
    var srcDesc = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(M), "src");
    for (var p = Object.getPrototypeOf(M); !srcDesc && p; p = Object.getPrototypeOf(p)) srcDesc = Object.getOwnPropertyDescriptor(p, "src");
    if (srcDesc && srcDesc.set) {
      Object.defineProperty(M, "src", {
        configurable: true, enumerable: true, get: srcDesc.get,
        set: function (v) { srcDesc.set.call(this, v); this.load(); },
      });
    }

    var VP = V.prototype;
    Object.defineProperty(VP, "videoWidth", { get: function () { return 0; }, configurable: true, enumerable: true });
    Object.defineProperty(VP, "videoHeight", { get: function () { return 0; }, configurable: true, enumerable: true });
    Object.defineProperty(VP, "playsInline", {
      configurable: true, enumerable: true,
      get: function () { return this.hasAttribute("playsinline"); },
      set: function (v) { if (v) this.setAttribute("playsinline", ""); else this.removeAttribute("playsinline"); },
    });
    def(VP, "getVideoPlaybackQuality", function getVideoPlaybackQuality() {
      return { creationTime: performance.now(), totalVideoFrames: 0, droppedVideoFrames: 0, corruptedVideoFrames: 0 };
    });
    var frameCallbacks = 0;
    def(VP, "requestVideoFrameCallback", function requestVideoFrameCallback() { return ++frameCallbacks; }); // no frames come
    def(VP, "cancelVideoFrameCallback", function cancelVideoFrameCallback() {});
    def(VP, "requestPictureInPicture", function requestPictureInPicture() {
      return Promise.reject(new DOMException("Picture-in-Picture is not supported", "NotSupportedError"));
    });
  })();

  // ------------------------------------------------------- Font Loading --
  // document.fonts: the engine loads @font-face fonts itself, so what
  // scripts ask for is ready at once. A FontFace a script makes is kept
  // in the set but not yet used for drawing.
  (function () {
    function FontFace(family, source, descriptors) {
      if (!(this instanceof FontFace)) throw new TypeError("Failed to construct 'FontFace': Please use the 'new' operator");
      var d = descriptors || {}, self = this;
      this.family = String(family);
      ["style", "weight", "stretch", "unicodeRange", "featureSettings", "variationSettings", "display", "ascentOverride",
        "descentOverride", "lineGapOverride"].forEach(function (k) {
        self[k] = d[k] !== undefined ? String(d[k]) : { unicodeRange: "U+0-10FFFF", display: "auto" }[k] || "normal";
      });
      this.status = "unloaded";
      var res;
      this.loaded = new Promise(function (r) { res = r; });
      this[$$resolve] = function () { self.status = "loaded"; res(self); return self.loaded; };
      if (typeof source !== "string") this[$$resolve](); // binary data: loaded at once
    }
    def(FontFace.prototype, "load", function load() { return this.status === "loaded" ? this.loaded : this[$$resolve](); });
    def(g, "FontFace", FontFace);

    var faces = new Set();
    var fonts = new EventTarget();
    def(fonts, "status", "loaded");
    def(fonts, "ready", Promise.resolve(fonts));
    Object.defineProperty(fonts, "size", { get: function () { return faces.size; } });
    def(fonts, "add", function add(f) { faces.add(f); return fonts; });
    def(fonts, "delete", function (f) { return faces.delete(f); });
    def(fonts, "has", function has(f) { return faces.has(f); });
    def(fonts, "clear", function clear() { faces.clear(); });
    def(fonts, "forEach", function forEach(cb, self) { faces.forEach(function (f) { cb.call(self, f, f, fonts); }); });
    def(fonts, "values", function values() { return faces.values(); });
    def(fonts, "keys", function keys() { return faces.values(); });
    def(fonts, "entries", function entries() { return faces.entries(); });
    fonts[Symbol.iterator] = function () { return faces.values(); };
    function matching(font) {
      var fam = String(font).replace(/^.*?\d[\w.%]*(\/[\w.%]+)?\s+/, "").split(",").map(function (x) { return x.trim().replace(/^["']|["']$/g, ""); });
      var out = [];
      faces.forEach(function (f) { if (fam.indexOf(f.family) >= 0) out.push(f); });
      return out;
    }
    def(fonts, "load", function load(font) {
      if (arguments.length < 1) return Promise.reject(new TypeError("Failed to execute 'load' on 'FontFaceSet': 1 argument required, but only 0 present."));
      return Promise.all(matching(font).map(function (f) { return f.load(); }));
    });
    def(fonts, "check", function check() { return true; });
    fonts.onloading = fonts.onloadingdone = fonts.onloadingerror = null;
    Object.defineProperty(g.document, "fonts", { value: fonts, configurable: true, enumerable: true });
  })();

  // Layout hooks: what wants to know the page was laid out (for the
  // screen): ResizeObservers, and paint timing. host.onLayout takes one.
  var layoutHooks = new Set();
  function runLayoutHooks() { layoutHooks.forEach(function (f) { f(); }); }
  function layoutHook(f, on) {
    if (on) layoutHooks.add(f); else layoutHooks.delete(f);
    if (host.onLayout) host.onLayout(layoutHooks.size ? runLayoutHooks : null);
  }

  // ------------------------------------------------------ User Timing --
  // performance.mark and measure keep their entries (Next.js times its
  // hydration so, and reads them back); getEntries* and clear* see them.
  (function (perf) {
    var entries = [];
    function PerformanceEntry() { throw new TypeError("Illegal constructor"); }
    PerformanceEntry.prototype.toJSON = function () {
      return { name: this.name, entryType: this.entryType, startTime: this.startTime, duration: this.duration, detail: this.detail };
    };
    function entry(proto, name, type, start, dur, detail) {
      var o = Object.create(proto);
      o[$$slot] = { name: String(name), entryType: type, startTime: start, duration: dur, detail: detail === undefined ? null : detail };
      return o;
    }
    function PerformanceMark(name, opts) {
      if (!(this instanceof PerformanceMark)) throw new TypeError("Failed to construct 'PerformanceMark': Please use the 'new' operator");
      var start = opts && opts.startTime !== undefined ? Number(opts.startTime) : perf.now();
      if (start < 0) throw new TypeError("Failed to construct 'PerformanceMark': '" + start + "' cannot have a negative start time.");
      return entry(PerformanceMark.prototype, name, "mark", start, 0, opts && opts.detail);
    }
    PerformanceMark.prototype = Object.create(PerformanceEntry.prototype, { constructor: { value: PerformanceMark } });
    function PerformanceMeasure() { throw new TypeError("Illegal constructor"); }
    PerformanceMeasure.prototype = Object.create(PerformanceEntry.prototype, { constructor: { value: PerformanceMeasure } });
    slots(PerformanceEntry, ["name", "entryType", "startTime", "duration"]);
    slots(PerformanceMark, ["detail"]);
    slots(PerformanceMeasure, ["detail"]);
    def(g, "PerformanceEntry", PerformanceEntry);
    def(g, "PerformanceMark", PerformanceMark);
    def(g, "PerformanceMeasure", PerformanceMeasure);

    // A time a measure is given: a mark's name (its latest) or a number.
    function timeOf(v, what) {
      if (typeof v === "number") {
        if (v < 0) throw new TypeError("Failed to execute 'measure' on 'Performance': '" + what + "' cannot be negative.");
        return v;
      }
      var name = String(v);
      for (var i = entries.length - 1; i >= 0; i--) {
        if (entries[i].entryType === "mark" && entries[i].name === name) return entries[i].startTime;
      }
      if (name === "navigationStart" || name === "fetchStart") return 0;
      throw new DOMException("Failed to execute 'measure' on 'Performance': The mark '" + name + "' does not exist.", "SyntaxError");
    }
    def(perf, "mark", function mark(name, opts) {
      if (arguments.length < 1) throw new TypeError("Failed to execute 'mark' on 'Performance': 1 argument required, but only 0 present.");
      var m = new PerformanceMark(name, opts);
      add(m);
      return m;
    });
    def(perf, "measure", function measure(name, start, end) {
      if (arguments.length < 1) throw new TypeError("Failed to execute 'measure' on 'Performance': 1 argument required, but only 0 present.");
      var s = 0, e = perf.now(), detail = null;
      if (start !== null && typeof start === "object") {
        var o = start;
        if (end !== undefined) throw new TypeError("Failed to execute 'measure' on 'Performance': If a non-empty PerformanceMeasureOptions object was passed, |end_mark| must not be passed.");
        if (o.start !== undefined && o.duration !== undefined && o.end !== undefined) throw new TypeError("Failed to execute 'measure' on 'Performance': If a non-empty PerformanceMeasureOptions object was passed, it must not have all of its 'start', 'duration', and 'end' properties defined");
        detail = o.detail === undefined ? null : o.detail;
        if (o.end !== undefined) e = timeOf(o.end, "end");
        else if (o.start !== undefined && o.duration !== undefined) e = timeOf(o.start, "start") + Number(o.duration);
        if (o.start !== undefined) s = timeOf(o.start, "start");
        else if (o.duration !== undefined && o.end !== undefined) s = e - Number(o.duration);
      } else {
        if (start !== undefined) s = timeOf(start, "start");
        if (end !== undefined) e = timeOf(end, "end");
      }
      var m = entry(PerformanceMeasure.prototype, name, "measure", s, e - s, detail);
      add(m);
      return m;
    });
    function clear(type) {
      return function (name) {
        entries = entries.filter(function (x) { return x.entryType !== type || (name !== undefined && x.name !== String(name)); });
      };
    }
    def(perf, "clearMarks", clear("mark"));
    def(perf, "clearMeasures", clear("measure"));
    def(perf, "clearResourceTimings", function clearResourceTimings() {});
    def(perf, "setResourceTimingBufferSize", function setResourceTimingBufferSize() {});
    function sorted(list) { return list.slice().sort(function (a, b) { return a.startTime - b.startTime; }); }
    def(perf, "getEntries", function getEntries() { return sorted(entries); });
    def(perf, "getEntriesByType", function getEntriesByType(type) {
      return sorted(entries.filter(function (x) { return x.entryType === String(type); }));
    });
    def(perf, "getEntriesByName", function getEntriesByName(name, type) {
      return sorted(entries.filter(function (x) { return x.name === String(name) && (type === undefined || x.entryType === String(type)); }));
    });

    // PerformanceObserver: the entries of the types it observes, as
    // they're added, in a task; with buffered, those there already.
    var observers = new Set();
    // (a worker's timeline has no navigation, paints or LCP)
    var supported = Object.freeze(g.document ? ["largest-contentful-paint", "mark", "measure", "navigation", "paint"] : ["mark", "measure"]);
    function add(e) {
      if (e.entryType !== "largest-contentful-paint") entries.push(e); // (only observers see those)
      observers.forEach(function (o) { var s = o[$$slot]; if (s.types.has(e.entryType)) { s.buf.push(e); deliver(o); } });
    }
    function deliver(o) {
      var s = o[$$slot];
      if (s.due) return;
      s.due = true;
      g.setTimeout(function () {
        s.due = false;
        if (!s.buf.length || !observers.has(o)) return;
        var list = Object.create(PerformanceObserverEntryList.prototype);
        list[$$slot] = s.buf;
        s.buf = [];
        var opts = { droppedEntriesCount: s.dropped };
        s.dropped = 0;
        try { s.cb.call(o, list, o, opts); } catch (err) { g.reportError(err); }
      }, 0);
    }
    function PerformanceObserverEntryList() { throw new TypeError("Illegal constructor"); }
    function listOf(x) { var l = x && x[$$slot]; if (!Array.isArray(l)) throw new TypeError("Illegal invocation"); return l; }
    def(PerformanceObserverEntryList.prototype, "getEntries", function getEntries() { return sorted(listOf(this)); });
    def(PerformanceObserverEntryList.prototype, "getEntriesByType", function getEntriesByType(type) {
      return sorted(listOf(this).filter(function (x) { return x.entryType === String(type); }));
    });
    def(PerformanceObserverEntryList.prototype, "getEntriesByName", function getEntriesByName(name, type) {
      return sorted(listOf(this).filter(function (x) { return x.name === String(name) && (type === undefined || x.entryType === String(type)); }));
    });
    def(g, "PerformanceObserverEntryList", PerformanceObserverEntryList);
    function PerformanceObserver(cb) {
      if (!(this instanceof PerformanceObserver)) throw new TypeError("Failed to construct 'PerformanceObserver': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
      if (typeof cb !== "function") throw new TypeError("Failed to construct 'PerformanceObserver': The callback provided as parameter 1 is not a function.");
      this[$$slot] = { cb: cb, types: new Set(), buf: [], mode: "", due: false, dropped: 0 };
    }
    function obsOf(x) { var s = x && x[$$slot]; if (!s || !s.types) throw new TypeError("Illegal invocation"); return s; }
    def(PerformanceObserver.prototype, "observe", function observe(opts) {
      var s = obsOf(this);
      opts = opts || {};
      var many = opts.entryTypes !== undefined, one = opts.type !== undefined;
      var fail = "Failed to execute 'observe' on 'PerformanceObserver': ";
      if (!many && !one) throw new TypeError(fail + "An observe() call must include either entryTypes or type arguments.");
      if (many && one) throw new TypeError(fail + "An observe() call must not include both entryTypes and type arguments.");
      if (many && opts.buffered !== undefined) g.console.warn("PerformanceObserver.observe(): buffered is ignored with entryTypes.");
      if (s.mode === "multiple" && one) throw new DOMException(fail + "This observer has already been registered with entryTypes.", "InvalidModificationError");
      if (s.mode === "single" && many) throw new DOMException(fail + "This observer has already been registered with type.", "InvalidModificationError");
      if (many) {
        var types = Array.from(opts.entryTypes, String).filter(function (t) { return supported.indexOf(t) >= 0; });
        if (!types.length) { g.console.warn("The entry types given to PerformanceObserver.observe() are all unsupported: ignored."); return; }
        s.mode = "multiple";
        s.types = new Set(types);
      } else {
        var type = String(opts.type);
        if (supported.indexOf(type) < 0) { g.console.warn("The entry type '" + type + "' isn't supported: ignored."); return; }
        s.mode = "single";
        s.types.add(type);
        if (opts.buffered) {
          var had = type === "largest-contentful-paint" ? lcpEntries : entries.filter(function (x) { return x.entryType === type; });
          if (had.length) { s.buf = s.buf.concat(had); deliver(this); }
        }
      }
      observers.add(this);
      if (s.types.has("largest-contentful-paint")) watchLCP();
    });
    def(PerformanceObserver.prototype, "disconnect", function disconnect() {
      var s = obsOf(this);
      observers.delete(this);
      s.buf = []; s.types = new Set(); s.mode = "";
    });
    def(PerformanceObserver.prototype, "takeRecords", function takeRecords() {
      var s = obsOf(this), b = s.buf;
      s.buf = [];
      return b;
    });
    Object.defineProperty(PerformanceObserver, "supportedEntryTypes", { get: function supportedEntryTypes() { return supported; }, configurable: true, enumerable: true });
    def(g, "PerformanceObserver", PerformanceObserver);

    // Paint Timing: first-paint and first-contentful-paint at the
    // page's first layout for the screen with text or an image in view. Largest Contentful Paint, while something observes it: at
    // each layout till the first input, the biggest text or image in
    // view, if it's bigger than the last.
    function PerformancePaintTiming() { throw new TypeError("Illegal constructor"); }
    PerformancePaintTiming.prototype = Object.create(PerformanceEntry.prototype, { constructor: { value: PerformancePaintTiming, writable: true, configurable: true } });
    PerformancePaintTiming.prototype.toJSON = function toJSON() { return { name: this.name, entryType: this.entryType, startTime: this.startTime, duration: this.duration }; };
    def(g, "PerformancePaintTiming", PerformancePaintTiming);
    function LargestContentfulPaint() { throw new TypeError("Illegal constructor"); }
    LargestContentfulPaint.prototype = Object.create(PerformanceEntry.prototype, { constructor: { value: LargestContentfulPaint, writable: true, configurable: true } });
    slots(LargestContentfulPaint, ["renderTime", "loadTime", "size", "id", "url", "element"]);
    LargestContentfulPaint.prototype.toJSON = function toJSON() {
      return { name: this.name, entryType: this.entryType, startTime: this.startTime, duration: this.duration,
        renderTime: this.renderTime, loadTime: this.loadTime, size: this.size, id: this.id, url: this.url };
    };
    def(g, "LargestContentfulPaint", LargestContentfulPaint);
    var painted = false, fcp = false, lcpOn = false, lcpDone = false, lcpChecks = 0, lcpSize = 0, lcpEntries = [];
    // paintable: in view, visible and not transparent (an element's).
    function paintable(el) {
      var r = el.getBoundingClientRect();
      if (r.width <= 0 || r.height <= 0 || r.bottom <= 0 || r.right <= 0 || r.top >= g.innerHeight || r.left >= g.innerWidth) return 0;
      var cs = g.getComputedStyle(el);
      if (cs.visibility === "hidden" || cs.visibility === "collapse") return 0;
      for (var x = el; x && x.nodeType === 1; x = x.parentElement) if (Number(g.getComputedStyle(x).opacity) <= 0) return 0;
      return (Math.min(r.right, g.innerWidth) - Math.max(r.left, 0)) * (Math.min(r.bottom, g.innerHeight) - Math.max(r.top, 0));
    }
    // contentful: an image that's loaded, a video's poster, an SVG, a
    // canvas, text (an element with some of its own), or a background
    // image.
    function contentful(el) {
      var tag = el.localName;
      if (tag === "img") return el.complete && el.naturalWidth > 0 ? "image" : "";
      if (tag === "video") return el.poster ? "image" : "";
      if (tag === "svg" || tag === "canvas") return "image";
      if (tag === "script" || tag === "style" || tag === "noscript" || tag === "template" || tag === "title") return "";
      if (tag === "input" || tag === "textarea") return el.value || el.placeholder ? "text" : "";
      for (var c = el.firstChild; c; c = c.nextSibling) if (c.nodeType === 3 && c.data.trim()) return "text";
      var bg = g.getComputedStyle(el).backgroundImage;
      return bg && bg !== "none" && bg.indexOf("url(") >= 0 ? "image" : "";
    }
    // eachContentful calls f(el, area) for the first so many elements
    // that are both (stopping if it says so).
    function eachContentful(f) {
      var els = g.document.body ? g.document.body.getElementsByTagName("*") : [];
      for (var i = 0, n = 0; i < els.length && n < 3000; i++) {
        if (!contentful(els[i])) continue;
        n++;
        var a = paintable(els[i]);
        if (a > 0 && f(els[i], a) === false) return;
      }
    }
    function hasContent() {
      var found = false;
      eachContentful(function () { found = true; return false; });
      return found;
    }
    function paintHook() {
      var t = perf.now(), d = g.document;
      if (!fcp && d && d.body && hasContent()) {
        fcp = true;
        // (first-paint with it: a blank page isn't one, as browsers have it)
        if (!painted) { painted = true; add(entry(PerformancePaintTiming.prototype, "first-paint", "paint", t, 0)); }
        add(entry(PerformancePaintTiming.prototype, "first-contentful-paint", "paint", t, 0));
      }
      if (lcpOn && !lcpDone && fcp) checkLCP(t);
      if (fcp && (!lcpOn || lcpDone)) layoutHook(paintHook, false);
    }
    function checkLCP(t) {
      if (++lcpChecks > 30) { lcpDone = true; return; } // (enough: it's a page's start that's wanted)
      var best = null, size = 0;
      eachContentful(function (el, a) { if (a > size) { size = a; best = el; } });
      if (!best || size <= lcpSize) return;
      lcpSize = size;
      var img = best.localName === "img" || best.localName === "video";
      var e = Object.create(LargestContentfulPaint.prototype);
      e[$$slot] = { name: "", entryType: "largest-contentful-paint", startTime: t, duration: 0, renderTime: t, loadTime: img ? t : 0,
        size: Math.round(size), id: best.id || "", url: img ? (best.currentSrc || best.src || best.poster || "") : "", element: best, detail: null };
      lcpEntries = [e];
      add(e);
    }
    function stopLCP() {
      lcpDone = true;
      ["keydown", "pointerdown", "mousedown", "scroll"].forEach(function (t) { g.removeEventListener(t, stopLCP, true); });
    }
    function watchLCP() {
      if (lcpOn || !g.document) return;
      lcpOn = true;
      ["keydown", "pointerdown", "mousedown", "scroll"].forEach(function (t) { g.addEventListener(t, stopLCP, true); });
      if (fcp) g.setTimeout(function () { if (!lcpDone) checkLCP(perf.now()); }, 0);
      layoutHook(paintHook, true);
    }
    if (g.document) layoutHook(paintHook, true);
    // Navigation Timing: the document's own entry, and the legacy
    // performance.timing and performance.navigation, all read live from
    // when its fetch and loading happened (0 for what hasn't yet).
    function sub(C, P, name) {
      C.prototype = Object.create(P.prototype, { constructor: { value: C, writable: true, configurable: true } });
      Object.setPrototypeOf(C, P);
      def(g, name, C);
    }
    function PerformanceResourceTiming() { throw new TypeError("Illegal constructor"); }
    function PerformanceNavigationTiming() { throw new TypeError("Illegal constructor"); }
    sub(PerformanceResourceTiming, PerformanceEntry, "PerformanceResourceTiming");
    sub(PerformanceNavigationTiming, PerformanceResourceTiming, "PerformanceNavigationTiming");
    var resFields = ["initiatorType", "deliveryType", "nextHopProtocol", "renderBlockingStatus", "contentType", "workerStart", "redirectStart",
      "redirectEnd", "fetchStart", "domainLookupStart", "domainLookupEnd", "connectStart", "connectEnd", "secureConnectionStart",
      "requestStart", "responseStart", "responseEnd", "transferSize", "encodedBodySize", "decodedBodySize", "responseStatus", "serverTiming"];
    var navFields = ["unloadEventStart", "unloadEventEnd", "domInteractive", "domContentLoadedEventStart", "domContentLoadedEventEnd",
      "domComplete", "loadEventStart", "loadEventEnd", "type", "redirectCount", "activationStart"];
    slots(PerformanceResourceTiming, resFields);
    slots(PerformanceNavigationTiming, navFields);
    PerformanceResourceTiming.prototype.toJSON = function toJSON() {
      var o = PerformanceEntry.prototype.toJSON.call(this), self = this;
      delete o.detail;
      resFields.forEach(function (k) { o[k] = self[k]; });
      return o;
    };
    PerformanceNavigationTiming.prototype.toJSON = function toJSON() {
      var o = PerformanceResourceTiming.prototype.toJSON.call(this), self = this;
      navFields.forEach(function (k) { o[k] = self[k]; });
      return o;
    };
    function nav() { return host.navTiming(); }
    function at(k) { return nav()[k] || 0; }
    var navSlot = {};
    var fixed = { initiatorType: "navigation", deliveryType: "", nextHopProtocol: "", renderBlockingStatus: "non-blocking",
      workerStart: 0, redirectStart: 0, redirectEnd: 0, fetchStart: 0, domainLookupStart: 0, domainLookupEnd: 0, connectStart: 0,
      connectEnd: 0, secureConnectionStart: 0, requestStart: 0, unloadEventStart: 0, unloadEventEnd: 0, redirectCount: 0,
      activationStart: 0, entryType: "navigation", startTime: 0 };
    var live = {
      name: function () { return g.document.URL; },
      duration: function () { return at("loadEventEnd"); },
      contentType: function () { return nav().contentType || ""; },
      type: function () { return nav().type; },
      transferSize: function () { return at("transferSize"); },
      encodedBodySize: function () { return at("transferSize"); },
      decodedBodySize: function () { return at("transferSize"); },
      responseStatus: function () { return at("responseStatus"); },
      serverTiming: function () { return []; },
    };
    resFields.concat(navFields, ["name", "entryType", "startTime", "duration"]).forEach(function (k) {
      var f = live[k] || (k in fixed ? function () { return fixed[k]; } : function () { return at(k); });
      Object.defineProperty(navSlot, k, { get: f, enumerable: true });
    });
    var navEntry = Object.create(PerformanceNavigationTiming.prototype);
    navEntry[$$slot] = navSlot;
    entries.push(navEntry);

    function PerformanceTiming() { throw new TypeError("Illegal constructor"); }
    function PerformanceNavigation() { throw new TypeError("Illegal constructor"); }
    def(g, "PerformanceTiming", PerformanceTiming);
    def(g, "PerformanceNavigation", PerformanceNavigation);
    var legacy = { navigationStart: "", unloadEventStart: null, unloadEventEnd: null, redirectStart: null, redirectEnd: null,
      fetchStart: "", domainLookupStart: "", domainLookupEnd: "", connectStart: "", connectEnd: "", secureConnectionStart: null,
      requestStart: "", responseStart: "responseStart", responseEnd: "responseEnd", domLoading: "responseEnd",
      domInteractive: "domInteractive", domContentLoadedEventStart: "domContentLoadedEventStart",
      domContentLoadedEventEnd: "domContentLoadedEventEnd", domComplete: "domComplete", loadEventStart: "loadEventStart",
      loadEventEnd: "loadEventEnd" };
    Object.keys(legacy).forEach(function (k) {
      var src = legacy[k];
      Object.defineProperty(PerformanceTiming.prototype, k, { enumerable: true, configurable: true, get: { ["get " + k]: function () {
        if (this !== timing) throw new TypeError("Illegal invocation");
        if (src === null) return 0;
        var v = src === "" ? 0 : at(src);
        return src !== "" && !v ? 0 : Math.round(perf.timeOrigin + v);
      } }["get " + k] });
    });
    PerformanceTiming.prototype.toJSON = function toJSON() { var o = {}; for (var k in legacy) o[k] = this[k]; return o; };
    var timing = Object.create(PerformanceTiming.prototype);
    var navTypes = { navigate: 0, reload: 1, back_forward: 2 };
    [["TYPE_NAVIGATE", 0], ["TYPE_RELOAD", 1], ["TYPE_BACK_FORWARD", 2], ["TYPE_RESERVED", 255]].forEach(function (c) {
      Object.defineProperty(PerformanceNavigation, c[0], { value: c[1], enumerable: true });
      Object.defineProperty(PerformanceNavigation.prototype, c[0], { value: c[1], enumerable: true });
    });
    var navigation = Object.create(PerformanceNavigation.prototype);
    Object.defineProperties(PerformanceNavigation.prototype, {
      type: { enumerable: true, configurable: true, get: function type() { if (this !== navigation) throw new TypeError("Illegal invocation"); return navTypes[nav().type] || 0; } },
      redirectCount: { enumerable: true, configurable: true, get: function redirectCount() { if (this !== navigation) throw new TypeError("Illegal invocation"); return 0; } },
    });
    PerformanceNavigation.prototype.toJSON = function toJSON() { return { type: this.type, redirectCount: 0 }; };
    def(perf, "timing", timing);
    def(perf, "navigation", navigation);
    def(perf, "eventCounts", new Map());
    def(perf, "toJSON", function toJSON() { return { timeOrigin: perf.timeOrigin, timing: timing, navigation: perf.navigation }; });
  })(g.performance);

  // ----------------------------------------------------------- canvas --
  // The element's size, getContext (2D only: no WebGL), toDataURL and
  // toBlob are the engine's (zcanvas.go); what's left isn't supported.
  if (g.HTMLCanvasElement) (function (P) {
    def(P, "captureStream", function captureStream() { throw new DOMException("Canvas capture is not supported", "NotSupportedError"); });
    def(P, "transferControlToOffscreen", function transferControlToOffscreen() { throw new DOMException("OffscreenCanvas is not supported", "InvalidStateError"); });
  })(g.HTMLCanvasElement.prototype);

  // ---------------------------------------------------- Web Animations --
  // element.animate(): an Animation that finishes at once (as with reduced
  // motion), its last keyframe left in place by fill forwards or both;
  // scripts waiting on finish, finished or onfinish go on.
  class Animation extends EventTarget {
    constructor(effect, timeline) {
      super();
      this.effect = effect || null; this.timeline = timeline || null; this.id = "";
      this.playState = "idle"; this.currentTime = null; this.startTime = null; this.playbackRate = 1;
      this.onfinish = null; this.oncancel = null; this.onremove = null; this.pending = false;
      this.replaceState = "active";
      var self = this;
      this[$$reset]();
      this.ready = Promise.resolve(this);
    }
    [$$reset]() {
      var self = this;
      this.finished = new Promise(function (res, rej) { self[$$res] = res; self[$$rej] = rej; });
      this.finished.catch(function () {});
    }
    play() {
      var self = this;
      if (this.playState === "finished") this[$$reset]();
      this.playState = "running";
      g.setTimeout(function () { if (self.playState === "running") self.finish(); }, 0);
    }
    pause() { if (this.playState === "running") this.playState = "paused"; }
    reverse() { this.playbackRate = -this.playbackRate; this.play(); }
    updatePlaybackRate(r) { this.playbackRate = r; }
    finish() {
      if (this.playState === "finished") return;
      this.playState = "finished";
      var t = this.effect && this.effect.getComputedTiming ? this.effect.getComputedTiming().endTime : 0;
      this.currentTime = t;
      this[$$res](this);
      var ev = new Event("finish");
      ev.currentTime = t; ev.timelineTime = null;
      if (typeof this.onfinish === "function") this.onfinish.call(this, ev);
      this.dispatchEvent(ev);
    }
    cancel() {
      if (this.playState === "idle") return;
      this.playState = "idle"; this.currentTime = null;
      var err = new DOMException("The user aborted a request.", "AbortError");
      this[$$rej](err);
      this[$$reset]();
      var ev = new Event("cancel");
      if (typeof this.oncancel === "function") this.oncancel.call(this, ev);
      this.dispatchEvent(ev);
    }
    commitStyles() { if (this.effect) this.effect[$$apply](); }
    persist() { this.replaceState = "persisted"; }
  }
  class KeyframeEffect {
    constructor(target, keyframes, options) {
      this.target = target || null;
      this[$$frames] = Array.isArray(keyframes) ? keyframes.slice() : keyframes ? [keyframes] : [];
      var o = typeof options === "number" ? { duration: options } : options || {};
      this[$$timing] = { delay: o.delay || 0, endDelay: o.endDelay || 0, duration: o.duration === undefined ? "auto" : o.duration,
        iterations: o.iterations === undefined ? 1 : o.iterations, fill: o.fill || "auto", easing: o.easing || "linear",
        direction: o.direction || "normal" };
      this.composite = o.composite || "replace";
    }
    getKeyframes() { return this[$$frames].slice(); }
    setKeyframes(k) { this[$$frames] = Array.isArray(k) ? k.slice() : [k]; }
    getTiming() { return Object.assign({}, this[$$timing]); }
    updateTiming(t) { Object.assign(this[$$timing], t || {}); }
    getComputedTiming() {
      var d = typeof this[$$timing].duration === "number" ? this[$$timing].duration : 0;
      var it = this[$$timing].iterations;
      return Object.assign({}, this[$$timing], { duration: d, endTime: this[$$timing].delay + d * (isFinite(it) ? it : 1) + this[$$timing].endDelay,
        activeDuration: d * (isFinite(it) ? it : 1), progress: null, currentIteration: null });
    }
    [$$apply]() {
      var f = this[$$frames][this[$$frames].length - 1];
      if (!f || !this.target || !this.target.style) return;
      for (var k in f) {
        if (k === "offset" || k === "easing" || k === "composite") continue;
        try { this.target.style[k] = f[k]; } catch (e) {}
      }
    }
  }
  def(g, "Animation", Animation);
  def(g, "KeyframeEffect", KeyframeEffect);
  if (g.Element && g.Element.prototype) {
    def(g.Element.prototype, "animate", function (keyframes, options) {
      var eff = new KeyframeEffect(this, keyframes, options), a = new Animation(eff);
      if (options && options.id) a.id = options.id;
      var fill = eff[$$timing].fill;
      if (fill === "forwards" || fill === "both") a.finished.then(function () { eff[$$apply](); });
      a.play();
      return a;
    });
    def(g.Element.prototype, "getAnimations", function () { return []; });
  }
  if (g.document) def(g.document, "getAnimations", function () { return []; });

  // -------------------------------------- TreeWalker and NodeIterator --
  var NodeFilter = {
    FILTER_ACCEPT: 1, FILTER_REJECT: 2, FILTER_SKIP: 3,
    SHOW_ALL: 0xFFFFFFFF, SHOW_ELEMENT: 0x1, SHOW_ATTRIBUTE: 0x2, SHOW_TEXT: 0x4, SHOW_CDATA_SECTION: 0x8,
    SHOW_ENTITY_REFERENCE: 0x10, SHOW_ENTITY: 0x20, SHOW_PROCESSING_INSTRUCTION: 0x40, SHOW_COMMENT: 0x80,
    SHOW_DOCUMENT: 0x100, SHOW_DOCUMENT_TYPE: 0x200, SHOW_DOCUMENT_FRAGMENT: 0x400, SHOW_NOTATION: 0x800,
  };
  def(g, "NodeFilter", NodeFilter);
  function acceptNode(w, n) {
    if (!((1 << (n.nodeType - 1)) & w.whatToShow)) return 3;
    var f = w.filter;
    if (!f) return 1;
    var r = typeof f === "function" ? f.call(undefined, n) : f.acceptNode(n);
    return Number(r) || 3;
  }
  function TreeWalker(root, what, filter) {
    this.root = root; this.whatToShow = what >>> 0; this.filter = filter || null; this.currentNode = root;
  }
  TreeWalker.prototype.parentNode = function () {
    var n = this.currentNode;
    while (n && n !== this.root) {
      n = n.parentNode;
      if (n && acceptNode(this, n) === 1) { this.currentNode = n; return n; }
    }
    return null;
  };
  function walkChild(w, first) {
    var n = first ? w.currentNode.firstChild : w.currentNode.lastChild;
    while (n) {
      var r = acceptNode(w, n);
      if (r === 1) { w.currentNode = n; return n; }
      if (r === 3) { var c = first ? n.firstChild : n.lastChild; if (c) { n = c; continue; } }
      while (n) {
        var s = first ? n.nextSibling : n.previousSibling;
        if (s) { n = s; break; }
        var p = n.parentNode;
        if (!p || p === w.root || p === w.currentNode) return null;
        n = p;
      }
    }
    return null;
  }
  TreeWalker.prototype.firstChild = function () { return walkChild(this, true); };
  TreeWalker.prototype.lastChild = function () { return walkChild(this, false); };
  function walkSibling(w, next) {
    var n = w.currentNode;
    if (n === w.root) return null;
    for (;;) {
      var s = next ? n.nextSibling : n.previousSibling;
      while (s) {
        n = s;
        var r = acceptNode(w, n);
        if (r === 1) { w.currentNode = n; return n; }
        s = next ? n.firstChild : n.lastChild;
        if (r === 2 || !s) s = next ? n.nextSibling : n.previousSibling;
      }
      n = n.parentNode;
      if (!n || n === w.root) return null;
      if (acceptNode(w, n) === 1) return null;
    }
  }
  TreeWalker.prototype.nextSibling = function () { return walkSibling(this, true); };
  TreeWalker.prototype.previousSibling = function () { return walkSibling(this, false); };
  TreeWalker.prototype.nextNode = function () {
    var n = this.currentNode, r = 1;
    for (;;) {
      while (r !== 2 && n.firstChild) {
        n = n.firstChild;
        r = acceptNode(this, n);
        if (r === 1) { this.currentNode = n; return n; }
      }
      var s = null, t = n;
      while (t) {
        if (t === this.root) return null;
        s = t.nextSibling;
        if (s) break;
        t = t.parentNode;
      }
      if (!s) return null;
      n = s;
      r = acceptNode(this, n);
      if (r === 1) { this.currentNode = n; return n; }
    }
  };
  TreeWalker.prototype.previousNode = function () {
    var n = this.currentNode;
    while (n !== this.root) {
      var s = n.previousSibling;
      while (s) {
        n = s;
        var r = acceptNode(this, n);
        while (r !== 2 && n.lastChild) { n = n.lastChild; r = acceptNode(this, n); }
        if (r === 1) { this.currentNode = n; return n; }
        s = n.previousSibling;
      }
      if (n === this.root || !n.parentNode) return null;
      n = n.parentNode;
      if (acceptNode(this, n) === 1) { this.currentNode = n; return n; }
    }
    return null;
  };
  function NodeIterator(root, what, filter) {
    this.root = root; this.whatToShow = what >>> 0; this.filter = filter || null;
    this.referenceNode = root; this.pointerBeforeReferenceNode = true;
  }
  function following(n, root) {
    if (n.firstChild) return n.firstChild;
    for (; n && n !== root; n = n.parentNode) if (n.nextSibling) return n.nextSibling;
    return null;
  }
  function preceding(n, root) {
    if (n === root) return null;
    var s = n.previousSibling;
    if (!s) return n.parentNode;
    while (s.lastChild) s = s.lastChild;
    return s;
  }
  NodeIterator.prototype.nextNode = function () {
    var n = this.referenceNode, before = this.pointerBeforeReferenceNode;
    for (;;) {
      if (!before) { n = following(n, this.root); if (!n) return null; }
      before = false;
      if (acceptNode(this, n) === 1) { this.referenceNode = n; this.pointerBeforeReferenceNode = false; return n; }
    }
  };
  NodeIterator.prototype.previousNode = function () {
    var n = this.referenceNode, before = this.pointerBeforeReferenceNode;
    for (;;) {
      if (before) { n = preceding(n, this.root); if (!n) return null; }
      before = true;
      if (acceptNode(this, n) === 1) { this.referenceNode = n; this.pointerBeforeReferenceNode = true; return n; }
    }
  };
  NodeIterator.prototype.detach = function () {};
  def(g, "TreeWalker", TreeWalker);
  def(g, "NodeIterator", NodeIterator);
  if (g.Document && g.Document.prototype) {
    def(g.Document.prototype, "createTreeWalker", function (root, what, filter) {
      var G = otherRealm(this);
      if (G) return G.Document.prototype.createTreeWalker.apply(this, arguments);
      if (!root || typeof root.nodeType !== "number") throw new TypeError("createTreeWalker: root is not a Node");
      return new TreeWalker(root, what === undefined ? 0xFFFFFFFF : what, filter);
    });
    def(g.Document.prototype, "createNodeIterator", function (root, what, filter) {
      var G = otherRealm(this);
      if (G) return G.Document.prototype.createNodeIterator.apply(this, arguments);
      if (!root || typeof root.nodeType !== "number") throw new TypeError("createNodeIterator: root is not a Node");
      return new NodeIterator(root, what === undefined ? 0xFFFFFFFF : what, filter);
    });
  }

  // ------------------------------------------------------ DOMException --
  // Its name, message and code are its interface's (with the legacy
  // codes as constants); its stack is its own, as V8 gives one.
  var excs = new WeakMap();
  var excCodes = { IndexSizeError: 1, DOMStringSizeError: 2, HierarchyRequestError: 3, WrongDocumentError: 4,
    InvalidCharacterError: 5, NoDataAllowedError: 6, NoModificationAllowedError: 7, NotFoundError: 8, NotSupportedError: 9,
    InUseAttributeError: 10, InvalidStateError: 11, SyntaxError: 12, InvalidModificationError: 13, NamespaceError: 14,
    InvalidAccessError: 15, ValidationError: 16, TypeMismatchError: 17, SecurityError: 18, NetworkError: 19, AbortError: 20,
    URLMismatchError: 21, QuotaExceededError: 22, TimeoutError: 23, InvalidNodeTypeError: 24, DataCloneError: 25 };
  function DOMException(message, name) {
    if (!new.target) throw new TypeError("Failed to construct 'DOMException': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    var x = { message: message === undefined ? "" : String(message), name: name === undefined ? "Error" : String(name) };
    excs.set(this, x);
    var st = new Error(x.message).stack;
    if (typeof st === "string") {
      var nl = st.indexOf("\n");
      Object.defineProperty(this, "stack", { value: x.name + (x.message ? ": " + x.message : "") + (nl < 0 ? "" : st.slice(nl)), writable: true, configurable: true });
    }
  }
  function excOf(o) { var x = excs.get(o); if (!x) throw new TypeError("Illegal invocation"); return x; }
  DOMException.prototype = Object.create(Error.prototype, { constructor: { value: DOMException, writable: true, configurable: true } });
  Object.defineProperty(DOMException.prototype, "name", { get: function name() { return excOf(this).name; }, enumerable: true, configurable: true });
  Object.defineProperty(DOMException.prototype, "message", { get: function message() { return excOf(this).message; }, enumerable: true, configurable: true });
  Object.defineProperty(DOMException.prototype, "code", { get: function code() { return excCodes[excOf(this).name] || 0; }, enumerable: true, configurable: true });
  ["INDEX_SIZE_ERR", "DOMSTRING_SIZE_ERR", "HIERARCHY_REQUEST_ERR", "WRONG_DOCUMENT_ERR", "INVALID_CHARACTER_ERR",
   "NO_DATA_ALLOWED_ERR", "NO_MODIFICATION_ALLOWED_ERR", "NOT_FOUND_ERR", "NOT_SUPPORTED_ERR", "INUSE_ATTRIBUTE_ERR",
   "INVALID_STATE_ERR", "SYNTAX_ERR", "INVALID_MODIFICATION_ERR", "NAMESPACE_ERR", "INVALID_ACCESS_ERR", "VALIDATION_ERR",
   "TYPE_MISMATCH_ERR", "SECURITY_ERR", "NETWORK_ERR", "ABORT_ERR", "URL_MISMATCH_ERR", "QUOTA_EXCEEDED_ERR",
   "TIMEOUT_ERR", "INVALID_NODE_TYPE_ERR", "DATA_CLONE_ERR"].forEach(function (k, i) {
    Object.defineProperty(DOMException, k, { value: i + 1, enumerable: true });
    Object.defineProperty(DOMException.prototype, k, { value: i + 1, enumerable: true });
  });
  def(g, "DOMException", DOMException);

  // ---------------------------------------------------------- encoders --
  // (The classes as WebIDL makes interfaces: attributes are getters on
  // the prototype, checking what they're called on; operations' lengths
  // count their required arguments.)
  var $$tenc = host.priv("tenc"), $$tdec = host.priv("tdec");
  function illegal() { return new TypeError("Illegal invocation"); }
  class TextEncoder {
    constructor() { this[$$tenc] = true; }
    get encoding() { if (!this || this[$$tenc] !== true) throw illegal(); return "utf-8"; }
    encode() {
      if (!this || this[$$tenc] !== true) throw illegal();
      var s = arguments[0];
      return new Uint8Array(host.encode(String(s === undefined ? "" : s)));
    }
  }
  def(TextEncoder.prototype, "encodeInto", function encodeInto(src, dest) {
    if (!this || this[$$tenc] !== true) throw illegal();
    if (!(dest instanceof Uint8Array)) throw new TypeError("Failed to execute 'encodeInto' on 'TextEncoder': parameter 2 is not of type 'Uint8Array'.");
    src = String(src);
    var read = 0, written = 0, n = dest.length;
    while (read < src.length) {
      var c = src.codePointAt(read), units = c > 0xffff ? 2 : 1;
      if (c >= 0xd800 && c <= 0xdfff) c = 0xfffd; // (a lone surrogate)
      var len = c < 0x80 ? 1 : c < 0x800 ? 2 : c < 0x10000 ? 3 : 4;
      if (written + len > n) break;
      if (len === 1) dest[written] = c;
      else if (len === 2) { dest[written] = 0xc0 | c >> 6; dest[written + 1] = 0x80 | c & 63; }
      else if (len === 3) { dest[written] = 0xe0 | c >> 12; dest[written + 1] = 0x80 | c >> 6 & 63; dest[written + 2] = 0x80 | c & 63; }
      else { dest[written] = 0xf0 | c >> 18; dest[written + 1] = 0x80 | c >> 12 & 63; dest[written + 2] = 0x80 | c >> 6 & 63; dest[written + 3] = 0x80 | c & 63; }
      written += len;
      read += units;
    }
    return { read: read, written: written };
  });
  // TextDecoder decodes the Encoding Standard's encodings, by their
  // labels (the host's decoders); with {stream: true}, a character split
  // between calls waits for its end.
  var $$dstate = host.priv("dstate"); // (the decoder's state between a stream's chunks: ISO-2022-JP's)
  class TextDecoder {
    constructor() {
      var label = arguments[0], opts = arguments[1];
      var name = host.encodingName(label === undefined ? "utf-8" : String(label));
      if (!name)
        throw new RangeError("Failed to construct 'TextDecoder': The encoding label provided ('" + label + "') is invalid.");
      this[$$tdec] = { encoding: name, fatal: !!(opts && opts.fatal), ignoreBOM: !!(opts && opts.ignoreBOM) };
      this[$$buf] = null;
      this[$$started] = false;
    }
    get encoding() { return decoderOf(this).encoding; }
    get fatal() { return decoderOf(this).fatal; }
    get ignoreBOM() { return decoderOf(this).ignoreBOM; }
  }
  function decoderOf(d) {
    var st = d && d[$$tdec];
    if (!st) throw illegal();
    return st;
  }
  def(TextDecoder.prototype, "decode", function decode() {
    decoderOf(this);
    var b = arguments[0], opts = arguments[1];
    var stream = !!(opts && opts.stream);
    var bytes;
    if (b === undefined || b === null) bytes = new Uint8Array(0);
    else if (isArrayBuffer(b) || (typeof SharedArrayBuffer === "function" && b instanceof SharedArrayBuffer)) bytes = new Uint8Array(b);
    else if (ArrayBuffer.isView(b)) bytes = new Uint8Array(b.buffer, b.byteOffset, b.byteLength);
    else throw new TypeError("Failed to execute 'decode' on 'TextDecoder': The provided value is not of type '(ArrayBuffer or ArrayBufferView)'.");
    var pend = this[$$buf];
    if (pend && pend.length) {
      var all = new Uint8Array(pend.length + bytes.length);
      all.set(pend);
      all.set(bytes, pend.length);
      bytes = all;
    }
    this[$$buf] = null;
    var copy = new Uint8Array(bytes.length);
    copy.set(bytes);
    var r = host.decodeText(this.encoding, copy.buffer, stream, this[$$dstate] || 0);
    var s = r[0];
    if (r[1]) this[$$buf] = bytes.slice(bytes.length - r[1]);
    this[$$dstate] = stream ? r[3] : 0;
    if (this.fatal && r[2]) {
      this[$$buf] = null;
      this[$$dstate] = 0;
      this[$$started] = false;
      throw new TypeError("Failed to execute 'decode' on 'TextDecoder': The encoded data was not valid.");
    }
    if (!this[$$started] && !this.ignoreBOM && s.charCodeAt(0) === 0xfeff &&
        (this.encoding === "utf-8" || this.encoding === "utf-16le" || this.encoding === "utf-16be")) s = s.slice(1);
    this[$$started] = stream && (this[$$started] || s.length > 0);
    return s;
  });
  [TextEncoder, TextDecoder].forEach(function (C) {
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
    idlMembers(C);
    def(g, C.name, C);
  });
  // idlMembers makes a class's prototype's members enumerable, as an
  // interface's attributes and operations are.
  function idlMembers(C) {
    Object.getOwnPropertyNames(C.prototype).forEach(function (k) {
      if (k === "constructor") return;
      var d = Object.getOwnPropertyDescriptor(C.prototype, k);
      d.enumerable = true;
      Object.defineProperty(C.prototype, k, d);
    });
  }

  // ------------------------------------------------- URLSearchParams --
  // Its list's parsing and serializing are application/x-www-form-
  // urlencoded's (the host's); a URL's search params update its query.
  function formList(s) {
    var out = [], l = host.formParse(s) || [];
    for (var i = 0; i < l.length; i++) out.push([l[i][0], l[i][1]]);
    return out;
  }
  function needArgs(n, want, method) {
    if (n < want) throw new TypeError("Failed to execute '" + method + "' on 'URLSearchParams': " + want + " argument" + (want > 1 ? "s" : "") + " required, but only " + n + " present.");
  }
  function URLSearchParams(init) {
    if (!new.target) throw new TypeError("Failed to construct 'URLSearchParams': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    this[$$list] = [];
    this[$$url] = null;
    if (init === undefined || init === null) {
      if (init === null) this[$$list] = formList("null");
      return;
    }
    if (typeof init === "object" || typeof init === "function") {
      var it = init[Symbol.iterator];
      if (it !== undefined && it !== null) {
        if (typeof it !== "function") throw new TypeError("Failed to construct 'URLSearchParams': The provided value cannot be converted to a sequence.");
        var iter = it.call(init); // (@@iterator got once)
        for (var p of { [Symbol.iterator]: function () { return iter; } }) {
          if (p === null || typeof p !== "object" && typeof p !== "function" || typeof p[Symbol.iterator] !== "function")
            throw new TypeError("Failed to construct 'URLSearchParams': The provided value cannot be converted to a sequence.");
          var pair = Array.from(p);
          if (pair.length !== 2) throw new TypeError("Failed to construct 'URLSearchParams': Sequence initializer must only contain pair elements");
          this[$$list].push([String(pair[0]), String(pair[1])]);
        }
      } else {
        for (var k of Reflect.ownKeys(init)) {
          var d = Object.getOwnPropertyDescriptor(init, k);
          if (!d || !d.enumerable) continue;
          if (typeof k === "symbol") throw new TypeError("Failed to construct 'URLSearchParams': Cannot convert a Symbol value to a string");
          var v = init[k];
          var found = false;
          for (var q of this[$$list]) if (q[0] === k) { q[1] = String(v); found = true; break; }
          if (!found) this[$$list].push([k, String(v)]);
        }
      }
      return;
    }
    var s = String(init);
    if (s.charAt(0) === "?") s = s.slice(1);
    this[$$list] = formList(s);
  }
  URLSearchParams.prototype = {
    [$$changed]: function () { var u = this[$$url]; if (u) u[$$query](this.toString()); },
    append: function append(k, v) { needArgs(arguments.length, 2, "append"); this[$$list].push([String(k), String(v)]); this[$$changed](); },
    delete: function (k) {
      needArgs(arguments.length, 1, "delete");
      var v = arguments[1];
      k = String(k);
      var hasV = v !== undefined;
      if (hasV) v = String(v);
      this[$$list] = this[$$list].filter(function (p) { return !(p[0] === k && (!hasV || p[1] === v)); });
      this[$$changed]();
    },
    get: function get(k) { needArgs(arguments.length, 1, "get"); k = String(k); for (var p of this[$$list]) if (p[0] === k) return p[1]; return null; },
    getAll: function getAll(k) { needArgs(arguments.length, 1, "getAll"); k = String(k); return this[$$list].filter(function (p) { return p[0] === k; }).map(function (p) { return p[1]; }); },
    has: function has(k) {
      needArgs(arguments.length, 1, "has");
      var v = arguments[1];
      k = String(k);
      var hasV = v !== undefined;
      if (hasV) v = String(v);
      for (var p of this[$$list]) if (p[0] === k && (!hasV || p[1] === v)) return true;
      return false;
    },
    set: function set(k, v) {
      needArgs(arguments.length, 2, "set");
      k = String(k); v = String(v);
      var found = false, out = [];
      for (var p of this[$$list]) {
        if (p[0] === k) { if (!found) { out.push([k, v]); found = true; } }
        else out.push(p);
      }
      if (!found) out.push([k, v]);
      this[$$list] = out;
      this[$$changed]();
    },
    sort: function sort() {
      // stable, by the names' UTF-16 code units
      var l = this[$$list].map(function (p, i) { return [p, i]; });
      l.sort(function (a, b) { return a[0][0] < b[0][0] ? -1 : a[0][0] > b[0][0] ? 1 : a[1] - b[1]; });
      this[$$list] = l.map(function (x) { return x[0]; });
      this[$$changed]();
    },
    forEach: function forEach(f, t) {
      if (typeof f !== "function") throw new TypeError("Failed to execute 'forEach' on 'URLSearchParams': The callback provided as parameter 1 is not a function.");
      for (var i = 0; i < this[$$list].length; i++) { var p = this[$$list][i]; f.call(t, p[1], p[0], this); }
    },
    keys: function keys() { return listIter(this, function (p) { return p[0]; }); },
    values: function values() { return listIter(this, function (p) { return p[1]; }); },
    entries: function entries() { return listIter(this, function (p) { return [p[0], p[1]]; }); },
    toString: function toString() { return this[$$list].map(function (p) { return host.formEncode(p[0]) + "=" + host.formEncode(p[1]); }).join("&"); },
    get size() { return this[$$list].length; }
  };
  // listIter iterates a URLSearchParams' list live (entries added or
  // removed while iterating are seen).
  var paramsIterProto = Object.create(Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]())), {
    [Symbol.toStringTag]: { value: "URLSearchParams Iterator", configurable: true }
  });
  def(paramsIterProto, "next", function next() {
    var st = this[$$state];
    if (!st) throw new TypeError("Illegal invocation");
    var l = st.o[$$list];
    if (st.i >= l.length) return { value: undefined, done: true };
    return { value: st.f(l[st.i++]), done: false };
  });
  function listIter(o, f) {
    var it = Object.create(paramsIterProto);
    it[$$state] = { o: o, f: f, i: 0 };
    return it;
  }
  URLSearchParams.prototype[Symbol.iterator] = URLSearchParams.prototype.entries;
  Object.defineProperty(URLSearchParams.prototype, Symbol.toStringTag, { value: "URLSearchParams", configurable: true });
  def(g, "URLSearchParams", URLSearchParams);

  // --------------------------------------------------------------- URL --
  // A URL's record is the host's (the URL Standard's parser): the object
  // keeps its parts, and each setter has the host apply it to the href.
  var urlIdx = { href: 0, origin: 1, protocol: 2, username: 3, password: 4, host: 5, hostname: 6, port: 7, pathname: 8, search: 9, hash: 10 };
  function URL(u, base) {
    if (!new.target) throw new TypeError("Failed to construct 'URL': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (arguments.length < 1) throw new TypeError("Failed to construct 'URL': 1 argument required, but only 0 present.");
    var s = String(u);
    var p = host.urlParse(s, base === undefined ? undefined : String(base));
    if (!p) throw new TypeError("Failed to construct 'URL': Invalid URL" + (base === undefined ? "" : " '" + s + "' with base '" + String(base) + "'"));
    this[$$parts] = Array.prototype.slice.call(p);
    var sp = new URLSearchParams();
    sp[$$list] = formList(this[$$parts][9].slice(1));
    sp[$$url] = this;
    this[$$slot] = { searchParams: sp };
  }
  var $$parts = host.priv("parts");
  function urlOf(o) { var p = o == null ? undefined : o[$$parts]; if (!p) throw new TypeError("Illegal invocation"); return p; }
  URL.prototype = {
    [$$query]: function (q) { var p = host.urlSet(this[$$parts][0], "query", q); if (p) this[$$parts] = Array.prototype.slice.call(p); },
    toString: function toString() { return urlOf(this)[0]; },
    toJSON: function toJSON() { return urlOf(this)[0]; }
  };
  Object.keys(urlIdx).forEach(function (k) {
    var i = urlIdx[k];
    var d = { get: { ["get " + k]: function () { return urlOf(this)[i]; } }["get " + k], enumerable: true, configurable: true };
    if (k !== "origin") d.set = { ["set " + k]: function (v) {
      var parts = urlOf(this);
      v = String(v);
      var p = host.urlSet(parts[0], k, v);
      if (!p) {
        if (k === "href") throw new TypeError("Failed to set the 'href' property on 'URL': Invalid URL '" + v + "'");
        return;
      }
      this[$$parts] = Array.prototype.slice.call(p);
      if (k === "href" || k === "search") this.searchParams[$$list] = formList(this[$$parts][9].slice(1));
    } }["set " + k];
    Object.defineProperty(URL.prototype, k, d);
  });
  Object.defineProperty(URL.prototype, Symbol.toStringTag, { value: "URL", configurable: true });
  // A Blob's URL: its contents, which fetch, scripts and workers load
  // (the engine's, for the page's life or until revoked).
  URL.createObjectURL = function createObjectURL(b) {
    if (!(b instanceof g.Blob)) throw new TypeError("Failed to execute 'createObjectURL' on 'URL': Overload resolution failed.");
    return host.blobURL(blobBuffer(b), b.type);
  };
  URL.revokeObjectURL = function revokeObjectURL(u) { host.blobRevoke(String(u)); };
  URL.parse = function parse(u, b) {
    if (arguments.length < 1) throw new TypeError("Failed to execute 'parse' on 'URL': 1 argument required, but only 0 present.");
    try { return new URL(u, b); } catch (e) { return null; }
  };
  URL.canParse = function canParse(u, b) {
    if (arguments.length < 1) throw new TypeError("Failed to execute 'canParse' on 'URL': 1 argument required, but only 0 present.");
    return !!host.urlParse(String(u), b === undefined ? undefined : String(b));
  };
  slots(URL, ["searchParams"]);
  // WebIDL's lengths (the required arguments) and prototypes.
  [[URL, 1], [URL.parse, 1], [URL.canParse, 1], [URLSearchParams, 0], [URLSearchParams.prototype.forEach, 1]].forEach(function (x) {
    Object.defineProperty(x[0], "length", { value: x[1], configurable: true });
  });
  Object.defineProperty(URL, "prototype", { writable: false });
  Object.defineProperty(URLSearchParams, "prototype", { writable: false });
  def(g, "URL", URL);
  def(g, "webkitURL", URL);

  // ------------------------------------------------------------- Blob --
  // A Blob holds bytes (a Uint8Array no one else has).
  var $$bytes = host.priv("bytes");
  function Blob(parts, opts) {
    if (!(this instanceof Blob)) throw new TypeError("Failed to construct 'Blob': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (parts !== undefined && parts !== null && (typeof parts !== "object" || typeof parts[Symbol.iterator] !== "function"))
      throw new TypeError("Failed to construct 'Blob': The provided value cannot be converted to a sequence.");
    this[$$slot] = {};
    var chunks = [], n = 0;
    for (var p of (parts || [])) {
      var c;
      if (p instanceof Blob) c = p[$$bytes];
      else if (isArrayBuffer(p)) c = new Uint8Array(p);
      else if (ArrayBuffer.isView(p)) c = new Uint8Array(p.buffer, p.byteOffset, p.byteLength);
      else c = new Uint8Array(host.encode(String(p)));
      chunks.push(c);
      n += c.length;
    }
    var all = new Uint8Array(n), at = 0;
    chunks.forEach(function (c) { all.set(c, at); at += c.length; });
    this[$$bytes] = all;
    var t = opts && opts.type !== undefined ? String(opts.type) : "";
    this[$$slot].type = /^[\x20-\x7e]*$/.test(t) ? t.toLowerCase() : "";
    this[$$slot].size = n;
  }
  // blobBuffer is a copy of a Blob's bytes, as an ArrayBuffer.
  function blobBuffer(b) { return b[$$bytes].slice().buffer; }
  Blob.prototype.text = function text() { return Promise.resolve(new TextDecoder().decode(this[$$bytes])); };
  Blob.prototype.arrayBuffer = function arrayBuffer() { return Promise.resolve(blobBuffer(this)); };
  // slice is by bytes; negative positions are from the end.
  Blob.prototype.slice = function slice(start, end, type) {
    var n = this[$$bytes].length;
    function at(v, d) {
      if (v === undefined) return d;
      v = Math.trunc(Number(v)) || 0;
      return v < 0 ? Math.max(n + v, 0) : Math.min(v, n);
    }
    var a = at(start, 0), z = at(end, n);
    var out = new Blob([], { type: type === undefined ? "" : type });
    out[$$bytes] = this[$$bytes].slice(a, Math.max(a, z));
    out[$$slot].size = out[$$bytes].length;
    return out;
  };
  slots(Blob, ["size", "type"]);
  def(g, "Blob", Blob);
  host.blobHook(function (b) { return blobBuffer(b); }); // a Blob to another runtime
  function File(parts, name, opts) { Blob.call(this, parts, opts); this[$$slot].name = String(name); this[$$slot].lastModified = opts && opts.lastModified !== undefined ? Number(opts.lastModified) : Date.now(); this[$$slot].webkitRelativePath = ""; }
  File.prototype = Object.create(Blob.prototype);
  slots(File, ["name", "lastModified", "webkitRelativePath"]);
  Object.defineProperty(File.prototype, "lastModifiedDate", { get: function lastModifiedDate() { return new Date(this.lastModified); }, enumerable: true, configurable: true });
  def(g, "File", File);

  // ------------------------------------------------------- FileReader --
  // readBlob is a Blob read as FileReader reads it: an ArrayBuffer, a
  // binary string, text (decoded as said, UTF-8 by default and by a BOM)
  // or a data: URL.
  function readBlob(b, kind, enc) {
    var u = b[$$bytes];
    function binary() {
      var out = "";
      for (var i = 0; i < u.length; i += 8192) out += String.fromCharCode.apply(null, u.subarray(i, i + 8192));
      return out;
    }
    switch (kind) {
      case "ArrayBuffer": return blobBuffer(b);
      case "BinaryString": return binary();
      case "DataURL": return "data:" + (b.type || "application/octet-stream") + ";base64," + btoa(binary());
    }
    var label = enc === undefined ? "utf-8" : String(enc).trim().toLowerCase();
    var bom16 = u.length >= 2 && (u[0] === 0xff && u[1] === 0xfe || u[0] === 0xfe && u[1] === 0xff);
    if (u.length >= 3 && u[0] === 0xef && u[1] === 0xbb && u[2] === 0xbf) label = "utf-8";
    else if (bom16) label = u[0] === 0xff ? "utf-16le" : "utf-16be";
    if (label === "utf-16le" || label === "utf-16be" || label === "utf-16") {
      var le = label !== "utf-16be", s = "", i = bom16 ? 2 : 0;
      for (; i + 1 < u.length; i += 2) s += String.fromCharCode(le ? u[i] | u[i + 1] << 8 : u[i] << 8 | u[i + 1]);
      return s;
    }
    if (/^(iso-8859-1|latin1|l1|windows-1252|cp1252|ascii|us-ascii|iso_8859-1)$/.test(label)) return binary();
    return new TextDecoder().decode(u);
  }
  function blobArg(b, what, iface) {
    if (!(b instanceof Blob)) throw new TypeError("Failed to execute '" + what + "' on '" + iface + "': parameter 1 is not of type 'Blob'.");
  }
  var $$fr = host.priv("fr"), $$progress = host.priv("progress");
  class FileReader extends EventTarget {
    constructor() { super(); this[$$fr] = { readyState: 0, result: null, error: null, gen: 0 }; }
    get readyState() { return this[$$fr].readyState; }
    get result() { return this[$$fr].result; }
    get error() { return this[$$fr].error; }
    readAsArrayBuffer(b) { this[$$fire]("readAsArrayBuffer", b, "ArrayBuffer"); }
    readAsBinaryString(b) { this[$$fire]("readAsBinaryString", b, "BinaryString"); }
    readAsText(b, enc) { this[$$fire]("readAsText", b, "Text", enc); }
    readAsDataURL(b) { this[$$fire]("readAsDataURL", b, "DataURL"); }
    abort() {
      var st = this[$$fr];
      if (st.readyState !== 1) { st.result = null; return; }
      st.readyState = 2; st.result = null; st.gen++;
      this[$$progress]("abort", 0, 0);
      if (st.readyState !== 1) this[$$progress]("loadend", 0, 0);
    }
    // fire: a read, its events each a task (loadstart, progress, load,
    // loadend), as browsers fire them.
    [$$fire](what, b, kind, enc) {
      blobArg(b, what, "FileReader");
      var st = this[$$fr], self = this;
      if (st.readyState === 1) throw new DOMException("Failed to execute '" + what + "' on 'FileReader': The object is already busy reading Blobs.", "InvalidStateError");
      st.readyState = 1; st.result = null; st.error = null;
      var gen = ++st.gen, n = b.size;
      host.task(function () {
        if (gen !== st.gen) return;
        self[$$progress]("loadstart", 0, n);
        host.task(function () {
          if (gen !== st.gen) return;
          var r;
          try { r = readBlob(b, kind, enc); } catch (e) {
            st.readyState = 2; st.error = new DOMException("A requested file or directory could not be found at the time an operation was processed.", "NotReadableError");
            self[$$progress]("error", 0, n);
            if (st.readyState !== 1) self[$$progress]("loadend", 0, n);
            return;
          }
          self[$$progress]("progress", n, n);
          if (gen !== st.gen) return;
          st.readyState = 2; st.result = r;
          self[$$progress]("load", n, n);
          if (st.readyState !== 1) self[$$progress]("loadend", n, n);
        });
      });
    }
    [$$progress](type, loaded, total) {
      this.dispatchEvent(new ProgressEvent(type, { lengthComputable: true, loaded: loaded, total: total }));
    }
  }
  ["EMPTY", "LOADING", "DONE"].forEach(function (k, i) {
    Object.defineProperty(FileReader, k, { value: i, enumerable: true });
    Object.defineProperty(FileReader.prototype, k, { value: i, enumerable: true });
  });
  host.handlerProps(FileReader.prototype, "loadstart progress load abort error loadend");
  def(g, "FileReader", FileReader);
  // FileReaderSync is a worker's (zscript_worker.js puts it there).
  class FileReaderSync {
    readAsArrayBuffer(b) { blobArg(b, "readAsArrayBuffer", "FileReaderSync"); return readBlob(b, "ArrayBuffer"); }
    readAsBinaryString(b) { blobArg(b, "readAsBinaryString", "FileReaderSync"); return readBlob(b, "BinaryString"); }
    readAsText(b, enc) { blobArg(b, "readAsText", "FileReaderSync"); return readBlob(b, "Text", enc); }
    readAsDataURL(b) { blobArg(b, "readAsDataURL", "FileReaderSync"); return readBlob(b, "DataURL"); }
  }
  host.FileReaderSync = FileReaderSync;
  // FileList: a file input's files (the user can't choose files for a
  // page yet, so it's always empty; other inputs have none, null), or a
  // DataTransfer's.
  function FileList() { throw new TypeError("Illegal constructor"); }
  function filesOf(l) { return (l && l[$$slot]) || []; }
  function fileList(files) {
    var l = Object.create(FileList.prototype);
    l[$$slot] = files;
    files.forEach(function (f, i) { Object.defineProperty(l, i, { value: f, enumerable: true, configurable: true }); });
    return l;
  }
  FileList.prototype.item = function item(i) { return filesOf(this)[i >>> 0] || null; };
  Object.defineProperty(FileList.prototype, "length", { get: function length() { return filesOf(this).length; }, enumerable: true, configurable: true });
  FileList.prototype[Symbol.iterator] = function () { return filesOf(this).slice()[Symbol.iterator](); };
  def(g, "FileList", FileList);

  // DataTransfer: what's dragged, pasted or copied, as pages make one
  // (new DataTransfer()) or are given one: its strings by type, and files.
  function normType(t) {
    t = String(t).toLowerCase();
    return t === "text" ? "text/plain" : t === "url" ? "text/uri-list" : t;
  }
  function DataTransferItem() { throw new TypeError("Illegal constructor"); }
  function itemOf(x) { var it = x && x[$$slot]; if (!it || !it.kind) throw new TypeError("Illegal invocation"); return it; }
  Object.defineProperties(DataTransferItem.prototype, {
    kind: { get: function kind() { return itemOf(this).kind; }, enumerable: true, configurable: true },
    type: { get: function type() { return itemOf(this).type; }, enumerable: true, configurable: true },
  });
  DataTransferItem.prototype.getAsString = function getAsString(cb) {
    var it = itemOf(this);
    if (typeof cb !== "function" || it.kind !== "string") return;
    g.setTimeout(function () { cb(it.data); }, 0);
  };
  DataTransferItem.prototype.getAsFile = function getAsFile() { var it = itemOf(this); return it.kind === "file" ? it.data : null; };
  def(g, "DataTransferItem", DataTransferItem);
  function DataTransferItemList() { throw new TypeError("Illegal constructor"); }
  function listItems(x) { var dt = x && x[$$slot]; if (!dt || !dt.items) throw new TypeError("Illegal invocation"); return dt; }
  function syncIndices(l, dt) {
    for (var i = 0; l.hasOwnProperty(i); i++) delete l[i];
    dt.items.forEach(function (it, i) { Object.defineProperty(l, i, { value: it.obj, enumerable: true, configurable: true }); });
  }
  Object.defineProperty(DataTransferItemList.prototype, "length", { get: function length() { return listItems(this).items.length; }, enumerable: true, configurable: true });
  DataTransferItemList.prototype.add = function add(data, type) {
    var dt = listItems(this), it;
    if (g.File && data instanceof g.File) it = { kind: "file", type: data.type, data: data };
    else {
      if (arguments.length < 2) throw new TypeError("Failed to execute 'add' on 'DataTransferItemList': parameter 1 is not of type 'File'.");
      var t = normType(type);
      if (dt.items.some(function (x) { return x.kind === "string" && x.type === t; }))
        throw new DOMException("Failed to execute 'add' on 'DataTransferItemList': An item already exists for type '" + t + "'.", "NotSupportedError");
      it = { kind: "string", type: t, data: String(data) };
    }
    it.obj = Object.create(DataTransferItem.prototype);
    it.obj[$$slot] = it;
    dt.items.push(it);
    syncIndices(this, dt);
    return it.obj;
  };
  DataTransferItemList.prototype.remove = function remove(i) {
    var dt = listItems(this);
    i = Number(i);
    if (i >= 0 && i < dt.items.length) dt.items.splice(i, 1);
    syncIndices(this, dt);
  };
  DataTransferItemList.prototype.clear = function clear() { var dt = listItems(this); dt.items.length = 0; syncIndices(this, dt); };
  def(g, "DataTransferItemList", DataTransferItemList);
  var dropEffects = ["none", "copy", "link", "move"];
  var allowedEffects = ["none", "copy", "copyLink", "copyMove", "link", "linkMove", "move", "all", "uninitialized"];
  function DataTransfer() {
    if (!(this instanceof DataTransfer)) throw new TypeError("Failed to construct 'DataTransfer': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    var dt = { items: [], drop: "none", allowed: "none" };
    dt.list = Object.create(DataTransferItemList.prototype);
    dt.list[$$slot] = dt;
    this[$$slot] = dt;
  }
  function dtOf(x) { var dt = x && x[$$slot]; if (!dt || !dt.list) throw new TypeError("Illegal invocation"); return dt; }
  Object.defineProperties(DataTransfer.prototype, {
    dropEffect: { get: function dropEffect() { return dtOf(this).drop; }, set: function dropEffect(v) { v = String(v); if (dropEffects.indexOf(v) >= 0) dtOf(this).drop = v; }, enumerable: true, configurable: true },
    effectAllowed: { get: function effectAllowed() { return dtOf(this).allowed; }, set: function effectAllowed(v) { v = String(v); if (allowedEffects.indexOf(v) >= 0) dtOf(this).allowed = v; }, enumerable: true, configurable: true },
    items: { get: function items() { return dtOf(this).list; }, enumerable: true, configurable: true },
    types: { get: function types() {
      var dt = dtOf(this), out = [];
      dt.items.forEach(function (it) { if (it.kind === "string") out.push(it.type); });
      if (dt.items.some(function (it) { return it.kind === "file"; })) out.push("Files");
      return Object.freeze(out);
    }, enumerable: true, configurable: true },
    files: { get: function files() {
      return fileList(dtOf(this).items.filter(function (it) { return it.kind === "file"; }).map(function (it) { return it.data; }));
    }, enumerable: true, configurable: true },
  });
  DataTransfer.prototype.getData = function getData(format) {
    if (arguments.length < 1) throw new TypeError("Failed to execute 'getData' on 'DataTransfer': 1 argument required, but only 0 present.");
    var raw = String(format).toLowerCase(), t = normType(format);
    var it = dtOf(this).items.find(function (x) { return x.kind === "string" && x.type === t; });
    if (!it) return "";
    if (raw === "url") { // the first URL of the list
      var urls = it.data.split(/\r?\n/).filter(function (l) { return l && l[0] !== "#"; });
      return urls[0] || "";
    }
    return it.data;
  };
  DataTransfer.prototype.setData = function setData(format, data) {
    if (arguments.length < 2) throw new TypeError("Failed to execute 'setData' on 'DataTransfer': 2 arguments required, but only " + arguments.length + " present.");
    var dt = dtOf(this), t = normType(format);
    dt.items = dt.items.filter(function (x) { return !(x.kind === "string" && x.type === t); });
    dt.list.add(String(data), t);
  };
  DataTransfer.prototype.clearData = function clearData(format) {
    var dt = dtOf(this), t = format === undefined ? null : normType(format);
    dt.items = dt.items.filter(function (x) { return x.kind !== "string" || (t !== null && x.type !== t); });
    syncIndices(dt.list, dt);
  };
  DataTransfer.prototype.setDragImage = function setDragImage(image, x, y) {};
  def(g, "DataTransfer", DataTransfer);
  if (g.HTMLInputElement) {
    var fileLists = new WeakMap();
    Object.defineProperty(g.HTMLInputElement.prototype, "files", { enumerable: true, configurable: true,
      get: function files() {
        if (String(this.type) !== "file") return null;
        var l = fileLists.get(this);
        if (!l) { l = Object.create(FileList.prototype); fileLists.set(this, l); }
        return l;
      },
      set: function files(v) {} });
  }

  // --------------------------------------------------------- FormData --
  // A form's own elements, even with a control named "elements".
  var formElements = (function () {
    for (var p = g.HTMLFormElement.prototype; p; p = Object.getPrototypeOf(p)) {
      var d = Object.getOwnPropertyDescriptor(p, "elements");
      if (d) return d.get;
    }
  })();
  function FormData(form) {
    this[$$list] = [];
    var F = g.HTMLFormElement; // (none in a worker)
    var els = F && form instanceof F ? formElements.call(form) : null;
    if (els) {
      for (var i = 0; i < els.length; i++) {
        var el = els[i];
        if (!el.name || el.disabled) continue;
        var t = (el.type || "").toLowerCase();
        if (t === "submit" || t === "button" || t === "reset" || t === "image" || t === "file") continue;
        if ((t === "checkbox" || t === "radio") && !el.checked) continue;
        this[$$list].push([el.name, String(el.value)]);
      }
    }
  }
  FormData.prototype = {
    append: function (k, v, name) { this[$$list].push([String(k), formValue(v, name)]); },
    delete: URLSearchParams.prototype.delete,
    get: URLSearchParams.prototype.get,
    getAll: URLSearchParams.prototype.getAll,
    has: URLSearchParams.prototype.has,
    set: function (k, v, name) { URLSearchParams.prototype.set.call(this, k, formValue(v, name)); },
    [$$changed]: function () {},
    forEach: URLSearchParams.prototype.forEach,
    keys: URLSearchParams.prototype.keys,
    values: URLSearchParams.prototype.values,
    entries: URLSearchParams.prototype.entries
  };
  FormData.prototype[Symbol.iterator] = FormData.prototype.entries;
  // formValue is an entry's value: a string, or a File (a Blob that isn't
  // one becomes one, named "blob" or as given).
  function formValue(v, name) {
    if (!(v instanceof Blob)) return String(v);
    if (v instanceof File && name === undefined) return v;
    return new File([v], name === undefined ? (v instanceof File ? v.name : "blob") : String(name), { type: v.type, lastModified: v instanceof File ? v.lastModified : undefined });
  }
  def(g, "FormData", FormData);

  // A body as the host takes it, and the content type it implies.
  function bodyOf(b) {
    if (b === undefined || b === null) return { body: "", type: null };
    if (typeof b === "string") return { body: b, type: "text/plain;charset=UTF-8" };
    if (b instanceof URLSearchParams) return { body: b.toString(), type: "application/x-www-form-urlencoded;charset=UTF-8" };
    if (b instanceof FormData) {
      // multipart/form-data, files' bytes as they are.
      var bd = "----zeropoint" + Math.random().toString(36).slice(2);
      var esc = function (x) { return String(x).replace(/"/g, "%22").replace(/\r/g, "%0D").replace(/\n/g, "%0A"); };
      var parts = [];
      b[$$list].forEach(function (p) {
        var head = "--" + bd + "\r\nContent-Disposition: form-data; name=\"" + esc(p[0]) + "\"";
        if (p[1] instanceof Blob) {
          parts.push(head + "; filename=\"" + esc(p[1].name || "blob") + "\"\r\nContent-Type: " + (p[1].type || "application/octet-stream") + "\r\n\r\n", p[1], "\r\n");
        } else parts.push(head + "\r\n\r\n" + String(p[1]).replace(/\r?\n|\r/g, "\r\n") + "\r\n");
      });
      parts.push("--" + bd + "--\r\n");
      return { body: blobBuffer(new Blob(parts)), type: "multipart/form-data; boundary=" + bd };
    }
    if (b instanceof Blob) return { body: blobBuffer(b), type: b.type || null };
    if (isArrayBuffer(b)) return { body: b, type: null };
    if (ArrayBuffer.isView(b)) return { body: b.buffer.slice(b.byteOffset, b.byteOffset + b.byteLength), type: null };
    return { body: String(b), type: "text/plain;charset=UTF-8" };
  }

  // ---------------------------------------------------------- Headers --
  // The Fetch standard's Headers: names and values checked, values
  // normalized, a guard saying what may change (request headers drop
  // what scripts may not set; immutable ones throw), iterated sorted and
  // combined. [$$map] is the header list: [lowercased name, value] pairs.
  var $$guard = host.priv("headersGuard");
  function byteString(v, what) {
    v = String(v);
    for (var i = 0; i < v.length; i++) if (v.charCodeAt(i) > 255)
      throw new TypeError("Failed to execute '" + what + "' on 'Headers': Value is not a valid ByteString.");
    return v;
  }
  var tokenRe = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;
  function headerName(k, what) {
    k = byteString(k, what);
    if (!tokenRe.test(k)) throw new TypeError("Failed to execute '" + what + "' on 'Headers': Invalid name");
    return k;
  }
  function headerValue(v, what) {
    v = byteString(v, what).replace(/^[\t\n\r ]+|[\t\n\r ]+$/g, "");
    if (/[\0\r\n]/.test(v)) throw new TypeError("Failed to execute '" + what + "' on 'Headers': Invalid value");
    return v;
  }
  // splitValues is the Fetch standard's "get, decode, and split".
  function splitValues(v) {
    var out = [], cur = "", i = 0;
    while (i < v.length) {
      var c = v[i];
      if (c === '"') {
        var j = i + 1;
        while (j < v.length && v[j] !== '"') j += v[j] === "\\" ? 2 : 1;
        cur += v.slice(i, j + 1); i = j + 1;
      } else if (c === ",") { out.push(cur.replace(/^[\t ]+|[\t ]+$/g, "")); cur = ""; i++; }
      else { cur += c; i++; }
    }
    out.push(cur.replace(/^[\t ]+|[\t ]+$/g, ""));
    return out;
  }
  var forbiddenNames = new Set(["accept-charset", "accept-encoding", "access-control-request-headers", "access-control-request-method",
    "connection", "content-length", "cookie", "cookie2", "date", "dnt", "expect", "host", "keep-alive", "origin", "referer",
    "set-cookie", "te", "trailer", "transfer-encoding", "upgrade", "via", "available-dictionary", "dictionary-id"]);
  function forbiddenRequestHeader(k, v) {
    k = k.toLowerCase();
    if (forbiddenNames.has(k) || k.indexOf("proxy-") === 0 || k.indexOf("sec-") === 0) return true;
    if (k === "x-http-method" || k === "x-http-method-override" || k === "x-method-override")
      return splitValues(v).some(function (m) { m = m.toUpperCase(); return m === "CONNECT" || m === "TRACE" || m === "TRACK"; });
    return false;
  }
  function forbiddenResponseName(k) { k = k.toLowerCase(); return k === "set-cookie" || k === "set-cookie2"; }
  function unsafeByte(v) { return /[\x00-\x08\x0a-\x1f"():<>?@\[\\\]{}\x7f]/.test(v); }
  function corsSafelisted(k, v) {
    if (v.length > 128) return false;
    switch (k.toLowerCase()) {
    case "accept": return !unsafeByte(v);
    case "accept-language": case "content-language": return /^[0-9A-Za-z *,\-.;=]*$/.test(v);
    case "content-type":
      if (unsafeByte(v)) return false;
      var mt = v.split(";")[0].replace(/^[\t\n\r ]+|[\t\n\r ]+$/g, "").toLowerCase();
      return mt === "application/x-www-form-urlencoded" || mt === "multipart/form-data" || mt === "text/plain";
    }
    return false;
  }
  function noCorsName(k) { k = k.toLowerCase(); return k === "accept" || k === "accept-language" || k === "content-language" || k === "content-type"; }
  function listGet(list, k) {
    var out = null;
    for (var i = 0; i < list.length; i++) if (list[i][0] === k) out = out === null ? list[i][1] : out + ", " + list[i][1];
    return out;
  }
  function headersOf(h, what) {
    if (!h || !Array.isArray(h[$$map])) throw new TypeError("Failed to execute '" + what + "' on 'Headers': Illegal invocation");
    return h;
  }
  function checkMutable(h, what) {
    if (h[$$guard] === "immutable") throw new TypeError("Failed to execute '" + what + "' on 'Headers': Headers are immutable");
  }
  // appendHeader is "append" for a Headers object (checked).
  function appendHeader(h, k, v, what) {
    k = headerName(k, what); v = headerValue(v, what);
    checkMutable(h, what);
    var g = h[$$guard], lk = k.toLowerCase();
    if (g === "request" && forbiddenRequestHeader(k, v)) return;
    if (g === "request-no-cors") {
      var cur = listGet(h[$$map], lk);
      if (!noCorsName(k) || !corsSafelisted(k, cur === null ? v : cur + ", " + v)) return;
    }
    if (g === "response" && forbiddenResponseName(k)) return;
    h[$$map].push([lk, v]);
  }
  function fillHeaders(h, init, what) {
    if (init === undefined) return;
    if (init === null || (typeof init !== "object" && typeof init !== "function"))
      throw new TypeError("Failed to construct 'Headers': The provided value is not of type '(record<ByteString, ByteString> or sequence<sequence<ByteString>>)'.");
    var it = init[Symbol.iterator];
    if (it !== undefined && it !== null) {
      if (typeof it !== "function") throw new TypeError("Failed to construct 'Headers': The object must have a callable @@iterator property.");
      var pairs = [];
      for (var p of init) {
        if (p === null || typeof p !== "object" && typeof p !== "function") throw new TypeError("Failed to construct 'Headers': The provided value cannot be converted to a sequence.");
        var arr = Array.from(p);
        if (arr.length !== 2) throw new TypeError("Failed to construct 'Headers': Invalid value");
        pairs.push(arr);
      }
      pairs.forEach(function (q) { appendHeader(h, q[0], q[1], what); });
      return;
    }
    var keys = Reflect.ownKeys(init), recs = [];
    for (var i = 0; i < keys.length; i++) {
      var key = keys[i];
      if (typeof key === "symbol") continue;
      var d = Reflect.getOwnPropertyDescriptor(init, key);
      if (d && d.enumerable) recs.push([byteString(key, what), byteString(init[key], what)]);
    }
    recs.forEach(function (q) { appendHeader(h, q[0], q[1], what); });
  }
  function makeHeaders(guard, init) {
    var h = Object.create(Headers.prototype);
    h[$$map] = [];
    h[$$guard] = "none";
    fillHeaders(h, init, "Headers");
    h[$$guard] = guard;
    return h;
  }
  // sortCombine: the pairs to iterate.
  function sortCombine(list) {
    var names = [], seen = {};
    list.forEach(function (p) { if (!seen[p[0]]) { seen[p[0]] = true; names.push(p[0]); } });
    names.sort(function (a, b) { return a < b ? -1 : a > b ? 1 : 0; });
    var out = [];
    names.forEach(function (n) {
      if (n === "set-cookie") list.forEach(function (p) { if (p[0] === n) out.push([n, p[1]]); });
      else out.push([n, listGet(list, n)]);
    });
    return out;
  }
  function Headers(init) {
    if (!(this instanceof Headers) || new.target === undefined) throw new TypeError("Failed to construct 'Headers': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    this[$$map] = [];
    this[$$guard] = "none";
    fillHeaders(this, init, "Headers");
  }
  var HeadersIteratorProto = Object.create(Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]())));
  Object.defineProperty(HeadersIteratorProto, "next", { writable: true, configurable: true, enumerable: true, value: function next() {
    var st = this && this[$$slot];
    if (!st || !st.headers) throw new TypeError("Illegal invocation");
    var pairs = sortCombine(st.headers[$$map]);
    if (st.i >= pairs.length) return { value: undefined, done: true };
    var p = pairs[st.i++];
    return { value: st.kind === "key" ? p[0] : st.kind === "value" ? p[1] : [p[0], p[1]], done: false };
  } });
  Object.defineProperty(HeadersIteratorProto, Symbol.toStringTag, { value: "Headers Iterator", configurable: true });
  function headersIterator(h, kind, what) {
    headersOf(h, what);
    var it = Object.create(HeadersIteratorProto);
    it[$$slot] = { headers: h, kind: kind, i: 0 };
    return it;
  }
  var headerMethods = {
    append: function append(k, v) {
      headersOf(this, "append");
      if (arguments.length < 2) throw new TypeError("Failed to execute 'append' on 'Headers': 2 arguments required, but only " + arguments.length + " present.");
      appendHeader(this, k, v, "append");
    },
    delete: function (k) {
      headersOf(this, "delete");
      if (arguments.length < 1) throw new TypeError("Failed to execute 'delete' on 'Headers': 1 argument required, but only 0 present.");
      k = headerName(k, "delete");
      checkMutable(this, "delete");
      var g = this[$$guard], lk = k.toLowerCase();
      if (g === "request" && forbiddenRequestHeader(k, "")) return;
      if (g === "request-no-cors" && !noCorsName(k)) return;
      if (g === "response" && forbiddenResponseName(k)) return;
      this[$$map] = this[$$map].filter(function (p) { return p[0] !== lk; });
    },
    get: function get(k) {
      headersOf(this, "get");
      if (arguments.length < 1) throw new TypeError("Failed to execute 'get' on 'Headers': 1 argument required, but only 0 present.");
      return listGet(this[$$map], headerName(k, "get").toLowerCase());
    },
    getSetCookie: function getSetCookie() {
      headersOf(this, "getSetCookie");
      return this[$$map].filter(function (p) { return p[0] === "set-cookie"; }).map(function (p) { return p[1]; });
    },
    has: function has(k) {
      headersOf(this, "has");
      if (arguments.length < 1) throw new TypeError("Failed to execute 'has' on 'Headers': 1 argument required, but only 0 present.");
      return listGet(this[$$map], headerName(k, "has").toLowerCase()) !== null;
    },
    set: function set(k, v) {
      headersOf(this, "set");
      if (arguments.length < 2) throw new TypeError("Failed to execute 'set' on 'Headers': 2 arguments required, but only " + arguments.length + " present.");
      k = headerName(k, "set"); v = headerValue(v, "set");
      checkMutable(this, "set");
      var g = this[$$guard], lk = k.toLowerCase();
      if (g === "request" && forbiddenRequestHeader(k, v)) return;
      if (g === "request-no-cors" && (!noCorsName(k) || !corsSafelisted(k, v))) return;
      if (g === "response" && forbiddenResponseName(k)) return;
      var list = this[$$map], done = false;
      this[$$map] = list.filter(function (p) {
        if (p[0] !== lk) return true;
        if (done) return false;
        done = true; p[1] = v; return true;
      });
      if (!done) this[$$map].push([lk, v]);
    },
    forEach: function forEach(f, t) {
      headersOf(this, "forEach");
      if (typeof f !== "function") throw new TypeError("Failed to execute 'forEach' on 'Headers': The callback provided as parameter 1 is not a function.");
      for (var i = 0; ; i++) {
        var pairs = sortCombine(this[$$map]);
        if (i >= pairs.length) break;
        f.call(t, pairs[i][1], pairs[i][0], this);
      }
    },
    keys: function keys() { return headersIterator(this, "key", "keys"); },
    values: function values() { return headersIterator(this, "value", "values"); },
    entries: function entries() { return headersIterator(this, "key+value", "entries"); },
  };
  Object.keys(headerMethods).forEach(function (k) {
    Object.defineProperty(Headers.prototype, k, { value: headerMethods[k], writable: true, enumerable: true, configurable: true });
  });
  Object.defineProperty(Headers.prototype, Symbol.iterator, { value: headerMethods.entries, writable: true, configurable: true });
  Object.defineProperty(Headers.prototype, Symbol.toStringTag, { value: "Headers", configurable: true });
  def(g, "Headers", Headers);

  // ---------------------------------------------------------- streams --
  // The Streams standard: readable, writable and transform streams, with
  // their readers, writers and controllers, piping, teeing and the text
  // codecs' streams. fetch's Response.body is one, filled as the network
  // gives the body.
  var $$sst = host.priv("streamState");
  function noop() {}
  function handled(p) { p.catch(noop); return p; }
  function deferred() {
    var d = {};
    d.promise = new Promise(function (res, rej) { d.resolve = res; d.reject = rej; });
    return d;
  }
  function illegal() { throw new TypeError("Illegal constructor"); }
  function strategyOf(st, dflt, bytes) {
    st = st || {};
    var hwm = st.highWaterMark === undefined ? dflt : Number(st.highWaterMark);
    if (hwm !== hwm || hwm < 0) throw new RangeError("Invalid highWaterMark");
    var size = st.size;
    if (size !== undefined && typeof size !== "function") throw new TypeError("size must be a function");
    return { hwm: hwm, size: bytes ? function (c) { return c.byteLength; } : size || function () { return 1; } };
  }
  function iterResult(value, done) { return { value: value, done: done }; }
  function streamOf(o, what) {
    var s = o && o[$$sst];
    if (!s || s.kind !== what) throw new TypeError("Illegal invocation");
    return s;
  }

  // ------------------------------------------------------ ReadableStream
  function rsCallPull(s) {
    if (!s.started || s.state !== "readable" || s.closeRequested) return;
    var wants = s.reader && s.reader.reqs.length > 0 || rsDesired(s) > 0;
    if (!wants || !s.source.pull) return;
    if (s.pulling) { s.pullAgain = true; return; }
    s.pulling = true;
    var p;
    try { p = Promise.resolve(s.source.pull.call(s.sourceObj, s.ctrl)); } catch (e) { p = Promise.reject(e); }
    p.then(function () {
      s.pulling = false;
      if (s.pullAgain) { s.pullAgain = false; rsCallPull(s); }
    }, function (e) { rsError(s, e); });
  }
  function rsDesired(s) {
    if (s.state === "errored") return null;
    if (s.state === "closed") return 0;
    return s.strategy.hwm - s.queueSize;
  }
  function rsFinishClose(s) {
    s.state = "closed";
    var r = s.reader;
    if (!r) return;
    r.reqs.splice(0).forEach(function (q) { q.resolve(iterResult(q.view ? q.emptyView() : undefined, true)); });
    r.closed.resolve();
  }
  function rsError(s, e) {
    if (s.state !== "readable") return;
    s.state = "errored";
    s.storedError = e;
    s.queue = []; s.queueSize = 0;
    var r = s.reader;
    if (!r) return;
    r.reqs.splice(0).forEach(function (q) { q.reject(e); });
    handled(r.closed.promise);
    r.closed.reject(e);
  }
  // A byte stream's chunk into a BYOB request: as much as fits.
  function fillView(q, chunk) {
    var n = Math.min(chunk.byteLength, q.view.byteLength);
    new Uint8Array(q.view.buffer, q.view.byteOffset, n).set(new Uint8Array(chunk.buffer, chunk.byteOffset, n));
    var per = q.view.BYTES_PER_ELEMENT || 1;
    q.resolve(iterResult(new q.view.constructor(q.view.buffer, q.view.byteOffset, Math.floor(n / per)), false));
    return n < chunk.byteLength ? new Uint8Array(chunk.buffer, chunk.byteOffset + n, chunk.byteLength - n) : null;
  }
  function rsEnqueue(s, chunk) {
    if (s.closeRequested || s.state !== "readable") throw new TypeError("Cannot enqueue a chunk into a closed stream");
    if (s.bytes) {
      if (!ArrayBuffer.isView(chunk)) throw new TypeError("chunk must be an ArrayBufferView");
      chunk = new Uint8Array(chunk.buffer.slice(chunk.byteOffset, chunk.byteOffset + chunk.byteLength));
    }
    var r = s.reader;
    while (r && r.reqs.length && chunk && !s.queue.length) {
      var q = r.reqs.shift();
      if (q.view) chunk = fillView(q, chunk);
      else { q.resolve(iterResult(chunk, false)); chunk = null; }
    }
    if (chunk) {
      var size;
      try { size = Number(s.strategy.size(chunk)); } catch (e) { rsError(s, e); throw e; }
      s.queue.push({ chunk: chunk, size: size });
      s.queueSize += size;
    }
    rsCallPull(s);
  }
  function rsClose(s) {
    if (s.closeRequested || s.state !== "readable") throw new TypeError("Cannot close a closed stream");
    s.closeRequested = true;
    if (!s.queue.length) rsFinishClose(s);
  }
  // A read: from the queue, or waiting for a chunk.
  function rsRead(s, view) {
    s.disturbed = true;
    var d = deferred();
    if (view) d.view = view, d.emptyView = function () { return new view.constructor(view.buffer, view.byteOffset, 0); };
    if (s.state === "errored") { d.reject(s.storedError); return d.promise; }
    if (s.queue.length) {
      var e = s.queue[0];
      if (view) {
        var rest = fillView(d, e.chunk);
        if (rest) { s.queueSize -= e.chunk.byteLength - rest.byteLength; e.chunk = rest; e.size = rest.byteLength; }
        else { s.queue.shift(); s.queueSize -= e.size; }
      } else {
        s.queue.shift();
        s.queueSize -= e.size;
        d.resolve(iterResult(e.chunk, false));
      }
      if (!s.queue.length) s.queueSize = 0;
      if (s.closeRequested && !s.queue.length) rsFinishClose(s);
      else rsCallPull(s);
      return d.promise;
    }
    if (s.state === "closed") { d.resolve(iterResult(view ? d.emptyView() : undefined, true)); return d.promise; }
    s.reader.reqs.push(d);
    rsCallPull(s);
    return d.promise;
  }
  function rsCancel(s, reason) {
    s.disturbed = true;
    if (s.state === "closed") return Promise.resolve();
    if (s.state === "errored") return Promise.reject(s.storedError);
    s.queue = []; s.queueSize = 0;
    rsFinishClose(s);
    var p;
    try { p = Promise.resolve(s.source.cancel ? s.source.cancel.call(s.sourceObj, reason) : undefined); } catch (e) { p = Promise.reject(e); }
    return p.then(noop);
  }

  class ReadableStreamDefaultController {
    constructor() { illegal(); }
    get desiredSize() { return rsDesired(streamOf(this, "rsc").s); }
    enqueue(chunk) { rsEnqueue(streamOf(this, "rsc").s, chunk); }
    close() { rsClose(streamOf(this, "rsc").s); }
    error(e) { rsError(streamOf(this, "rsc").s, e); }
  }
  class ReadableByteStreamController {
    constructor() { illegal(); }
    get desiredSize() { return rsDesired(streamOf(this, "rsc").s); }
    get byobRequest() { return null; }
    enqueue(chunk) { rsEnqueue(streamOf(this, "rsc").s, chunk); }
    close() { rsClose(streamOf(this, "rsc").s); }
    error(e) { rsError(streamOf(this, "rsc").s, e); }
  }
  function newReader(R, stream) {
    var s = streamOf(stream, "rs");
    if (s.reader) throw new TypeError("ReadableStream is locked to a reader");
    var r = Object.create(R.prototype);
    var st = { kind: "reader", s: s, reqs: [], closed: deferred() };
    r[$$sst] = st;
    s.reader = st;
    if (s.state === "closed") st.closed.resolve();
    else if (s.state === "errored") { handled(st.closed.promise); st.closed.reject(s.storedError); }
    return r;
  }
  function readerRelease(r) {
    var st = streamOf(r, "reader");
    if (!st.s) return;
    var e = new TypeError("Reader was released");
    st.reqs.splice(0).forEach(function (q) { q.reject(e); });
    if (st.s.state === "readable") st.closed.reject(e);
    else { st.closed = deferred(); st.closed.reject(e); }
    handled(st.closed.promise);
    st.s.reader = null;
    st.s = null;
  }
  function readerCommon(R) {
    Object.defineProperty(R.prototype, "closed", { get: function () { return streamOf(this, "reader").closed.promise; }, enumerable: true, configurable: true });
    R.prototype.cancel = function cancel(reason) {
      var st = streamOf(this, "reader");
      if (!st.s) return Promise.reject(new TypeError("Reader was released"));
      return rsCancel(st.s, reason);
    };
    R.prototype.releaseLock = function releaseLock() { readerRelease(this); };
  }
  class ReadableStreamDefaultReader {
    constructor(stream) { return newReader(ReadableStreamDefaultReader, stream); }
    read() {
      var st = streamOf(this, "reader");
      if (!st.s) return Promise.reject(new TypeError("Reader was released"));
      return rsRead(st.s, null);
    }
  }
  readerCommon(ReadableStreamDefaultReader);
  class ReadableStreamBYOBReader {
    constructor(stream) {
      if (!streamOf(stream, "rs").bytes) throw new TypeError("Cannot use a BYOB reader with a non-byte stream");
      return newReader(ReadableStreamBYOBReader, stream);
    }
    read(view) {
      var st = streamOf(this, "reader");
      if (!ArrayBuffer.isView(view) || view.byteLength === 0) return Promise.reject(new TypeError("view must be a non-empty ArrayBufferView"));
      if (!st.s) return Promise.reject(new TypeError("Reader was released"));
      return rsRead(st.s, view);
    }
  }
  readerCommon(ReadableStreamBYOBReader);

  class ReadableStream {
    constructor(source, strategy) {
      source = source === undefined || source === null ? {} : source;
      var bytes = source.type !== undefined && String(source.type) === "bytes";
      if (source.type !== undefined && !bytes) throw new RangeError("Invalid type: " + source.type);
      var s = { kind: "rs", state: "readable", queue: [], queueSize: 0, reader: null, storedError: undefined, disturbed: false,
        started: false, pulling: false, pullAgain: false, closeRequested: false, bytes: bytes, sourceObj: source,
        source: { pull: source.pull, cancel: source.cancel }, strategy: strategyOf(strategy, bytes ? 0 : 1, bytes) };
      if (bytes && strategy && strategy.size) throw new RangeError("A byte stream's strategy can't have a size");
      this[$$sst] = s;
      var ctrl = Object.create((bytes ? ReadableByteStreamController : ReadableStreamDefaultController).prototype);
      ctrl[$$sst] = { kind: "rsc", s: s };
      s.ctrl = ctrl;
      var p;
      try { p = Promise.resolve(source.start ? source.start.call(source, ctrl) : undefined); } catch (e) { throw e; }
      p.then(function () { s.started = true; rsCallPull(s); }, function (e) { rsError(s, e); });
    }
    get locked() { return !!streamOf(this, "rs").reader; }
    cancel(reason) {
      var s = streamOf(this, "rs");
      if (s.reader) return Promise.reject(new TypeError("Cannot cancel a locked stream"));
      return rsCancel(s, reason);
    }
    getReader(opts) {
      var mode = opts && opts.mode;
      if (mode === undefined) return new ReadableStreamDefaultReader(this);
      if (String(mode) === "byob") return new ReadableStreamBYOBReader(this);
      throw new TypeError("Invalid mode: " + mode);
    }
    pipeThrough(t, opts) {
      if (!t || !(t.writable instanceof WritableStream) || !(t.readable instanceof ReadableStream)) throw new TypeError("pipeThrough needs a {writable, readable} pair");
      if (this.locked) throw new TypeError("Cannot pipe a locked stream");
      if (t.writable.locked) throw new TypeError("Cannot pipe to a locked stream");
      handled(this.pipeTo(t.writable, opts));
      return t.readable;
    }
    pipeTo(dest, opts) {
      if (!(dest instanceof WritableStream)) return Promise.reject(new TypeError("pipeTo needs a WritableStream"));
      if (this.locked) return Promise.reject(new TypeError("Cannot pipe a locked stream"));
      if (dest.locked) return Promise.reject(new TypeError("Cannot pipe to a locked stream"));
      opts = opts || {};
      var preventClose = !!opts.preventClose, preventAbort = !!opts.preventAbort, preventCancel = !!opts.preventCancel, signal = opts.signal;
      var reader = this.getReader(), writer = dest.getWriter();
      return new Promise(function (resolve, reject) {
        var done = false, last = Promise.resolve();
        function finish(err, failed) {
          if (done) return;
          done = true;
          last.then(noop, noop).then(function () {
            reader.releaseLock();
            writer.releaseLock();
            if (failed) reject(err); else resolve();
          });
        }
        if (signal) {
          var onAbort = function () {
            var r = signal.reason;
            if (!preventAbort) handled(writer.abort(r));
            if (!preventCancel) handled(reader.cancel(r));
            finish(r, true);
          };
          if (signal.aborted) { onAbort(); return; }
          signal.addEventListener("abort", onAbort);
        }
        reader.closed.then(null, function (e) {
          if (done) return;
          if (!preventAbort) handled(writer.abort(e));
          finish(e, true);
        });
        writer.closed.then(null, function (e) {
          if (done) return;
          if (!preventCancel) handled(reader.cancel(e));
          finish(e, true);
        });
        function step() {
          if (done) return;
          writer.ready.then(function () { return done ? null : reader.read(); }).then(function (r) {
            if (done || !r) return;
            if (r.done) {
              if (preventClose) finish();
              else writer.close().then(function () { finish(); }, function (e) { finish(e, true); });
              return;
            }
            last = handled(writer.write(r.value));
            step();
          }, noop);
        }
        step();
      });
    }
    tee() {
      var reader = this.getReader(), bytes = streamOf(this, "rs").bytes;
      var reading = false, readAgain = false, canceled = [false, false], reasons = [], ctrls = [], gone = deferred();
      function pull() {
        if (reading) { readAgain = true; return Promise.resolve(); }
        reading = true;
        reader.read().then(function (r) {
          reading = false;
          if (r.done) {
            ctrls.forEach(function (c, i) { if (!canceled[i]) try { c.close(); } catch (e) {} });
            gone.resolve();
            return;
          }
          ctrls.forEach(function (c, i) {
            if (canceled[i]) return;
            var v = r.value;
            if (bytes && i === 1) v = new Uint8Array(v);
            try { c.enqueue(v); } catch (e) {}
          });
          if (readAgain) { readAgain = false; pull(); }
        }, function (e) {
          reading = false;
          ctrls.forEach(function (c) { try { c.error(e); } catch (x) {} });
          gone.resolve();
        });
        return Promise.resolve();
      }
      function branch(i) {
        return new ReadableStream({
          type: bytes ? "bytes" : undefined,
          start: function (c) { ctrls[i] = c; },
          pull: pull,
          cancel: function (reason) {
            canceled[i] = true;
            reasons[i] = reason;
            if (canceled[0] && canceled[1]) reader.cancel(reasons).then(gone.resolve, gone.resolve);
            return gone.promise;
          }
        });
      }
      return [branch(0), branch(1)];
    }
    values(opts) {
      var reader = this.getReader(), preventCancel = !!(opts && opts.preventCancel), finished = false;
      var it = Object.create(asyncIterProto);
      it.next = function next() {
        if (finished) return Promise.resolve(iterResult(undefined, true));
        return reader.read().then(function (r) {
          if (r.done) { finished = true; reader.releaseLock(); }
          return r;
        }, function (e) { finished = true; reader.releaseLock(); throw e; });
      };
      it.return = function (v) {
        if (finished) return Promise.resolve(iterResult(v, true));
        finished = true;
        var p = preventCancel ? Promise.resolve() : reader.cancel(v);
        return p.then(function () { reader.releaseLock(); return iterResult(v, true); });
      };
      return it;
    }
    static from(src) {
      if (src instanceof ReadableStream) return src;
      var it;
      if (src != null && typeof src[Symbol.asyncIterator] === "function") it = src[Symbol.asyncIterator]();
      else if (src != null && typeof src[Symbol.iterator] === "function") it = src[Symbol.iterator]();
      else throw new TypeError("ReadableStream.from needs an iterable");
      return new ReadableStream({
        pull: function (c) {
          return Promise.resolve(it.next()).then(function (r) {
            if (r.done) c.close();
            else return Promise.resolve(r.value).then(function (v) { c.enqueue(v); });
          });
        },
        cancel: function (reason) { if (typeof it.return === "function") return Promise.resolve(it.return(reason)).then(noop); }
      }, { highWaterMark: 0 });
    }
  }
  var asyncIterProto = {};
  asyncIterProto[Symbol.asyncIterator] = function () { return this; };
  ReadableStream.prototype[Symbol.asyncIterator] = ReadableStream.prototype.values;
  // A stream of bytes already in hand (a body that isn't the network's).
  function bytesStream(buf) {
    return new ReadableStream({
      type: "bytes",
      start: function (c) {
        if (buf && buf.byteLength) c.enqueue(new Uint8Array(buf));
        c.close();
      }
    });
  }
  // readAll: all of a stream's bytes, in one ArrayBuffer.
  function readAll(stream) {
    var reader = stream.getReader(), parts = [], n = 0;
    function step() {
      return reader.read().then(function (r) {
        if (r.done) {
          var out = new Uint8Array(n), at = 0;
          parts.forEach(function (p) { out.set(p, at); at += p.byteLength; });
          return out.buffer;
        }
        var v = r.value;
        if (isArrayBuffer(v)) v = new Uint8Array(v);
        else if (ArrayBuffer.isView(v)) v = new Uint8Array(v.buffer, v.byteOffset, v.byteLength);
        else return Promise.reject(new TypeError("The body's stream gave a chunk that isn't bytes"));
        parts.push(v);
        n += v.byteLength;
        return step();
      });
    }
    return step();
  }

  // ------------------------------------------------------ WritableStream
  function wsDesired(s) { return s.state === "writable" ? s.strategy.hwm - s.queueSize : s.state === "closed" ? 0 : null; }
  function wsBackpressure(s) {
    var w = s.writer;
    if (!w || s.state !== "writable") return;
    var bp = !s.closeRequested && wsDesired(s) <= 0;
    if (bp && !w.bp) { w.bp = true; w.ready = deferred(); }
    else if (!bp && w.bp) { w.bp = false; w.ready.resolve(); }
  }
  function wsError(s, e) {
    if (s.state === "errored" || s.state === "closed") return;
    s.state = "errored";
    s.storedError = e;
    s.queue.splice(0).forEach(function (q) { q.d.reject(e); });
    s.queueSize = 0;
    var w = s.writer;
    if (w) {
      handled(w.closed.promise); w.closed.reject(e);
      if (!w.bp) w.ready = deferred();
      w.bp = false;
      handled(w.ready.promise); w.ready.reject(e);
    }
    if (s.abortSignal) s.abortCtl.abort(e);
  }
  function wsAdvance(s) {
    if (!s.started || s.inFlight || s.state !== "writable" || !s.queue.length) return;
    var q = s.queue[0], p;
    s.inFlight = true;
    if (q.close) {
      try { p = Promise.resolve(s.sink.close ? s.sink.close.call(s.sinkObj) : undefined); } catch (e) { p = Promise.reject(e); }
      p.then(function () {
        s.inFlight = false;
        s.queue.shift();
        s.state = "closed";
        q.d.resolve();
        if (s.writer) s.writer.closed.resolve();
      }, function (e) { s.inFlight = false; s.queue.shift(); q.d.reject(e); wsError(s, e); });
      return;
    }
    try { p = Promise.resolve(s.sink.write ? s.sink.write.call(s.sinkObj, q.chunk, s.ctrl) : undefined); } catch (e) { p = Promise.reject(e); }
    p.then(function () {
      s.inFlight = false;
      if (s.state !== "writable") return;
      s.queue.shift();
      s.queueSize -= q.size;
      q.d.resolve();
      wsBackpressure(s);
      wsAdvance(s);
    }, function (e) { s.inFlight = false; s.queue.shift(); q.d.reject(e); wsError(s, e); });
  }
  function wsWrite(s, chunk) {
    if (s.state === "errored") return Promise.reject(s.storedError);
    if (s.closeRequested || s.state === "closed") return Promise.reject(new TypeError("Cannot write to a closing or closed stream"));
    var size;
    try { size = Number(s.strategy.size(chunk)); } catch (e) { wsError(s, e); return Promise.reject(e); }
    var d = deferred();
    s.queue.push({ chunk: chunk, size: size, d: d });
    s.queueSize += size;
    wsBackpressure(s);
    wsAdvance(s);
    return d.promise;
  }
  function wsClose(s) {
    if (s.state === "errored") return Promise.reject(s.storedError);
    if (s.closeRequested || s.state === "closed") return Promise.reject(new TypeError("Cannot close a closing or closed stream"));
    s.closeRequested = true;
    var d = deferred();
    s.queue.push({ close: true, size: 0, d: d });
    if (s.writer && s.writer.bp) { s.writer.bp = false; s.writer.ready.resolve(); }
    wsAdvance(s);
    return d.promise;
  }
  function wsAbort(s, reason) {
    if (s.state === "closed" || s.state === "errored") return Promise.resolve();
    wsError(s, reason);
    var p;
    try { p = Promise.resolve(s.sink.abort ? s.sink.abort.call(s.sinkObj, reason) : undefined); } catch (e) { p = Promise.reject(e); }
    return p.then(noop);
  }
  class WritableStreamDefaultController {
    constructor() { illegal(); }
    get signal() { var s = streamOf(this, "wsc").s; s.abortSignal = true; return s.abortCtl.signal; }
    error(e) { var s = streamOf(this, "wsc").s; if (s.state === "writable") wsError(s, e); }
  }
  class WritableStreamDefaultWriter {
    constructor(stream) {
      var s = streamOf(stream, "ws");
      if (s.writer) throw new TypeError("WritableStream is locked to a writer");
      var w = { kind: "writer", s: s, closed: deferred(), ready: deferred(), bp: false };
      this[$$sst] = w;
      s.writer = w;
      if (s.state === "closed") { w.closed.resolve(); w.ready.resolve(); }
      else if (s.state === "errored") {
        handled(w.closed.promise); w.closed.reject(s.storedError);
        handled(w.ready.promise); w.ready.reject(s.storedError);
      } else {
        w.ready.resolve();
        wsBackpressure(s);
      }
    }
    get closed() { return streamOf(this, "writer").closed.promise; }
    get ready() { return streamOf(this, "writer").ready.promise; }
    get desiredSize() {
      var w = streamOf(this, "writer");
      if (!w.s) throw new TypeError("Writer was released");
      return wsDesired(w.s);
    }
    write(chunk) { var w = streamOf(this, "writer"); return w.s ? wsWrite(w.s, chunk) : Promise.reject(new TypeError("Writer was released")); }
    close() { var w = streamOf(this, "writer"); return w.s ? wsClose(w.s) : Promise.reject(new TypeError("Writer was released")); }
    abort(reason) { var w = streamOf(this, "writer"); return w.s ? wsAbort(w.s, reason) : Promise.reject(new TypeError("Writer was released")); }
    releaseLock() {
      var w = streamOf(this, "writer");
      if (!w.s) return;
      var e = new TypeError("Writer was released");
      if (w.s.state === "writable" && !w.s.closeRequested) w.closed.reject(e);
      else { w.closed = deferred(); w.closed.reject(e); }
      handled(w.closed.promise);
      w.ready = deferred(); w.ready.reject(e); handled(w.ready.promise);
      w.s.writer = null;
      w.s = null;
    }
  }
  class WritableStream {
    constructor(sink, strategy) {
      sink = sink === undefined || sink === null ? {} : sink;
      if (sink.type !== undefined) throw new RangeError("Invalid type: " + sink.type);
      var s = { kind: "ws", state: "writable", queue: [], queueSize: 0, writer: null, storedError: undefined, started: false,
        inFlight: false, closeRequested: false, sinkObj: sink, sink: { write: sink.write, close: sink.close, abort: sink.abort },
        strategy: strategyOf(strategy, 1, false), abortCtl: new AbortController(), abortSignal: false };
      this[$$sst] = s;
      var ctrl = Object.create(WritableStreamDefaultController.prototype);
      ctrl[$$sst] = { kind: "wsc", s: s };
      s.ctrl = ctrl;
      Promise.resolve(sink.start ? sink.start.call(sink, ctrl) : undefined).then(function () {
        s.started = true;
        wsAdvance(s);
      }, function (e) { s.started = true; wsError(s, e); });
    }
    get locked() { return !!streamOf(this, "ws").writer; }
    getWriter() { return new WritableStreamDefaultWriter(this); }
    abort(reason) {
      var s = streamOf(this, "ws");
      if (s.writer) return Promise.reject(new TypeError("Cannot abort a locked stream"));
      return wsAbort(s, reason);
    }
    close() {
      var s = streamOf(this, "ws");
      if (s.writer) return Promise.reject(new TypeError("Cannot close a locked stream"));
      return wsClose(s);
    }
  }

  // ----------------------------------------------------- TransformStream
  class TransformStreamDefaultController {
    constructor() { illegal(); }
    get desiredSize() { return rsDesired(streamOf(this, "tsc").rs); }
    enqueue(chunk) { var t = streamOf(this, "tsc"); rsEnqueue(t.rs, chunk); }
    error(e) { var t = streamOf(this, "tsc"); rsError(t.rs, e); wsError(t.ws, e); }
    terminate() {
      var t = streamOf(this, "tsc");
      if (t.rs.state === "readable" && !t.rs.closeRequested) rsClose(t.rs);
      wsError(t.ws, new TypeError("The transform stream was terminated"));
    }
  }
  class TransformStream {
    constructor(tr, wStrategy, rStrategy) {
      tr = tr === undefined || tr === null ? {} : tr;
      if (tr.readableType !== undefined) throw new RangeError("Invalid readableType");
      if (tr.writableType !== undefined) throw new RangeError("Invalid writableType");
      var ctrl = Object.create(TransformStreamDefaultController.prototype), t = { kind: "tsc" }, waiters = [];
      ctrl[$$sst] = t;
      var started = deferred();
      function ready() {
        // Room on the readable side: a read waiting, or space in its queue.
        var rs = t.rs;
        return rs.state !== "readable" || rs.reader && rs.reader.reqs.length > 0 || rsDesired(rs) > 0;
      }
      function wait() {
        return started.promise.then(function () {
          if (ready()) return;
          return new Promise(function (res) { waiters.push(res); });
        });
      }
      function run(f, args) {
        try { return Promise.resolve(f.apply(tr, args)); } catch (e) { return Promise.reject(e); }
      }
      this[$$sst] = { kind: "ts" };
      this.readable = new ReadableStream({
        start: function (c) { t.rsc = c; },
        pull: function () { waiters.splice(0).forEach(function (f) { f(); }); },
        cancel: function (reason) {
          var p = tr.cancel ? run(tr.cancel, [reason]) : Promise.resolve();
          return p.then(function () { wsError(t.ws, reason); });
        }
      }, rStrategy === undefined ? { highWaterMark: 0 } : rStrategy);
      this.writable = new WritableStream({
        write: function (chunk) {
          return wait().then(function () {
            if (t.rs.state !== "readable") throw t.rs.storedError || new TypeError("The transform stream's readable side is closed");
            return tr.transform ? run(tr.transform, [chunk, ctrl]) : ctrl.enqueue(chunk);
          }).then(null, function (e) { rsError(t.rs, e); throw e; });
        },
        close: function () {
          return (tr.flush ? run(tr.flush, [ctrl]) : Promise.resolve()).then(function () {
            if (t.rs.state === "readable" && !t.rs.closeRequested) rsClose(t.rs);
          }, function (e) { rsError(t.rs, e); throw e; });
        },
        abort: function (reason) {
          var p = tr.cancel ? run(tr.cancel, [reason]) : Promise.resolve();
          return p.then(function () { rsError(t.rs, reason); });
        }
      }, wStrategy === undefined ? { highWaterMark: 1 } : wStrategy);
      t.rs = this.readable[$$sst];
      t.ws = this.writable[$$sst];
      Promise.resolve(tr.start ? tr.start.call(tr, ctrl) : undefined).then(started.resolve, function (e) {
        rsError(t.rs, e); wsError(t.ws, e); started.reject(e);
      });
      handled(started.promise);
    }
  }
  Object.defineProperty(TransformStream.prototype, "readable", { get: function () { return this[$$sst].r; }, set: function (v) { this[$$sst].r = v; }, enumerable: true, configurable: true });
  Object.defineProperty(TransformStream.prototype, "writable", { get: function () { return this[$$sst].w; }, set: function (v) { this[$$sst].w = v; }, enumerable: true, configurable: true });

  // ------------------------------------------------- queuing strategies
  class CountQueuingStrategy {
    constructor(init) { this[$$sst] = { hwm: Number(init && init.highWaterMark) }; }
    get highWaterMark() { return this[$$sst].hwm; }
    get size() { return function size() { return 1; }; }
  }
  class ByteLengthQueuingStrategy {
    constructor(init) { this[$$sst] = { hwm: Number(init && init.highWaterMark) }; }
    get highWaterMark() { return this[$$sst].hwm; }
    get size() { return function size(c) { return c.byteLength; }; }
  }

  // --------------------------------------------- the text codecs' streams
  class TextDecoderStream {
    constructor() {
      var dec = new TextDecoder(arguments[0], arguments[1]);
      var ts = new TransformStream({
        transform: function (chunk, c) {
          if (!(isArrayBuffer(chunk)) && !ArrayBuffer.isView(chunk)) throw new TypeError("TextDecoderStream needs bytes");
          var s = dec.decode(chunk, { stream: true });
          if (s) c.enqueue(s);
        },
        flush: function (c) { var s = dec.decode(); if (s) c.enqueue(s); }
      });
      this[$$sst] = { dec: dec, ts: ts };
    }
    get encoding() { return streamOf(this).dec.encoding; }
    get fatal() { return streamOf(this).dec.fatal; }
    get ignoreBOM() { return streamOf(this).dec.ignoreBOM; }
    get readable() { return streamOf(this).ts.readable; }
    get writable() { return streamOf(this).ts.writable; }
  }
  function streamOf(x) {
    var st = x && x[$$sst];
    if (!st) throw illegal();
    return st;
  }
  class TextEncoderStream {
    constructor() {
      var enc = new TextEncoder(), high = "";
      var ts = new TransformStream({
        transform: function (chunk, c) {
          var s = high + String(chunk);
          high = "";
          // A lone high surrogate at the end waits for its pair.
          var last = s.charCodeAt(s.length - 1);
          if (last >= 0xd800 && last <= 0xdbff) { high = s.slice(-1); s = s.slice(0, -1); }
          if (s) c.enqueue(enc.encode(s));
        },
        flush: function (c) { if (high) c.enqueue(enc.encode("�")); }
      });
      this[$$sst] = { ts: ts };
    }
    get encoding() { streamOf(this); return "utf-8"; }
    get readable() { return streamOf(this).ts.readable; }
    get writable() { return streamOf(this).ts.writable; }
  }
  idlMembers(TextDecoderStream);
  idlMembers(TextEncoderStream);
  // CompressionStream and DecompressionStream: the bytes through Go's
  // gzip, zlib, flate and brotli (host.codec).
  function codecStream(self, args, compress, what) {
    if (args.length < 1) throw new TypeError("Failed to construct '" + what + "': 1 argument required, but only 0 present.");
    var format = String(args[0]);
    var id = host.codec("new", format, compress);
    if (id < 0) throw new TypeError("Failed to construct '" + what + "': The provided value '" + format + "' is not a valid enum value of type CompressionFormat.");
    function answer(r, c) {
      if (r[0] && r[0].byteLength) c.enqueue(new Uint8Array(r[0]));
      if (r[1] !== null && r[1] !== undefined) throw new TypeError(r[1]);
    }
    var ts = new TransformStream({
      transform: function (chunk, c) {
        var bytes;
        if (isArrayBuffer(chunk)) bytes = new Uint8Array(chunk);
        else if (ArrayBuffer.isView(chunk) && isArrayBuffer(chunk.buffer)) bytes = new Uint8Array(chunk.buffer, chunk.byteOffset, chunk.byteLength);
        else { host.codec("stop", id); throw new TypeError("The chunk is not a BufferSource."); }
        answer(host.codec("push", id, bytes.slice().buffer), c);
      },
      flush: function (c) {
        answer(host.codec("end", id), c);
      },
      cancel: function () { host.codec("stop", id); }
    });
    self[$$sst] = { ts: ts };
  }
  class CompressionStream {
    constructor(format) { codecStream(this, arguments, true, "CompressionStream"); }
    get readable() { return streamOf(this).ts.readable; }
    get writable() { return streamOf(this).ts.writable; }
  }
  class DecompressionStream {
    constructor(format) { codecStream(this, arguments, false, "DecompressionStream"); }
    get readable() { return streamOf(this).ts.readable; }
    get writable() { return streamOf(this).ts.writable; }
  }
  idlMembers(CompressionStream);
  idlMembers(DecompressionStream);

  [ReadableStream, ReadableStreamDefaultReader, ReadableStreamBYOBReader, ReadableStreamDefaultController,
    ReadableByteStreamController, WritableStream, WritableStreamDefaultWriter, WritableStreamDefaultController,
    TransformStream, TransformStreamDefaultController, CountQueuingStrategy, ByteLengthQueuingStrategy,
    TextDecoderStream, TextEncoderStream, CompressionStream, DecompressionStream].forEach(function (C) {
    Object.defineProperty(C.prototype, Symbol.toStringTag, { value: C.name, configurable: true });
    def(g, C.name, C);
  });
  Blob.prototype.stream = function stream() { return bytesStream(blobBuffer(this)); };

  // -------------------------------------------------- Request, Response --
  function fetchURL(s, what) {
    var base = g.document ? g.document.baseURI : g.location && g.location.href;
    try { return new URL(String(s), base); } catch (e) { throw new TypeError("Failed to construct '" + what + "': Failed to parse URL from " + s); }
  }
  function enumIn(v, list, what, name) {
    v = String(v);
    if (list.indexOf(v) < 0) throw new TypeError("Failed to construct '" + what + "': The provided value '" + v + "' is not a valid enum value of type " + name + ".");
    return v;
  }
  var policies = ["", "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin", "strict-origin", "origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url"];
  function followSignal(from) {
    var s = new AbortSignal();
    if (!from) return s;
    if (from.aborted) { s.aborted = true; s.reason = from.reason; return s; }
    from.addEventListener("abort", function () {
      if (s.aborted) return;
      s.aborted = true; s.reason = from.reason;
      s.dispatchEvent(new Event("abort"));
    });
    return s;
  }
  function Request(input, init) {
    if (!(this instanceof Request) || new.target === undefined) throw new TypeError("Failed to construct 'Request': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (arguments.length < 1) throw new TypeError("Failed to construct 'Request': 1 argument required, but only 0 present.");
    if (init !== undefined && init !== null && typeof init !== "object" && typeof init !== "function") throw new TypeError("Failed to construct 'Request': The provided value is not of type 'RequestInit'.");
    init = init || {};
    var W = "Request", st = {}, from = input instanceof Request ? input : null, fs = from ? from[$$slot] : null;
    if (from) {
      st.url = fs.url; st.method = fs.method; st.mode = fs.mode; st.credentials = fs.credentials; st.cache = fs.cache;
      st.redirect = fs.redirect; st.referrer = fs.referrer; st.referrerPolicy = fs.referrerPolicy; st.integrity = fs.integrity;
      st.keepalive = fs.keepalive; st.priority = fs.priority;
    } else {
      var u = fetchURL(input, W);
      if (u.username || u.password) throw new TypeError("Failed to construct 'Request': Request cannot be constructed from a URL that includes credentials: " + input);
      st.url = u.href; st.method = "GET"; st.mode = "cors"; st.credentials = "same-origin"; st.cache = "default"; st.redirect = "follow";
      st.referrer = "about:client"; st.referrerPolicy = ""; st.integrity = ""; st.keepalive = false; st.priority = "auto";
    }
    if (init.window !== undefined && init.window !== null) throw new TypeError("Failed to construct 'Request': 'window' can only be null.");
    var given = Object.keys(init).length > 0 || ["method", "headers", "body", "referrer", "referrerPolicy", "mode", "credentials", "cache", "redirect", "integrity", "keepalive", "signal", "priority", "duplex", "window"].some(function (k) { return init[k] !== undefined; });
    if (given) {
      if (st.mode === "navigate") st.mode = "same-origin";
      st.referrer = "about:client"; st.referrerPolicy = "";
    }
    if (init.referrer !== undefined) {
      var rf = String(init.referrer);
      if (rf === "") st.referrer = "";
      else {
        var ru = fetchURL(rf, W);
        var here = g.location ? g.location.origin : "null";
        st.referrer = ru.href === "about:client" || ru.origin !== here ? "about:client" : ru.href;
      }
    }
    if (init.referrerPolicy !== undefined) st.referrerPolicy = enumIn(init.referrerPolicy, policies, W, "ReferrerPolicy");
    if (init.mode !== undefined) {
      var md = enumIn(init.mode, ["navigate", "same-origin", "no-cors", "cors"], W, "RequestMode");
      if (md === "navigate") throw new TypeError("Failed to construct 'Request': Cannot construct a Request with a RequestInit whose mode member is set as 'navigate'.");
      st.mode = md;
    }
    if (init.credentials !== undefined) st.credentials = enumIn(init.credentials, ["omit", "same-origin", "include"], W, "RequestCredentials");
    if (init.cache !== undefined) st.cache = enumIn(init.cache, ["default", "no-store", "reload", "no-cache", "force-cache", "only-if-cached"], W, "RequestCache");
    if (st.cache === "only-if-cached" && st.mode !== "same-origin") throw new TypeError("Failed to construct 'Request': 'only-if-cached' can be set only with 'same-origin' mode");
    if (init.redirect !== undefined) st.redirect = enumIn(init.redirect, ["follow", "error", "manual"], W, "RequestRedirect");
    if (init.integrity !== undefined) st.integrity = String(init.integrity);
    if (init.keepalive !== undefined) st.keepalive = !!init.keepalive;
    if (init.priority !== undefined) st.priority = enumIn(init.priority, ["high", "low", "auto"], W, "RequestPriority");
    if (init.method !== undefined) {
      var m = byteString(init.method, "Request");
      if (!tokenRe.test(m)) throw new TypeError("Failed to construct 'Request': '" + m + "' is not a valid HTTP method.");
      var um = m.toUpperCase();
      if (um === "CONNECT" || um === "TRACE" || um === "TRACK") throw new TypeError("Failed to construct 'Request': '" + m + "' HTTP method is unsupported.");
      st.method = ["DELETE", "GET", "HEAD", "OPTIONS", "POST", "PUT"].indexOf(um) >= 0 ? um : m;
    }
    var sig = from ? fs.signal : null;
    if (init.signal !== undefined) {
      // (an AbortSignal of this realm or another's: a frame's fetch may
      // follow its parent's)
      var sg = init.signal;
      if (sg !== null && !(sg instanceof AbortSignal || sg && typeof sg === "object" && typeof sg.aborted === "boolean" && typeof sg.addEventListener === "function"))
        throw new TypeError("Failed to construct 'Request': member signal is not of type AbortSignal.");
      sig = init.signal;
    }
    st.signal = followSignal(sig);
    // Headers: the request's guard (no-cors: only what's safelisted).
    if (st.mode === "no-cors" && ["GET", "HEAD", "POST"].indexOf(st.method) < 0)
      throw new TypeError("Failed to construct 'Request': '" + st.method + "' is unsupported in no-cors mode.");
    var guard = st.mode === "no-cors" ? "request-no-cors" : "request";
    st.headers = makeHeaders(guard);
    if (init.headers !== undefined) fillHeaders(st.headers, init.headers, "Request");
    else if (from) st.headers[$$map] = fs.headers[$$map].map(function (p) { return [p[0], p[1]]; });
    this[$$slot] = st;
    // The body: init's, or the input's (taken over: the input's used).
    var hasInit = init.body !== undefined && init.body !== null;
    var inBody = !!from && (from[$$buf] !== null && from[$$buf] !== undefined || !!from[$$stream]);
    if ((hasInit || inBody) && (st.method === "GET" || st.method === "HEAD"))
      throw new TypeError("Failed to construct 'Request': Request with GET/HEAD method cannot have body.");
    if (hasInit) {
      this[$$body] = init.body;
      if (init.body instanceof ReadableStream) {
        if (init.body.locked || init.body[$$sst].disturbed) throw new TypeError("Failed to construct 'Request': The body's stream is locked or used.");
        if (st.keepalive) throw new TypeError("Failed to construct 'Request': keepalive cannot be set with a ReadableStream body.");
        if (init.duplex !== "half") throw new TypeError("Failed to construct 'Request': The duplex member must be specified for a request with a streaming body");
        this[$$stream] = init.body;
        this[$$buf] = null;
      } else {
        var bd = bodyOf(init.body);
        if (bd.type && !st.headers.has("content-type")) st.headers[$$map].push(["content-type", bd.type]);
        this[$$buf] = typeof bd.body === "string" ? host.encode(bd.body) : bd.body;
      }
    } else if (inBody) {
      if (from.bodyUsed || from[$$stream] && from[$$stream].locked)
        throw new TypeError("Failed to construct 'Request': Cannot construct a Request with a Request object that has already been used.");
      this[$$body] = from[$$body];
      this[$$buf] = from[$$buf];
      if (from[$$stream]) {
        // (the input's stream, passed through: the input's is used)
        var ts = new TransformStream();
        from[$$stream].pipeTo(ts.writable).catch(function () {});
        this[$$stream] = ts.readable;
      } else from[$$used] = true;
    } else {
      this[$$body] = null;
      this[$$buf] = null;
    }
    if (this[$$buf] === undefined) this[$$buf] = null;
    st.destination = "";
    st.isHistoryNavigation = false;
    st.duplex = "half";
    st.targetAddressSpace = "unknown";
    st.isReloadNavigation = false;
  }
  Request.prototype.clone = function clone() {
    if (!(this instanceof Request) || !this[$$slot] || !this[$$slot].headers) throw new TypeError("Illegal invocation");
    if (this.bodyUsed || this[$$stream] && this[$$stream].locked) throw new TypeError("Failed to execute 'clone' on 'Request': Request body is already used");
    var r = Object.create(Request.prototype), st = Object.assign({}, this[$$slot]);
    st.headers = makeHeaders(this[$$slot].headers[$$guard]);
    st.headers[$$map] = this[$$slot].headers[$$map].map(function (p) { return [p[0], p[1]]; });
    st.signal = followSignal(this[$$slot].signal);
    r[$$slot] = st;
    r[$$body] = this[$$body];
    r[$$buf] = this[$$buf];
    if (this[$$stream]) {
      var t = this[$$stream].tee();
      this[$$stream] = t[0];
      r[$$stream] = t[1];
    }
    return r;
  };
  slots(Request, ["url", "method", "headers", "mode", "credentials", "signal", "cache", "redirect", "referrer",
    "keepalive", "integrity", "referrerPolicy", "destination", "isHistoryNavigation", "duplex", "targetAddressSpace", "isReloadNavigation"]);
  Object.defineProperty(Request.prototype, "referrer", { enumerable: true, configurable: true, get: function referrer() {
    var st = this && this[$$slot];
    if (!st || !st.headers) throw new TypeError("Illegal invocation");
    return st.referrer === "" ? "" : st.referrer === "about:client" ? "about:client" : st.referrer;
  } });
  def(g, "Request", Request);

  var nullBodyStatus = [101, 103, 204, 205, 304];
  function initResponse(r, init, body, W) {
    if (init !== undefined && init !== null && typeof init !== "object" && typeof init !== "function") throw new TypeError("Failed to construct '" + W + "': The provided value is not of type 'ResponseInit'.");
    init = init || {};
    var status = init.status === undefined ? 200 : Number(init.status) & 0xffff;
    if (init.status !== undefined && (Number(init.status) !== Number(init.status) || !isFinite(Number(init.status)))) status = 0;
    if (status < 200 || status > 599) throw new RangeError("Failed to construct '" + W + "': The status provided (" + status + ") is outside the range [200, 599].");
    var text = init.statusText === undefined ? "" : byteString(init.statusText, W);
    if (!/^[\t\x20-\x7e\x80-\xff]*$/.test(text)) throw new TypeError("Failed to construct '" + W + "': Invalid statusText");
    var st = { status: status, statusText: text, ok: status >= 200 && status < 300, url: "", type: "default", redirected: false };
    st.headers = makeHeaders("response");
    if (init.headers !== undefined) fillHeaders(st.headers, init.headers, W);
    r[$$slot] = st;
    if (body !== null && nullBodyStatus.indexOf(status) >= 0) throw new TypeError("Failed to construct '" + W + "': Response with null body status cannot have body");
  }
  function Response(body, init) {
    if (!(this instanceof Response) || new.target === undefined) throw new TypeError("Failed to construct 'Response': Please use the 'new' operator, this DOM object constructor cannot be called as a function.");
    if (body === undefined) body = null;
    var b = { body: "", type: null };
    initResponse(this, init, body, "Response");
    if (body instanceof ReadableStream) {
      if (body.locked || body[$$sst].disturbed) throw new TypeError("Failed to construct 'Response': Response body object should not be disturbed or locked");
      this[$$stream] = body;
      this[$$buf] = null;
    } else {
      b = bodyOf(body);
      this[$$buf] = typeof b.body === "string" ? host.encode(b.body) : b.body;
      this[$$none] = body === null;
    }
    if (b.type && !this[$$slot].headers.has("content-type")) this[$$slot].headers[$$map].push(["content-type", b.type]);
  }
  Response.prototype = {
    // take: the whole body, once (from its stream, if it has one).
    [$$take]: function () {
      if (this.bodyUsed) return Promise.reject(new TypeError("Failed to execute on '" + (this instanceof Request ? "Request" : "Response") + "': body stream already read"));
      var st = this[$$stream];
      if (st) {
        if (st.locked) return Promise.reject(new TypeError("body stream is locked"));
        return readAll(st);
      }
      this[$$used] = true;
      return Promise.resolve(this[$$buf] || new ArrayBuffer(0));
    },
    arrayBuffer: function () { return this[$$take](); },
    text: function () { return this[$$take]().then(function (b) { return host.utf8(b); }); },
    json: function () { return this.text().then(JSON.parse); },
    blob: function () { var t = this.headers.get("content-type") || ""; return this[$$take]().then(function (b) { return new Blob([b], { type: t }); }); },
    formData: function () { return this.text().then(function (s) { var f = new FormData(); new URLSearchParams(s).forEach(function (v, k) { f.append(k, v); }); return f; }); },
    clone: function () {
      if (this.bodyUsed || this[$$stream] && this[$$stream].locked) throw new TypeError("Failed to execute 'clone' on 'Response': Response body is already used");
      var r = Object.create(Response.prototype);
      r[$$slot] = Object.assign({}, this[$$slot]);
      r[$$buf] = this[$$buf];
      r[$$none] = this[$$none];
      if (this[$$stream]) {
        var t = this[$$stream].tee();
        this[$$stream] = t[0];
        r[$$stream] = t[1];
      }
      r[$$slot].headers = makeHeaders(this[$$slot].headers[$$guard]);
      r[$$slot].headers[$$map] = this[$$slot].headers[$$map].map(function (p) { return [p[0], p[1]]; });
      return r;
    }
  };
  // body is the body's stream (made when it's first asked for, from the
  // bytes in hand), or null for none; bodyUsed says whether it was read.
  [Request, Response].forEach(function (C) {
    Object.defineProperty(C.prototype, "body", { enumerable: true, configurable: true, get: function body() {
      if (!this[$$stream]) {
        if (this[$$buf] === null || this[$$buf] === undefined || this[$$none]) return null;
        if (this[$$used]) return null;
        this[$$stream] = bytesStream(this[$$buf]);
      }
      return this[$$stream];
    } });
    Object.defineProperty(C.prototype, "bodyUsed", { enumerable: true, configurable: true, get: function bodyUsed() {
      var st = this[$$stream];
      return !!(this[$$used] || st && st[$$sst].disturbed);
    } });
  });
  function bareResponse(status, guard) {
    var r = Object.create(Response.prototype);
    r[$$slot] = { status: status, statusText: "", ok: status >= 200 && status < 300, url: "", type: "default", redirected: false, headers: makeHeaders(guard) };
    r[$$buf] = null; r[$$none] = true;
    return r;
  }
  Response.error = function error() { var r = bareResponse(0, "immutable"); r[$$slot].type = "error"; return r; };
  Response.json = function json(d, init) {
    var text = JSON.stringify(d);
    if (text === undefined) throw new TypeError("Failed to execute 'json' on 'Response': The data is not JSON serializable");
    var r = Object.create(Response.prototype);
    initResponse(r, init, text, "Response");
    r[$$buf] = host.encode(text); r[$$none] = false;
    if (!r[$$slot].headers.has("content-type")) r[$$slot].headers[$$map].push(["content-type", "application/json"]);
    return r;
  };
  Response.redirect = function redirect(u, status) {
    var url = fetchURL(u, "Response");
    status = status === undefined ? 302 : Number(status) & 0xffff;
    if ([301, 302, 303, 307, 308].indexOf(status) < 0) throw new RangeError("Failed to execute 'redirect' on 'Response': Invalid status code");
    var r = bareResponse(status, "immutable");
    r[$$slot].headers[$$map].push(["location", url.href]);
    return r;
  };
  slots(Response, ["status", "statusText", "headers", "ok", "url", "type", "redirected"]);
  def(g, "Response", Response);
  // Request reads its body as Response does (Body); both have bytes().
  Blob.prototype.bytes = function bytes() { return this.arrayBuffer().then(function (b) { return new Uint8Array(b); }); };
  Response.prototype.bytes = function bytes() { return this[$$take]().then(function (b) { return new Uint8Array(b); }); };
  ["arrayBuffer", "text", "json", "blob", "formData", "bytes", $$take].forEach(function (k) {
    Object.defineProperty(Request.prototype, k, { value: Response.prototype[k], writable: true, configurable: true, enumerable: typeof k === "string" });
  });

  function abortError() { return new DOMException("The operation was aborted.", "AbortError"); }

  // ------------------------------------------------------------ fetch --
  def(g, "fetch", function (input, init) {
    var req;
    try { req = new Request(input, init); } catch (e) { return Promise.reject(e); }
    // The body to send: what it is, or all its stream gives.
    // (The Request made it, and its content type, once: a form's boundary
    // is in both.)
    var sending = req[$$stream] ? readAll(req[$$stream]) : Promise.resolve(req[$$buf] || "");
    return sending.then(function (body) { return new Promise(function (resolve, reject) {
      if (req.signal && req.signal.aborted) { reject(req.signal.reason === undefined ? abortError() : req.signal.reason); return; }
      // It resolves with the headers; the body's stream fills as the
      // network gives it.
      var state = "waiting", ctrl = null, id;
      function fail(e) {
        if (state === "waiting") reject(e);
        else if (state === "body" && ctrl) { try { ctrl.error(e); } catch (x) {} }
        state = "done";
      }
      if (req.signal) req.signal.addEventListener("abort", function () {
        if (state === "done") return;
        host.fetchCancel(id);
        fail(req.signal.reason === undefined ? abortError() : req.signal.reason);
      });
      id = host.fetch({ method: req.method, url: req.url, headers: req.headers[$$map], mode: req.mode, referrerPolicy: req.referrerPolicy, credentials: req.credentials }, body,
        function (kind, a) {
          if (state === "done") return;
          switch (kind) {
          case "head":
            var r = bareResponse(a.status, "immutable");
            r[$$slot].statusText = a.statusText || "";
            r[$$slot].headers[$$map] = (a.headers || []).map(function (p) { return [String(p[0]).toLowerCase(), String(p[1])]; });
            r[$$none] = false;
            r[$$buf] = null;
            r[$$stream] = new ReadableStream({ type: "bytes", start: function (c) { ctrl = c; }, cancel: function () { state = "done"; host.fetchCancel(id); } });
            r[$$slot].ok = a.status >= 200 && a.status < 300;
            r[$$slot].url = a.url || "";
            r[$$slot].type = a.type;
            r[$$slot].redirected = a.redirected;
            if (a.type === "opaque") r[$$none] = true;
            state = "body";
            resolve(r);
            return;
          case "data":
            if (ctrl) try { ctrl.enqueue(new Uint8Array(a)); } catch (x) {}
            return;
          case "end":
            if (ctrl) try { ctrl.close(); } catch (x) {}
            state = "done";
            return;
          case "error":
            fail(new TypeError(String(a).replace(/^TypeError: /, "")));
          }
        });
    }); });
  });

  // ---------------------------------------------- AbortController etc. --
  function AbortSignal() { this.aborted = false; this.reason = undefined; }
  AbortSignal.prototype = Object.create(EventTarget.prototype);
  host.handlerProps(AbortSignal.prototype, "abort");
  AbortSignal.prototype.throwIfAborted = function () { if (this.aborted) throw this.reason; };
  AbortSignal.abort = function (r) { var s = new AbortSignal(); s.aborted = true; s.reason = r === undefined ? abortError() : r; return s; };
  AbortSignal.timeout = function (ms) { var c = new AbortController(); g.setTimeout(function () { c.abort(new DOMException("timed out", "TimeoutError")); }, ms); return c.signal; };
  function AbortController() { this.signal = new AbortSignal(); }
  AbortController.prototype.abort = function (r) {
    var s = this.signal;
    if (s.aborted) return;
    s.aborted = true;
    s.reason = r === undefined ? abortError() : r;
    s.dispatchEvent(new Event("abort"));
  };
  def(g, "AbortSignal", AbortSignal);
  def(g, "AbortController", AbortController);

  // --------------------------------------------------- XMLHttpRequest --
  function XMLHttpRequest() {
    this[$$slot] = {};
    this[$$slot].readyState = 0;
    this[$$slot].status = 0;
    this[$$slot].statusText = "";
    this[$$slot].response = null;
    this[$$slot].responseText = "";
    this[$$slot].responseURL = "";
    this.responseType = "";
    this[$$slot].responseXML = null;
    this.timeout = 0;
    this.withCredentials = false;
    this[$$slot].upload = Object.create(XMLHttpRequestUpload.prototype);
    this[$$headers] = makeHeaders("request");
    this[$$reply] = null;
    this[$$sent] = false;
    this[$$gen] = 0;
  }
  // XMLHttpRequestEventTarget: what a request and its upload fire.
  function XMLHttpRequestEventTarget() { throw new TypeError("Illegal constructor"); }
  XMLHttpRequestEventTarget.prototype = Object.create(EventTarget.prototype, { constructor: { value: XMLHttpRequestEventTarget, writable: true, configurable: true } });
  Object.setPrototypeOf(XMLHttpRequestEventTarget, EventTarget);
  host.handlerProps(XMLHttpRequestEventTarget.prototype, "loadstart progress abort error load timeout loadend");
  def(g, "XMLHttpRequestEventTarget", XMLHttpRequestEventTarget);
  function XMLHttpRequestUpload() { throw new TypeError("Illegal constructor"); }
  XMLHttpRequestUpload.prototype = Object.create(XMLHttpRequestEventTarget.prototype, { constructor: { value: XMLHttpRequestUpload, writable: true, configurable: true } });
  def(g, "XMLHttpRequestUpload", XMLHttpRequestUpload);
  XMLHttpRequest.prototype = Object.create(XMLHttpRequestEventTarget.prototype);
  host.handlerProps(XMLHttpRequest.prototype, "readystatechange");
  XMLHttpRequest.UNSENT = 0; XMLHttpRequest.OPENED = 1; XMLHttpRequest.HEADERS_RECEIVED = 2;
  XMLHttpRequest.LOADING = 3; XMLHttpRequest.DONE = 4;
  var xp = XMLHttpRequest.prototype;
  xp.UNSENT = 0; xp.OPENED = 1; xp.HEADERS_RECEIVED = 2; xp.LOADING = 3; xp.DONE = 4;
  xp[$$fire] = function (type, progress, loaded) {
    loaded = loaded || 0;
    var ev = progress ? new ProgressEvent(type, { lengthComputable: loaded > 0, loaded: loaded, total: loaded }) : new Event(type);
    this.dispatchEvent(ev); // on<type> too: EventTarget's accessors keep it
  };
  xp[$$state] = function (s) { this[$$slot].readyState = s; this[$$fire]("readystatechange"); };
  xp.open = function (method, url, async) {
    url = String(url);
    if (!host.parses(url)) throw new DOMException("Failed to execute 'open' on 'XMLHttpRequest': Invalid URL", "SyntaxError");
    this[$$sync] = async === false;
    method = String(method); var um = method.toUpperCase();
    this[$$method] = ["DELETE", "GET", "HEAD", "OPTIONS", "POST", "PUT"].indexOf(um) >= 0 ? um : method;
    this[$$url] = host.resolve(String(url));
    this[$$headers] = makeHeaders("request");
    this[$$reply] = null;
    this[$$sent] = false;
    this[$$gen]++;
    this[$$slot].status = 0; this[$$slot].statusText = ""; this[$$slot].response = null; this[$$slot].responseText = "";
    this[$$state](1);
  };
  xp.setRequestHeader = function (k, v) {
    if (arguments.length < 2) throw new TypeError("Failed to execute 'setRequestHeader' on 'XMLHttpRequest': 2 arguments required, but only " + arguments.length + " present.");
    if (this.readyState !== 1 || this[$$sent]) throw new DOMException("Failed to execute 'setRequestHeader' on 'XMLHttpRequest': The object's state must be OPENED.", "InvalidStateError");
    var map = this[$$headers][$$map], n = map.length;
    try { appendHeader(this[$$headers], k, v, "setRequestHeader"); }
    catch (e) { throw new DOMException("Failed to execute 'setRequestHeader' on 'XMLHttpRequest': '" + String(k) + "' is not a valid HTTP header field " + (tokenRe.test(String(k)) ? "value." : "name."), "SyntaxError"); }
    // (XHR combines a header set again into the one it has: "t1, t2")
    if (map.length > n) {
      var e = map[map.length - 1];
      for (var i = 0; i < n; i++) if (map[i][0] === e[0]) { map[i][1] += ", " + e[1]; map.pop(); break; }
    }
  };
  xp.overrideMimeType = function (m) {
    if (this.readyState === 3 || this.readyState === 4) throw new DOMException("The object's state must not be LOADING or DONE.", "InvalidStateError");
    m = String(m);
    this[$$mime] = /^[^\s\/;]+\/[^\s\/;]+/.test(m.trim()) ? m : "application/octet-stream"; // (one that doesn't parse)
  };
  xp.getResponseHeader = function (k) {
    if (!this[$$reply]) return null;
    k = String(k).toLowerCase();
    var out = null;
    (this[$$reply].headers || []).forEach(function (p) { if (p[0] === k) out = out === null ? p[1] : out + ", " + p[1]; });
    return out;
  };
  xp.getAllResponseHeaders = function () {
    if (!this[$$reply]) return "";
    return (this[$$reply].headers || []).map(function (p) { return p[0] + ": " + p[1]; }).join("\r\n") + "\r\n";
  };
  xp.abort = function () {
    this[$$gen]++;
    if (this[$$sent] && this.readyState !== 4) {
      this[$$sent] = false;
      this[$$slot].readyState = 4;
      this[$$fire]("readystatechange");
      this[$$fire]("abort", true);
      this[$$fire]("loadend", true);
    }
    this[$$slot].readyState = 0;
  };
  xp.send = function (body) {
    if (this.readyState !== 1 || this[$$sent]) throw new DOMException("not open", "InvalidStateError");
    this[$$sent] = true;
    var self = this, gen = this[$$gen];
    var b = this[$$method] === "GET" || this[$$method] === "HEAD" ? bodyOf(null) : bodyOf(body);
    if (b.type && !this[$$headers].has("content-type")) this[$$headers].set("content-type", b.type);
    this[$$fire]("loadstart", true);
    var req = { method: this[$$method], url: this[$$url], headers: this[$$headers][$$map], mode: "cors", credentials: this.withCredentials ? "include" : "same-origin" };
    if (this[$$sync]) {
      // Synchronous: the page waits for it (as in browsers).
      var r = host.requestSync(req, b.body);
      finish(r.error || null, r.reply, r.buf);
      return;
    }
    var timer = 0;
    if (this.timeout > 0) {
      timer = g.setTimeout(function () {
        if (gen !== self[$$gen]) return;
        self[$$gen]++;
        self[$$slot].readyState = 4;
        self[$$fire]("readystatechange");
        self[$$fire]("timeout", true);
        self[$$fire]("loadend", true);
      }, this.timeout);
    }
    host.request(req, b.body, function (err, reply, buf) {
      if (gen !== self[$$gen]) return;
      if (timer) g.clearTimeout(timer);
      finish(err, reply, buf);
    });
    function finish(err, reply, buf) {
        if (err) {
          self[$$slot].readyState = 4;
          self[$$fire]("readystatechange");
          self[$$fire]("error", true);
          self[$$fire]("loadend", true);
          return;
        }
        self[$$reply] = reply;
        self[$$slot].status = reply.status;
        self[$$slot].statusText = reply.statusText;
        self[$$slot].responseURL = reply.url || "";
        self[$$state](2);
        // LOADING with the body received (all of it, here): a streaming
        // reader (Google's suggestions) parses responseText then.
        var text = xhrText(self, buf), n = buf ? buf.byteLength : 0;
        var plain = self.responseType === "" || self.responseType === "text";
        if (plain) { self[$$slot].response = text; self[$$slot].responseText = text; }
        self[$$state](3);
        if (gen !== self[$$gen]) return; // aborted, or opened again
        self[$$fire]("progress", true, n);
        if (gen !== self[$$gen]) return;
        switch (self.responseType) {
          case "arraybuffer": self[$$slot].response = buf; break;
          case "json": try { self[$$slot].response = JSON.parse(host.utf8(buf || new ArrayBuffer(0))); } catch (e) { self[$$slot].response = null; } break;
          case "blob": self[$$slot].response = new Blob([buf || new ArrayBuffer(0)], { type: self.getResponseHeader("content-type") || "" }); break;
        }
        if (self.responseType === "" || self.responseType === "document") {
          // the document response: XML (or HTML, asked for as a document)
          var mime = (self[$$mime] || self.getResponseHeader("content-type") || "text/xml").split(";")[0].trim().toLowerCase(), d = null;
          if (mime.indexOf("/") < 0) mime = "text/xml"; // (not a MIME type)
          var xmlish = mime === "text/xml" || mime === "application/xml" || /\+xml$/.test(mime);
          if (xmlish || mime === "text/html" && self.responseType === "document") d = host.parseDocument ? host.parseDocument(text, mime, self[$$slot].responseURL) : null;
          self[$$slot].responseXML = d;
          if (self.responseType === "document") self[$$slot].response = d;
        }
        self[$$state](4);
        self[$$fire]("load", true, n);
        self[$$fire]("loadend", true, n);
    }
  };
  // xhrText is the response's text: in the encoding its BOM, or the
  // charset of its (or the overridden) type, says; else UTF-8.
  function xhrText(self, buf) {
    if (!buf || !buf.byteLength) return "";
    var b = new Uint8Array(buf), name = "";
    if (b[0] === 0xef && b[1] === 0xbb && b[2] === 0xbf) return host.utf8(buf.slice(3));
    if (b[0] === 0xfe && b[1] === 0xff) name = "utf-16be";
    else if (b[0] === 0xff && b[1] === 0xfe) name = "utf-16le";
    if (name) return host.decodeText(name, buf.slice(2), false)[0];
    var cs = /;\s*charset\s*=\s*"?([^";\s]+)/i, m = cs.exec(self[$$mime] || "") || cs.exec(self.getResponseHeader("content-type") || "");
    if (m) {
      name = host.encodingName(m[1]);
      if (!name && host.replacementLabel(m[1])) return "\ufffd"; // (the replacement encoding: one error)
    }
    if (!name || name === "utf-8") return host.utf8(buf);
    return host.decodeText(name, buf, false)[0];
  }
  slots(XMLHttpRequest, ["readyState", "status", "statusText", "response", "responseText", "responseURL", "responseXML", "upload"], ["responseType", "timeout", "withCredentials"]);
  def(g, "XMLHttpRequest", XMLHttpRequest);

  // ------------------------------------------------------------ Range --
  // Boundaries, comparison, contents (clone, extract, delete), insertNode,
  // surroundContents, createContextualFragment, text and rects (the
  // rects of what it covers, approximately: elements' boxes).
  function Range() {
    this[$$slot] = {};
    this[$$slot].startContainer = this[$$slot].endContainer = document;
    this[$$slot].startOffset = this[$$slot].endOffset = 0;
  }
  function nodeLength(n) {
    return n.nodeType === 3 || n.nodeType === 8 || n.nodeType === 7 ? n.data.length : n.childNodes.length;
  }
  function indexOf(n) { var i = 0; while ((n = n.previousSibling)) i++; return i; }
  // Where (a, ao) is against (b, bo): -1, 0, 1.
  function comparePoints(a, ao, b, bo) {
    if (a === b) return ao === bo ? 0 : ao < bo ? -1 : 1;
    var pos = a.compareDocumentPosition(b);
    if (pos & 16) { // b inside a
      var c = b; while (c.parentNode !== a) c = c.parentNode;
      return indexOf(c) < ao ? 1 : -1;
    }
    if (pos & 8) return -comparePoints(b, bo, a, ao); // a inside b
    return pos & 4 ? -1 : 1;
  }
  var rp = Range.prototype;
  Object.defineProperty(rp, "collapsed", { configurable: true, get: function () { return this.startContainer === this.endContainer && this.startOffset === this.endOffset; } });
  Object.defineProperty(rp, "commonAncestorContainer", { get: function () {
    var a = this.startContainer;
    while (a && a !== this.endContainer && !(a.compareDocumentPosition(this.endContainer) & 16)) a = a.parentNode;
    return a || document;
  } });
  rp.setStart = function (n, o) {
    if (o > nodeLength(n)) throw new DOMException("offset out of range", "IndexSizeError");
    this[$$slot].startContainer = n; this[$$slot].startOffset = o;
    if (comparePoints(n, o, this.endContainer, this.endOffset) > 0 || this.endContainer === document && this.endOffset === 0) { this[$$slot].endContainer = n; this[$$slot].endOffset = o; }
  };
  rp.setEnd = function (n, o) {
    if (o > nodeLength(n)) throw new DOMException("offset out of range", "IndexSizeError");
    this[$$slot].endContainer = n; this[$$slot].endOffset = o;
    if (comparePoints(n, o, this.startContainer, this.startOffset) < 0) { this[$$slot].startContainer = n; this[$$slot].startOffset = o; }
  };
  rp.setStartBefore = function (n) { this.setStart(n.parentNode, indexOf(n)); };
  rp.setStartAfter = function (n) { this.setStart(n.parentNode, indexOf(n) + 1); };
  rp.setEndBefore = function (n) { this.setEnd(n.parentNode, indexOf(n)); };
  rp.setEndAfter = function (n) { this.setEnd(n.parentNode, indexOf(n) + 1); };
  rp.selectNode = function (n) { var p = n.parentNode, i = indexOf(n); this.setStart(p, i); this.setEnd(p, i + 1); };
  rp.selectNodeContents = function (n) { this[$$slot].startContainer = this[$$slot].endContainer = n; this[$$slot].startOffset = 0; this[$$slot].endOffset = nodeLength(n); };
  rp.collapse = function (toStart) {
    if (toStart) { this[$$slot].endContainer = this.startContainer; this[$$slot].endOffset = this.startOffset; }
    else { this[$$slot].startContainer = this.endContainer; this[$$slot].startOffset = this.endOffset; }
  };
  rp.cloneRange = function () {
    var G = otherRealm(this);
    if (G) return G.Range.prototype.cloneRange.call(this);
    var r = new Range();
    r[$$slot].startContainer = this.startContainer; r[$$slot].startOffset = this.startOffset;
    r[$$slot].endContainer = this.endContainer; r[$$slot].endOffset = this.endOffset;
    return r;
  };
  rp.detach = function () {};
  rp.compareBoundaryPoints = function (how, other) {
    // START_TO_START 0, START_TO_END 1, END_TO_END 2, END_TO_START 3
    var a = how === 0 || how === 3 ? [this.startContainer, this.startOffset] : [this.endContainer, this.endOffset];
    var b = how === 0 || how === 1 ? [other.startContainer, other.startOffset] : [other.endContainer, other.endOffset];
    return comparePoints(a[0], a[1], b[0], b[1]);
  };
  rp.comparePoint = function (n, o) {
    if (comparePoints(n, o, this.startContainer, this.startOffset) < 0) return -1;
    return comparePoints(n, o, this.endContainer, this.endOffset) > 0 ? 1 : 0;
  };
  rp.isPointInRange = function (n, o) { return this.comparePoint(n, o) === 0; };
  rp.intersectsNode = function (n) {
    var p = n.parentNode; if (!p) return true;
    var i = indexOf(n);
    return comparePoints(p, i, this.endContainer, this.endOffset) < 0 && comparePoints(p, i + 1, this.startContainer, this.startOffset) > 0;
  };
  // contents does what cloneContents, extractContents and deleteContents
  // share: the range's content as a fragment (cut, when cut), with the
  // partly selected ends split.
  rp[$$contents] = function (clone, cut) {
    var frag = document.createDocumentFragment();
    var sc = this.startContainer, so = this.startOffset, ec = this.endContainer, eo = this.endOffset;
    if (this.collapsed) return frag;
    var isText = function (n) { return n.nodeType === 3 || n.nodeType === 8 || n.nodeType === 7; };
    if (sc === ec && isText(sc)) {
      if (clone) { var c = sc.cloneNode(false); c.data = sc.data.slice(so, eo); frag.appendChild(c); }
      if (cut) sc.data = sc.data.slice(0, so) + sc.data.slice(eo);
      return frag;
    }
    var common = this.commonAncestorContainer;
    // The children of common the range touches, first to last.
    var first = sc, last = ec;
    if (sc !== common) while (first.parentNode !== common) first = first.parentNode;
    if (ec !== common) while (last.parentNode !== common) last = last.parentNode;
    var kids = Array.prototype.slice.call(common.childNodes);
    var from = sc === common ? so : kids.indexOf(first), to = ec === common ? eo - 1 : kids.indexOf(last);
    var self = this;
    for (var i = from; i <= to; i++) {
      var k = kids[i];
      var partStart = sc !== common && k === first, partEnd = ec !== common && k === last;
      if (partStart || partEnd) {
        var sub = new Range();
        if (partStart) sub.setStart(sc, so); else sub.setStart(k, 0);
        if (partEnd) sub.setEnd(ec, eo); else sub.setEnd(k, nodeLength(k));
        var inner = sub[$$contents](clone, cut);
        if (clone) {
          if (isText(k)) frag.appendChild(inner);
          else { var shell = k.cloneNode(false); shell.appendChild(inner); frag.appendChild(shell); }
        }
      } else if (cut && clone) frag.appendChild(k);
      else if (clone) frag.appendChild(k.cloneNode(true));
      else if (cut) common.removeChild(k);
    }
    if (cut) {
      // Collapse to where the start was, at common's level when the start
      // node went.
      if (sc === common || sc.parentNode) self.collapse(true);
      else { self.setStart(common, from); self.collapse(true); }
    }
    return frag;
  };
  rp.cloneContents = function () { return this[$$contents](true, false); };
  rp.extractContents = function () { return this[$$contents](true, true); };
  rp.deleteContents = function () { this[$$contents](false, true); };
  rp.insertNode = function (n) {
    var sc = this.startContainer, so = this.startOffset, parent, before;
    if (sc.nodeType === 3) {
      parent = sc.parentNode;
      var rest = document.createTextNode(sc.data.slice(so));
      sc.data = sc.data.slice(0, so);
      parent.insertBefore(rest, sc.nextSibling);
      before = rest;
    } else { parent = sc; before = sc.childNodes[so] || null; }
    var count = n.nodeType === 11 ? n.childNodes.length : 1;
    parent.insertBefore(n, before);
    if (this.collapsed) this.setEnd(parent, (before ? indexOf(before) : parent.childNodes.length));
    else if (sc !== parent) this.setEnd(this.endContainer, this.endOffset);
    void count;
  };
  rp.surroundContents = function (n) {
    var frag = this.extractContents();
    while (n.firstChild) n.removeChild(n.firstChild);
    this.insertNode(n);
    n.appendChild(frag);
    this.selectNode(n);
  };
  rp.createContextualFragment = function (html) {
    var t = document.createElement("template");
    t.innerHTML = String(html);
    var frag = document.createDocumentFragment();
    var c = t.content;
    while (c.firstChild) frag.appendChild(c.firstChild);
    // Scripts in it run when it's inserted, as they do from this.
    return frag;
  };
  rp.toString = function () {
    var sc = this.startContainer, ec = this.endContainer;
    if (sc === ec && sc.nodeType === 3) return sc.data.slice(this.startOffset, this.endOffset);
    var f = this.cloneContents();
    return f.textContent || "";
  };
  // The boxes it covers: the elements in it, or the element its text is in.
  rp.getClientRects = function () {
    var out = [], sc = this.startContainer, ec = this.endContainer;
    var el = function (n) { return n.nodeType === 1 ? n : n.parentElement; };
    if (sc === ec && sc.nodeType === 3) { var p = el(sc); if (p) out.push(p.getBoundingClientRect()); return out; }
    if (sc === ec && sc.nodeType === 1 && this.endOffset - this.startOffset === 1) {
      var k = sc.childNodes[this.startOffset];
      var e = el(k); if (e) out.push(e.getBoundingClientRect());
      return out;
    }
    var c = el(this.commonAncestorContainer);
    if (c && c.getBoundingClientRect) out.push(c.getBoundingClientRect());
    return out;
  };
  rp.getBoundingClientRect = function () {
    var rs = this.getClientRects();
    var rect = function (x, y, w, h) { return { x: x, y: y, left: x, top: y, width: w, height: h, right: x + w, bottom: y + h }; };
    if (!rs.length) return rect(0, 0, 0, 0);
    var l = Infinity, t = Infinity, r = -Infinity, b = -Infinity;
    rs.forEach(function (x) { l = Math.min(l, x.left); t = Math.min(t, x.top); r = Math.max(r, x.right); b = Math.max(b, x.bottom); });
    return rect(l, t, r - l, b - t);
  };
  Range.START_TO_START = rp.START_TO_START = 0; Range.START_TO_END = rp.START_TO_END = 1;
  Range.END_TO_END = rp.END_TO_END = 2; Range.END_TO_START = rp.END_TO_START = 3;
  slots(Range, ["startContainer", "startOffset", "endContainer", "endOffset"]);
  def(g, "Range", Range);
  // A range at the start of this document, in its realm.
  var createRange = function createRange() {
    var G = otherRealm(this);
    if (G) return G.Document.prototype.createRange.call(this);
    var r = new Range();
    if (this && this.nodeType === 9) r[$$slot].startContainer = r[$$slot].endContainer = this;
    return r;
  };
  if (g.Document && g.Document.prototype) def(g.Document.prototype, "createRange", createRange);
  def(document, "createRange", createRange);

  // -------------------------------------- messages: postMessage, channels --
  // Ports are the engine's (web/zscriptports.go): a port can go to
  // another window in a message's transfer list, and is a new object
  // there (this one is then dead). A port's messages come as tasks; it
  // delivers once started (onmessage starts it, as in browsers).
  var $$pid = host.priv("pid"), $$dead = host.priv("dead"), $$make = {};
  function dataCloneError(m) { return new DOMException(m, "DataCloneError"); }
  function isPort(x) { return x !== null && typeof x === "object" && x[$$pid] !== undefined; }
  // A transfer list, checked: the ports (and their ids) and buffers.
  function transferList(t, self, what) {
    var out = { objs: [], ids: [], bufs: [] };
    if (t === undefined || t === null) return out;
    if (typeof t !== "object" || typeof t[Symbol.iterator] !== "function")
      throw new TypeError("Failed to execute 'postMessage' on '" + what + "': The provided value cannot be converted to a sequence.");
    var seen = new Set(), i = 0;
    for (var x of t) {
      if (seen.has(x)) throw dataCloneError("Failed to execute 'postMessage' on '" + what + "': " + (isPort(x) ? "Message port" : "ArrayBuffer") + " at index " + i + " is a duplicate of an earlier port.");
      seen.add(x);
      if (isPort(x)) {
        if (x === self) throw dataCloneError("Failed to execute 'postMessage' on '" + what + "': Port at index " + i + " contains the source port.");
        if (x[$$dead]) throw dataCloneError("Failed to execute 'postMessage' on '" + what + "': Port at index " + i + " is already neutered.");
        out.objs.push(x); out.ids.push(x[$$pid]);
      } else if (isArrayBuffer(x)) {
        if (x.detached) throw dataCloneError("Failed to execute 'postMessage' on '" + what + "': ArrayBuffer at index " + i + " is already detached.");
        out.bufs.push(x);
      } else {
        throw dataCloneError("Failed to execute 'postMessage' on '" + what + "': Value at index " + i + " does not have a transferable type.");
      }
      i++;
    }
    return out;
  }
  // After a message went: what it transferred is gone from here.
  function transferred(tl) {
    tl.objs.forEach(function (p) { p[$$dead] = true; p[$$queue] = []; });
    tl.bufs.forEach(function (b) { if (!b.detached) b.transfer(); });
  }
  // postMessage's arguments: (data, transfer) or (data, {transfer}).
  function transferArg(a) {
    if (a && typeof a === "object" && typeof a[Symbol.iterator] !== "function") return a.transfer;
    return a;
  }
  class MessagePort extends EventTarget {
    constructor(token) {
      if (token !== $$make) throw new TypeError("Illegal constructor");
      super();
      this[$$pid] = 0; this[$$queue] = []; this[$$started] = false; this[$$closed] = false; this[$$dead] = false; this[$$onmessage] = null;
    }
    get onmessage() { return this[$$onmessage]; }
    set onmessage(f) {
      if (this[$$onmessage]) this.removeEventListener("message", this[$$onmessage]);
      this[$$onmessage] = typeof f === "function" ? f : null;
      if (this[$$onmessage]) { this.addEventListener("message", this[$$onmessage]); this.start(); }
    }
    postMessage(data, t) {
      var tl = transferList(transferArg(t), this, "MessagePort");
      if (this[$$dead]) return;
      host.portPost(this[$$pid], data, tl.objs, tl.ids);
      transferred(tl);
    }
    start() { if (this[$$dead]) return; this[$$started] = true; this[$$flush](); }
    close() {
      if (this[$$closed] || this[$$dead]) return;
      this[$$closed] = true;
      host.portClose(this[$$pid]);
    }
    // Each message is a task of its own (a scheduler posting itself a
    // message to yield gives the page its frame in between), queued in
    // turn: one task waits at a time.
    [$$flush]() {
      if (!this[$$started] || this[$$scheduled] || !this[$$queue].length) return;
      var self = this;
      this[$$scheduled] = true;
      host.task(function () {
        self[$$scheduled] = false;
        var m = self[$$queue].shift();
        if (m && !self[$$closed] && !self[$$dead]) self.dispatchEvent(new MessageEvent("message", { data: m[0], ports: Object.freeze(m[1] || []) }));
        self[$$flush]();
      });
    }
  }
  ["onmessageerror", "onclose"].forEach(function (k) {
    var typ = k.slice(2), $$h = host.priv(k);
    Object.defineProperty(MessagePort.prototype, k, { configurable: true, enumerable: true,
      get: function () { return this[$$h] || null; },
      set: function (f) {
        if (this[$$h]) this.removeEventListener(typ, this[$$h]);
        this[$$h] = typeof f === "function" ? f : null;
        if (this[$$h]) this.addEventListener(typ, this[$$h]);
      } });
  });
  def(g, "MessagePort", MessagePort);
  host.portHooks(
    function (port, data, ports) { port[$$queue].push([data, ports]); port[$$flush](); },
    function (id, waiting) {
      var p = new MessagePort($$make);
      p[$$pid] = id;
      if (Array.isArray(waiting)) p[$$queue] = waiting;
      return p;
    },
    function (port) { var q = port[$$queue]; port[$$queue] = []; return q; },
    function (port) { if (!port[$$dead]) port.dispatchEvent(new Event("close")); });
  function MessageChannel() {
    if (!new.target) throw new TypeError("Failed to construct 'MessageChannel': Please use the 'new' operator.");
    var a = new MessagePort($$make), b = new MessagePort($$make), ids = host.portPair(a, b);
    a[$$pid] = ids[0]; b[$$pid] = ids[1];
    Object.defineProperty(this, "port1", { value: a, enumerable: true });
    Object.defineProperty(this, "port2", { value: b, enumerable: true });
  }
  def(g, "MessageChannel", MessageChannel);
  // What a worker's global scope's postMessage needs (zscript_worker.js).
  host.messaging = { transferList: transferList, transferArg: transferArg, transferred: transferred };

  // ----------------------------------------------------------- Worker --
  // A dedicated worker (web/zscriptworker.go): its own runtime, on its
  // own thread; messages to it and from it are cloned across.
  var $$wid = host.priv("wid");
  class Worker extends EventTarget {
    constructor(url, opts) {
      super();
      if (arguments.length < 1) throw new TypeError("Failed to construct 'Worker': 1 argument required, but only 0 present.");
      if (opts !== undefined && opts !== null && typeof opts !== "object") throw new TypeError("Failed to construct 'Worker': The provided value is not of type 'WorkerOptions'.");
      var type = opts && opts.type !== undefined ? String(opts.type) : "classic";
      if (type !== "classic" && type !== "module") throw new TypeError("Failed to construct 'Worker': The provided value '" + type + "' is not a valid enum value of type WorkerType.");
      this[$$wid] = host.workerNew(this, String(url), type, opts && opts.name !== undefined ? String(opts.name) : "");
    }
    postMessage(data, t) {
      var tl = transferList(transferArg(t), null, "Worker");
      host.workerPostTo(this[$$wid], data, tl.objs, tl.ids);
      transferred(tl);
    }
    terminate() { host.workerTerminate(this[$$wid]); }
  }
  host.handlerProps(Worker.prototype, "message messageerror error");
  def(g, "Worker", Worker);

  // -------------------------------------------------------- WebSocket --
  // A WebSocket (web/zscriptsocket.go): the connection's the host's; what
  // happens on it comes back as tasks.
  var $$ws = host.priv("ws");
  function utf8Length(s) { return new TextEncoder().encode(s).length; }
  class WebSocket extends EventTarget {
    constructor(url, protocols) {
      super();
      if (arguments.length < 1) throw new TypeError("Failed to construct 'WebSocket': 1 argument required, but only 0 present.");
      var ps = protocols === undefined ? [] : typeof protocols === "string" ? [protocols] :
        typeof protocols === "object" && protocols !== null && typeof protocols[Symbol.iterator] === "function" ? Array.from(protocols, String) : [String(protocols)];
      var st = { url: "", origin: "", readyState: 0, buffered: 0, protocol: "", extensions: "", binaryType: "blob", id: 0 };
      this[$$ws] = st;
      var self = this;
      var r = host.wsOpen(String(url), ps, function (kind, a, b, c) {
        switch (kind) {
          case "open":
            if (st.readyState !== 0) return;
            st.readyState = 1; st.protocol = a; st.extensions = b;
            self.dispatchEvent(new Event("open"));
            return;
          case "message":
            if (st.readyState !== 1) return; // closing: what comes is dropped
            var data = a;
            if (typeof a !== "string" && st.binaryType === "blob") data = new g.Blob([a]);
            self.dispatchEvent(new MessageEvent("message", { data: data, origin: st.origin }));
            return;
          case "sent":
            st.buffered = Math.max(0, st.buffered - a);
            return;
          case "error":
            self.dispatchEvent(new Event("error"));
            return;
          case "close":
            st.readyState = 3;
            self.dispatchEvent(new CloseEvent("close", { wasClean: !!c, code: a, reason: b }));
            return;
        }
      });
      if (r[0] !== "ok") throw new DOMException(r[1], r[0]);
      st.url = r[1]; st.origin = r[2]; st.id = r[3];
    }
    get url() { return this[$$ws].url; }
    get readyState() { return this[$$ws].readyState; }
    get bufferedAmount() { return this[$$ws].buffered; }
    get protocol() { return this[$$ws].protocol; }
    get extensions() { return this[$$ws].extensions; }
    get binaryType() { return this[$$ws].binaryType; }
    set binaryType(v) {
      v = String(v);
      if (v === "blob" || v === "arraybuffer") this[$$ws].binaryType = v; // others ignored, as in Chrome
    }
    send(data) {
      var st = this[$$ws];
      if (arguments.length < 1) throw new TypeError("Failed to execute 'send' on 'WebSocket': 1 argument required, but only 0 present.");
      if (st.readyState === 0) throw new DOMException("Failed to execute 'send' on 'WebSocket': Still in CONNECTING state.", "InvalidStateError");
      var payload, n;
      if (isArrayBuffer(data)) { payload = data.slice(0); n = data.byteLength; }
      else if (ArrayBuffer.isView(data)) { payload = data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength); n = data.byteLength; }
      else if (data instanceof g.Blob) { payload = blobBuffer(data); n = payload.byteLength; }
      else { payload = String(data); n = utf8Length(payload); }
      st.buffered += n; // counted even once closing (and never sent then)
      if (st.readyState !== 1) return;
      host.wsSend(st.id, payload);
    }
    close(code, reason) {
      var st = this[$$ws];
      if (code !== undefined) {
        code = Number(code);
        code = isNaN(code) ? 0 : Math.max(0, Math.min(65535, Math.round(code)));
        if (code !== 1000 && (code < 3000 || code > 4999)) throw new DOMException("Failed to execute 'close' on 'WebSocket': The close code must be either 1000, or between 3000 and 4999. " + code + " is neither.", "InvalidAccessError");
      }
      reason = reason === undefined ? "" : String(reason);
      if (utf8Length(reason) > 123) throw new DOMException("Failed to execute 'close' on 'WebSocket': The message must not be greater than 123 bytes.", "SyntaxError");
      if (st.readyState >= 2) return;
      st.readyState = 2;
      host.wsClose(st.id, code === undefined ? (reason ? 1000 : 0) : code, reason);
    }
  }
  ["CONNECTING", "OPEN", "CLOSING", "CLOSED"].forEach(function (k, i) {
    Object.defineProperty(WebSocket, k, { value: i, enumerable: true });
    Object.defineProperty(WebSocket.prototype, k, { value: i, enumerable: true });
  });
  host.handlerProps(WebSocket.prototype, "open message error close");
  def(g, "WebSocket", WebSocket);
  host.workerHooks(
    function (w, data, ports) { w.dispatchEvent(new MessageEvent("message", { data: data, ports: Object.freeze(ports || []) })); },
    function (w, message, filename, lineno, colno) {
      // message null: its script didn't load (a plain error event).
      var ev = message === null ? new Event("error") :
        new ErrorEvent("error", { message: message, filename: filename, lineno: lineno, colno: colno, cancelable: true });
      w.dispatchEvent(ev);
    });
  // targetOrigin, from postMessage's second argument.
  function targetOrigin(o) {
    if (o && typeof o === "object") o = o.targetOrigin;
    return o === undefined ? "/" : String(o);
  }
  var winSelf = host.winSelf();
  // window.postMessage: to this window, through the engine as to any
  // other (origin checked, data cloned, ports moved).
  def(g, "postMessage", function postMessage(data, a, b) {
    var tl = transferList(a && typeof a === "object" ? a.transfer : b, null, "Window");
    host.winPost(winSelf, data, targetOrigin(a), tl.objs, tl.ids);
    transferred(tl);
  });

  // ----------------------------------------------- other windows --
  // Frames and the windows they're in, by handle: one proxy each (so
  // e.source === iframe.contentWindow), with what the HTML spec lets a
  // script do to another window across origins: postMessage, location
  // (to navigate), closed, length, frames by index and name, parent, top.
  var winProxies = new Map();
  function winProxy(h) {
    if (!h) return null;
    if (h === winSelf) return g;
    // An ancestor of this engine (same origin) is itself: its global.
    var w = host.winSame ? host.winSame(h) : undefined;
    if (w) return w;
    var p = winProxies.get(h);
    if (p) return p;
    var loc = {};
    Object.defineProperties(loc, {
      href: { get: function () { return host.winHref(h); }, set: function (v) { host.winNavigate(h, String(v), false); } },
      assign: { value: function assign(u) { host.winNavigate(h, String(u), false); } },
      replace: { value: function replace(u) { host.winNavigate(h, String(u), true); } },
      toString: { value: function toString() { return host.winHref(h); } }
    });
    var t = {
      postMessage: function postMessage(data, a, b) {
        var tl = transferList(a && typeof a === "object" ? a.transfer : b, null, "Window");
        host.winPost(h, data, targetOrigin(a), tl.objs, tl.ids);
        transferred(tl);
      },
      close: function close() {}, focus: function focus() {}, blur: function blur() {}
    };
    // (configurable: a proxy's traps may then answer for them)
    Object.defineProperties(t, {
      closed: { get: function () { return host.winClosed(h); }, configurable: true },
      length: { get: function () { return host.winFrames(h).length; }, configurable: true },
      parent: { get: function () { return winProxy(host.winParentOf(h)) || p; }, configurable: true },
      top: { get: function () { return winProxy(host.winTopOf(h)); }, configurable: true },
      self: { get: function () { return p; }, configurable: true }, window: { get: function () { return p; }, configurable: true }, frames: { get: function () { return p; }, configurable: true },
      opener: { value: null, configurable: true, writable: true },
      // (a same-origin window's own Location; else one that only navigates)
      location: { get: function () { return host.winSame && host.winHas(h, "location") ? host.winGet(h, "location") : loc; }, configurable: true },
      // same-origin only (else a SecurityError, as browsers give)
      document: { get: function () { return host.winDoc(h); }, configurable: true },
      frameElement: { get: function () { return host.winFrameElement(h); }, configurable: true }
    });
    // A same-origin window's own globals are reached through it too
    // (host.winGet and the rest: the engine carries what goes across).
    function blocked() { return new DOMException("Blocked a frame from accessing a cross-origin frame.", "SecurityError"); }
    p = new Proxy(t, {
      get: function (t, k) {
        if (typeof k === "string" && /^(0|[1-9]\d*)$/.test(k)) { var hs = host.winFrames(h); return +k < hs.length ? winProxy(hs[+k]) : undefined; }
        // The window itself and the windows around it are the proxies;
        // the rest, if it's reachable in this engine (same origin), is its
        // own (its postMessage, its errors). (With a runtime per window,
        // the proxy's own act for it.)
        if (k === "self" || k === "window" || k === "frames" || k === "parent" || k === "top") return t[k];
        if (host.winSame && host.winHas(h, k)) return host.winGet(h, k);
        if (k in t) return t[k];
        if (host.winHas(h, k)) return host.winGet(h, k);
        if (k === Symbol.toStringTag) return "Window";
        if (typeof k !== "string") return undefined;
        var n = host.winNamed(h, k);
        return n ? winProxy(n) : undefined;
      },
      set: function (t, k, v) {
        if (k === "location" && !host.winSame) { host.winNavigate(h, String(v), false); return true; }
        if (host.winSet(h, k, v)) return true;
        if (k === "location") { host.winNavigate(h, String(v), false); return true; }
        throw blocked();
      },
      has: function (t, k) { return k in t || host.winHas(h, k); },
      defineProperty: function (t, k, d) { if (host.winDefine(h, k, d)) return true; throw blocked(); },
      deleteProperty: function (t, k) { return host.winDelete(h, k); },
      getPrototypeOf: function () { return null; }
    });
    winProxies.set(h, p);
    host.winProxyMade(p, h);
    return p;
  }
  host.winProxyHook(winProxy);
  Object.defineProperty(g, "parent", { get: function () { return winProxy(host.winParentOf(winSelf)) || g; }, configurable: true, enumerable: true });
  Object.defineProperty(g, "top", { get: function () { return winProxy(host.winTopOf(winSelf)) || g; }, configurable: true, enumerable: true });
  Object.defineProperty(g, "length", { get: function () { return host.winFrames(winSelf).length; }, configurable: true, enumerable: true });
  g.name = host.frameName();
  // window[i] and window[name], as the frames come and go.
  var frameProps = [];
  host.onFrames(function (n, names) {
    frameProps.forEach(function (k) { delete g[k]; });
    frameProps = [];
    function add(k, get) {
      if (Object.prototype.hasOwnProperty.call(g, k)) return;
      Object.defineProperty(g, k, { get: get, configurable: true });
      frameProps.push(k);
    }
    for (var i = 0; i < n; i++) (function (i) { add(String(i), function () { return winProxy(host.winFrames(winSelf)[i]); }); })(i);
    names.forEach(function (name) { if (name) add(name, function () { return winProxy(host.winNamed(winSelf, name)); }); });
  });
  // A message from another window.
  host.onWinMessage(function (data, origin, src, ports) {
    g.dispatchEvent(new MessageEvent("message", { data: data, origin: origin, source: winProxy(src), ports: Object.freeze(ports || []) }));
  });
  if (g.HTMLIFrameElement) {
    Object.defineProperty(g.HTMLIFrameElement.prototype, "contentWindow", { get: function () { return winProxy(host.frameOf(this)); }, configurable: true, enumerable: true });
    Object.defineProperty(g.HTMLIFrameElement.prototype, "contentDocument", { get: function () { return host.frameDoc(this); }, configurable: true, enumerable: true });
  }

  // ------------------------------------- permissions and geolocation --
  // The engine can't tell pages where the user is, show notifications or
  // use cameras: it says so, as a browser whose user blocked them does,
  // so pages don't offer what can't work ("Use precise location").
  var permissionStates = {
    "geolocation": "denied", "notifications": "denied", "push": "denied", "camera": "denied",
    "microphone": "denied", "midi": "denied", "background-sync": "granted", "persistent-storage": "prompt",
    "clipboard-read": "denied", "clipboard-write": "granted", "screen-wake-lock": "denied",
    "accelerometer": "denied", "gyroscope": "denied", "magnetometer": "denied", "local-fonts": "denied",
    "storage-access": "granted", "window-management": "denied", "payment-handler": "denied"
  };
  class PermissionStatus extends EventTarget {
    constructor(token) { if (token !== $$make) throw new TypeError("Illegal constructor"); super(); this[$$onmessage] = null; }
    get onchange() { return this[$$onmessage]; }
    set onchange(f) {
      if (this[$$onmessage]) this.removeEventListener("change", this[$$onmessage]);
      this[$$onmessage] = typeof f === "function" ? f : null;
      if (this[$$onmessage]) this.addEventListener("change", this[$$onmessage]);
    }
  }
  class Permissions {
    constructor(token) { if (token !== $$make) throw new TypeError("Illegal constructor"); }
    query(desc) {
      return new Promise(function (resolve, reject) {
        if (!desc || typeof desc !== "object" || !("name" in desc)) {
          reject(new TypeError("Failed to execute 'query' on 'Permissions': Failed to read the 'name' property from 'PermissionDescriptor': Required member is undefined."));
          return;
        }
        var name = String(desc.name);
        if (!Object.prototype.hasOwnProperty.call(permissionStates, name)) {
          reject(new TypeError("Failed to execute 'query' on 'Permissions': The provided value '" + name + "' is not a valid enum value of type PermissionName."));
          return;
        }
        var st = new PermissionStatus($$make);
        Object.defineProperty(st, "name", { value: name, enumerable: true });
        Object.defineProperty(st, "state", { value: permissionStates[name], enumerable: true });
        resolve(st);
      });
    }
  }
  def(g, "PermissionStatus", PermissionStatus);
  def(g, "Permissions", Permissions);
  class GeolocationPositionError {
    constructor(token, code, message) {
      if (token !== $$make) throw new TypeError("Illegal constructor");
      Object.defineProperty(this, "code", { value: code, enumerable: true });
      Object.defineProperty(this, "message", { value: message, enumerable: true });
    }
  }
  [["PERMISSION_DENIED", 1], ["POSITION_UNAVAILABLE", 2], ["TIMEOUT", 3]].forEach(function (c) {
    Object.defineProperty(GeolocationPositionError, c[0], { value: c[1], enumerable: true });
    Object.defineProperty(GeolocationPositionError.prototype, c[0], { value: c[1], enumerable: true });
  });
  def(g, "GeolocationPositionError", GeolocationPositionError);
  class Geolocation {
    constructor(token) { if (token !== $$make) throw new TypeError("Illegal constructor"); this[$$gen] = 0; }
    getCurrentPosition(success, error) {
      if (typeof success !== "function") throw new TypeError("Failed to execute 'getCurrentPosition' on 'Geolocation': parameter 1 is not of type 'Function'.");
      if (typeof error === "function") host.task(function () { error(new GeolocationPositionError($$make, 1, "User denied Geolocation")); });
    }
    watchPosition(success, error) {
      if (typeof success !== "function") throw new TypeError("Failed to execute 'watchPosition' on 'Geolocation': parameter 1 is not of type 'Function'.");
      this.getCurrentPosition(success, error);
      return ++this[$$gen];
    }
    clearWatch() {}
  }
  def(g, "Geolocation", Geolocation);
  (function () {
    var perms = new Permissions($$make), geo = new Geolocation($$make);
    Object.defineProperty(g.navigator, "permissions", { get: function () { return perms; }, configurable: true, enumerable: true });
    Object.defineProperty(g.navigator, "geolocation", { get: function () { return geo; }, configurable: true, enumerable: true });
  })();

  // --------------------------------------------- the rest, simply stood --
  // window.external, as Chrome has it (scripts test for IE's members in
  // it: "msTrackingProtectionEnabled" in window.external).
  if (!("external" in g)) {
    function External() {}
    External.prototype.AddSearchProvider = function () {};
    External.prototype.IsSearchProviderInstalled = function () { return 0; };
    Object.defineProperty(g, "External", { configurable: true, writable: true, value: External });
    Object.defineProperty(g, "external", { configurable: true, enumerable: true, value: new External() });
  }
  function Observer(cb) { this[$$cb] = cb; }
  Observer.prototype.observe = function () {};
  Observer.prototype.unobserve = function () {};
  Observer.prototype.disconnect = function () {};
  Observer.prototype.takeRecords = function () { return []; };
  // IntersectionObserver says everything is in view (lazy loaders load):
  // each target once, as it's observed, in a task with the others
  // observed meanwhile. What's unobserved (or disconnected) before then
  // isn't reported: pages tear their observers down in between.
  function IntersectionObserver(cb, opts) {
    if (typeof cb !== "function") throw new TypeError("Failed to construct 'IntersectionObserver': parameter 1 is not of type 'Function'.");
    Observer.call(this, cb);
    opts = opts || {};
    var th = opts.threshold === undefined ? [0] : [].concat(opts.threshold).map(Number);
    this.root = opts.root || null; this.rootMargin = opts.rootMargin || "0px"; this.thresholds = Object.freeze(th.sort());
    this[$$targets] = new Set(); this[$$queue] = []; this[$$scheduled] = false;
  }
  IntersectionObserver.prototype = Object.create(Observer.prototype);
  IntersectionObserver.prototype.constructor = IntersectionObserver;
  function intersectionEntry(el) {
    var r = el.getBoundingClientRect();
    return { target: el, isIntersecting: true, intersectionRatio: 1, boundingClientRect: r, intersectionRect: r, rootBounds: null, time: performance.now() };
  }
  IntersectionObserver.prototype.observe = function (el) {
    if (!(el instanceof g.Element)) throw new TypeError("Failed to execute 'observe' on 'IntersectionObserver': parameter 1 is not of type 'Element'.");
    if (this[$$targets].has(el)) return;
    this[$$targets].add(el);
    this[$$queue].push(el);
    if (this[$$scheduled]) return;
    this[$$scheduled] = true;
    var self = this;
    host.task(function () {
      self[$$scheduled] = false;
      var entries = self.takeRecords();
      if (entries.length) self[$$cb].call(self, entries, self);
    });
  };
  IntersectionObserver.prototype.unobserve = function (el) {
    this[$$targets].delete(el);
    this[$$queue] = this[$$queue].filter(function (x) { return x !== el; });
  };
  IntersectionObserver.prototype.disconnect = function () { this[$$targets].clear(); this[$$queue] = []; };
  IntersectionObserver.prototype.takeRecords = function () {
    var q = this[$$queue], self = this;
    this[$$queue] = [];
    return q.filter(function (el) { return self[$$targets].has(el); }).map(intersectionEntry);
  };
  def(g, "IntersectionObserver", IntersectionObserver);
  // ResizeObserver: each target's size checked after each layout (and
  // once it's observed), its callback told of those that changed.
  var resizeObservers = new Set();
  function sizeEntry(el, s) {
    var cw = s[0], ch = s[1], r = { x: s[4], y: s[5], width: cw, height: ch, top: s[5], left: s[4], right: s[4] + cw, bottom: s[5] + ch };
    r.toJSON = function () { return r; };
    var dpr = g.devicePixelRatio || 1;
    return {
      target: el, contentRect: r,
      contentBoxSize: [{ inlineSize: cw, blockSize: ch }],
      borderBoxSize: [{ inlineSize: s[2], blockSize: s[3] }],
      devicePixelContentBoxSize: [{ inlineSize: Math.round(cw * dpr), blockSize: Math.round(ch * dpr) }],
    };
  }
  function checkResizes() {
    resizeObservers.forEach(function (ro) {
      var entries = [];
      ro[$$targets].forEach(function (t, el) {
        var s = host.boxSizes(el) || [0, 0, 0, 0, 0, 0];
        var w = t.box === "border-box" ? s[2] : s[0], h = t.box === "border-box" ? s[3] : s[1];
        if (w === t.last[0] && h === t.last[1]) return;
        t.last = [w, h];
        entries.push(sizeEntry(el, s));
      });
      if (entries.length) {
        try { ro[$$cb].call(ro, entries, ro); } catch (err) { g.setTimeout(function () { throw err; }, 0); }
      }
    });
  }
  function watchResizes() {
    layoutHook(checkResizes, resizeObservers.size > 0);
    if (resizeObservers.size) g.setTimeout(checkResizes, 0);
  }
  function ResizeObserver(cb) {
    if (!(this instanceof ResizeObserver)) throw new TypeError("Failed to construct 'ResizeObserver': Please use the 'new' operator");
    if (typeof cb !== "function") throw new TypeError("Failed to construct 'ResizeObserver': parameter 1 is not of type 'Function'.");
    this[$$cb] = cb;
    this[$$targets] = new Map();
  }
  ResizeObserver.prototype.observe = function (el, opts) {
    if (!(el instanceof Element)) throw new TypeError("Failed to execute 'observe' on 'ResizeObserver': parameter 1 is not of type 'Element'.");
    var box = (opts && opts.box) || "content-box";
    this[$$targets].set(el, { box: box, last: [0, 0] }); // as the spec has it: a 0x0 box isn't reported at first
    resizeObservers.add(this);
    watchResizes();
  };
  ResizeObserver.prototype.unobserve = function (el) {
    this[$$targets].delete(el);
    if (!this[$$targets].size) { resizeObservers.delete(this); watchResizes(); }
  };
  ResizeObserver.prototype.disconnect = function () {
    this[$$targets].clear();
    resizeObservers.delete(this);
    watchResizes();
  };
  def(g, "ResizeObserver", ResizeObserver);

  def(g, "CSS", { supports: function supports(a, b) { return arguments.length > 1 ? host.cssSupports(String(a), String(b)) : host.cssSupports(String(a)); }, escape: function (s) { return String(s).replace(/([^\w-])/g, "\\$1"); } });

  // ------------------------------------------------------ Web Crypto --
  // Random values from the system's generator; SubtleCrypto over Go's
  // (host.subtle), with CryptoKeys holding Go's key material.
  function getRandomValues(a) {
    if (!ArrayBuffer.isView(a) || a instanceof Float32Array || a instanceof Float64Array || a instanceof DataView)
      throw new DOMException("The provided ArrayBufferView is not an integer array.", "TypeMismatchError");
    if (a.byteLength > 65536) throw new DOMException("The ArrayBufferView's byte length exceeds 65536.", "QuotaExceededError");
    new Uint8Array(a.buffer, a.byteOffset, a.byteLength).set(new Uint8Array(host.random(a.byteLength)));
    return a;
  }
  function randomUUID() {
    var b = new Uint8Array(host.random(16));
    b[6] = (b[6] & 0x0f) | 0x40; b[8] = (b[8] & 0x3f) | 0x80;
    var h = Array.prototype.map.call(b, function (x) { return (x + 0x100).toString(16).slice(1); }).join("");
    return h.slice(0, 8) + "-" + h.slice(8, 12) + "-" + h.slice(12, 16) + "-" + h.slice(16, 20) + "-" + h.slice(20);
  }
  function bufOf(x) {
    if (isArrayBuffer(x)) return x.slice(0);
    if (ArrayBuffer.isView(x)) return x.buffer.slice(x.byteOffset, x.byteOffset + x.byteLength);
    throw new TypeError("Failed to execute on 'SubtleCrypto': not an ArrayBuffer or ArrayBufferView");
  }
  function algOf(a) {
    if (typeof a === "string") a = { name: a };
    if (!a || typeof a !== "object") throw new TypeError("Algorithm: not an object");
    var o = {};
    for (var k in a) {
      var v = a[k];
      if (k === "hash") v = typeof v === "string" ? v : v && v.name;
      else if (k === "public") v = v instanceof CryptoKey ? v[$$h] : null;
      else if (isArrayBuffer(v) || ArrayBuffer.isView(v)) v = bufOf(v);
      o[k] = v;
    }
    o.name = String(o.name);
    return o;
  }
  function CryptoKey() { throw new TypeError("Illegal constructor"); }
  var pairUses = { public: ["verify", "encrypt", "wrapKey"], private: ["sign", "decrypt", "unwrapKey", "deriveKey", "deriveBits"] };
  function makeKey(r, extractable, usages) {
    var k = Object.create(CryptoKey.prototype), alg = r.algorithm;
    if (alg.hash) alg.hash = { name: alg.hash };
    if (alg.publicExponent) alg.publicExponent = new Uint8Array(alg.publicExponent);
    usages = Array.prototype.slice.call(usages || []).map(String);
    if (pairUses[r.type]) usages = usages.filter(function (u) { return pairUses[r.type].indexOf(u) >= 0; });
    def(k, $$h, r.h);
    Object.defineProperties(k, {
      type: { value: r.type, enumerable: true },
      extractable: { value: r.type === "public" || Boolean(extractable), enumerable: true },
      algorithm: { value: alg, enumerable: true },
      usages: { value: usages, enumerable: true },
    });
    return k;
  }
  Object.defineProperty(CryptoKey.prototype, Symbol.toStringTag, { value: "CryptoKey" });
  function handle(k, use) {
    if (!(k instanceof CryptoKey)) throw new TypeError("parameter is not of type 'CryptoKey'");
    if (use && k.usages.indexOf(use) < 0) throw new DOMException("key.usages does not permit this operation", "InvalidAccessError");
    return k[$$h];
  }
  function call() {
    var r = host.subtle.apply(null, arguments);
    if (r.e === "TypeError") throw new TypeError(r.m);
    if (r.e) throw new DOMException(r.m, r.e);
    return r.v;
  }
  function later(f) { return new Promise(function (resolve) { resolve(f()); }); }
  function hmacBits(d) { return d.hash === "SHA-384" || d.hash === "SHA-512" ? 1024 : 512; }
  function SubtleCrypto() { throw new TypeError("Illegal constructor"); }
  var subtle = Object.create(SubtleCrypto.prototype);
  var subtleOps = {
    digest: function (alg, data) { return later(function () { return call("digest", algOf(alg), bufOf(data)); }); },
    generateKey: function (alg, extractable, usages) {
      return later(function () {
        var r = call("generateKey", algOf(alg));
        if (Array.isArray(r)) return { publicKey: makeKey(r[0], true, usages), privateKey: makeKey(r[1], extractable, usages) };
        return makeKey(r, extractable, usages);
      });
    },
    importKey: function (format, data, alg, extractable, usages) {
      return later(function () {
        var d = format === "jwk" ? Object.assign({}, data) : bufOf(data);
        return makeKey(call("importKey", String(format), d, algOf(alg)), extractable, usages);
      });
    },
    exportKey: function (format, key) {
      return later(function () {
        handle(key);
        if (!key.extractable) throw new DOMException("key is not extractable", "InvalidAccessError");
        var r = call("exportKey", String(format), key[$$h]);
        if (format === "jwk") { r.ext = true; r.key_ops = key.usages.slice(); }
        return r;
      });
    },
    sign: function (alg, key, data) { return later(function () { return call("sign", algOf(alg), handle(key, "sign"), bufOf(data)); }); },
    verify: function (alg, key, sig, data) { return later(function () { return call("verify", algOf(alg), handle(key, "verify"), bufOf(sig), bufOf(data)); }); },
    encrypt: function (alg, key, data) { return later(function () { return call("encrypt", algOf(alg), handle(key, "encrypt"), bufOf(data)); }); },
    decrypt: function (alg, key, data) { return later(function () { return call("decrypt", algOf(alg), handle(key, "decrypt"), bufOf(data)); }); },
    deriveBits: function (alg, key, length) {
      return later(function () { return call("deriveBits", algOf(alg), handle(key, "deriveBits"), length == null ? null : Number(length)); });
    },
    deriveKey: function (alg, key, derived, extractable, usages) {
      return later(function () {
        var d = algOf(derived);
        var bits = call("deriveBits", algOf(alg), handle(key, "deriveKey"), d.length || (/^HMAC$/i.test(d.name) ? hmacBits(d) : null));
        return makeKey(call("importKey", "raw", bits, d), extractable, usages);
      });
    },
    wrapKey: function (format, key, wrapping, alg) {
      return subtle.exportKey(format, key).then(function (r) {
        var data = format === "jwk" ? new TextEncoder().encode(JSON.stringify(r)) : r;
        return call("encrypt", algOf(alg), handle(wrapping, "wrapKey"), bufOf(data));
      });
    },
    unwrapKey: function (format, data, unwrapping, alg, keyAlg, extractable, usages) {
      return later(function () {
        var r = call("decrypt", algOf(alg), handle(unwrapping, "unwrapKey"), bufOf(data));
        if (format === "jwk") r = JSON.parse(new TextDecoder().decode(r));
        return subtle.importKey(format, r, keyAlg, extractable, usages);
      });
    },
  };
  Object.keys(subtleOps).forEach(function (k) { def(SubtleCrypto.prototype, k, subtleOps[k]); });
  function Crypto() { throw new TypeError("Illegal constructor"); }
  var cryptoObj = Object.create(Crypto.prototype);
  def(Crypto.prototype, "getRandomValues", getRandomValues);
  def(Crypto.prototype, "randomUUID", randomUUID);
  Object.defineProperty(Crypto.prototype, "subtle", { configurable: true, enumerable: true, get: function () { return subtle; } });
  def(g, "Crypto", Crypto);
  def(g, "SubtleCrypto", SubtleCrypto);
  def(g, "CryptoKey", CryptoKey);
  def(g, "crypto", cryptoObj);

  // ------------------------------------------------ BroadcastChannel --
  // To the others of its name in every window of this origin (the
  // engine's, web/zscriptports.go).
  class BroadcastChannel extends EventTarget {
    constructor(name) {
      super();
      if (arguments.length < 1) throw new TypeError("Failed to construct 'BroadcastChannel': 1 argument required, but only 0 present.");
      Object.defineProperty(this, "name", { value: String(name), enumerable: true });
      this[$$closed] = false;
      this[$$onmessage] = null;
      host.bcOpen(this, this.name);
    }
    get onmessage() { return this[$$onmessage]; }
    set onmessage(f) {
      if (this[$$onmessage]) this.removeEventListener("message", this[$$onmessage]);
      this[$$onmessage] = typeof f === "function" ? f : null;
      if (this[$$onmessage]) this.addEventListener("message", this[$$onmessage]);
    }
    postMessage(data) {
      if (this[$$closed]) throw new DOMException("Failed to execute 'postMessage' on 'BroadcastChannel': Channel is closed", "InvalidStateError");
      host.bcPost(this, this.name, data);
    }
    close() {
      if (this[$$closed]) return;
      this[$$closed] = true;
      host.bcClose(this);
    }
  }
  host.bcHook(function (c, data, origin) {
    if (!c[$$closed]) c.dispatchEvent(new MessageEvent("message", { data: data, origin: origin }));
  });
  def(g, "BroadcastChannel", BroadcastChannel);
})(this);
