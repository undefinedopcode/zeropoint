// Package cef is a web.Engine on Chromium, through CEF's C API: a real
// browser engine, painting offscreen into a zp.WebView. It builds with
// the cef build tag, against a CEF binary distribution (see
// scripts/cef.sh); without the tag the package is empty.
//
// A spike (the Zero Point board's "Web B0"): enough to load pages, show
// their frames (as pixels, or as GPU buffers on Linux), and pass the
// pointer, the wheel and keys.
package cef
