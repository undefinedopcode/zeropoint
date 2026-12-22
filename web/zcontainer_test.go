package web

import "testing"

const containerPage = `<!doctype html><style>body { margin: 0 } div { min-height: 1px }
.i { container-type: inline-size } .s { container-type: size; height: 60px; } .n { container: card / inline-size }
@container (min-width: 250px) { .t { width: 50cqw } }
@container (width < 250px) { .t { width: 10px } }
@container card (width > 100px) { .c { width: 25cqi } }
@container style(--theme: dark) { .d { width: 17px } }
@container (100px < width <= 20em) and (not (orientation: portrait)) { .r { width: 33px } }
@container (width > 0px) { .o { container-type: inline-size; width: 40% } .p::before { content: 'x'; display: block; width: 50cqw } }
@container (height > 50px) { .h { height: 50cqh } }
@container nosuch (width > 0px) { .x { width: 1px } }
</style>
<div class=i style="width: 300px"><div class=t id=a></div></div>
<div class=i style="width: 200px"><div class=t id=b></div></div>
<div class=n style="width: 200px"><div class=i style="width: 80px"><div class=c id=c></div></div></div>
<div style="--theme: dark"><div class=d id=d></div></div>
<div class=s style="width: 300px"><div class=r id=e></div><div class=h id=f></div><div class="x r" id=g></div></div>
<div class=i style="width: 400px"><div class=o id=h><div class=o id=i><div class=t id=j></div></div></div></div>
<div class=i style="width: 100px"><div class=p id=k></div></div>
<div style="float: left" class=i id=l>words that take room</div>
<div style="clear: both; contain: size; contain-intrinsic-size: 30px 40px; float: left" id=m>words</div>
<div style="width: 20cqw; height: 10cqh" id=n></div>`

// Rules under @container go by the size of the container an element is in,
// however deep, and container units are of it. (Chrome's answers.)
func TestContainerQueries(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": containerPage}}, "https://e.com/")
	for _, c := range [][2]string{
		{`'abcdefghijklmn'.split('').map(function (i) { var r = document.getElementById(i).getBoundingClientRect(); return i + r.width + 'x' + r.height; }).join(' ')`,
			"a150x1 b10x1 c20x1 d17x1 e33x1 f300x30 g33x1 h160x1 i64x1 j10x1 k100x18 l0x72 m30x40 n160x60"},
		{`getComputedStyle(k, '::before').width`, "50px"},
		{`a.parentNode.style.width = '240px'; getComputedStyle(a).width`, "10px"},
		{`a.parentNode.style.width = '260px'; a.offsetWidth + ''`, "130"},
		{`a.parentNode.style.containerType = 'normal'; getComputedStyle(a).width`, "260px"},
		{`d.parentNode.style.setProperty('--theme', 'light'); d.offsetWidth + ''`, "800"},
		{`h.parentNode.style.width = '1000px'; [h, i, j].map(function (e) { return e.offsetWidth; }).join()`, "400,160,10"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s\ngot  %s\nwant %s", c[0], got, c[1])
		}
	}
}
