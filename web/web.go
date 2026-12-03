// Package web shows web pages in zeropoint: engines that load, lay out
// and paint them, behind one interface, for zp.WebView.
//
// An Engine is a page in a view: the app makes one, shows it with
// zp.WebView(t, id, engine), and drives it (Load, Back, Reload…); the
// view's events (zp.WebNavigated, zp.WebTitleChanged, zp.WebLoaded,
// zp.WebLinkHovered, zp.WebOpenRequested) report what it does. Engines
// load through a Fetcher, which an app may replace to serve its own
// resources.
//
// Two kinds of engine are planned: zeropoint's own, in pure Go, for
// documents and app content that should look of a piece with the app;
// and a real browser engine, for the web as it is. Zero is the first:
// pages styled by their CSS and laid out in blocks and lines, with floats
// and positioning, flexbox, grids and tables, painted with backgrounds,
// borders, shadows, effects and images (PNG, JPEG, GIF, WebP and SVG).
// It reacts as a browser does: :hover, :active and :focus restyle what
// they reach (only repainting when only paint changes), links are
// followed and shown in a status pill, text is selected, copied and
// found (Ctrl+F opens its find bar), Tab moves through links and fields,
// and the page has a context menu. Form fields are the toolkit's own
// controls (zp.WebControls), and forms submit by GET or POST. Basic, its
// earlier stand-in, shows a page's text, headings and links
// without styles.
package web

import (
	zp "github.com/undefinedopcode/zeropoint"
)

// Engine is a page in a WebView: what the toolkit calls (zp.WebContent)
// and what the app calls to navigate. Its methods are for the UI thread.
type Engine interface {
	zp.WebContent
	// Load shows the page at url: an http(s) or file URL, or a path.
	Load(url string)
	// LoadHTML shows src, with relative URLs resolved against base.
	LoadHTML(src, base string)
	// Back and Forward move through the pages shown; Reload loads this
	// one again; Stop stops loading.
	Back()
	Forward()
	Reload()
	Stop()
	// Close stops the engine and frees what it holds.
	Close()
}
