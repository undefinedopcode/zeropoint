package fprint

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func privateBus(t *testing.T) string {
	t.Helper()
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
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(line)
}

// fakeDevice is fprintd's reader: each verification's results are the
// next of scans (the last done).
type fakeDevice struct {
	conn    *dbus.Conn
	mu      sync.Mutex
	fingers []string
	scans   [][]string
	claimed bool
	log     []string
}

const devPath = dbus.ObjectPath("/net/reactivated/Fprint/Device/0")

func (d *fakeDevice) GetDefaultDevice() (dbus.ObjectPath, *dbus.Error) { return devPath, nil }

func (d *fakeDevice) ListEnrolledFingers(user string) ([]string, *dbus.Error) {
	if len(d.fingers) == 0 {
		return nil, dbus.NewError("net.reactivated.Fprint.Error.NoEnrolledPrints", nil)
	}
	return d.fingers, nil
}

func (d *fakeDevice) Claim(user string) *dbus.Error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.claimed = true
	d.log = append(d.log, "claim")
	return nil
}

func (d *fakeDevice) Release() *dbus.Error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.claimed = false
	d.log = append(d.log, "release")
	return nil
}

func (d *fakeDevice) VerifyStart(finger string) *dbus.Error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.log = append(d.log, "start:"+finger)
	if !d.claimed || len(d.scans) == 0 {
		return dbus.NewError("net.reactivated.Fprint.Error.Internal", nil)
	}
	scan := d.scans[0]
	d.scans = d.scans[1:]
	go func() {
		for i, r := range scan {
			time.Sleep(5 * time.Millisecond)
			d.conn.Emit(devPath, "net.reactivated.Fprint.Device.VerifyStatus", r, i == len(scan)-1)
		}
	}()
	return nil
}

func (d *fakeDevice) VerifyStop() *dbus.Error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.log = append(d.log, "stop")
	return nil
}

func fake(t *testing.T, fingers []string, scans ...[]string) (string, *fakeDevice) {
	addr := privateBus(t)
	c, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	d := &fakeDevice{conn: c, fingers: fingers, scans: scans}
	c.Export(d, "/net/reactivated/Fprint/Manager", "net.reactivated.Fprint.Manager")
	c.Export(d, devPath, "net.reactivated.Fprint.Device")
	if _, err := c.RequestName("net.reactivated.Fprint", 0); err != nil {
		t.Fatal(err)
	}
	return addr, d
}

func open(t *testing.T, addr string) (*Reader, error) {
	c, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	r, err := OpenOn(c)
	if err != nil {
		c.Close()
	} else {
		t.Cleanup(func() { r.Close() })
	}
	return r, err
}

// A finger that matches (after a scan to try again) verifies; one that
// doesn't, as many times as it's tried, doesn't; the reader's claimed
// and let go each time. No reader, or no finger enrolled, is ErrNone.
func TestVerify(t *testing.T) {
	addr, d := fake(t, []string{"right-index-finger"},
		[]string{"verify-retry-scan", "verify-match"},
		[]string{"verify-no-match"}, []string{"verify-no-match"},
		[]string{"verify-disconnected"})
	r, err := open(t, addr)
	if err != nil {
		t.Fatal(err)
	}
	var heard []string
	if ok, err := r.Verify(context.Background(), 3, func(s string) { heard = append(heard, s) }); !ok || err != nil {
		t.Errorf("match: %v %v", ok, err)
	}
	if ok, err := r.Verify(context.Background(), 2, nil); ok || err != nil {
		t.Errorf("no match: %v %v", ok, err)
	}
	if ok, err := r.Verify(context.Background(), 2, nil); ok || err == nil {
		t.Errorf("disconnected: %v %v", ok, err)
	}
	d.mu.Lock()
	log := strings.Join(d.log, ",")
	d.mu.Unlock()
	if strings.Join(heard, ",") != "verify-retry-scan,verify-match" ||
		log != "claim,start:any,stop,release,claim,start:any,stop,start:any,stop,release,claim,start:any,stop,release" {
		t.Errorf("heard %v; %s", heard, log)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	d.mu.Lock()
	d.scans = [][]string{{}}
	d.mu.Unlock()
	if _, err := r.Verify(ctx, 1, nil); err == nil {
		t.Error("no finger came, and it didn't time out")
	}

	addr, _ = fake(t, nil)
	if _, err := open(t, addr); err != ErrNone {
		t.Errorf("none enrolled: %v", err)
	}
	if _, err := open(t, privateBus(t)); err != ErrNone {
		t.Errorf("no fprintd: %v", err)
	}
}

// With ZP_REAL_FPRINT=1, the person touches the system's reader.
func TestRealReader(t *testing.T) {
	if os.Getenv("ZP_REAL_FPRINT") != "1" {
		t.Skip("ZP_REAL_FPRINT not set")
	}
	r, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	t.Log("touch the fingerprint reader")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ok, err := r.Verify(ctx, 3, func(s string) { t.Log(s) })
	t.Logf("matched %v (%v)", ok, err)
	if err != nil {
		t.Fatal(err)
	}
}
