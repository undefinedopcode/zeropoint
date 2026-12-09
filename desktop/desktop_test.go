package desktop

import (
	"os"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	zp "github.com/undefinedopcode/zeropoint"
)

func TestApply(t *testing.T) {
	var a Appearance
	if !a.apply(gnomeAnimations, dbus.MakeVariant(false)) || !a.ReducedMotion ||
		!a.apply(kdeAnimations, dbus.MakeVariant("1.5")) || a.ReducedMotion ||
		!a.apply(kdeAnimations, dbus.MakeVariant(0.0)) || !a.ReducedMotion {
		t.Fatal("reduced motion")
	}
	if !a.apply("color-scheme", dbus.MakeVariant(uint32(1))) || a.Scheme != Dark {
		t.Fatalf("scheme %+v", a)
	}
	// Wrapped in another variant, as older portals send it.
	if !a.apply("color-scheme", dbus.MakeVariant(dbus.MakeVariant(uint32(2)))) || a.Scheme != Light {
		t.Fatalf("wrapped %+v", a)
	}
	accent := dbus.MakeVariant([]any{0.5, 0.25, 1.0})
	if !a.apply("accent-color", accent) || a.Accent.Hex() != "#8040ff" {
		t.Fatalf("accent %s", a.Accent.Hex())
	}
	if !a.apply("accent-color", dbus.MakeVariant([]any{-1.0, 0.0, 0.0})) || a.Accent.A != 0 {
		t.Fatalf("no accent %+v", a.Accent)
	}
	if a.apply("color-scheme", dbus.MakeVariant("dark")) {
		t.Fatal("took a string")
	}
}

func TestOptions(t *testing.T) {
	o := FileDialog{AcceptLabel: "Import", Folder: "/tmp",
		Filters: []FileFilter{{Name: "Schemes", Patterns: []string{"*.colorscheme", "*.conf"}}}}.options()
	fs, ok := o["filters"].Value().([]filter)
	if !ok || len(fs) != 1 || len(fs[0].Rules) != 2 || fs[0].Rules[1].Pattern != "*.conf" {
		t.Fatalf("filters %#v", o["filters"])
	}
	if sig := o["filters"].Signature().String(); sig != "a(sa(us))" {
		t.Fatalf("filter signature %s", sig)
	}
	if b, _ := o["current_folder"].Value().([]byte); string(b) != "/tmp\x00" {
		t.Fatalf("folder %q", b)
	}
}

// The rest talk to the session's desktop, when there is one.

func live(t *testing.T) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no session bus")
	}
	if _, err := session(); err != nil {
		t.Skip(err)
	}
}

func TestReadAppearance(t *testing.T) {
	live(t)
	a, err := ReadAppearance()
	if err != nil {
		t.Skip("no settings portal:", err)
	}
	t.Logf("appearance %+v (accent %s)", a, a.Accent.Hex())
}

func TestNotify(t *testing.T) {
	live(t)
	if os.Getenv("ZEROPOINT_NOTIFY_TEST") == "" {
		t.Skip("shows a notification: set ZEROPOINT_NOTIFY_TEST=1")
	}
	closed := make(chan NotificationEvent, 4)
	stop, err := WatchNotifications(func(e NotificationEvent) {
		if e.Closed {
			closed <- e
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	id, err := Notify(Notification{App: "zeropoint test", Title: "zeropoint", Body: "a test notification",
		Actions: []Action{{"default", "Open"}}, Urgency: UrgencyLow})
	if err != nil {
		t.Fatal(err)
	}
	// Replacing keeps the ID.
	id2, err := Notify(Notification{App: "zeropoint test", Title: "zeropoint", Body: "replaced", Replaces: id, Urgency: UrgencyLow})
	if err != nil || id2 != id {
		t.Fatalf("replaced as %d (was %d): %v", id2, id, err)
	}
	time.Sleep(1500 * time.Millisecond)
	if err := CloseNotification(id); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-closed:
		if e.ID != id || e.Reason != 3 {
			t.Fatalf("closed %+v", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no NotificationClosed")
	}
}

// On macOS the theme is the Mac look's colours, light or dark as the
// system is, in its accent; the base's fonts and metrics stay.
func TestMacTheme(t *testing.T) {
	base := zp.DarkTheme
	base.Font, base.Radius = "Base Sans", 7
	pink := zp.Hex("#F74F9E")
	light := Appearance{Desktop: "macOS", Scheme: Light, Accent: pink}.Theme(&base)
	dark := Appearance{Desktop: "macOS", Scheme: Dark, Accent: pink}.Theme(&base)
	if !light.IsLight() || dark.IsLight() {
		t.Errorf("light %v, dark %v", light.IsLight(), dark.IsLight())
	}
	if light.Accent != pink || dark.Accent != pink {
		t.Errorf("accents %v %v", light.Accent, dark.Accent)
	}
	if light.Font != "Base Sans" || light.Radius != 7 {
		t.Errorf("base's font %q, radius %v", light.Font, light.Radius)
	}
}

func TestMacExts(t *testing.T) {
	for _, c := range []struct {
		fs   []FileFilter
		want string
	}{
		{[]FileFilter{{Patterns: []string{"*.png", "*.jpg"}}, {Patterns: []string{"*.colorscheme"}}}, "png\njpg\ncolorscheme"},
		{[]FileFilter{{Patterns: []string{"*"}}, {Patterns: []string{"*.colorscheme"}}}, ""},
		{[]FileFilter{{Patterns: []string{"image/png"}, Mime: true}}, ""},
		{nil, ""},
	} {
		if got := macExts(c.fs); got != c.want {
			t.Errorf("%+v: %q, want %q", c.fs, got, c.want)
		}
	}
}
