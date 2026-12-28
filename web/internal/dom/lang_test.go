package dom

import (
	"strings"
	"testing"
)

// An XML document can start with a byte order mark.
func TestXMLMark(t *testing.T) {
	d, err := ParseXML(strings.NewReader("\ufeff<?xml version='1.0' encoding='UTF-8'?>\n<a xml:lang='NL-be'><b>x</b></a>"), "application/xml")
	if err != nil {
		t.Fatal(err)
	}
	if d.XMLEncoding != "UTF-8" {
		t.Errorf("encoding %q", d.XMLEncoding)
	}
	if l := d.DocumentElement().FirstChild.Lang(true); l != "nl-be" {
		t.Errorf("in %q; want nl-be", l)
	}
}

func TestLang(t *testing.T) {
	d, err := Parse(strings.NewReader(`<head><meta http-equiv=Content-Language content=" tr "></head><p id=a></p><div lang=DE><p id=b></p><p id=c lang=""></p></div>`))
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"a": "tr", "b": "de", "c": ""} {
		if l := d.ByID(id).Lang(false); l != want {
			t.Errorf("%s: in %q; want %q", id, l, want)
		}
	}
}
