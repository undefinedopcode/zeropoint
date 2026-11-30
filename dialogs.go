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
	head := Row(Text(m.Title).Bold().Size(t.FontSize + 2)).Gap(10).Align(Center)
	if m.Icon != nil {
		head = Row(Icon(m.Icon, 20).Fg(t.Accent), head).Gap(10).Align(Center)
	}
	body := Col(head).Gap(10).W(Px(400))
	if m.Text != "" {
		body.Kids(Text(m.Text).Fg(t.Text.Mix(t.TextDim, 0.35)))
	}
	if m.Detail != "" {
		body.Kids(Col(Text(m.Detail).Mono().Size(t.FontSize-1)).
			Padding(8, 10).Radius(t.ControlRadius).Bg(t.Window.Mix(Hex("#000000"), 0.2)).Border(1, t.Border).
			widget("message-detail"))
	}
	buttons := Row(Spacer()).Gap(8).Margin(8, 0, 0, 0)
	for _, b := range m.Buttons {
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
		buttons.Kids(e)
	}
	body.Kids(buttons)
	return Modal(t, id, open, body.widget("message-box"))
}
