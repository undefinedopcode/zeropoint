package desktop

import zp "github.com/undefinedopcode/zeropoint"

// The system's color and font panels: macOS's NSColorPanel and
// NSFontPanel, which its apps' color wells and font buttons open. They
// float beside the app's windows and change what's chosen as the user
// picks. Elsewhere there are none (ok is false): a ColorWell's own
// ColorPicker is the way there.

// ColorPanel shows the system's color panel with c chosen, calling
// changed as the user picks a color (on the app's event loop's thread:
// it shouldn't block), until stop, or until ColorPanel or FontPanel is
// called again. alpha shows the panel's opacity slider. ok is false
// where there's no panel.
func ColorPanel(c zp.Color, alpha bool, changed func(zp.Color)) (stop func(), ok bool) {
	return nativeColorPanel(c, alpha, changed)
}

// FontPanel shows the system's font panel with f chosen, calling changed
// as the user picks a font (as ColorPanel calls its changed), until stop
// or another panel's asked for. ok is false where there's no panel.
func FontPanel(f Font, changed func(Font)) (stop func(), ok bool) {
	return nativeFontPanel(f, changed)
}
