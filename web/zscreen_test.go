package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Pages see the screen and window the toolkit says the view's in, with
// screen.orientation and visualViewport, and their events.
func TestScreenPlacement(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="height:3000px"><script>
var log = [];
screen.onchange = function () { log.push("screen"); };
screen.orientation.addEventListener("change", function () { log.push("orientation " + screen.orientation.type); });
visualViewport.onresize = function () { log.push("viewport " + visualViewport.width); };
function geom() { return [screen.width, screen.height, screen.availWidth, screen.availHeight, outerWidth, outerHeight, innerWidth, screen.orientation.type, matchMedia("(device-width: " + screen.width + "px)").matches].join(); }
</script>`), "https://e.com/")
	// (no window: a common screen, the view as the window)
	if got := eval(t, z, "geom()"); got != "1920,1080,1920,1080,800,600,800,landscape-primary,true" {
		t.Errorf("unplaced: %s", got)
	}
	z.Place(zp.WebPlacement{ScreenW: 2560, ScreenH: 1440, AvailW: 2560, AvailH: 1400, Screens: 1, WindowW: 1000, WindowH: 700})
	z.Settle(testText, 800, 600, time.Second)
	if got := eval(t, z, "geom()"); got != "2560,1440,2560,1400,1000,700,800,landscape-primary,true" {
		t.Errorf("placed: %s", got)
	}
	z.Place(zp.WebPlacement{ScreenW: 1440, ScreenH: 2560, AvailW: 1440, AvailH: 2560, Screens: 2, WindowW: 1000, WindowH: 700})
	z.Settle(testText, 900, 600, time.Second)
	waitFor(t, z, "log.length >= 4")
	// (the first placement changed the screen too; scrollbars here are
	// over the page, so the visual viewport is the view)
	if got := eval(t, z, "log.join('|') + ' ' + screen.isExtended"); got != "screen|screen|orientation portrait-primary|viewport 900 true" {
		t.Errorf("events: %s", got)
	}
}
