package zeropoint

// Message is what a MessageBox says.
type Message struct {
	Title   string
	Text    string // the body; wraps
	Detail  string // optional: shown in a monospace box (a path, a list of programs, an error)
	Icon    *IconImage
	Buttons []MessageButton // left to right; put the safe choice first
}

// MessageButton is one of a MessageBox's buttons; choosing it sends
// Click with its ID.
type MessageButton struct {
	ID, Label string
	Kind      ButtonKind
	Default   bool // focused when the box opens (and so chosen by Enter)
}

// ButtonKind is how a MessageButton looks.
type ButtonKind uint8

const (
	ButtonNormal  ButtonKind = iota
	ButtonPrimary            // the accent color: the expected choice
	ButtonDanger             // the danger color: a destructive choice
)

// MessageBox is a Modal asking a question or reporting an error: a title,
// text, an optional detail box, and buttons along the bottom. Like Modal,
// keep it in the tree and toggle open; a backdrop click or Escape sends
// Click{ID: id}, which should cancel.
func MessageBox(t *Theme, id string, open bool, m Message) *El {
	if t.spec().mac {
		return Modal(t, id, open, macAlert(t, m))
	}
	head := Row(Text(m.Title).Bold().Size(t.FontSize + 2)).Gap(10).Align(Center)
	if m.Icon != nil {
		head = Row(Icon(m.Icon, 20).Fg(t.Accent), head).Gap(10).Align(Center)
	}
	body := Col(head).Gap(10).W(Px(400))
	if m.Text != "" {
		body.Kids(Text(m.Text).Fg(t.Text.Mix(t.TextDim, 0.35)))
	}
	if m.Detail != "" {
		detail := Col(Text(m.Detail).Mono().Size(t.FontSize-1)).
			Padding(8, 10).Radius(t.ControlRadius).Bg(t.Sunken()).Border(1, t.Border).
			widget("message-detail")
		if t.spec().halo {
			haloField(t, detail).hover = nil // (nothing to type in)
		}
		body.Kids(detail)
	}
	buttons := Row(Spacer()).Gap(8).Margin(8, 0, 0, 0)
	for _, b := range m.Buttons {
		buttons.Kids(messageButton(t, b))
	}
	body.Kids(buttons)
	return Modal(t, id, open, body.widget("message-box"))
}

// messageButton is b's button.
func messageButton(t *Theme, b MessageButton) *El {
	var e *El
	switch b.Kind {
	case ButtonPrimary:
		e = PrimaryButton(t, b.ID, b.Label)
	case ButtonDanger:
		e = DangerButton(t, b.ID, b.Label)
	default:
		e = Button(t, b.ID, b.Label)
	}
	if b.Default {
		e.AutoFocus()
	}
	return e
}

// macAlert is macOS's alert: a narrow column, centred, its icon large
// above a bold title and small text, its buttons equally wide (side by
// side when there are two, else stacked, the default first).
func macAlert(t *Theme, m Message) *El {
	body := Col().W(Px(260)).Align(Center).Gap(0).widget("message-box")
	if m.Icon != nil {
		body.Kids(Icon(m.Icon, 52).Fg(t.Accent).Margin(4, 0, 12, 0))
	}
	body.Kids(Text(m.Title).Bold().Size(13).TextCenter().Self(Stretch))
	if m.Text != "" {
		body.Kids(Text(m.Text).Size(11).TextCenter().Self(Stretch).Margin(6, 0, 0, 0))
	}
	if m.Detail != "" {
		body.Kids(Col(Text(m.Detail).Mono().Size(11)).Self(Stretch).Margin(10, 0, 0, 0).
			Padding(6, 8).Radius(macM(t).fieldR).Bg(macFill(t)).widget("message-detail"))
	}
	buttons := Row().Gap(8).Self(Stretch).Margin(16, 0, 0, 0)
	if len(m.Buttons) > 2 {
		buttons = Col().Gap(8).Self(Stretch).Margin(16, 0, 0, 0)
		for i := len(m.Buttons) - 1; i >= 0; i-- { // the expected choice first
			buttons.Kids(messageButton(t, m.Buttons[i]).Large().Justify(Center))
		}
	} else {
		for _, b := range m.Buttons {
			buttons.Kids(messageButton(t, b).Large().Grow(1).Basis(Px(0)).Justify(Center))
		}
	}
	return body.Kids(buttons)
}
