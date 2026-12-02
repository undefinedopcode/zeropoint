package zeropoint

import "strings"

// AboutInfo is what an About dialog shows (AboutSheet).
type AboutInfo struct {
	Icon    *IconImage // the app's mark, drawn in the accent colour
	Name    string
	Version string // "0.2.0 (a1b2c3d)"
	// Summary is what the app is, a line or two ("\n" between them).
	Summary string
	// Details are quieter lines below it: the system, credits, licence.
	Details []string
	// Link is the project's page, shown under the details; clicked, it
	// sends Click{ID: id + ".link"} (the app opens it).
	Link string
}

// VersionInfo is the name, version and first detail as plain text, for
// a bug report: what AboutSheet's Copy Version Info is for.
func (a AboutInfo) VersionInfo() string {
	s := strings.TrimSpace(a.Name + " " + a.Version)
	if len(a.Details) > 0 {
		s += "\n" + a.Details[0]
	}
	return s + "\n"
}

// AboutSheet is an About dialog's content, centred, to put in a Modal:
// the icon, name, version, summary, details and link, then two buttons
// that send Click{ID: id + ".copy"} (the app copies a.VersionInfo();
// copied says so on the button) and Click{ID: id + ".close"}.
func AboutSheet(t *Theme, id string, a AboutInfo, copied bool) *El {
	lines := func(s []string, size float32, fg Color) []*El {
		var out []*El
		for _, l := range s {
			out = append(out, Text(l).Size(size).Fg(fg).NoWrap())
		}
		return out
	}
	col := Col().Align(Center).Padding(8, 12, 0, 12).MinW(Px(320)).widget("about")
	if a.Icon != nil {
		col.Kids(Icon(a.Icon, 72).Fg(t.Accent).Margin(0, 0, 14, 0))
	}
	col.Kids(Text(a.Name).Size(t.FontSize * 1.6).Bold().ID(id + ".name"))
	if a.Version != "" {
		col.Kids(Text("Version "+a.Version).Fg(t.TextDim).Margin(2, 0, 0, 0).ID(id + ".version"))
	}
	if a.Summary != "" {
		col.Kids(Col(lines(strings.Split(a.Summary, "\n"), t.FontSize, t.Text)...).Align(Center).Margin(14, 0, 0, 0))
	}
	if len(a.Details) > 0 || a.Link != "" {
		small := t.FontSize * 0.88
		d := Col(lines(a.Details, small, t.TextDim)...).Align(Center).Gap(2).Margin(14, 0, 0, 0)
		if a.Link != "" {
			d.Kids(Link(t, id+".link", strings.TrimPrefix(strings.TrimPrefix(a.Link, "https://"), "http://")).Size(small))
		}
		col.Kids(d)
	}
	label := "Copy Version Info"
	if copied {
		label = "Copied"
	}
	col.Kids(Row(Button(t, id+".copy", label), PrimaryButton(t, id+".close", "Close").AutoFocus()).
		Gap(8).Justify(Center).Margin(20, 0, 0, 0))
	return col
}
