package desktop

import (
	"errors"
	"testing"
)

// A body's markup is left out: a Mac's notifications are plain text.
func TestPlainText(t *testing.T) {
	for in, want := range map[string]string{
		"<b>make</b> needs you":                  "make needs you",
		`see <a href="x">the log</a> &amp; more`: "see the log & more",
		"a &lt;b&gt; tag":                        "a <b> tag",
	} {
		if got := plainText(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// Outside an app bundle (as tests run) nothing's posted: the system's
// notifications are an app's.
func TestNotifyNeedsBundle(t *testing.T) {
	if _, err := Notify(Notification{Title: "test"}); !errors.Is(err, ErrNoBundle) {
		t.Fatalf("Notify outside a bundle: %v", err)
	}
	if _, err := WatchNotifications(func(NotificationEvent) {}); !errors.Is(err, ErrNoBundle) {
		t.Fatalf("WatchNotifications outside a bundle: %v", err)
	}
}
