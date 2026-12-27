package filepick

import (
	"slices"
	"testing"

	"github.com/undefinedopcode/zeropoint/web"
)

func TestDialog(t *testing.T) {
	d := dialog(web.FileAsk{Page: "https://e.com", Multiple: true, Kinds: []web.FileKind{{Types: []string{"image/*"}}, {Types: []string{".txt"}}, {Name: "Both", Types: []string{".a1", "text/plain"}}}})
	if d.Title != "Choose Files for e.com" || !d.Multiple || len(d.Filters) != 4 {
		t.Fatalf("%+v", d)
	}
	if f := d.Filters[0]; f.Name != "Images" || !slices.Equal(f.Types, []string{"image/*"}) {
		t.Errorf("%+v", f)
	}
	if f := d.Filters[1]; f.Name != "TXT Files" || !slices.Equal(f.Patterns, []string{"*.[tT][xX][tT]"}) {
		t.Errorf("%+v", f)
	}
	if f := d.Filters[2]; f.Name != "Both" || len(f.Patterns) != 1 || len(f.Types) != 1 {
		t.Errorf("%+v", f)
	}
	if d := dialog(web.FileAsk{Page: "null", Save: true, Name: "a.txt", OnlyKinds: true, Kinds: []web.FileKind{{Types: []string{".txt"}}}}); d.Title != "Save a File" || d.Name != "a.txt" || len(d.Filters) != 1 {
		t.Errorf("%+v", d)
	}
}
