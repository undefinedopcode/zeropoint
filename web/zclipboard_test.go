package web

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// navigator.clipboard writes text (to the toolkit's clipboard: a
// WebCopied) only after the user's pressed something in the page, and
// never reads it. (Blink's messages are TestV8Errors'.)
func TestClipboardAPI(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var log = [];
function note(p) { p.then(function () { log.push("ok"); }, function (e) { log.push(e.name + ": " + e.message.replace(/^Failed to execute '\w+' on 'Clipboard': /, "")); }); }
note(navigator.clipboard.writeText("early"));
</script>`), "https://e.com/")
	waitFor(t, z, "log.length >= 1")
	if got := eval(t, z, "log.join('|')"); got != "NotAllowedError: Write permission denied." {
		t.Fatalf("without a press: %s", got)
	}
	z.userActivated()
	eval(t, z, `log = []; note(navigator.clipboard.writeText("from the page"));
note(navigator.clipboard.readText());
note(navigator.clipboard.write([new ClipboardItem({"text/plain": new Blob(["item text"]), "text/html": "<b>x</b>"})]));`)
	waitFor(t, z, "log.length >= 3")
	if got := eval(t, z, "log.sort().join('|')"); got != "NotAllowedError: Read permission denied.|ok|ok" {
		t.Fatalf("with a press: %s", got)
	}
	var copied []string
	for _, e := range zupdate(z).Effects {
		if c, ok := e.(zp.WebCopied); ok {
			copied = append(copied, c.Text)
		}
	}
	if len(copied) != 2 || copied[0] != "from the page" || copied[1] != "item text" {
		t.Errorf("copied %q", copied)
	}
}
