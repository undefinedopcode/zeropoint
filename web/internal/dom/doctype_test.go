package dom

import "testing"

// TestDoctypes has each doctype give the mode the HTML standard says.
func TestDoctypes(t *testing.T) {
	for _, c := range []struct {
		doctype         string
		quirks, limited bool
	}{
		{"", true, false},
		{"<!doctype html>", false, false},
		{"<!DOCTYPE HTML SYSTEM \"about:legacy-compat\">", false, false},
		{`<!DOCTYPE html PUBLIC "-//W3C//DTD HTML 4.01//EN" "http://www.w3.org/TR/html4/strict.dtd">`, false, false},
		{`<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01 Transitional//EN" "http://www.w3.org/TR/html4/loose.dtd">`, false, true},
		{`<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01 Transitional//EN">`, true, false},
		{`<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.0 Transitional//EN" "http://www.w3.org/TR/REC-html40/loose.dtd">`, true, false},
		{`<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 3.2 Final//EN">`, true, false},
		{`<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Transitional//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-transitional.dtd">`, false, true},
		{`<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd">`, false, false},
	} {
		d, err := ParseString(c.doctype + "<p>x")
		if err != nil {
			t.Fatal(err)
		}
		if d.Quirks != c.quirks || d.LimitedQuirks() != c.limited {
			t.Errorf("%q: quirks %v, limited %v", c.doctype, d.Quirks, d.LimitedQuirks())
		}
	}
}
