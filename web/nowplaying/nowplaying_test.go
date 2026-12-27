package nowplaying

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web"
)

// A page's player on a bus of the test's own: what it shows, a command,
// its picture, and it going with the page.
func TestHub(t *testing.T) {
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("no dbus-daemon")
	}
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address=1", "--address=unix:path="+t.TempDir()+"/bus")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(addr))

	wav := make([]byte, 44+60*8000)
	copy(wav, "RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x40\x1f\x00\x00\x01\x00\x08\x00data")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	binary.LittleEndian.PutUint32(wav[40:], uint32(len(wav)-44))
	var pic bytes.Buffer
	png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 9, 9)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a.wav":
			http.ServeContent(w, r, "a.wav", time.Time{}, bytes.NewReader(wav))
		case "/p.png":
			w.Write(pic.Bytes())
		default:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<!doctype html><audio id=a src=a.wav autoplay></audio><script>
navigator.mediaSession.metadata = new MediaMetadata({ title: "Song", artist: "Band", artwork: [{ src: "p.png" }] });</script>`))
		}
	}))
	defer srv.Close()

	h := New("hubtest", "Hub test", "", nil)
	defer h.Close()
	z := web.NewZero(web.ZeroOptions{Fetcher: &web.NetFetcher{}, Scripts: true, Thread: true, AutoplayPolicy: web.AutoplayAllowed, NowPlaying: h.Changed})
	defer z.Close()
	z.Resize(400, 300, 1)
	z.Load(srv.URL)
	ts := text.New(1024, nil)
	conn, err := dbus.SessionBusPrivate()
	if err == nil {
		err = conn.Auth(nil)
	}
	if err == nil {
		err = conn.Hello()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	o := conn.Object("org.mpris.MediaPlayer2.hubtest", "/org/mpris/MediaPlayer2")
	get := func(p string) any {
		v, _ := o.GetProperty("org.mpris.MediaPlayer2.Player." + p)
		return v.Value()
	}
	wait := func(what string, f func() bool) {
		t.Helper()
		for range 150 {
			var st zp.WebState // (a window's frame)
			var l render.List
			z.Update(&st)
			z.Paint(canvasx.NewPainter(&l, ts, 400, 300, 1, time.Now(), false).(*zp.Painter))
			if f() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("never: %s (%v, %v)", what, get("PlaybackStatus"), get("Metadata"))
	}
	wait("playing", func() bool { return get("PlaybackStatus") == "Playing" })
	art := ""
	wait("its picture", func() bool {
		m, _ := get("Metadata").(map[string]dbus.Variant)
		art, _ = m["mpris:artUrl"].Value().(string)
		return art != "" && m["xesam:title"].Value() == "Song" && m["mpris:length"].Value() == int64(60e6)
	})
	if _, err := os.Stat(strings.TrimPrefix(art, "file://")); err != nil {
		t.Error(err)
	}
	o.Call("org.mpris.MediaPlayer2.Player.PlayPause", 0)
	wait("paused", func() bool { return get("PlaybackStatus") == "Paused" })
	z.Close()
	wait("gone", func() bool { return get("PlaybackStatus") == nil })
	if _, err := os.Stat(strings.TrimPrefix(art, "file://")); err == nil {
		t.Error("its picture's still there")
	}
}
