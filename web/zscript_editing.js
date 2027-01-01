// Selection (the document's: one range, live, with a direction; the
// engine paints it and the caret from its copy, and tells of the user's
// selections, host.selPull), designMode, execCommand and the
// queryCommand* methods, and the editing the user does in editing hosts
// (host.setEditFn: typing, deleting, Enter, formatting keys, undo and
// redo), with beforeinput and input. The commands are the editing
// standard's (zscript_commands.js), loaded the first time one's used;
// undo and redo replay the mutations an edit made, recorded.
// Run after the interfaces, in windows.
(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!g.document || !g.Range || !g.Document) return;
  var document = g.document, DOMException = g.DOMException, MO = g.MutationObserver;
  var mkRange = document.createRange, getRoot = g.Node.prototype.getRootNode;
  function newRange() { return mkRange.call(document); }
  function root(n) { return getRoot.call(n); }
  function inDoc(n) { return getRoot.call(n, { composed: true }) === document; }
  function len(n) {
    switch (n.nodeType) {
      case 10: return 0;
      case 3: case 4: case 7: case 8: return n.data.length;
    }
    return n.childNodes.length;
  }
  function err(what, msg, name) { return new DOMException("Failed to execute '" + what + "' on 'Selection': " + msg, name); }
  function node(n, what, i) {
    if (!host.isNode(n)) throw new TypeError("Failed to execute '" + what + "' on 'Selection': parameter " + i + " is not of type 'Node'.");
    return n;
  }
  // cmp is where point a is against point b: -1 before, 0 at, 1 after.
  function cmp(an, ao, bn, bo) {
    if (root(an) !== root(bn)) return 1;
    var t = newRange();
    t.setStart(bn, bo);
    return t.comparePoint(an, ao);
  }

  // ---------------------------------------------------------- Selection --
  var sel = { range: null, back: false };
  // sync takes the user's selection, if they made one since.
  function sync() {
    var u = host.selPull();
    if (u === undefined) return;
    if (u === false) { sel.back = false; return; }
    sel.range = null; sel.back = false;
    if (!u.length) return;
    try {
      var r = newRange();
      r.setStart(u[0], u[1]); r.setEnd(u[2], u[3]);
      sel.range = r; sel.back = !!u[4];
      host.selAdopt(r);
    } catch (e) {}
  }
  function set(r, back) { sel.range = r; sel.back = !!(r && back); host.selSet(r, sel.back); }
  // across sets the selection from (a, ao) to (b, bo), in different trees:
  // its range is at the later end.
  function across(a, ao, b, bo) {
    var back = host.pointOrder(a, ao, b, bo) > 0, r = newRange();
    if (back) { var n = a, o = ao; a = b; ao = bo; b = n; bo = o; }
    r.setStart(b, bo); r.setEnd(b, bo);
    set(r, back);
    host.selCompose(a, ao, b, bo);
  }
  // ends is [start, offset, end, offset] of the selection x is the range of,
  // whichever trees they're in.
  function ends(x) { return host.selComposed() || [x.startContainer, x.startOffset, x.endContainer, x.endOffset]; }
  function empty(x) { var p = ends(x); return p[0] === p[2] && p[1] === p[3]; }
  function range0() {
    sync();
    // (a range moved out of the document is no longer the selection's)
    if (sel.range && !inDoc(sel.range.startContainer) && !(host.selComposed() && !(sel.range.collapsed && empty(sel.range)))) set(null, false);
    return sel.range;
  }

  function Selection() { throw new TypeError("Illegal constructor"); }
  var S = Selection.prototype;
  // (each works on the document's selection alone)
  function mine(name, f) {
    var w = function () { if (this !== theSelection) throw new TypeError("Illegal invocation"); return f.apply(this, arguments); };
    Object.defineProperty(w, "name", { value: name, configurable: true });
    Object.defineProperty(w, "length", { value: f.length, configurable: true });
    return w;
  }
  function acc(name, f) { Object.defineProperty(S, name, { get: mine("get " + name, f), enumerable: true, configurable: true }); }
  function method(name, f) { Object.defineProperty(S, name, { value: mine(name, f), writable: true, enumerable: true, configurable: true }); }
  acc("anchorNode", function () { var x = range0(); return x ? (sel.back ? x.endContainer : x.startContainer) : null; });
  acc("anchorOffset", function () { var x = range0(); return x ? (sel.back ? x.endOffset : x.startOffset) : 0; });
  acc("focusNode", function () { var x = range0(); return x ? (sel.back ? x.startContainer : x.endContainer) : null; });
  acc("focusOffset", function () { var x = range0(); return x ? (sel.back ? x.startOffset : x.endOffset) : 0; });
  acc("isCollapsed", function () { var x = range0(); return !x || x.collapsed; });
  acc("rangeCount", function () { return range0() ? 1 : 0; });
  acc("type", function () { var x = range0(), f = x ? host.selField() : undefined; return !x ? "None" : f !== undefined ? (f ? "Range" : "Caret") : empty(x) ? "Caret" : "Range"; });
  acc("direction", function () { var x = range0(); return !x || empty(x) ? "none" : sel.back ? "backward" : "forward"; });
  acc("baseNode", function () { return this.anchorNode; });
  acc("baseOffset", function () { return this.anchorOffset; });
  acc("extentNode", function () { return this.focusNode; });
  acc("extentOffset", function () { return this.focusOffset; });
  method("getRangeAt", function getRangeAt(i) {
    i = i >>> 0;
    var x = range0();
    if (!x || i !== 0) throw err("getRangeAt", i + " is not a valid index.", "IndexSizeError");
    return x;
  });
  method("addRange", function addRange(r) {
    if (!host.isRange(r)) throw new TypeError("Failed to execute 'addRange' on 'Selection': parameter 1 is not of type 'Range'.");
    if (range0() || !inDoc(r.startContainer)) return;
    set(r, false);
  });
  method("removeRange", function removeRange(r) {
    if (!host.isRange(r)) throw new TypeError("Failed to execute 'removeRange' on 'Selection': parameter 1 is not of type 'Range'.");
    if (r !== range0()) throw err("removeRange", "The given range isn't in document.", "NotFoundError");
    set(null, false);
  });
  function removeAllRanges() { if (range0()) set(null, false); }
  method("removeAllRanges", removeAllRanges);
  method("empty", function empty() { removeAllRanges(); });
  function collapse(n, o) {
    if (n === null) { removeAllRanges(); return; }
    node(n, "collapse", 1);
    o = o >>> 0;
    if (n.nodeType === 10) throw err("collapse", "The node provided is of type 'DocumentType'.", "InvalidNodeTypeError");
    if (o > len(n)) throw err("collapse", "There is no child at offset " + o + ".", "IndexSizeError");
    if (!inDoc(n)) return;
    var r = newRange();
    r.setStart(n, o); r.setEnd(n, o);
    set(r, false);
  }
  method("collapse", function collapse_(n, o) { if (arguments.length < 1) throw new TypeError("Failed to execute 'collapse' on 'Selection': 1 argument required, but only 0 present."); collapse(n, o); });
  method("setPosition", function setPosition(n, o) { if (arguments.length < 1) throw new TypeError("Failed to execute 'setPosition' on 'Selection': 1 argument required, but only 0 present."); collapse(n, o); });
  method("collapseToStart", function collapseToStart() {
    var x = range0();
    if (!x) throw err("collapseToStart", "There is no selection.", "InvalidStateError");
    var r = newRange(); r.setStart(x.startContainer, x.startOffset); r.collapse(true);
    set(r, false);
  });
  method("collapseToEnd", function collapseToEnd() {
    var x = range0();
    if (!x) throw err("collapseToEnd", "There is no selection.", "InvalidStateError");
    var r = newRange(); r.setStart(x.endContainer, x.endOffset); r.collapse(true);
    set(r, false);
  });
  method("extend", function extend(n, o) {
    node(n, "extend", 1);
    o = o >>> 0;
    if (!inDoc(n)) return;
    var x = range0();
    if (!x) throw err("extend", "This Selection object doesn't have any Ranges.", "InvalidStateError");
    if (n.nodeType === 10) throw err("extend", "The node provided is of type 'DocumentType'.", "InvalidNodeTypeError");
    if (o > len(n)) throw err("extend", "There is no child at offset " + o + ".", "IndexSizeError");
    var p = ends(x), an = sel.back ? p[2] : p[0], ao = sel.back ? p[3] : p[1];
    var r = newRange(), back = false;
    if (root(n) !== root(an)) { r.setStart(n, o); r.setEnd(n, o); }
    else if (cmp(an, ao, n, o) <= 0) { r.setStart(an, ao); r.setEnd(n, o); }
    else { r.setStart(n, o); r.setEnd(an, ao); back = true; }
    set(r, back);
  });
  method("setBaseAndExtent", function setBaseAndExtent(a, ao, f, fo) {
    if (arguments.length < 4) throw new TypeError("Failed to execute 'setBaseAndExtent' on 'Selection': 4 arguments required, but only " + arguments.length + " present.");
    node(a, "setBaseAndExtent", 1); node(f, "setBaseAndExtent", 3);
    ao = ao >>> 0; fo = fo >>> 0;
    if (ao > len(a)) throw err("setBaseAndExtent", "There is no child at offset " + ao + ".", "IndexSizeError");
    if (fo > len(f)) throw err("setBaseAndExtent", "There is no child at offset " + fo + ".", "IndexSizeError");
    if (a.nodeType === 10 || f.nodeType === 10) throw err("setBaseAndExtent", "The node provided is of type 'DocumentType'.", "InvalidNodeTypeError");
    if (!inDoc(a) || !inDoc(f)) return;
    if (root(a) !== root(f)) return across(a, ao, f, fo);
    var r = newRange(), back = false;
    if (cmp(a, ao, f, fo) <= 0) { r.setStart(a, ao); r.setEnd(f, fo); }
    else { r.setStart(f, fo); r.setEnd(a, ao); back = true; }
    set(r, back);
  });
  method("selectAllChildren", function selectAllChildren(n) {
    node(n, "selectAllChildren", 1);
    if (n.nodeType === 10) throw err("selectAllChildren", "The node provided is of type 'DocumentType'.", "InvalidNodeTypeError");
    if (!inDoc(n)) return;
    var r = newRange(); r.setStart(n, 0); r.setEnd(n, n.childNodes.length);
    set(r, false);
  });
  method("deleteFromDocument", function deleteFromDocument() { var x = range0(); if (x) x.deleteContents(); });
  method("containsNode", function containsNode(n, partial) {
    node(n, "containsNode", 1);
    var x = range0();
    var p = x && host.selComposed(), up = n.parentNode;
    if (p && up) { // (across trees)
      var i = Array.prototype.indexOf.call(up.childNodes, n);
      return host.pointOrder(p[0], p[1], up, partial ? i + 1 : i) <= 0 && host.pointOrder(p[2], p[3], up, partial ? i : i + 1) >= 0;
    }
    if (!x || root(n) !== root(x.startContainer)) return false;
    var L = len(n);
    if (partial) return cmp(x.startContainer, x.startOffset, n, L) <= 0 && cmp(x.endContainer, x.endOffset, n, 0) >= 0;
    return cmp(x.startContainer, x.startOffset, n, 0) <= 0 && cmp(x.endContainer, x.endOffset, n, L) >= 0;
  });
  var granularities = { character: 1, word: 1, sentence: 1, line: 1, paragraph: 1, lineboundary: 1,
    sentenceboundary: 1, paragraphboundary: 1, documentboundary: 1 };
  method("modify", function modify(alter, direction, granularity) {
    alter = String(alter).toLowerCase(); direction = String(direction).toLowerCase(); granularity = String(granularity).toLowerCase();
    if (alter !== "move" && alter !== "extend") return;
    if (direction !== "forward" && direction !== "backward" && direction !== "left" && direction !== "right") return;
    if (!granularities[granularity] || !range0()) return;
    var fwd = direction === "forward" || direction === "right";
    if (direction === "left" || direction === "right") { // (in a block written right to left, right is back)
      var f = this.focusNode, el = f && (f.nodeType === 1 ? f : f.parentElement);
      for (var up; el && /^(inline|contents)$/.test(g.getComputedStyle(el).display) && (up = el.parentElement);) el = up;
      if (el && g.getComputedStyle(el).direction === "rtl") fwd = !fwd;
    }
    host.selModify(alter === "extend", fwd, granularity);
  });
  method("getComposedRanges", function getComposedRanges() {
    var o = arguments[0], known = [], what = "Failed to execute 'getComposedRanges' on 'Selection': ";
    if (o !== undefined && o !== null) {
      if (typeof o !== "object" && typeof o !== "function") throw new TypeError(what + "The provided value is not of type 'GetComposedRangesOptions'.");
      var l = o.shadowRoots;
      what += "Failed to read the 'shadowRoots' property from 'GetComposedRangesOptions': ";
      if (l !== undefined) {
        if (l === null || typeof l !== "object" && typeof l !== "function" || typeof l[Symbol.iterator] !== "function") throw new TypeError(what + "The provided value cannot be converted to a sequence.");
        known = Array.from(l);
        known.forEach(function (s) { if (!(s instanceof g.ShadowRoot)) throw new TypeError(what + "Failed to convert value to 'ShadowRoot'."); });
      }
    }
    var x = range0();
    if (!x) return [];
    var p = ends(x);
    // (a tree's told of if it's one of those known, or around one)
    function told(r) {
      return known.some(function (s) {
        for (; s && s !== r; s = s.host && root(s.host));
        return !!s;
      });
    }
    function out(n, o, after) {
      for (var r = root(n); r !== document && r.host && !told(r); r = root(n)) {
        var h = r.host;
        n = h.parentNode;
        if (!n) break;
        o = Array.prototype.indexOf.call(n.childNodes, h) + after;
      }
      return [n, o];
    }
    var a = out(p[0], p[1], 0), b = out(p[2], p[3], 1);
    return [new g.StaticRange({ startContainer: a[0], startOffset: a[1], endContainer: b[0], endOffset: b[1] })];
  });
  method("toString", function toString() { var x = range0(), f = x ? host.selField() : undefined; return f !== undefined ? f : x ? host.selText(x) : ""; });
  Object.defineProperty(g, "Selection", { value: Selection, writable: true, configurable: true });
  Object.defineProperty(Selection, "prototype", { writable: false });
  var theSelection = Object.create(S);
  function getSelection() { return theSelection; }
  Object.defineProperty(g, "getSelection", { value: getSelection, writable: true, enumerable: true, configurable: true });
  var DP = g.Document.prototype;
  function docMethod(name, f) { Object.defineProperty(DP, name, { value: f, writable: true, enumerable: true, configurable: true }); }
  docMethod("getSelection", function getSelection() { return this === document ? theSelection : null; });

  // --------------------------------------------------------- designMode --
  Object.defineProperty(DP, "designMode", {
    get: function () { return host.designMode(this) ? "on" : "off"; },
    set: function (v) {
      v = String(v).toLowerCase();
      if (v === "on" && !host.designMode(this)) {
        host.designMode(this, true);
        if (this === document) { var r = newRange(); r.setStart(document, 0); set(r, false); }
      } else if (v === "off") host.designMode(this, false);
    }, enumerable: true, configurable: true });

  // ---------------------------------------------------------- commands --
  var cmds = null;
  function commands() {
    if (!cmds) {
      var box = { getSelection: getSelection, charUnits: host.charUnits };
      g.__host = box;
      try { host.loadCommands(); } finally { delete g.__host; }
      cmds = box.api;
    }
    return cmds;
  }
  // What execCommand's input event's inputType is, by command.
  var inputTypes = { bold: "formatBold", italic: "formatItalic", underline: "formatUnderline", strikethrough: "formatStrikeThrough",
    superscript: "formatSuperscript", subscript: "formatSubscript", justifycenter: "formatJustifyCenter",
    justifyfull: "formatJustifyFull", justifyleft: "formatJustifyLeft", justifyright: "formatJustifyRight",
    indent: "formatIndent", outdent: "formatOutdent", removeformat: "formatRemove", createlink: "insertLink",
    "delete": "deleteContentBackward", forwarddelete: "deleteContentForward", inserttext: "insertText",
    insertparagraph: "insertParagraph", insertlinebreak: "insertLineBreak", insertorderedlist: "insertOrderedList",
    insertunorderedlist: "insertUnorderedList", inserthorizontalrule: "insertHorizontalRule", undo: "historyUndo", redo: "historyRedo" };
  var dataOf = { inserttext: true, createlink: true }; // (colours and fonts are told of with no type and no data, as in Chrome)
  var misc = { copy: true, cut: true, paste: true, defaultparagraphseparator: true, selectall: true, stylewithcss: true, usecss: true, redo: true, undo: true };

  // The undo history: each edit's mutations, and the selection before
  // and after it.
  var undos = [], redos = [];
  function selNow() { var x = range0(); return x ? [x.startContainer, x.startOffset, x.endContainer, x.endOffset, sel.back] : null; }
  function selTo(s) {
    if (!s) { set(null, false); return; }
    try { var r = newRange(); r.setStart(s[0], s[1]); r.setEnd(s[2], s[3]); set(r, s[4]); } catch (e) {}
  }
  function recorded(target, f) {
    var mo = new MO(function () {}), before = selNow(), recs, ret;
    mo.observe(target, { subtree: true, childList: true, characterData: true, characterDataOldValue: true, attributes: true, attributeOldValue: true });
    try { ret = f(); } finally { recs = mo.takeRecords(); mo.disconnect(); }
    if (recs.length) { undos.push({ recs: recs, before: before, after: selNow() }); redos = []; if (undos.length > 200) undos.shift(); }
    return ret;
  }
  function apply(rec, undo) {
    var t = rec.target;
    switch (rec.type) {
      case "characterData":
        if (undo) { rec.newValue = t.data; t.data = rec.oldValue; } else t.data = rec.newValue;
        return;
      case "attributes":
        var ns = rec.attributeNamespace, name = rec.attributeName;
        var v = undo ? rec.oldValue : rec.newValue;
        if (undo) rec.newValue = ns === null ? t.getAttribute(name) : t.getAttributeNS(ns, name);
        if (v === null) { if (ns === null) t.removeAttribute(name); else t.removeAttributeNS(ns, name); }
        else if (ns === null) t.setAttribute(name, v);
        else t.setAttributeNS(ns, name, v);
        return;
    }
    var out = undo ? rec.addedNodes : rec.removedNodes, back = undo ? rec.removedNodes : rec.addedNodes, i;
    for (i = 0; i < out.length; i++) if (out[i].parentNode === t) t.removeChild(out[i]);
    var ref = rec.nextSibling && rec.nextSibling.parentNode === t ? rec.nextSibling : null;
    for (i = 0; i < back.length; i++) t.insertBefore(back[i], ref);
  }
  function undo() {
    var u = undos.pop(); if (!u) return false;
    for (var i = u.recs.length - 1; i >= 0; i--) apply(u.recs[i], true);
    redos.push(u); selTo(u.before);
    return true;
  }
  function redo() {
    var u = redos.pop(); if (!u) return false;
    for (var i = 0; i < u.recs.length; i++) apply(u.recs[i], false);
    undos.push(u); selTo(u.after);
    return true;
  }
  // affected is the editing host the active range is in (the innermost
  // that has both its ends), or null.
  function affected() {
    var x = range0(); if (!x) return null;
    var h = host.editingHost(x.startContainer);
    while (h && !h.contains(x.endContainer)) h = h.parentNode && host.editingHost(h.parentNode);
    return h;
  }
  // outer is the outermost editing host h is in: what's told of the edits.
  function outer(h) {
    for (var p; h.nodeType === 1 && (p = h.parentElement) && p.isContentEditable;) h = p;
    return h;
  }
  function checkDoc(d, what) {
    if (!(d instanceof g.Document) || d.contentType !== "text/html" && d !== document) {
      throw new DOMException("Failed to execute '" + what + "' on 'Document': " + what + " is only supported on HTML documents.", "InvalidStateError");
    }
  }
  // In a plaintext-only host, only commands that edit text work (and
  // insertHTML inserts its text).
  var plainOK = { inserttext: true, "delete": true, forwarddelete: true, insertparagraph: true, insertlinebreak: true,
    inserthtml: true, selectall: true, copy: true, cut: true, paste: true, defaultparagraphseparator: true,
    stylewithcss: true, usecss: true };
  // plain says h is a plaintext-only host (outermost: one in what's
  // editable, or in design mode, edits as that does).
  function plain(h) {
    if (!h || h.getAttribute("contenteditable") === null || String(h.getAttribute("contenteditable")).toLowerCase() !== "plaintext-only") return false;
    var p = h.parentElement;
    return !(p && p.isContentEditable) && !host.designMode(h);
  }
  function textOf(html) {
    var t = document.createElement("template");
    t.innerHTML = html;
    var c = t.content;
    Array.prototype.slice.call(c.querySelectorAll("script, style, noscript, noframes, template")).forEach(function (x) { x.remove(); });
    return c.textContent;
  }
  // ------------------------------------------- commands in text fields --
  // (As Chrome has them: they edit the focused field's text, with an input
  // event but no beforeinput.)
  var fieldTypes = { text: true, search: true, url: true, tel: true, password: true, email: true, number: true };
  var fieldEdits = { "delete": true, forwarddelete: true, inserttext: true, inserthtml: true, insertparagraph: true, insertlinebreak: true };
  function get(n, k) {
    for (var p = Object.getPrototypeOf(n); p; p = Object.getPrototypeOf(p)) {
      var d = Object.getOwnPropertyDescriptor(p, k);
      if (d) return d.get ? d.get.call(n) : d.value;
    }
  }
  // field is the focused text field, or null.
  function field() {
    var a = document.activeElement;
    while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement;
    if (!a || get(a, "namespaceURI") !== "http://www.w3.org/1999/xhtml") return null;
    var l = get(a, "localName");
    return (l === "textarea" || l === "input" && fieldTypes[get(a, "type")]) && !get(a, "disabled") ? a : null;
  }
  // Each field's undo history: steps of its state before and after. One
  // the page has since set the value of has none.
  var histories = new WeakMap();
  function history(f, now) {
    var h = histories.get(f);
    if (!h) histories.set(f, h = { undos: [], redos: [], value: now[0], sets: now[3] });
    if (h.value !== now[0] || h.sets !== now[3]) { h.undos = []; h.redos = []; h.value = now[0]; h.sets = now[3]; }
    return h;
  }
  function put(f, h, s) { host.editField(f, s[0], s[1], s[2]); s = host.fieldState(f); h.value = s[0]; h.sets = s[3]; }
  function fieldEnabled(f, x) {
    var ro = get(f, "readOnly"), s = host.fieldState(f);
    if (x === "copy" || x === "cut") return host.clipAllowed() && s[1] !== s[2] && get(f, "type") !== "password" && !(ro && x === "cut");
    if (x === "undo" || x === "redo") return !ro && history(f, s)[x + "s"].length > 0;
    return !!fieldEdits[x] && !ro && host.fieldShown(f) || x === "selectall" || x === "stylewithcss" || x === "usecss" || x === "defaultparagraphseparator";
  }
  // edit puts text in place of what's from a to b in f.
  function edit(f, a, b, text, kind, inputType, data) {
    var was = host.fieldState(f), h = history(f, was), s = [was[0].slice(0, a) + text + was[0].slice(b), a + text.length, a + text.length];
    if (s[0] === was[0]) return;
    var last = h.undos[h.undos.length - 1];
    if (last && last.kind === kind && !h.redos.length && last.after[1] === was[1] && last.after[2] === was[2]) last.after = s;
    else {
      h.undos.push({ kind: kind, before: was, after: s });
      if (h.undos.length > 200) h.undos.shift();
    }
    h.redos = [];
    put(f, h, s);
    host.fireInput(f, "input", inputType, data, false);
  }
  function fieldCommand(f, x, value) {
    var s = host.fieldState(f), v = s[0], a = s[1], b = s[2], area = get(f, "localName") === "textarea";
    switch (x) {
      case "undo": case "redo":
        var h = history(f, s), u = h[x + "s"].pop();
        h[x === "undo" ? "redos" : "undos"].push(u);
        put(f, h, x === "undo" ? u.before : u.after);
        host.fireInput(f, "input", inputTypes[x], null, false);
        return true;
      case "selectall":
        host.editField(f, v, 0, v.length);
        return true;
      case "delete":
        if (a === b && a > 0) a -= host.charUnits(v, a, false);
        edit(f, a, b, "", "delete", inputTypes[x], null);
        return true;
      case "forwarddelete":
        if (a === b && b < v.length) b += host.charUnits(v, b, true);
        edit(f, a, b, "", "forward", inputTypes[x], null);
        return true;
      case "insertparagraph": case "insertlinebreak":
        if (area) type("\n", inputTypes[x], null);
        return true;
    }
    if (x === "inserthtml") value = textOf(value);
    value = value.replace(/\r\n?/g, "\n");
    if (get(f, "type") === "number") {
      value = value.replace(/[^0-9.eE+-]/g, "");
      if (!value) return true;
    }
    if (!area) type(value.replace(/\n/g, " "), "insertText", true);
    else if (x === "inserthtml") type(value, "", null);
    else value.split("\n").forEach(function (line, i) {
      if (i) type("\n", "insertText", null);
      if (line || !i && value === "") type(line, "insertText", true);
    });
    return true;
    function type(text, inputType, data) {
      var s = host.fieldState(f), max = get(f, "maxLength");
      if (max >= 0 && get(f, "type") !== "number") text = text.slice(0, Math.max(0, max - (s[0].length - (s[2] - s[1])))).replace(/[\ud800-\udbff]$/, "");
      edit(f, s[1], s[2], text, "type", inputType, data ? text : null);
    }
  }
  // copyOrCut does copy or cut (kind) for a script, if the user has just
  // pressed something: the event first, then what's selected (or what the
  // page put in the event instead) goes on the clipboard.
  function copyOrCut(kind) {
    if (!host.clipAllowed()) return false;
    var f = field(), h = null, x = null, target, text;
    if (f) {
      if (get(f, "type") === "password") return true;
      var s = host.fieldState(f);
      target = f; text = s[0].slice(s[1], s[2]);
    } else {
      x = range0(); h = affected();
      var n = x && x.startContainer;
      target = h || n && (n.nodeType === 1 ? n : n.parentNode) || document.activeElement || document.body || document.documentElement;
      text = x ? host.selText(x) : "";
    }
    var dt = DT ? new DT() : null;
    if (!host.fireClipboard(target, kind, dt)) {
      var own = given(dt);
      if (own) host.clipPut(own);
      return true;
    }
    if (text === "" && !(x && !x.collapsed && !f)) return true;
    var styled = f ? "" : copyHTML(x);
    if (text === "" && !styled) return true;
    host.clipPut(styled ? [["text/plain", text], ["text/html", styled]] : [["text/plain", text]]);
    if (kind === "copy") return true;
    if (f) {
      if (!get(f, "readOnly")) { s = host.fieldState(f); edit(f, s[1], s[2], "", "cut", "deleteByCut", null); }
    } else if (h && !x.collapsed) {
      executing++;
      try { var ok = recorded(h, function () { return commands().exec("delete", false, ""); }); } finally { executing--; }
      if (ok) host.fireInput(outer(h), "input", "deleteByCut", null, false);
    }
    return true;
  }
  // given is the strings a page put in dt, [type, string] each (null:
  // none).
  function given(dt) {
    var out = [];
    if (dt) dt.types.forEach(function (t) { if (t !== "Files") out.push([t, dt.getData(t)]); });
    return out.length ? out : null;
  }
  // copyHTML is what's in range x as HTML for other pages and programs,
  // as Chrome's: what's shown of it, addresses whole, with the styles it
  // has from where it is written on it.
  var carried1 = ["color", "font-family", "font-size", "font-style", "font-variant-ligatures", "font-variant-caps", "font-weight", "letter-spacing",
    "orphans", "text-align", "text-indent", "text-transform", "widows", "word-spacing", "-webkit-text-stroke-width", "white-space"];
  var noLines = "text-decoration-thickness: initial; text-decoration-style: initial; text-decoration-color: initial;";
  var clear = "rgba(0, 0, 0, 0)";
  function tagged(l) { var o = Object.create(null); l.split(" ").forEach(function (k) { o[k] = true; }); return o; }
  var unsaid = tagged("script style noscript template title meta link base head"), inputs = tagged("input button select textarea");
  var wrapsIn = tagged("b strong i em u s strike del ins code kbd samp tt var cite a sub sup small font mark h1 h2 h3 h4 h5 h6 pre");
  var wrapsAll = tagged("ul ol dl table tbody thead tfoot tr");
  // plainly says whether tag k gives itself p, v by itself.
  function plainly(k, p, v) {
    switch (p) {
    case "font-weight": return v === "700" && /^(b|strong|th|h[1-6])$/.test(k);
    case "font-style": return v === "italic" && /^(i|em|cite|var|dfn|address)$/.test(k);
    case "font-family": return v === "monospace" && /^(pre|code|kbd|samp|tt)$/.test(k);
    case "font-size": return /^(small|sub|sup|pre|code|kbd|samp|tt)$/.test(k);
    case "white-space": return v === "pre" && k === "pre";
    case "text-indent": return k === "table";
    case "color": return k === "a" && (v === "rgb(0, 0, 238)" || v === "rgb(85, 26, 139)");
    }
    return false;
  }
  function copyHTML(x) {
    if (!x || x.collapsed) return "";
    var inert = document.implementation.createHTMLDocument(""), box = inert.createElement("div"), count = 0;
    var n = x.commonAncestorContainer;
    if (n.nodeType !== 1) n = n.parentElement;
    if (!n) return "";
    var top = null, edge = host.editingHost(n);
    for (var a = n; a && a !== edge && a !== document.body && a !== document.documentElement; a = a.parentElement)
      if (wrapsIn[a.localName] || wrapsAll[a.localName] && (a === n || top && wrapsAll[top.localName] && top.parentElement === a)) top = a;
    function style(el) { return g.getComputedStyle(el); }
    function ground(el) { // what's painted behind it
      for (; el; el = el.parentElement) { var c = style(el).backgroundColor; if (c !== clear) return c; }
      return "";
    }
    function whole(from, skip) { // all it has, from where it is
      var s = style(from), b = ground(from), out = "";
      carried1.forEach(function (p) { var v = s.getPropertyValue(p); if (v !== "" && !(skip && plainly(skip, p, v))) out += p + ": " + v + "; "; });
      if (b) out += "background-color: " + b + "; ";
      return out + (skip === "a" ? "" : noLines);
    }
    function blocky(e) { return e && e.nodeType === 1 && !/^(inline|none|contents)/.test(style(e).display); }
    var startIn = x.startContainer, endIn = x.endContainer;
    // kids calls f(child, lo, hi) for p's children in the range: lo says
    // the range starts in p (then in the child), hi that it ends there.
    function kids(p, lo, hi, f) {
      function holder(c) { while (c.parentNode !== p) c = c.parentNode; return c; }
      var c = !lo ? p.firstChild : startIn === p ? p.childNodes[x.startOffset] : holder(startIn);
      var last = !hi ? p.lastChild : endIn === p ? p.childNodes[x.endOffset - 1] : holder(endIn);
      if (!c || !last) return;
      lo = lo && startIn !== p;
      hi = hi && endIn !== p;
      for (; c; c = c.nextSibling, lo = false) {
        f(c, lo, hi && c === last);
        if (c === last) break;
      }
    }
    function copy(src, outer, lo, hi) {
      if (src.nodeType === 3) {
        var t = src.data;
        t = t.slice(lo ? x.startOffset : 0, hi ? x.endOffset : t.length);
        if (t === "" || !/[^ \t\r\n\f]/.test(t) && (blocky(src.previousSibling) || blocky(src.nextSibling) || /^(table|flex|grid|inline-flex|inline-grid)/.test(style(src.parentElement).display)) && !/^(pre|break-spaces)/.test(style(src.parentElement).whiteSpace)) return null;
        t = inert.createTextNode(t);
        if (!outer) return t;
        var span = inert.createElement("span");
        span.setAttribute("style", whole(src.parentElement, "") + " display: inline !important; float: none;");
        span.append(t);
        return span;
      }
      if (src.nodeType !== 1 || unsaid[src.localName]) return null;
      var s = style(src), k = src.localName;
      if (s.display === "none") return null;
      var el = inert.importNode(src, false);
      count++;
      ["href", "src"].forEach(function (p) {
        if (src.hasAttribute(p) && typeof src[p] === "string" && src[p] !== "" && g.location.protocol !== "file:") el.setAttribute(p, src[p]);
      });
      if (!inputs[k] && src.namespaceURI === "http://www.w3.org/1999/xhtml") {
        var add = "";
        if (outer) add = whole(src, k);
        else if (count < 3000 && src.parentElement) {
          var up = style(src.parentElement);
          carried1.concat("background-color").forEach(function (p) {
            var v = s.getPropertyValue(p);
            if (v !== up.getPropertyValue(p) && !(p === "background-color" && v === clear) && !plainly(k, p, v) && src.style.getPropertyValue(p) === "") add += (add ? " " : "") + p + ": " + v + ";";
          });
        }
        var had = src.getAttribute("style");
        if (add) el.setAttribute("style", had ? had.replace(/;?\s*$/, "; ") + add : add);
      }
      kids(src, lo, hi, function (c, lo, hi) { var d = copy(c, false, lo, hi); if (d) el.append(d); });
      if (!el.firstChild && src.firstChild && (lo || hi)) return null;
      return el;
    }
    function add(c, lo, hi) { var d = copy(c, true, lo, hi); if (d) box.append(d); }
    if (top) add(top, true, true);
    else if (startIn.nodeType !== 1 && startIn === endIn) add(startIn, true, true);
    else kids(n, true, true, add);
    return box.innerHTML;
  }
  var executing = 0;
  docMethod("execCommand", function execCommand(command, showUI, value) {
    if (arguments.length < 1) throw new TypeError("Failed to execute 'execCommand' on 'Document': 1 argument required, but only 0 present.");
    checkDoc(this, "execCommand");
    command = String(command).toLowerCase();
    if (value === undefined) value = "";
    value = command === "inserthtml" ? host.trustedText("TrustedHTML", value, "Document execCommand", "execute 'execCommand' on 'Document'") : String(value);
    if (this !== document || executing > 4) return false;
    if (command !== "copy" && host.ecNow()) return false; // (its page does the editing)
    var c = commands(), f = command === "copy" || command === "cut" ? null : field();
    if (command === "copy" || command === "cut" || f && !setting[command]) {
      if (f && !fieldEnabled(f, command)) return false;
      executing++;
      try { return f ? fieldCommand(f, command, value) : copyOrCut(command); } finally { executing--; }
    }
    if (command === "undo" || command === "redo") {
      var h0 = affected();
      if (!h0 || !(command === "undo" ? undos : redos).length) return false;
      var done = command === "undo" ? undo() : redo();
      if (done) host.fireInput(outer(h0), "input", inputTypes[command], null, false);
      return done;
    }
    if (!c.supported(command) || !able(c, command)) return false;
    if (command === "selectall" && !host.selectStart(affected() || document.body || document.documentElement)) return true;
    var h = misc[command] ? null : affected();
    if (plain(affected())) {
      if (!plainOK[command]) return false;
      if (command === "inserthtml") { command = "inserttext"; value = textOf(value); }
    }
    var ok, quiet = bare() && /^(bold|italic|underline|strikethrough|subscript|superscript|(fore|back|hilite)color|font(name|size))$/.test(command); // (what's typed next will have it)
    executing++;
    if (command === "inserthtml") host.trustPass(value);
    try {
      ok = h ? recorded(h, function () { return c.exec(command, !!showUI, value); }) : c.exec(command, !!showUI, value);
    } finally { executing--; host.trustPass(); }
    if (quiet) return ok;
    if (ok && h) host.fireInput(outer(h), "input", inputTypes[command] || "", dataOf[command] ? value : null, false);
    return ok;
  });
  function bare() { var x = range0(); return !x || x.collapsed; }
  // able is a command's being enabled: with a caret there's no formatting or
  // link to take off.
  function able(c, x) { return c.enabled(x) && !((x === "removeformat" || x === "unlink") && bare()); }
  var setting = { stylewithcss: true, usecss: true, defaultparagraphseparator: true }; // (what's no edit)
  function query(name, f, none) {
    docMethod(name, { [name]: function (command) {
      if (arguments.length < 1) throw new TypeError("Failed to execute '" + name + "' on 'Document': 1 argument required, but only 0 present.");
      checkDoc(this, name);
      command = String(command).toLowerCase();
      if (this !== document) return none;
      if (command !== "copy" && name !== "queryCommandSupported" && (host.ecNow() || host.ecAt(range0() && range0().startContainer))) return none;
      var clip = command === "copy" || command === "cut", at = field();
      if (clip && name === "queryCommandSupported") return true;
      if (at && !setting[command] && name !== "queryCommandSupported") return name === "queryCommandEnabled" ? fieldEnabled(at, command) : none;
      if (clip) {
        var x = range0();
        return name === "queryCommandEnabled" ? host.clipAllowed() && !!x && !x.collapsed && (command === "copy" || !!affected()) : none;
      }
      if (command === "undo" || command === "redo") {
        if (name === "queryCommandSupported") return true;
        if (name === "queryCommandEnabled") return !!affected() && (command === "undo" ? undos : redos).length > 0;
        return none;
      }
      return f(commands(), command);
    } }[name]);
  }
  query("queryCommandEnabled", function (c, x) { return c.supported(x) && able(c, x) && (plainOK[x] || !plain(affected())); }, false);
  query("queryCommandIndeterm", function (c, x) { return c.supported(x) && !/color$|^font/.test(x) && c.indeterm(x); }, false);
  query("queryCommandState", function (c, x) { return c.supported(x) && c.state(x); }, false);
  query("queryCommandSupported", function (c, x) { return c.supported(x); }, false);
  var toggles = { bold: true, italic: true, underline: true, strikethrough: true, subscript: true, superscript: true };
  query("queryCommandValue", function (c, x) { if (!c.supported(x)) return "";
    return toggles[x] ? String(c.state(x)) : String(c.value(x)); }, "");

  // -------------------------------------------- the user's own editing --
  var userCommands = { insertFromPaste: "inserttext", insertFromDrop: "inserttext", deleteByCut: "delete", deleteByDrag: "delete", insertText: "inserttext", insertParagraph: "insertparagraph", insertLineBreak: "insertlinebreak",
    deleteContentBackward: "delete", deleteContentForward: "forwarddelete", deleteWordBackward: "delete",
    deleteWordForward: "forwarddelete", formatBold: "bold", formatItalic: "italic", formatUnderline: "underline" };
  host.setEditFn(editFn);
  // targets is what gives an edit's target ranges, asked for: what's
  // selected, or what a deletion takes.
  var StaticRange = g.StaticRange;
  // inText moves a range's ends, where they're between nodes, to the text
  // that's first and last in it.
  function inText(r) {
    function first(n) { while (n && n.nodeType === 1 && n.firstChild) n = n.firstChild; return n; }
    function last(n) { while (n && n.nodeType === 1 && n.lastChild) n = n.lastChild; return n; }
    var a = r[0].nodeType === 1 && first(r[0].childNodes[r[1]]), b = r[2].nodeType === 1 && r[3] > 0 && last(r[2].childNodes[r[3] - 1]);
    r = r.slice();
    if (a && a.nodeType === 3) { r[0] = a; r[1] = 0; }
    if (b && b.nodeType === 3) { r[2] = b; r[3] = b.data.length; }
    return r;
  }
  function targets(inputType) {
    var x = range0();
    if (!x) return null;
    var x0 = x.collapsed, at = [x.startContainer, x.startOffset, x.endContainer, x.endOffset], m = x.collapsed && /^delete(Content|Word)(Backward|Forward)$/.exec(inputType);
    return function () {
      var r = m && host.selAhead(m[1] === "Word" ? "word" : "character", m[2] === "Forward", at[0], at[1]) || at;
      if (m && m[1] === "Content" && m[2] === "Backward" && r[2].nodeType === 3 && r[0] === r[2]) {
        r[1] = Math.max(r[1], r[3] - host.charUnits(r[2].data, r[3], false));
      }
      if (!x0) r = inText(r);
      return [new StaticRange({ startContainer: r[0], startOffset: r[1], endContainer: r[2], endOffset: r[3] })];
    };
  }
  // lined is text as it's pasted in an editor, when it has more than one
  // line, or spaces that wouldn't show: HTML, its lines each a paragraph of
  // the caret's kind ("": it's just typed).
  function lined(text) {
    text = text.replace(/\r\n?/g, "\n");
    var x = range0(), at = x && x.startContainer;
    if (!at || !/[\n\t]|  |^ | $/.test(text)) return "";
    var el = at.nodeType === 1 ? at : at.parentElement, kept = /^(pre|break-spaces)/.test(g.getComputedStyle(el).whiteSpace);
    function esc(s) {
      s = s.replace(/&/g, "&amp;").replace(/</g, "&lt;");
      if (kept) return s;
      return s.replace(/^ | $/g, "&nbsp;").replace(/  /g, "&nbsp; ").replace(/\t+/g, '<span style="white-space: pre;">$&</span>');
    }
    if (text.indexOf("\n") < 0) return kept ? "" : esc(text);
    var edge = host.editingHost(el), block = el, styled = false;
    for (; block !== edge && /^inline/.test(g.getComputedStyle(block).display); block = block.parentElement) styled = true;
    var lines = text.split("\n").map(esc), k = block === edge ? "div" : block.localName;
    if (styled || kept && k === "pre") return lines.join(kept && k === "pre" ? "\n" : "<br>");
    if (!/^(p|li|h[1-6])$/.test(k)) k = "div";
    lines = lines.map(function (l) { return "<" + k + ">" + (l || "<br>") + "</" + k + ">"; }).join("");
    return k === "li" ? "<ul>" + lines + "</ul>" : lines;
  }
  function editFn(inputType, data, html, from) {
    var h = affected();
    if (!h) return;
    var t = outer(h), sel0 = range0();
    if (sel0 && !sel0.collapsed) inputType = inputType.replace(/^deleteWord/, "deleteContent");
    var hasData = inputType === "insertText" || inputType === "insertFromPaste" || inputType === "insertFromDrop";
    if (inputType === "historyUndo" || inputType === "historyRedo") {
      if (!host.fireInput(t, "beforeinput", inputType, null, true)) return;
      // (told of even when there's nothing to undo)
      if (inputType === "historyUndo") undo(); else redo();
      host.fireInput(t, "input", inputType, null, false);
      return;
    }
    // (What's put in an editor may be more than text: the event has it as
    // a DataTransfer.)
    var dt = null;
    if (DT && inputType.startsWith("insertFrom") && !plain(h)) {
      dt = from;
      if (!dt) { dt = new DT(); dt.setData("text/plain", data); if (html) dt.setData("text/html", html); }
    }
    var told = hasData && !dt ? data : null;
    if (!host.fireInput(t, "beforeinput", inputType, told, true, dt, targets(inputType))) return;
    if (/^insert(Text|Paragraph|LineBreak|FromPaste)$/.test(inputType) && !host.fireText(t, hasData ? told || "" : "\n")) return;
    if (!h.isConnected || host.editingHost(h) !== h && !h.isContentEditable) return;
    var c = commands(), cmd = userCommands[inputType];
    if (!cmd) return;
    var ok, before = selNow(), undoable = undos[undos.length - 1];
    if (inputType === "insertFromPaste") { // (formatted, without its scripts; nothing if it's only files)
      var clean = html && !plain(h) ? host.cleanHTML(html) : "";
      if (clean) { cmd = "inserthtml"; data = clean; }
      else if (data === "") return;
      else if (!plain(h) && (clean = lined(data))) { cmd = "inserthtml"; data = clean; }
    }
    executing++;
    try {
      ok = recorded(h, function () {
        var x = range0();
        if (/^deleteWord/.test(inputType) && x && x.collapsed) {
          // (the word that way, if there's one in the line; else as a character)
          host.selModify(true, inputType === "deleteWordForward", "word");
          x = range0();
          if (!x || c.blockOf(x.startContainer) !== c.blockOf(x.endContainer)) document.getSelection().collapse(before[0], before[1]);
        }
        if (cmd === "inserthtml") host.trustPass(data);
        return c.exec(cmd, false, hasData ? data : "");
      });
    } finally { executing--; }
    if (ok && /^delete/.test(inputType) && h.textContent && undos[undos.length - 1] === undoable) return; // (nothing to delete)
    if (ok) host.fireInput(t, "input", inputType, told, false, dt);
  }

  // ---------------------------------------------------------- composing --
  // What an input method's writing (null: nothing): who's told of it, the
  // text, where it is (a live range), and its place in the undo history,
  // all of it one edit. As Chrome's: it can't be cancelled, a page that
  // takes the text away ends it without a word, and moving the selection
  // doesn't.
  var comp = null;
  function compLive() { return comp && comp.range && !comp.range.collapsed && inDoc(comp.range.startContainer); }
  function compDrop() { comp = null; host.composing(false, null); }
  function compose(text, at, last) {
    var h = affected();
    if (comp && (!h || !compLive())) compDrop();
    if (!h) return;
    if (!comp) {
      if (!text) return;
      comp = { to: outer(h), text: "", range: null, hist: null };
      host.composing(true, null);
      host.fireComp(comp.to, "compositionstart", String(theSelection));
      h = affected();
      if (!comp || !h) return;
    } else set(comp.range.cloneRange(), false);
    var c = comp;
    host.fireComp(c.to, "compositionupdate", text);
    if (comp !== c || !affected()) return;
    host.fireInput(c.to, "beforeinput", "insertCompositionText", text, false, null, targets(""), true);
    if (last && text) host.fireText(c.to, text);
    if (comp !== c || !(h = affected())) return;
    var api = commands(), x = range0(), was = undos.length ? undos[undos.length - 1] : null;
    executing++;
    try {
      if (text || !x.collapsed) recorded(h, function () { return api.exec(text ? "inserttext" : "delete", false, text); });
    } finally { executing--; }
    var now = undos[undos.length - 1];
    if (now && now !== was) {
      if (c.hist && c.hist === was) { undos.pop(); was.recs = was.recs.concat(now.recs); was.after = now.after; }
      else c.hist = now;
    }
    x = range0();
    c.range = null;
    var told = text || c.text;
    c.text = text;
    if (text && x && x.startContainer.nodeType === 3 && x.startOffset >= text.length) {
      var n = x.startContainer, a = x.startOffset - text.length;
      c.range = newRange();
      c.range.setStart(n, a); c.range.setEnd(n, a + text.length);
      if (!last && at < text.length) { x = newRange(); x.setStart(n, a + at); set(x, false); }
    }
    last = last || !text;
    host.composing(!last, last ? null : c.range);
    host.fireInput(c.to, "input", "insertCompositionText", told, false, null, null, true);
    if (last && comp === c) { comp = null; host.fireComp(c.to, "compositionend", text); }
  }
  // (before and after: how much round the caret is taken away first)
  host.setComposeFn(0, function (before, after, commit, text, at) {
    var x = range0(), n = x && x.startContainer;
    if ((before || after) && n && n.nodeType === 3 && x.endContainer === n) {
      theSelection.setBaseAndExtent(n, Math.max(0, x.startOffset - before), n, Math.min(n.data.length, x.endOffset + after));
      editFn("deleteContentBackward", "");
    }
    if (commit) { if (compLive()) compose(commit, 0, true); else editFn("insertText", commit); }
    if (text || comp && !commit) compose(text, at, false);
  }, function () {
    if (!comp) return;
    var c = comp, live = compLive();
    compDrop();
    if (live) host.fireComp(c.to, "compositionend", c.text);
  });

  // The clipboard's events, as the user copies, cuts and pastes: copy,
  // cut or paste is fired (with a DataTransfer: what's pasted, or for the
  // page to put what's copied in); unless the page cancels it, a cut
  // deletes what's selected and a paste inserts the text. It answers
  // [canceled, what the page put in (or null), the selection's text, and
  // as HTML]. (pasted is a paste's DataTransfer, html what it has of it.)
  var DT = g.DataTransfer;
  // carried is the selected text being dragged, a live range.
  var carried = null;
  host.setClipFn(function (kind, text, into, html, pasted) {
    if (kind === "dragged") { var from = range0(); carried = from && from.cloneRange(); return null; }
    if (kind === "html") { // the selection, as HTML
      return copyHTML(range0());
    }
    if (kind.slice(0, 5) === "field") { // in a form's field, into, whose control does it
      var data = pasted || (DT ? new DT() : null), does = kind.slice(5);
      if (data && does === "paste" && !pasted) data.setData("text/plain", text);
      if (host.fireClipboard(into, does, data)) return [false, null];
      return [true, does !== "paste" ? given(data) : null];
    }
    if (kind === "moved") { // it's been dropped elsewhere: it goes from here. false: dropped on itself.
      var out = carried, to = range0();
      carried = null;
      if (!out || out.collapsed) return true;
      if (into && to && inDoc(to.startContainer)) {
        if (out.isPointInRange(to.startContainer, to.startOffset)) return false;
        to = to.cloneRange();
      } else to = null;
      var ds = document.getSelection();
      ds.setBaseAndExtent(out.startContainer, out.startOffset, out.endContainer, out.endOffset);
      editFn("deleteByDrag", "");
      if (to) ds.collapse(to.startContainer, to.startOffset);
      return true;
    }
    if (kind === "drop") { // text dropped on a field, or (into: null) at the caret: it's selected there
      if (!into) {
        var at = range0(), was = at && at.cloneRange();
        editFn("insertFromDrop", text, html);
        var end = range0();
        if (was && end && end.collapsed && was.comparePoint(end.startContainer, end.startOffset) >= 0)
          document.getSelection().setBaseAndExtent(was.startContainer, was.startOffset, end.startContainer, end.startOffset);
      } else if (host.fireInput(into, "beforeinput", "insertFromDrop", text, true)) {
        var a = into.selectionStart, b = into.selectionEnd;
        if (a === null) into.value += text; // (a number's, an e-mail address's: no selection to be had)
        else into.setRangeText(text, a, b, "select");
        host.fireInput(into, "input", "insertFromDrop", text, false);
      }
      return [false, null, ""];
    }
    var x = range0(), selText = x ? host.selText(x) : "";
    var target = document.activeElement || document.body || document.documentElement;
    if (x) {
      var n = x.startContainer;
      target = host.editingHost(n) || (n.nodeType === 1 ? n : n.parentNode) || target;
    }
    var ec = host.ecNow(), was = field();
    if (ec && !ec.contains(target)) target = ec;
    var dt = pasted || (DT ? new DT() : null), styled = "";
    if (dt && kind === "paste" && !pasted) dt.setData("text/plain", text);
    if (!host.fireClipboard(target, kind, dt)) return [true, kind !== "paste" ? given(dt) : null, selText, ""];
    if (kind !== "paste") styled = copyHTML(x);
    ec = host.ecNow(); // (as its handler leaves things)
    if (ec) {
      if (kind === "paste") host.ecTell("insertFromPaste", dt);
      else if (kind === "cut" && x && !x.collapsed) host.ecTell("deleteByCut", null);
    } else if (kind === "paste" && !was && field()) {
      was = field();
      var fs = host.fieldState(was);
      if (!get(was, "readOnly")) edit(was, fs[1], fs[2], text, "type", "insertFromPaste", text);
    } else if (kind === "paste" && affected()) editFn("insertFromPaste", text, html, pasted);
    else if (kind === "cut" && affected() && x && !x.collapsed) editFn("deleteByCut", "");
    return [false, null, selText, styled];
  });
})(globalThis);
