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

// Form fixes the blind test found, with what Chrome gives: the form
// attribute, reset (outputs too), FormData (multiple selects, the
// formdata event, a submitter), requestSubmit's submitter, input.files,
// value sanitizing, stepping, selects, textarea newlines, and
// form-associated custom elements with ElementInternals and :state().
func TestBlindForms(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://f.test/": `<!doctype html><div id=m></div>
<script>function mk(h) { var d = document.createElement('div'); d.innerHTML = h; document.getElementById('m').append(d.firstChild); return document.getElementById('m').lastChild; }</script>`}}, "https://f.test/")
	cases := []struct{ name, src, want string }{
		{"formAttribute", `var c = mk('<div><form id="fattr"></form><input form="fattr" name="o" value="1"><input form="nope"></div>'); [c.children[1].form === c.firstChild, c.firstChild.elements.length, c.children[2].form].join()`,
			"true,1,"},
		{"reset", `var f = mk('<form><input name="q" value="init"><textarea>ta</textarea><output name="o">def</output></form>'); f.q.value = 'changed'; f.querySelector('textarea').value = 'x'; f.o.value = 'v';
			var r = [f.o.defaultValue]; f.reset(); r.push(f.q.value, f.querySelector('textarea').value, f.o.value); r.join()`,
			"def,init,ta,def"},
		{"formdata", `var f = mk('<form><input name="a" value="1"><input type="checkbox" name="d" checked><select name="s" multiple><option selected>x</option><option selected value="y">Y</option></select><input name="dis" disabled value="z"><button name="b" value="2">s</button></form>');
			f.addEventListener('formdata', function (e) { e.formData.append('extra', 'e'); }); [...new FormData(f, f.querySelector('button')).entries()].map(function (x) { return x.join('='); }).join('&')`,
			"a=1&d=on&s=x&s=y&b=2&extra=e"},
		{"requestSubmit", `var f = mk('<form action="javascript:void 0"><input name="a" value="1"><button name="b" value="2" id="sub2">s</button></form>'), info;
			f.addEventListener('submit', function (e) { info = e.submitter && e.submitter.id; e.preventDefault(); }); f.requestSubmit(f.querySelector('button'));
			var r = [info]; try { f.requestSubmit(document.createElement('div')); } catch (e) { r.push(e.name); } r.join()`,
			"sub2,TypeError"},
		{"files", `var i = document.createElement('input'); i.type = 'file'; var dt = new DataTransfer(); dt.items.add(new File(['x'], 'a.txt')); i.files = dt.files; [i.files.length, i.value, i.files[0].name].join()`,
			`1,C:\fakepath\a.txt,a.txt`},
		{"sanitize", `var c = document.createElement('input'); c.type = 'checkbox'; c.value = ''; var k = document.createElement('input'); k.type = 'color'; var r = [JSON.stringify(c.value)];
			['RED', '#ABCDEF', '#abc', 'nope'].forEach(function (v) { k.value = v; r.push(k.value); }); r.join()`,
			`"",#ff0000,#abcdef,#aabbcc,#000000`},
		{"step", `var i = document.createElement('input'); i.type = 'number'; i.min = '0'; i.max = '10'; i.step = '3'; i.value = '4'; i.stepUp(); var a = i.value; i.stepDown(2); var b = i.value; i.value = '9'; i.stepUp(5); [a, b, i.value].join()`,
			"6,0,9"},
		{"select", `var s = mk('<select><option>a</option><option selected value="bv">b</option><optgroup label="g"><option> c  d </option></optgroup></select>'); var r = [s.value, s.selectedIndex, s.item(2).text];
			s.options.add(new Option('d', 'dv', false, true)); r.push(s.value, s.selectedOptions.length); s.selectedIndex = -1; r.push(JSON.stringify(s.value), s.selectedIndex);
			var m = mk('<select multiple><option selected>a</option><option>b</option><option selected>c</option></select>'); r.push(m.selectedOptions.length, m.options[1].selected);
			m.options[1].selected = true; r.push(m.selectedOptions.length); var c = mk('<div><input list="dl1"><datalist id="dl1"><option value="x"></option></datalist></div>');
			r.push(c.firstChild.list === c.lastChild, c.lastChild.options.length); r.join()`,
			`bv,1,c d,dv,1,"",-1,2,false,3,true,1`},
		{"textarea", `var t = document.createElement('textarea'); t.textContent = 'a\r\nb'; [JSON.stringify(t.value), t.textLength].join()`,
			`"a\nb",3`},
		{"clone", `var c = mk('<div><input value="x"></div>'); c.firstChild.value = 'changed'; c.cloneNode(true).firstChild.value`, "changed"},
		{"internals", `var log = [];
			class FA extends HTMLElement { static formAssociated = true; constructor() { super(); this.i = this.attachInternals(); }
				formAssociatedCallback(f) { log.push('assoc:' + !!f); } formResetCallback() { log.push('reset'); } formDisabledCallback(d) { log.push('dis:' + d); } }
			customElements.define('x-fa', FA);
			var f = mk('<form><fieldset><x-fa name="n"></x-fa></fieldset><label for="fal">L</label></form>'), el = f.querySelector('x-fa'), i = el.i; el.id = 'fal';
			i.setFormValue('v1'); var r = [new FormData(f).get('n')]; i.setValidity({customError: true}, 'bad');
			r.push(i.validity.valid, i.validationMessage, f.checkValidity(), i.willValidate, i.form === f, i.labels.length, f.elements.length);
			i.setValidity({}); i.setFormValue(null); r.push(new FormData(f).has('n'), f.checkValidity());
			f.reset(); f.firstChild.disabled = true; r.push(log.join('|'));
			i.states.add('on'); r.push(el.matches(':state(on)')); i.states.delete('on'); r.push(el.matches(':state(on)'), i.states.size); r.join()`,
			"v1,false,bad,false,true,true,1,2,false,true,assoc:true|reset|dis:true,true,false,0"},
	}
	for _, c := range cases {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.name, got, c.want)
		}
	}
}
