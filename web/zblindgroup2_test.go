package web

import "testing"

// Dialogs and invoker commands as Chrome has them: showModal (:modal,
// the top layer, position fixed, the rest inert), close and its return
// value, requestClose and cancel, closedBy, <form method=dialog>, inert,
// and commandfor/command buttons.
func TestBlindDialogs(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://d.test/": `<!doctype html>
<button id=out>out</button><div id=m></div>
<script>var log = [], done = false;</script>`}}, "https://d.test/")
	cases := []struct{ name, src, want string }{
		{"modal", `var m = document.getElementById('m'); m.innerHTML = '<dialog id=d1><input id=di></dialog>'; var d = m.firstChild, o = document.getElementById('out');
			d.showModal(); var r = [d.open, d.matches(':modal'), getComputedStyle(d).position, document.activeElement.id, d.closedBy];
			o.focus(); r.push(document.activeElement === o); d.close('rv'); r.push(d.open, d.returnValue, d.matches(':modal')); o.focus(); r.push(document.activeElement === o); o.blur();
			try { document.createElement('dialog').showModal(); } catch (e) { r.push(e.name); } r.join()`,
			"true,true,fixed,di,closerequest,false,false,rv,false,true,InvalidStateError"},
		{"requestClose", `var m = document.getElementById('m'); m.innerHTML = '<dialog closedby=none>x</dialog>'; var d = m.firstChild, r = [d.closedBy];
			d.show(); d.addEventListener('cancel', function (e) { r.push('cancel:' + e.cancelable); e.preventDefault(); }, {once: true});
			d.requestClose('a'); r.push(d.open); d.requestClose('b'); r.push(d.open, d.returnValue); r.join()`,
			"none,cancel:true,true,false,b"},
		{"inert", `var m = document.getElementById('m'); m.innerHTML = '<div inert><button>b</button></div>'; var c = m.firstChild;
			c.firstChild.focus(); var r = [document.activeElement === c.firstChild, c.inert]; c.inert = false; c.firstChild.focus();
			r.push(document.activeElement === c.firstChild); c.firstChild.blur(); r.join()`,
			"false,true,true"},
		{"commands", `var m = document.getElementById('m'); m.innerHTML = '<button commandfor=dc command=show-modal>b</button><dialog id=dc>d</dialog><button commandfor=dc command=--custom>c</button>';
			var c = m.children, d = c[1], l = []; d.addEventListener('command', function (e) { l.push(e.command + ':' + (e.source === c[2])); });
			c[0].click(); var r = [d.open, d.matches(':modal')]; c[2].click(); d.close(); r.push(l.join('|'), c[0].command, c[0].commandForElement === d); r.join()`,
			"true,true,show-modal:false|--custom:true,show-modal,true"},
		{"methodDialog", `var m = document.getElementById('m'); m.innerHTML = '<dialog><form method=dialog><button value=yes>y</button></form></dialog>'; var d = m.firstChild;
			d.showModal(); d.addEventListener('close', function () { log.push('close:' + d.returnValue + ':' + d.open); done = true; }); d.querySelector('button').click(); ''`,
			""},
	}
	for _, c := range cases {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.name, got, c.want)
		}
	}
	waitJS(t, z, `done`)
	if got := eval(t, z, `log.join()`); got != "close:yes:false" {
		t.Errorf("method=dialog: got %s", got)
	}
}
