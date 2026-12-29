package web

import "testing"

func TestShapeImage(t *testing.T) {
	const svg = `data:image/svg+xml,<svg xmlns='http://www.w3.org/2000/svg' width='100' height='100'><rect width='50' height='100'/></svg>`
	z := scripted(t, onePage(`<body style="margin:0"><style>.f{float:left;width:100px;height:100px;shape-outside:url("`+svg+`")}</style>
<div class=f></div><span id=a>a</span><script>
var at;
onload = () => { at = a.getBoundingClientRect().left };
</script>`), "https://e.com/")
	waitJS(t, z, "at !== undefined")
	if got := eval(t, z, "at"); got != "50" {
		t.Errorf("at load the text is at %s, want 50", got)
	}
	for _, c := range [][2]string{
		{"document.querySelector('.f').style.shapeOutside = 'circle(5px at 10px 10px) margin-box'; getComputedStyle(document.querySelector('.f')).shapeOutside", "circle(5px at 10px 10px)"},
		{"document.querySelector('.f').style.shapeOutside = 'fill-box'; document.querySelector('.f').style.shapeOutside", "circle(5px at 10px 10px)"},
		{"document.querySelector('.f').style.shapeImageThreshold = '300%'; getComputedStyle(document.querySelector('.f')).shapeImageThreshold", "1"},
		{"document.querySelector('.f').style.shapeMargin = '-1px'; getComputedStyle(document.querySelector('.f')).shapeMargin", "0px"},
		{"document.querySelector('.f').style.shapeOutside = 'circle(at center 60% left 50%)'; document.querySelector('.f').style.shapeOutside", "circle(5px at 10px 10px)"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}
