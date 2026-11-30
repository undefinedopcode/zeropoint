package gopu

// Widgets are plain functions returning styled elements; anything they
// do, app code can do too.

// Button is a labelled push button reporting Click{ID: id}.
func Button(t *Theme, id, label string) *El {
	return Row(Text(label)).ID(id).
		Padding(5, 12).Radius(t.ControlRadius).
		Bg(t.Surface).Border(1, t.Border).Justify(Center).Align(Center).
		Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background = t.Surface.Mix(Hex("#ffffff"), 0.08) }).
		Active(func(s *Style) { s.Background = t.Surface.Mix(Hex("#ffffff"), 0.16) })
}

// PrimaryButton is a Button in the accent color.
func PrimaryButton(t *Theme, id, label string) *El {
	return Button(t, id, label).Bg(t.Accent).Border(1, t.Accent.Mix(Hex("#ffffff"), 0.15)).
		Fg(Hex("#ffffff")).
		Hover(func(s *Style) { s.Background = t.Accent.Mix(Hex("#ffffff"), 0.12) }).
		Active(func(s *Style) { s.Background = t.Accent.Mix(Hex("#000000"), 0.12) })
}

// IconButton is a small square button showing a symbol.
func IconButton(t *Theme, id, symbol string) *El {
	return Row(Text(symbol).Size(t.FontSize + 1)).ID(id).
		W(Px(28)).H(Px(24)).Radius(t.ControlRadius).Justify(Center).Align(Center).
		Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).
		Active(func(s *Style) { s.Background = t.Pressed })
}
