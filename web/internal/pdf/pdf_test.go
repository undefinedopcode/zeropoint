package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// cache keeps the compiled engine between tests' runs.
func cache(t testing.TB) string {
	return filepath.Join(os.TempDir(), "zeropoint-test-pdf")
}

// made is a PDF of two pages: text and links on the first, the second
// turned.
func made() []byte {
	objs := []string{
		`<</Type/Catalog/Pages 2 0 R>>`,
		`<</Type/Pages/Kids[3 0 R 4 0 R]/Count 2>>`,
		`<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 300]/Contents 5 0 R/Resources<</Font<</F 6 0 R>>>>/Annots[7 0 R 8 0 R]>>`,
		`<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 300]/Rotate 90/Contents 5 0 R/Resources<</Font<</F 6 0 R>>>>>>`,
		"", // the contents
		`<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>`,
		`<</Type/Annot/Subtype/Link/Rect[20 200 120 220]/A<</S/URI/URI(https://e.com/x)>>>>`,
		`<</Type/Annot/Subtype/Link/Rect[20 100 120 120]/Dest[4 0 R/Fit]>>`,
		`<</Title(A test)>>`,
	}
	c := "BT /F 20 Tf 20 250 Td (Hello PDF) Tj 0 -50 Td (second) Tj ET 1 0 0 rg 0 0 100 50 re f"
	objs[4] = fmt.Sprintf("<</Length %d>>stream\n%s\nendstream", len(c), c)
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	at := make([]int, len(objs))
	for i, o := range objs {
		at[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj%s endobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer<</Size %d/Root 1 0 R/Info 9 0 R>>\nstartxref\n%d\n%%%%EOF", len(objs)+1, x)
	return b.Bytes()
}

func TestDoc(t *testing.T) {
	d, err := Open(made(), "", cache(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if d.Title != "A test" || len(d.Sizes) != 2 || d.Sizes[0] != (Size{200, 300}) || d.Sizes[1] != (Size{300, 200}) {
		t.Errorf("title %q, sizes %v", d.Title, d.Sizes)
	}
	runs, err := d.Text(0)
	if err != nil || len(runs) != 2 || runs[0].Text != "Hello PDF" || runs[1].Text != "second" {
		t.Fatalf("text %+v, %v", runs, err)
	}
	if r := runs[0]; r.X < 19 || r.X > 23 || r.Y < 30 || r.Y > 40 || r.W < 80 || r.W > 100 || r.H < 12 || r.H > 25 {
		t.Errorf("placed at %+v", r)
	}
	ls, err := d.Links(0)
	if err != nil || len(ls) != 2 || ls[0].URL != "https://e.com/x" || ls[1].URL != "" || ls[1].Page != 1 {
		t.Fatalf("links %+v, %v", ls, err)
	}
	if r := ls[0].Rect; r.X != 20 || r.Y != 80 || r.W != 100 || r.H != 20 {
		t.Errorf("link at %+v", r)
	}
	im, err := d.Render(0, 400, 600)
	if err != nil || im.Rect.Dx() != 400 || im.Rect.Dy() != 600 {
		t.Fatalf("drawn %v, %v", im.Rect, err)
	}
	if c := im.RGBAAt(50, 580); c.R != 255 || c.G != 0 || c.A != 255 {
		t.Errorf("the red box is %v", c)
	}
	if c := im.RGBAAt(350, 580); c.R != 255 || c.G != 255 {
		t.Errorf("the paper is %v", c)
	}
	if im, err = d.Render(1, 600, 400); err != nil {
		t.Fatal(err)
	}
	if c := im.RGBAAt(20, 20); c.R != 255 || c.G != 0 { // (turned clockwise: at its top left)
		t.Errorf("turned, the red box is %v", c)
	}
	d.Close()
	if _, err := d.Render(0, 10, 10); !errors.Is(err, errClosed) {
		t.Errorf("closed: %v", err)
	}
}

func TestBad(t *testing.T) {
	for _, s := range []string{"", "not a PDF", "%PDF-1.4\n" + strings.Repeat("x", 100)} {
		if d, err := Open([]byte(s), "", cache(t)); err == nil {
			d.Close()
			t.Errorf("%q opened", s)
		}
	}
}

// ZP_PDF=file times a document's reading.
func TestTime(t *testing.T) {
	f := os.Getenv("ZP_PDF")
	if f == "" {
		t.Skip("no ZP_PDF")
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	lap := func(s string) { t.Logf("%s %v", s, time.Since(t0).Round(time.Millisecond/10)); t0 = time.Now() }
	d, err := Open(b, "", cache(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	lap(fmt.Sprint("open, pages: ", len(d.Sizes)))
	n, l := 0, 0
	for i := range d.Sizes {
		r, _ := d.Text(i)
		n += len(r)
	}
	lap(fmt.Sprint("text runs: ", n))
	for i := range d.Sizes {
		r, _ := d.Links(i)
		l += len(r)
	}
	lap(fmt.Sprint("links: ", l))
	d.Render(0, 1632, 2112)
	lap("page 1")
}
