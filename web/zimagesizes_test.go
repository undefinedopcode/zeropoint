package web

import (
	"context"
	"testing"
)

// SVG pictures' natural sizes, as Chrome says them: one given as 0 is 0,
// and a pixel density has no say in the default ones.
func TestSVGNaturalSizes(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var got = {};
function pic(k, attrs, density) {
  var i = new Image(), u = "data:image/svg+xml," + encodeURIComponent("<svg xmlns='http://www.w3.org/2000/svg' " + attrs + "></svg>");
  i.onload = function () { document.body.append(i); got[k] = [i.naturalWidth, i.naturalHeight, i.width, i.height].join(); };
  if (density) i.srcset = u + " " + density + "x"; else i.src = u;
}
onload = function () {
  pic("none", ""); pic("w0", "width='0'"); pic("h0", "height='0'"); pic("w0box", "width='0' viewBox='0 0 600 200'");
  pic("neg", "width='-5'"); pic("w", "width='60'", 2); pic("box", "width='60' viewBox='0 0 600 200'", 2); pic("dens", "", 2);
};
</script><body style="margin:0;width:740px">`), "https://e.com/")
	waitJS(t, z, `Object.keys(got).length === 8`)
	for k, want := range map[string]string{"none": "300,150,300,150", "w0": "0,150,0,150", "h0": "300,0,300,0", "w0box": "0,0,0,0",
		"neg": "300,150,300,150", "w": "30,150,30,150", "box": "30,10,30,10", "dens": "300,150,300,150"} {
		if got := eval(t, z, "got."+k); got != want {
			t.Errorf("%s: %s, not %s", k, got, want)
		}
	}
}

// decode() is refused if another picture's asked for first; what a script
// says of a picture right after its src counts; one that's here already is
// complete at once.
func TestImageDecodeAndBegin(t *testing.T) {
	s := onePage(`<!doctype html><script>
var log = [], a = new Image(), b;
a.src = "1.png";
var one = a.decode().then(() => "ok", e => e.name);
a.src = "2.png";
Promise.all([one, a.decode().then(() => "ok", e => e.name)]).then(function (r) {
  log = r;
  b = new Image(); b.src = "2.png"; log.push(b.complete);
  b = new Image(); b.src = "3.png"; log.push(b.complete); b.src = "2.png";
  setTimeout(function () { log.push("done"); }, 50);
});
</script>`)
	for _, n := range []string{"1", "2", "3"} {
		s.pages["https://e.com/"+n+".png"] = pngOfSize(4, 4)
	}
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `log.length === 5`)
	if got, want := eval(t, z, `log.join()`), "EncodingError,ok,true,false,done"; got != want {
		t.Errorf("%s, not %s", got, want)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.asked {
		if r.URL.Path == "/3.png" {
			t.Error("a picture that another took the place of at once was fetched")
		}
	}
}

// An image adopted from a document without a window loads.
func TestImageAdopted(t *testing.T) {
	s := onePage(`<!doctype html><script>
var got, d = new DOMParser().parseFromString("<img src='/1.png'>", "text/html"), i = d.images[0];
i.onload = function () { got = i.naturalWidth; };
document.adoptNode(i);
</script>`)
	s.pages["https://e.com/1.png"] = pngOfSize(4, 4)
	waitJS(t, scripted(t, s, "https://e.com/"), `got === 4`)
}

// An image with others to choose from chooses again when its view's
// resized, and tells of it.
func TestSrcsetResized(t *testing.T) {
	s := onePage(`<!doctype html><iframe id=f style="width:100px" src="in.html"></iframe>`)
	s.pages["https://e.com/in.html"] = `<!doctype html><img srcset="1.png 200w, 2.png 800w" sizes="100vw">`
	for _, n := range []string{"1", "2"} {
		s.pages["https://e.com/"+n+".png"] = pngOfSize(4, 4)
	}
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `f.contentDocument.images[0] && f.contentDocument.images[0].naturalWidth > 0`)
	eval(t, z, `var got = "", i = f.contentDocument.images[0]; got += i.currentSrc.slice(-5) + " "; i.onload = function () { got += i.currentSrc.slice(-5); }; f.style.width = "1000px"; ""`)
	waitJS(t, z, `got === "1.png 2.png"`)
}

// An image moved to another window's document loads again there.
func TestImageMovedWindow(t *testing.T) {
	s := onePage(`<!doctype html><img id=i src="1.png"><iframe id=f srcdoc="x"></iframe>`)
	s.pages["https://e.com/1.png"] = pngOfSize(4, 4)
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `i.naturalWidth === 4 && f.contentDocument.body && f.contentDocument.body.textContent === "x"`)
	eval(t, z, `var n = 0, pic = i; pic.onload = function () { n++; }; f.contentDocument.body.append(pic); ""`)
	waitJS(t, z, `n === 1 && pic.naturalWidth === 4`)
	eval(t, z, `document.body.append(pic); ""`)
	waitJS(t, z, `n === 2`)
}

// A picture stays, as big as it was, until the one its src was set to has
// come; scripts are told of neither meanwhile.
func TestImageStaysTillNext(t *testing.T) {
	s := onePage(`<!doctype html><body style="margin:0"><img id=i src="1.png">`)
	s.pages["https://e.com/1.png"], s.pages["https://e.com/2.png"] = pngOfSize(40, 30), pngOfSize(4, 4)
	hold := make(chan bool)
	z := scripted(t, s, "https://e.com/", func(o *ZeroOptions) {
		f := o.Fetcher
		o.Fetcher = FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
			if r.URL.Path == "/2.png" {
				<-hold
			}
			return f.Fetch(ctx, r)
		})
	})
	waitJS(t, z, `i.complete && i.naturalWidth === 40`)
	const say = `[i.offsetWidth, i.naturalWidth, i.complete, i.currentSrc.slice(-5)].join(" ")`
	if got, want := eval(t, z, `var ev = ""; i.onload = function () { ev = "load"; }; i.src = "2.png"; `+say), "40 40 false 1.png"; got != want {
		t.Errorf("at once: %s, not %s", got, want)
	}
	if got, want := eval(t, z, say), "40 0 false "; got != want {
		t.Errorf("waiting: %s, not %s", got, want)
	}
	close(hold)
	waitJS(t, z, `ev !== ""`)
	if got, want := eval(t, z, say), "4 4 true 2.png"; got != want {
		t.Errorf("come: %s, not %s", got, want)
	}
	if got := eval(t, z, `i.removeAttribute("src"); `+say); got != "0 0 true " {
		t.Errorf("taken away: %s", got)
	}
}
