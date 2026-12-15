//go:build linux

package web

import (
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/jfreymuth/pulse"
	"github.com/jfreymuth/pulse/proto"

	"github.com/undefinedopcode/zeropoint/web/internal/v4l2"
)

// SystemCaptureDevices are the machine's: its cameras (Video4Linux2),
// and its microphones and speakers (the PulseAudio server's, or
// PipeWire's in its stead), as app (the name the sound server shows for
// what's recording). Pages only use them as the embedder's Permissions
// say.
func SystemCaptureDevices(app string) CaptureDevices {
	return &systemDevices{app: app}
}

type systemDevices struct {
	app string
	mu  sync.Mutex
	// cams: the cameras last listed (by ID), for their modes and paths
	cams map[string]v4l2.Camera
}

func (s *systemDevices) Devices() []CaptureDevice {
	var out []CaptureDevice
	// (microphones first, the default first of them: a page that takes
	// the first takes that)
	if c, err := pulse.NewClient(pulse.ClientApplicationName(s.app)); err == nil {
		out = append(out, pulseDevices(c)...)
		c.Close()
	}
	cams := v4l2.List()
	s.mu.Lock()
	s.cams = map[string]v4l2.Camera{}
	for _, c := range cams {
		s.cams[c.ID] = c
		out = append(out, CaptureDevice{ID: c.ID, Kind: "videoinput", Label: cameraLabel(c.Label), Group: "bus:" + c.Bus})
	}
	s.mu.Unlock()
	return out
}

// cameraLabel is a driver's card name as people know it: UVC's repeat
// themselves ("Integrated Camera: Integrated C").
func cameraLabel(card string) string {
	// (the second half's cut short, at 31 bytes, as often as not)
	if a, b, ok := strings.Cut(card, ": "); ok && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a)) {
		return a
	}
	return card
}

func pulseDevices(c *pulse.Client) []CaptureDevice {
	var def proto.GetServerInfoReply
	c.RawRequest(&proto.GetServerInfo{}, &def)
	group := func(card uint32, name string) string {
		if card != proto.Undefined {
			return "card:" + itoa(int(card))
		}
		return "sound:" + name
	}
	var mics, speakers []CaptureDevice
	var srcs proto.GetSourceInfoListReply
	if c.RawRequest(&proto.GetSourceInfoList{}, &srcs) == nil {
		for _, s := range srcs {
			// (a speaker's monitor's what's played, not a microphone)
			if s.MonitorSourceIndex != proto.Undefined || strings.HasSuffix(s.SourceName, ".monitor") {
				continue
			}
			d := CaptureDevice{ID: "pulse:" + s.SourceName, Kind: "audioinput", Label: s.Device, Group: group(s.CardIndex, s.SourceName)}
			if s.SourceName == def.DefaultSourceName {
				mics = append([]CaptureDevice{d}, mics...)
			} else {
				mics = append(mics, d)
			}
		}
	}
	var sinks proto.GetSinkInfoListReply
	if c.RawRequest(&proto.GetSinkInfoList{}, &sinks) == nil {
		for _, s := range sinks {
			d := CaptureDevice{ID: "pulse:" + s.SinkName, Kind: "audiooutput", Label: s.Device, Group: group(s.CardIndex, s.SinkName)}
			if s.SinkName == def.DefaultSinkName {
				speakers = append([]CaptureDevice{d}, speakers...)
			} else {
				speakers = append(speakers, d)
			}
		}
	}
	return append(mics, speakers...)
}

func (s *systemDevices) camera(id string) (v4l2.Camera, bool) {
	s.mu.Lock()
	c, ok := s.cams[id]
	s.mu.Unlock()
	if !ok {
		s.Devices()
		s.mu.Lock()
		c, ok = s.cams[id]
		s.mu.Unlock()
	}
	return c, ok
}

func (s *systemDevices) VideoModes(id string) []VideoMode {
	c, ok := s.camera(id)
	if !ok {
		return nil
	}
	out := make([]VideoMode, len(c.Modes))
	for i, m := range c.Modes {
		out[i] = VideoMode{m.Width, m.Height, m.FrameRate}
	}
	return out
}

// (microphones are recorded as one channel at 48 kHz: the sound server
// mixes down, and resamples, as need be)
func (s *systemDevices) AudioFormat(id string) AudioFormat { return AudioFormat{48000, 1} }

func (s *systemDevices) OpenVideo(id string, m VideoMode) (VideoCapture, error) {
	c, ok := s.camera(id)
	if !ok {
		return nil, errors.New("no such camera")
	}
	for _, x := range c.Modes {
		if x.Width == m.Width && x.Height == m.Height && x.FrameRate == m.FrameRate {
			return v4l2.Open(c.Path, x)
		}
	}
	return nil, v4l2.ErrNoMode
}

func (s *systemDevices) OpenAudio(id string) (AudioCapture, error) {
	name, ok := strings.CutPrefix(id, "pulse:")
	if !ok {
		return nil, errors.New("no such microphone")
	}
	c, err := pulse.NewClient(pulse.ClientApplicationName(s.app))
	if err != nil {
		return nil, err
	}
	src, err := c.SourceByID(name)
	if err != nil {
		c.Close()
		return nil, err
	}
	m := &pulseMic{c: c}
	m.cond = sync.NewCond(&m.mu)
	r, err := c.NewRecord(pulse.Float32Writer(m.heard), pulse.RecordSource(src), pulse.RecordSampleRate(48000), pulse.RecordLatency(0.02))
	if err != nil {
		c.Close()
		return nil, err
	}
	m.r = r
	r.Start()
	go m.watch()
	return m, nil
}

// pulseMic is a microphone recording: what it's heard, till it's read
// (two seconds of it at most).
type pulseMic struct {
	c      *pulse.Client
	r      *pulse.RecordStream
	mu     sync.Mutex
	cond   *sync.Cond
	buf    []float32
	closed bool
}

func (m *pulseMic) heard(p []float32) (int, error) {
	m.mu.Lock()
	m.buf = append(m.buf, p...)
	if over := len(m.buf) - 2*48000; over > 0 {
		m.buf = append(m.buf[:0], m.buf[over:]...)
	}
	m.cond.Broadcast()
	m.mu.Unlock()
	return len(p), nil
}

// watch notices the microphone's gone (unplugged, or the server's).
func (m *pulseMic) watch() {
	for {
		time.Sleep(200 * time.Millisecond)
		m.mu.Lock()
		closed := m.closed
		m.mu.Unlock()
		if closed {
			return
		}
		if m.r.Closed() {
			m.mu.Lock()
			m.closed = true
			m.cond.Broadcast()
			m.mu.Unlock()
			m.c.Close()
			return
		}
	}
}

func (m *pulseMic) Read(p []float32) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for len(m.buf) == 0 && !m.closed {
		m.cond.Wait()
	}
	if len(m.buf) == 0 {
		return 0, io.EOF
	}
	n := copy(p, m.buf)
	m.buf = append(m.buf[:0], m.buf[n:]...)
	return n, nil
}

func (m *pulseMic) Close() error {
	m.mu.Lock()
	was := m.closed
	m.closed = true
	m.cond.Broadcast()
	m.mu.Unlock()
	if !was {
		m.r.Close()
		m.c.Close()
	}
	return nil
}
