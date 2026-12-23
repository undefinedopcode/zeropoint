package web

import (
	"os"
	"strings"
	"testing"
)

// Cues of a WebVTT file a <track> loads, and those scripts make: their
// settings, their text as HTML, a media element's list of tracks and
// its default track's selection.
func TestTextTracks(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://m.test/": `<!doctype html><video id=v>
<track id=a src="a.vtt" kind=captions default>
<track id=b src="a.vtt" kind=subtitles>
<track id=bad src="bad.vtt" kind=metadata default>
</video>
<script>
var log = [];
a.onload = function () { log.push("a:load"); };
bad.onerror = function () { log.push("bad:error"); };
v.textTracks.onaddtrack = function (e) { log.push("add:" + e.track.kind); };
</script>`,
		"https://m.test/a.vtt":   "WEBVTT\n\nREGION\nid:r1 width:40%\n\none\n00:01.000 --> 00:02.500 align:start position:10% line:-2 region:r1\n<v Bob>Hi &amp; <b>there</b></v>\n\n00:00.500 --> 00:03.000\n<i>first</i><00:00:01.000> later\n",
		"https://m.test/bad.vtt": "NOT VTT\n",
	}}
	z := scripted(t, s, "https://m.test/")
	waitJS(t, z, `a.readyState === 2 && bad.readyState === 3`)
	if got := eval(t, z, `[v.textTracks.length, a.track.mode, b.track.mode, bad.track.mode, b.track.cues, log.slice().sort().join()].join(" ")`); got != "3 showing disabled hidden  a:load,add:captions,add:metadata,add:subtitles,bad:error" {
		t.Errorf("tracks: %s", got)
	}
	if got := eval(t, z, `var c = a.track.cues; [c.length, c[0].startTime, c[1].id, c[1].align, c[1].position, c[1].line, c[1].region && c[1].region.width, c.getCueById("one") === c[1]].join(" ")`); got != "2 0.5 one start 10 -2 40 true" {
		t.Errorf("cues: %s", got)
	}
	html := func(js string) string {
		return eval(t, z, `var d = document.createElement("div"); d.appendChild(`+js+`.getCueAsHTML()); d.innerHTML`)
	}
	if got := html(`a.track.cues[1]`); got != `<span title="Bob">Hi &amp; <b>there</b></span>` {
		t.Errorf("as HTML: %s", got)
	}
	if got := html(`a.track.cues[0]`); got != `<i>first</i><?timestamp 00:00:01.000?> later` {
		t.Errorf("as HTML: %s", got)
	}
	// Scripts' tracks and cues, kept in cue order.
	if got := eval(t, z, `var tt = v.addTextTrack("metadata", "m"); tt.addCue(new VTTCue(2, 3, "y")); var x = new VTTCue(1, 5, "x"); tt.addCue(x);
var r = [v.textTracks.length, tt.mode, tt.cues[0].text, tt.cues.length];
tt.removeCue(x);
try { tt.removeCue(x); } catch (e) { r.push(e.name); }
try { x.position = 101; } catch (e) { r.push(e.name); }
x.align = "bogus"; r.push(x.align, tt.cues.length); r.join(" ")`); got != "4 hidden x 2 NotFoundError IndexSizeError center 1" {
		t.Errorf("script's track: %s", got)
	}
}

// As a video plays, its cues are entered and exited in order (with
// cuechange on the track and its element), a cue it skipped past is
// entered and exited, and those showing are the engine's to draw.
func TestTextTrackCuesPlaying(t *testing.T) {
	clip, err := os.ReadFile("internal/media/testdata/clip-vp8.webm")
	if err != nil {
		t.Fatal(err)
	}
	s := &site{pages: map[string]string{
		"https://m.test/": `<!doctype html><video id=v src="clip.webm" muted>
<track id=tr src="c.vtt" kind=subtitles default>
</video>
<script>
var log = [], ready;
v.oncanplay = function () { ready = tr.readyState + ":" + tr.track.cues.length; };
tr.oncuechange = function () { log.push("change"); };
tr.onload = function () {
  for (var c of tr.track.cues) {
    c.onenter = function () { log.push(this.text + ":enter"); };
    c.onexit = function () { log.push(this.text + ":exit"); };
  }
};
</script>`,
		"https://m.test/clip.webm": string(clip),
		"https://m.test/c.vtt":     "WEBVTT\n\n00:00.000 --> 00:00.300\nA\n\n00:00.400 --> 00:00.400\nZ\n\n00:00.500 --> 00:00.700\n<b>B</b> b\n",
	}}
	z := scripted(t, s, "https://m.test/")
	waitJS(t, z, `v.readyState === 4 && log.length > 0`)
	// (the video waited for its default track before it could play)
	if got := eval(t, z, `ready + " " + log.join()`); got != "2:3 A:enter,change" {
		t.Errorf("before playing: %s", got)
	}
	e := z.scriptsOn()
	n := z.cur.dom.ByID("v")
	shown := func() string {
		var out []string
		for _, c := range e.mediaCueShows[n] {
			for _, r := range c.runs() {
				out = append(out, r.text)
				if r.bold {
					out = append(out, "(b)")
				}
			}
		}
		return strings.Join(out, "")
	}
	if got := shown(); got != "A" {
		t.Errorf("showing: %q", got)
	}
	eval(t, z, `v.play()`)
	waitJS(t, z, `v.ended`)
	if got := eval(t, z, `log.join()`); got != "A:enter,change,A:exit,change,Z:enter,Z:exit,change,<b>B</b> b:enter,change,<b>B</b> b:exit,change" {
		t.Errorf("playing: %s", got)
	}
	if got := shown(); got != "" {
		t.Errorf("showing at the end: %q", got)
	}
	// A seek into a cue enters it (and it's drawn).
	eval(t, z, `log = []; v.currentTime = 0.6`)
	waitJS(t, z, `!v.seeking && log.length >= 2`)
	if got := eval(t, z, `log.join() + " " + tr.track.activeCues.length`); got != "<b>B</b> b:enter,change 1" {
		t.Errorf("seeked: %s", got)
	}
	if got := shown(); got != "B(b) b" {
		t.Errorf("showing: %q", got)
	}
}
