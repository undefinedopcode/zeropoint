package web

import "testing"

// Forms as Chrome 159 has them, in and out of the page.
func TestFormState(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>
<form id=f><input name=a id=a1><input name=b><input type=image name=pic><input type=radio name=r id=r1 checked><input type=radio name=r id=r2>
<select id=s><option>one<option>two</select></form><label id=lb for=a1>x</label>`), "https://e.com/")
	for _, c := range []struct{ name, js, want string }{
		{"radio group", `r2.checked=true; [r1.checked,r2.checked]+""`, "false,true"},
		{"radio group again", `r1.checked=true; [r1.checked,r2.checked]+""`, "true,false"},
		{"radios out of the page", `(()=>{const d=document.createElement("div");d.innerHTML="<input type=radio name=q checked><input type=radio name=q>";d.lastChild.checked=true;return d.firstChild.checked+""})()`, "false"},
		{"cloned state", `(()=>{const i=document.createElement("input");i.type="checkbox";i.checked=i.indeterminate=true;const c=i.cloneNode();c.setAttribute("checked","");c.removeAttribute("checked");return [c.checked,c.indeterminate]+""})()`, "true,true"},
		{"select[i]", `s[1].text+","+(s[2]===undefined)`, "two,true"},
		{"select[i]=", `s[3]=new Option("four"); [s.length,s[2].text,s[3].text]+""`, "4,,four"},
		{"form[i], form.name", `[f[0]===a1,f.a===a1,f.elements.pic===undefined,f.pic===undefined]+""`, "true,true,true,true"},
		{"a form's past names", `a1.name="z"; [f.a===a1,f.z===a1]+""`, "true,true"},
		{"label.focus()", `lb.focus(); document.activeElement.id`, "a1"},
		{"no name, no group", `(()=>{const i=document.createElement("input");i.type="radio";i.required=true;return i.validity.valueMissing+""})()`, "false"},
		{"step", `(()=>{const i=document.createElement("input");i.type="number";const a=(s,v)=>{i.step=s;i.value=v;return i.validity.stepMismatch};return [a("0.003","3.6"),a("3e-15","17"),a("","-.8"),a("0.1","0.3")]+""})()`, "false,true,true,false"},
		{"stepDown to the least", `(()=>{const i=document.createElement("input");i.type="number";i.min=7;i.stepDown();const a=i.value;i.value=3;i.stepDown();return a+","+i.value})()`, "7,3"},
		{"default value till dirty", `(()=>{const i=document.body.appendChild(document.createElement("input"));i.focus();i.defaultValue="something";const a=i.value;i.setRangeText("xyz",4,6);const b=i.value;i.defaultValue="no";i.remove();return a+","+b+","+i.value})()`, "something,somexyzing,somexyzing"},
		{"range's default", `(()=>{const i=document.createElement("input");i.type="range";i.setAttribute("value"," 123");return i.value})()`, "50"},
		{"action", `(()=>{const g=document.createElement("form");const a=g.action===document.URL;g.setAttribute("action","x");return a+","+g.action})()`, "true,https://e.com/x"},
		{"time past a day", `(()=>{const i=document.createElement("input");i.type="time";i.valueAsNumber=-3600000;return i.value})()`, "23:00"},
		{"autocomplete", `(()=>{const i=document.createElement("input");i.setAttribute("autocomplete"," Section-A shipping  Street-Address ");const a=i.autocomplete;i.setAttribute("autocomplete","nonsense");return a+"|"+i.autocomplete})()`, "section-a shipping street-address|"},
		{"wrap=hard", `(()=>{const g=document.createElement("form");g.innerHTML="<textarea name=t cols=5 wrap=hard></textarea>";g.t.value="aaa bbb ccc";document.body.append(g);const v=new FormData(g).get("t");g.remove();return v.replace(/\r/g,"").split("\n").length>1?"wrapped":v})()`, "wrapped"},
		{"one submission at a time", `(()=>{let n=0;const g=document.createElement("form");g.innerHTML="<input required><button></button><button></button>";document.body.append(g);g[0].oninvalid=()=>{n++;g[2].click()};g[1].click();g.remove();return n+""})()`, "1"},
	} {
		if got := eval(t, z, c.js); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A script setting a field's selection has select fire, a collapsed one too.
func TestSelectEventScripted(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><input id=a value=abcdef><script>var n=0;a.onselect=()=>n++;a.selectionStart=2</script>`), "https://e.com/")
	turnTill(t, z, `n==1`)
}

// A form sent to a frame whose javascript: address hasn't run is what it
// loads, and one in no window goes nowhere.
func TestFormIntoFrames(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": `<!doctype html><body><script>var r=[];
const i=document.createElement("iframe");i.name="mf";i.onload=()=>r.push(i.contentDocument.location.pathname);
const g=document.createElement("form");g.target="mf";g.action="/to";document.body.append(g);
i.src="javascript:false";document.body.append(i);g.submit();
const lone=document.createElement("form");lone.action="/away";lone.submit();</script>`,
		"https://e.com/to?": "<p>there", "https://e.com/to": "<p>there"}}, "https://e.com/")
	turnTill(t, z, `r.length>0`)
	if got := eval(t, z, `r+" "+location.pathname`); got != "/to /" {
		t.Errorf("%s", got)
	}
}
