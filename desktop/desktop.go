// Package desktop talks to the Linux desktop over D-Bus: its appearance
// (dark or light, the accent color), notifications, file dialogs, and
// the media keys and player controls (MediaPlayer, MPRIS).
// They're separate from the toolkit so an app that doesn't need them
// doesn't connect to D-Bus.
//
// Appearance and file dialogs go through the XDG desktop portal (as in a
// Flatpak); notifications through org.freedesktop.Notifications, which
// has replacement and actions.
package desktop

import (
	"sync"

	"github.com/godbus/dbus/v5"
)

var (
	busOnce sync.Once
	bus     *dbus.Conn
	busErr  error
)

// session is the session bus, connected once, shared.
func session() (*dbus.Conn, error) {
	busOnce.Do(func() {
		bus, busErr = dbus.SessionBusPrivate()
		if busErr == nil {
			if busErr = bus.Auth(nil); busErr == nil {
				busErr = bus.Hello()
			}
		}
	})
	return bus, busErr
}

// signals delivers the session bus's signals matching opts to f, on its
// own goroutine, until stop is called.
func signals(opts []dbus.MatchOption, f func(*dbus.Signal)) (stop func(), err error) {
	return signalsOf([][]dbus.MatchOption{opts}, f)
}

// signalsOf is signals for several match rules, all to f.
func signalsOf(matches [][]dbus.MatchOption, f func(*dbus.Signal)) (stop func(), err error) {
	conn, err := session()
	if err != nil {
		return nil, err
	}
	for i, opts := range matches {
		if err := conn.AddMatchSignal(opts...); err != nil {
			for _, o := range matches[:i] {
				conn.RemoveMatchSignal(o...)
			}
			return nil, err
		}
	}
	ch := make(chan *dbus.Signal, 16)
	conn.Signal(ch)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-ch:
				f(s)
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			conn.RemoveSignal(ch)
			for _, opts := range matches {
				conn.RemoveMatchSignal(opts...)
			}
			close(done)
		})
	}, nil
}

const (
	portalName = "org.freedesktop.portal.Desktop"
	portalPath = dbus.ObjectPath("/org/freedesktop/portal/desktop")
)
