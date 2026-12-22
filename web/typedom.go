package web

// CSS Typed OM (CSSStyleValue and its kinds, CSS.px() and the rest,
// attributeStyleMap and computedStyleMap()): script over the string OM.

import _ "embed"

// scriptTypedOM is its script.
//
//go:embed zscript_typedom.js
var scriptTypedOM string
