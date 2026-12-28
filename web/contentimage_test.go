package web

import "testing"

// Images that styles put in the page (content's and list-style-image's),
// sized and placed as Chrome does.
func TestContentImages(t *testing.T) {
	const img = `url("data:image/svg+xml,<svg xmlns='http://www.w3.org/2000/svg' width='40' height='24'/>")`
	const shape = `url("data:image/svg+xml,<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 2 1'/>")`
	z := scripted(t, &site{pages: map[string]string{"https://a.test/": `<!doctype html><script>log = []</script><style>
body{margin:0;font:16px/20px monospace} ul{margin:0} div{width:500px}
#a::before{content:` + img + `} #b{content:` + img + `} #c{content:` + img + `;width:60px}
#d{content:linear-gradient(red,blue);width:50px;height:30px} #e{content:` + img + ` "x"}
#f{list-style-image:` + img + `} #g{list-style-image:` + img + `;list-style-position:inside}
#h{list-style-image:` + shape + `} #i{list-style-image:url(gone.png)} #j{content:` + shape + `}
</style><div id=a><span></span></div><div><span id=b>text</span></div><div><span id=c>text</span></div>
<div><span id=d>text</span></div><div id=e>text</div>
<ul><li id=f>f<li id=g>g<li id=h>h<li id=i>i</ul><div><span id=j>text</span></div>`}}, "https://a.test/")
	const sizes = `[...'abcdefghij'].map(i => { const r = document.getElementById(i).getBoundingClientRect(); return i + Math.round(r.width) + 'x' + Math.round(r.height) }).join(' ')`
	want := "a500x28 b40x24 c60x36 d50x30 e500x20 f760x28 g760x28 h760x20 i760x20 j500x250"
	waitJS(t, z, `(log = [`+sizes+`])[0] === '`+want+`'`)
	// Changed, and gone again.
	eval(t, z, `document.getElementById('a').style.fontSize = '17px'; document.getElementById('b').style.content = 'normal'; document.getElementById('f').style.listStyleImage = 'none'`)
	waitJS(t, z, `document.getElementById('f').offsetHeight === 20 && document.getElementById('b').offsetWidth < 40`)
}
