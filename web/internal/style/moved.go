package style

// MovedBy says whether b, a's style anew, moves the element's box itself, or
// what's in it: scroll anchoring doesn't follow it then.
func MovedBy(a, b *Computed) bool {
	return a.Position != b.Position || a.Margin != b.Margin || a.Padding != b.Padding ||
		a.Position != "static" && a.Inset != b.Inset ||
		a.Width != b.Width || a.Height != b.Height || a.MinWidth != b.MinWidth || a.MinHeight != b.MinHeight ||
		a.MaxWidth != b.MaxWidth || a.MaxHeight != b.MaxHeight ||
		!tokensSame(a.Transform, b.Transform) || !tokensSame(a.Translate, b.Translate) ||
		!tokensSame(a.Rotate, b.Rotate) || !tokensSame(a.Scale, b.Scale)
}
