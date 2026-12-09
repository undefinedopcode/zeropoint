//go:build !darwin

package desktop

// The system's own notifications, where it has no D-Bus service: none
// here (ok false: D-Bus's).

func nativeNotify(Notification) (uint32, error, bool) { return 0, nil, false }
func nativeCloseNotification(uint32) (error, bool)    { return nil, false }
func nativeWatchNotifications(func(NotificationEvent)) (func(), error, bool) {
	return nil, nil, false
}
