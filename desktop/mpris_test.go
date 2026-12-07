package desktop

import (
	"bufio"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// privateBus starts a bus of the test's own (never the desktop's) and
// gives its address.
func privateBus(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("no dbus-daemon")
	}
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address=1",
		"--address=unix:path="+t.TempDir()+"/bus")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(line)
}

func connect(t *testing.T, addr string) *dbus.Conn {
	t.Helper()
	c, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestMediaPlayer(t *testing.T) {
	addr := privateBus(t)
	cmds := make(chan MediaCommand, 8)
	pos := 42 * time.Second
	m, err := newMediaPlayer(connect(t, addr), MediaPlayerOptions{
		Name: "zp-test", Identity: "Test", DesktopEntry: "test",
		Position: func() time.Duration { return pos },
		Command:  func(c MediaCommand) { cmds <- c },
	})
	if err != nil {
		t.Fatal(err)
	}
	if m.BusName() != "org.mpris.MediaPlayer2.zptest" {
		t.Fatalf("name %s", m.BusName())
	}
	// A second one (another instance) gets a name of its own.
	m2, err := newMediaPlayer(connect(t, addr), MediaPlayerOptions{Name: "zp-test"})
	if err != nil || !strings.Contains(m2.BusName(), ".instance") {
		t.Fatalf("second: %v %v", m2, err)
	}

	cl := connect(t, addr)
	all := make(chan *dbus.Signal, 16)
	cl.Signal(all)
	sig := make(chan *dbus.Signal, 16) // the player's (not the bus's own)
	go func() {
		for s := range all {
			if s.Path == mprisPath {
				sig <- s
			}
		}
	}()
	if err := cl.AddMatchSignal(dbus.WithMatchObjectPath(mprisPath)); err != nil {
		t.Fatal(err)
	}
	obj := cl.Object(m.BusName(), mprisPath)
	get := func(iface, name string) any {
		t.Helper()
		v, err := obj.GetProperty(iface + "." + name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return v.Value()
	}
	if get(mprisPlayer, "PlaybackStatus") != "Stopped" || get(mprisRoot, "Identity") != "Test" {
		t.Fatal("start")
	}
	if p := get(mprisPlayer, "Position"); p != int64(42_000_000) {
		t.Fatalf("position %v", p)
	}

	tr := &Track{ID: "/music/a b.xm", Title: "A B", Length: 90 * time.Second, File: "/music/a b.xm"}
	m.Set(MediaState{Status: Playing, Track: tr, Loop: LoopPlaylist, Volume: 0.5,
		CanPlay: true, CanPause: true, CanSeek: true, CanNext: true})
	select {
	case s := <-sig:
		if s.Name != propsIface+".PropertiesChanged" || s.Body[0] != mprisPlayer {
			t.Fatalf("signal %v", s)
		}
		ch := s.Body[1].(map[string]dbus.Variant)
		if _, ok := ch["Rate"]; ok {
			t.Fatal("unchanged Rate sent")
		}
		md := ch["Metadata"].Value().(map[string]dbus.Variant)
		if md["xesam:url"].Value() != "file:///music/a%20b.xm" || md["mpris:length"].Value() != int64(90_000_000) ||
			md["xesam:title"].Value() != "A B" || ch["PlaybackStatus"].Value() != "Playing" {
			t.Fatalf("changed %v", ch)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no PropertiesChanged")
	}
	// The same again says nothing.
	m.Set(MediaState{Status: Playing, Track: &Track{ID: "/music/a b.xm", Title: "A B", Length: 90 * time.Second, File: "/music/a b.xm"},
		Loop: LoopPlaylist, Volume: 0.5, CanPlay: true, CanPause: true, CanSeek: true, CanNext: true})
	m.Seeked(3 * time.Second)
	if s := <-sig; s.Name != mprisPlayer+".Seeked" || s.Body[0] != int64(3_000_000) {
		t.Fatalf("after an unchanged Set: %v", s)
	}

	call := func(method string, args ...any) {
		t.Helper()
		if err := obj.Call(method, 0, args...).Err; err != nil {
			t.Fatalf("%s: %v", method, err)
		}
	}
	want := func(c MediaCommand) {
		t.Helper()
		select {
		case got := <-cmds:
			if got != c {
				t.Fatalf("got %+v, want %+v", got, c)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %+v", c)
		}
	}
	call(mprisPlayer + ".PlayPause")
	want(MediaCommand{Kind: MediaPlayPause})
	call(mprisPlayer+".Seek", int64(-5_000_000))
	want(MediaCommand{Kind: MediaSeek, Offset: -5 * time.Second})
	call(mprisPlayer+".SetPosition", dbus.ObjectPath("/org/zeropoint/track/other"), int64(1))
	call(mprisPlayer+".SetPosition", trackPath(tr.ID), int64(7_000_000))
	want(MediaCommand{Kind: MediaSetPosition, Position: 7 * time.Second}) // (not the other track's)
	if err := obj.SetProperty(mprisPlayer+".LoopStatus", dbus.MakeVariant("Track")); err != nil {
		t.Fatal(err)
	}
	want(MediaCommand{Kind: MediaSetLoop, Loop: LoopTrack})
	if err := obj.SetProperty(mprisPlayer+".Volume", dbus.MakeVariant(1.5)); err != nil {
		t.Fatal(err)
	}
	want(MediaCommand{Kind: MediaSetVolume, Volume: 1})
	if obj.SetProperty(mprisPlayer+".LoopStatus", dbus.MakeVariant("Sometimes")) == nil ||
		obj.SetProperty(mprisPlayer+".PlaybackStatus", dbus.MakeVariant("Playing")) == nil {
		t.Fatal("took a bad value, or a read-only property")
	}
	if obj.Call(mprisPlayer+".OpenUri", 0, "file:///x").Err == nil {
		t.Fatal("OpenUri with no schemes")
	}
	var xml string
	if err := obj.Call("org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&xml); err != nil ||
		!strings.Contains(xml, "org.mpris.MediaPlayer2.Player") {
		t.Fatalf("introspect: %v", err)
	}
	m.Close()
	if err := obj.Call(mprisPlayer+".Play", 0).Err; err == nil {
		t.Fatal("still there after Close")
	}
}
