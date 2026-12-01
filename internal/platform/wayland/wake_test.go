//go:build linux

package wayland

import (
	"os"
	"sync"
	"testing"
)

// Waking from other goroutines while the display closes, as a terminal's
// reader can when its window closes, must not reach the closed display.
func TestWakeDuringClose(t *testing.T) {
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no Wayland display")
	}
	for range 20 {
		d, err := Open()
		if err != nil {
			t.Skip(err)
		}
		var wg sync.WaitGroup
		stop := make(chan struct{})
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					select {
					case <-stop:
						return
					default:
						d.Wake()
					}
				}
			}()
		}
		d.Close()
		d.Wake() // after: nothing
		close(stop)
		wg.Wait()
	}
}
