package desktop

import (
	"errors"
	"runtime"
	"sync"

	"github.com/godbus/dbus/v5"
)

// Notification is a desktop notification.
type Notification struct {
	App   string // the app's name, as the desktop shows it
	Icon  string // an icon name or file path
	Title string
	Body  string // may have simple markup: <b>, <i>, <a href>
	// Replaces is the ID of a notification this one replaces (0: none),
	// so a program's progress or repeated bell updates one notification.
	Replaces uint32
	// Actions are the buttons, ID then label; the ID "default" is a click
	// on the notification itself.
	Actions []Action
	Urgency Urgency
	// Timeout in milliseconds; 0: the desktop's default; -1: until
	// dismissed.
	Timeout int32
	// DesktopEntry is the app's .desktop file name without the extension,
	// so the desktop groups and ranks its notifications.
	DesktopEntry string
}

// Action is a notification button.
type Action struct{ ID, Label string }

// Urgency is a notification's urgency (the zero value is normal).
type Urgency byte

const (
	UrgencyNormal Urgency = iota
	UrgencyLow
	UrgencyCritical
)

// wire is the urgency as the spec numbers it.
func (u Urgency) wire() byte {
	switch u {
	case UrgencyLow:
		return 0
	case UrgencyCritical:
		return 2
	}
	return 1
}

// NotificationEvent reports what happened to a notification: an action
// was invoked (Action is its ID, "default" for a click), or it closed
// (Closed, with the desktop's reason: 1 expired, 2 dismissed, 3 closed by
// the app).
type NotificationEvent struct {
	ID     uint32
	Action string
	Closed bool
	Reason uint32
}

const (
	notifyName = "org.freedesktop.Notifications"
	notifyPath = dbus.ObjectPath("/org/freedesktop/Notifications")
)

// Notify shows a notification and returns its ID (for Replaces and
// CloseNotification, and to match NotificationEvents).
func Notify(n Notification) (uint32, error) {
	if id, err, ok := nativeNotify(n); ok {
		return id, err
	}
	conn, err := session()
	if err != nil {
		return 0, err
	}
	actions := make([]string, 0, 2*len(n.Actions))
	for _, a := range n.Actions {
		actions = append(actions, a.ID, a.Label)
	}
	hints := map[string]dbus.Variant{"urgency": dbus.MakeVariant(n.Urgency.wire())}
	if n.DesktopEntry != "" {
		hints["desktop-entry"] = dbus.MakeVariant(n.DesktopEntry)
	}
	var id uint32
	err = conn.Object(notifyName, notifyPath).Call(notifyName+".Notify", 0,
		n.App, n.Replaces, n.Icon, n.Title, n.Body, actions, hints, n.Timeout).Store(&id)
	return id, err
}

// CloseNotification closes a notification this app showed.
func CloseNotification(id uint32) error {
	if err, ok := nativeCloseNotification(id); ok {
		return err
	}
	conn, err := session()
	if err != nil {
		return err
	}
	return conn.Object(notifyName, notifyPath).Call(notifyName+".CloseNotification", 0, id).Err
}

// WatchNotifications calls f with what happens to notifications (this
// app's and others': match the IDs Notify returned), on its own
// goroutine, until stop is called.
func WatchNotifications(f func(NotificationEvent)) (stop func(), err error) {
	if stop, err, ok := nativeWatchNotifications(f); ok {
		return stop, err
	}
	return signals([]dbus.MatchOption{
		dbus.WithMatchInterface(notifyName),
		dbus.WithMatchObjectPath(notifyPath),
	}, func(s *dbus.Signal) {
		switch s.Name {
		case notifyName + ".ActionInvoked":
			if len(s.Body) == 2 {
				id, _ := s.Body[0].(uint32)
				key, _ := s.Body[1].(string)
				f(NotificationEvent{ID: id, Action: key})
			}
		case notifyName + ".NotificationClosed":
			if len(s.Body) == 2 {
				id, _ := s.Body[0].(uint32)
				reason, _ := s.Body[1].(uint32)
				f(NotificationEvent{ID: id, Closed: true, Reason: reason})
			}
		}
	})
}

// InhibitNotifications asks the desktop to hold back notifications (Do
// Not Disturb) until release is called: while the user's focusing, say.
// The app's own critical ones still come. desktopEntry and reason are
// what the desktop shows of why ("zerotask", "Focusing on the report").
// KDE Plasma has it; elsewhere it's an error. The desktop ends it if the
// app quits.
func InhibitNotifications(desktopEntry, reason string) (release func(), err error) {
	if runtime.GOOS == "darwin" {
		return nil, errors.New("desktop: macOS has no notification inhibit for apps")
	}
	conn, err := session()
	if err != nil {
		return nil, err
	}
	obj := conn.Object(notifyName, notifyPath)
	var cookie uint32
	if err := obj.Call(notifyName+".Inhibit", 0, desktopEntry, reason, map[string]dbus.Variant{}).Store(&cookie); err != nil {
		return nil, err
	}
	var once sync.Once
	return func() {
		once.Do(func() { obj.Call(notifyName+".UnInhibit", 0, cookie) })
	}, nil
}
