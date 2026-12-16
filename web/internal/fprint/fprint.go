// Package fprint checks the person's fingerprint with fprintd (over the
// system bus): their finger on the reader matches one they've enrolled.
package fprint

import (
	"context"
	"errors"
	"fmt"

	"github.com/godbus/dbus/v5"
)

const (
	service = "net.reactivated.Fprint"
	manager = dbus.ObjectPath("/net/reactivated/Fprint/Manager")
	device  = "net.reactivated.Fprint.Device."
)

// ErrNone is no fprintd, no reader, or no finger enrolled.
var ErrNone = errors.New("fprint: no fingerprint reader with a finger enrolled")

// Reader is a fingerprint reader with fingers enrolled.
type Reader struct {
	conn *dbus.Conn
	dev  dbus.ObjectPath
}

// Open is the system's default reader, if fprintd has one with one of
// the person's fingers enrolled.
func Open() (*Reader, error) {
	c, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, ErrNone
	}
	r, err := OpenOn(c)
	if err != nil {
		c.Close()
	}
	return r, err
}

// OpenOn uses conn's fprintd (conn is the reader's to close).
func OpenOn(conn *dbus.Conn) (*Reader, error) {
	var owned bool
	var names []string
	conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, service).Store(&owned)
	conn.BusObject().Call("org.freedesktop.DBus.ListActivatableNames", 0).Store(&names)
	found := owned
	for _, n := range names {
		found = found || n == service
	}
	if !found {
		return nil, ErrNone
	}
	var dev dbus.ObjectPath
	if err := conn.Object(service, manager).Call(service+".Manager.GetDefaultDevice", 0).Store(&dev); err != nil {
		return nil, ErrNone
	}
	var fingers []string
	if err := conn.Object(service, dev).Call(device+"ListEnrolledFingers", 0, "").Store(&fingers); err != nil || len(fingers) == 0 {
		return nil, ErrNone
	}
	return &Reader{conn: conn, dev: dev}, nil
}

// Close lets go of the bus.
func (r *Reader) Close() error { return r.conn.Close() }

// Verify waits for a finger on the reader: matched says it's one
// enrolled. A scan that can't be read is tried again; a finger that
// doesn't match is, tries times in all. status hears fprintd's results
// as they come ("verify-retry-scan", "verify-no-match"…). ctx's end
// stops it (an error).
func (r *Reader) Verify(ctx context.Context, tries int, status func(string)) (matched bool, err error) {
	dev := r.conn.Object(service, r.dev)
	if err := dev.Call(device+"Claim", 0, "").Err; err != nil {
		return false, fmt.Errorf("fprint: %v", err)
	}
	defer dev.Call(device+"Release", 0)
	ch := make(chan *dbus.Signal, 8)
	r.conn.Signal(ch)
	defer r.conn.RemoveSignal(ch)
	opt := []dbus.MatchOption{dbus.WithMatchObjectPath(r.dev), dbus.WithMatchInterface("net.reactivated.Fprint.Device"), dbus.WithMatchMember("VerifyStatus")}
	if err := r.conn.AddMatchSignal(opt...); err != nil {
		return false, err
	}
	defer r.conn.RemoveMatchSignal(opt...)
	for try := 0; try < max(1, tries); try++ {
		if err := dev.Call(device+"VerifyStart", 0, "any").Err; err != nil {
			return false, fmt.Errorf("fprint: %v", err)
		}
		result, err := r.wait(ctx, ch, status)
		dev.Call(device+"VerifyStop", 0)
		if err != nil {
			return false, err
		}
		switch result {
		case "verify-match":
			return true, nil
		case "verify-no-match":
			continue
		default:
			return false, fmt.Errorf("fprint: %s", result)
		}
	}
	return false, nil
}

// wait waits for a verification's last result.
func (r *Reader) wait(ctx context.Context, ch chan *dbus.Signal, status func(string)) (string, error) {
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case s := <-ch:
			if s.Path != r.dev || s.Name != "net.reactivated.Fprint.Device.VerifyStatus" || len(s.Body) < 2 {
				continue
			}
			result, _ := s.Body[0].(string)
			done, _ := s.Body[1].(bool)
			if status != nil {
				status(result)
			}
			if done {
				return result, nil
			}
		}
	}
}
