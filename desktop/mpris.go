package desktop

import (
	"fmt"
	"hash/fnv"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
)

// A MediaPlayer is an app's player as the desktop sees it (MPRIS; on a
// Mac, its Now Playing): the media keys, the panel's and lock screen's
// player controls, and playerctl drive it, and they show what it's
// playing. The app says what
// it's doing with Set, and hears what the desktop asks for through the
// func it was made with.

// PlaybackStatus is whether a player's playing.
type PlaybackStatus byte

const (
	Stopped PlaybackStatus = iota
	Playing
	Paused
)

func (s PlaybackStatus) String() string {
	return [...]string{"Stopped", "Playing", "Paused"}[s]
}

// LoopStatus is what a player does at the end of a track.
type LoopStatus byte

const (
	LoopNone     LoopStatus = iota // goes on to the next, and stops after the last
	LoopTrack                      // plays it again
	LoopPlaylist                   // goes on, and after the last to the first
)

func (l LoopStatus) String() string {
	return [...]string{"None", "Track", "Playlist"}[l]
}

func parseLoop(s string) (LoopStatus, bool) {
	for l := range LoopPlaylist + 1 {
		if l.String() == s {
			return l, true
		}
	}
	return 0, false
}

// Track is what a player's playing.
type Track struct {
	// ID tells this track from others (a path, say); it needn't be an
	// object path, it's made one.
	ID     string
	Title  string
	Artist []string
	Album  string
	Length time.Duration
	// File is the track's file (or URL is where it's from).
	File, URL string
	ArtURL    string // its cover's address (file:// for a file)
}

// MediaState is what a player's doing and can do.
type MediaState struct {
	Status  PlaybackStatus
	Track   *Track // nil: none
	Loop    LoopStatus
	Shuffle bool
	Volume  float64 // 0..1

	CanPlay, CanPause, CanSeek bool
	CanNext, CanPrevious       bool
	CanQuit, CanRaise          bool
}

// MediaCommand is what the desktop asks a player to do.
type MediaCommand struct {
	Kind MediaCommandKind
	// Seek: by how much (it may be negative). SetPosition: to where.
	Offset, Position time.Duration
	Loop             LoopStatus // SetLoop
	Shuffle          bool       // SetShuffle
	Volume           float64    // SetVolume
	URI              string     // OpenURI
}

type MediaCommandKind byte

const (
	MediaPlay MediaCommandKind = iota
	MediaPause
	MediaPlayPause
	MediaStop
	MediaNext
	MediaPrevious
	MediaSeek
	MediaSetPosition
	MediaSetLoop
	MediaSetShuffle
	MediaSetVolume
	MediaOpenURI
	MediaRaise
	MediaQuit
)

// MediaPlayerOptions make a MediaPlayer.
type MediaPlayerOptions struct {
	// Name is the bus name's last part (org.mpris.MediaPlayer2.Name):
	// the app's, in letters and digits. A second instance gets
	// ".instance" and its process ID added.
	Name string
	// Identity is the name the desktop shows ("zerotracker").
	Identity string
	// DesktopEntry is the app's .desktop file's name, no extension (for
	// its icon).
	DesktopEntry string
	// Position is how far into the track the player is, asked for when
	// the desktop wants it (on any goroutine).
	Position func() time.Duration
	// Command is called, on the bus's goroutine, with what the desktop
	// asks for. It shouldn't block: hand it to the app's loop.
	Command func(MediaCommand)
	// URISchemes and MIMETypes are what OpenURI takes (none: it isn't
	// offered).
	URISchemes, MIMETypes []string
}

// MediaPlayer is a player on the session bus, or the Mac's Now Playing.
type MediaPlayer struct {
	conn   *dbus.Conn
	name   string
	opts   MediaPlayerOptions
	native nativePlayer // the system's own (the Mac's): no bus

	mu    sync.Mutex
	state MediaState
	props map[string]map[string]dbus.Variant // by interface
}

const (
	mprisPath   = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	mprisRoot   = "org.mpris.MediaPlayer2"
	mprisPlayer = "org.mpris.MediaPlayer2.Player"
	propsIface  = "org.freedesktop.DBus.Properties"
)

// nativePlayer is a system's own player controls (the Mac's).
type nativePlayer interface {
	set(MediaState, time.Duration)
	seeked(time.Duration)
	close()
}

// NewMediaPlayer puts a player on the session bus (on a Mac, makes it the
// app's Now Playing). It's stopped, with no track, until Set says
// otherwise.
func NewMediaPlayer(o MediaPlayerOptions) (*MediaPlayer, error) {
	if n := newNativePlayer(o); n != nil {
		return &MediaPlayer{opts: o, native: n}, nil
	}
	conn, err := dbus.SessionBusPrivate()
	if err != nil {
		return nil, err
	}
	if err = conn.Auth(nil); err == nil {
		err = conn.Hello()
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	m, err := newMediaPlayer(conn, o)
	if err != nil {
		conn.Close()
	}
	return m, err
}

// newMediaPlayer is NewMediaPlayer on conn (its own: Close closes it).
func newMediaPlayer(conn *dbus.Conn, o MediaPlayerOptions) (*MediaPlayer, error) {
	m := &MediaPlayer{conn: conn, opts: o}
	m.props = m.properties(MediaState{})
	h := mprisHandler{m}
	for _, ex := range []struct {
		v     any
		names map[string]string
		iface string
	}{
		{rootMethods{h}, nil, mprisRoot},
		{playerMethods{h}, map[string]string{"SeekBy": "Seek"}, mprisPlayer},
		{propMethods{h}, nil, propsIface},
		{introspect.Introspectable(mprisIntrospection), nil, "org.freedesktop.DBus.Introspectable"},
	} {
		if err := conn.ExportWithMap(ex.v, ex.names, mprisPath, ex.iface); err != nil {
			return nil, err
		}
	}
	base := "org.mpris.MediaPlayer2." + busNamePart(o.Name)
	for _, name := range []string{base, fmt.Sprintf("%s.instance%d", base, os.Getpid())} {
		reply, err := conn.RequestName(name, dbus.NameFlagDoNotQueue)
		if err != nil {
			return nil, err
		}
		if reply == dbus.RequestNameReplyPrimaryOwner {
			m.name = name
			return m, nil
		}
	}
	return nil, fmt.Errorf("mpris: %s is taken", base)
}

// busNamePart is s as a bus name's element may be: letters, digits and _,
// not starting with a digit.
func busNamePart(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_', r >= '0' && r <= '9' && b.Len() > 0:
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "app"
	}
	return b.String()
}

// BusName is the name the player has on the bus.
func (m *MediaPlayer) BusName() string { return m.name }

// Close takes the player off the bus.
func (m *MediaPlayer) Close() error {
	if m.native != nil {
		m.native.close()
		return nil
	}
	m.conn.ReleaseName(m.name)
	return m.conn.Close()
}

// Set says what the player's doing; the desktop's told what changed.
func (m *MediaPlayer) Set(s MediaState) {
	m.mu.Lock()
	if mediaStateEqual(m.state, s) {
		m.mu.Unlock()
		return
	}
	m.state = s
	if m.native != nil {
		m.mu.Unlock()
		var pos time.Duration
		if m.opts.Position != nil {
			pos = m.opts.Position()
		}
		m.native.set(s, pos)
		return
	}
	old, now := m.props, m.properties(s)
	m.props = now
	m.mu.Unlock()
	for iface, ps := range now {
		changed := map[string]dbus.Variant{}
		for k, v := range ps {
			if o, ok := old[iface][k]; !ok || !variantEqual(o, v) {
				changed[k] = v
			}
		}
		if len(changed) > 0 {
			m.conn.Emit(mprisPath, propsIface+".PropertiesChanged", iface, changed, []string{})
		}
	}
}

// Seeked tells the desktop the position jumped (a seek, or the track
// started again), so it doesn't go on from where it was.
func (m *MediaPlayer) Seeked(pos time.Duration) {
	if m.native != nil {
		m.native.seeked(pos)
		return
	}
	m.conn.Emit(mprisPath, mprisPlayer+".Seeked", pos.Microseconds())
}

func mediaStateEqual(a, b MediaState) bool {
	if (a.Track == nil) != (b.Track == nil) {
		return false
	}
	if a.Track != nil {
		ta, tb := *a.Track, *b.Track
		if ta.ID != tb.ID || ta.Title != tb.Title || ta.Album != tb.Album || ta.Length != tb.Length ||
			ta.File != tb.File || ta.URL != tb.URL || ta.ArtURL != tb.ArtURL || !slicesEqual(ta.Artist, tb.Artist) {
			return false
		}
	}
	a.Track, b.Track = nil, nil
	return a == b
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func variantEqual(a, b dbus.Variant) bool {
	return a.Signature() == b.Signature() && a.String() == b.String()
}

// properties are the two interfaces' properties in state s (Position
// aside: it's asked for).
func (m *MediaPlayer) properties(s MediaState) map[string]map[string]dbus.Variant {
	o := m.opts
	strs := func(a []string) dbus.Variant {
		if a == nil {
			a = []string{}
		}
		return dbus.MakeVariant(a)
	}
	root := map[string]dbus.Variant{
		"CanQuit":             dbus.MakeVariant(s.CanQuit),
		"CanRaise":            dbus.MakeVariant(s.CanRaise),
		"HasTrackList":        dbus.MakeVariant(false),
		"Identity":            dbus.MakeVariant(o.Identity),
		"SupportedUriSchemes": strs(o.URISchemes),
		"SupportedMimeTypes":  strs(o.MIMETypes),
	}
	if o.DesktopEntry != "" {
		root["DesktopEntry"] = dbus.MakeVariant(o.DesktopEntry)
	}
	has := s.Track != nil
	player := map[string]dbus.Variant{
		"PlaybackStatus": dbus.MakeVariant(s.Status.String()),
		"LoopStatus":     dbus.MakeVariant(s.Loop.String()),
		"Rate":           dbus.MakeVariant(1.0),
		"MinimumRate":    dbus.MakeVariant(1.0),
		"MaximumRate":    dbus.MakeVariant(1.0),
		"Shuffle":        dbus.MakeVariant(s.Shuffle),
		"Volume":         dbus.MakeVariant(max(0, s.Volume)),
		"Metadata":       dbus.MakeVariant(metadata(s.Track)),
		"CanGoNext":      dbus.MakeVariant(s.CanNext),
		"CanGoPrevious":  dbus.MakeVariant(s.CanPrevious),
		"CanPlay":        dbus.MakeVariant(s.CanPlay),
		"CanPause":       dbus.MakeVariant(s.CanPause),
		"CanSeek":        dbus.MakeVariant(s.CanSeek && has),
		"CanControl":     dbus.MakeVariant(true),
	}
	return map[string]map[string]dbus.Variant{mprisRoot: root, mprisPlayer: player}
}

// noTrack is the track ID of none.
const noTrack = dbus.ObjectPath("/org/mpris/MediaPlayer2/TrackList/NoTrack")

// trackPath is a track's ID as an object path: a hash of it (MPRIS keeps
// /org/mpris for itself).
func trackPath(id string) dbus.ObjectPath {
	h := fnv.New64a()
	h.Write([]byte(id))
	return dbus.ObjectPath(fmt.Sprintf("/org/zeropoint/track/t%016x", h.Sum64()))
}

func metadata(t *Track) map[string]dbus.Variant {
	if t == nil {
		return map[string]dbus.Variant{"mpris:trackid": dbus.MakeVariant(noTrack)}
	}
	md := map[string]dbus.Variant{"mpris:trackid": dbus.MakeVariant(trackPath(t.ID))}
	if t.Title != "" {
		md["xesam:title"] = dbus.MakeVariant(t.Title)
	}
	if len(t.Artist) > 0 {
		md["xesam:artist"] = dbus.MakeVariant(t.Artist)
	}
	if t.Album != "" {
		md["xesam:album"] = dbus.MakeVariant(t.Album)
	}
	if t.Length > 0 {
		md["mpris:length"] = dbus.MakeVariant(t.Length.Microseconds())
	}
	switch {
	case t.File != "":
		abs, err := filepath.Abs(t.File)
		if err != nil {
			abs = t.File
		}
		md["xesam:url"] = dbus.MakeVariant((&url.URL{Scheme: "file", Path: abs}).String())
	case t.URL != "":
		md["xesam:url"] = dbus.MakeVariant(t.URL)
	}
	if t.ArtURL != "" {
		md["mpris:artUrl"] = dbus.MakeVariant(t.ArtURL)
	}
	return md
}

// The exported methods: each interface's on its own type, as godbus
// exports every method of a value.

type mprisHandler struct{ m *MediaPlayer }

func (h mprisHandler) send(c MediaCommand) *dbus.Error {
	if h.m.opts.Command != nil {
		h.m.opts.Command(c)
	}
	return nil
}

func (h mprisHandler) current() MediaState {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return h.m.state
}

type rootMethods struct{ h mprisHandler }

func (r rootMethods) Raise() *dbus.Error { return r.h.send(MediaCommand{Kind: MediaRaise}) }
func (r rootMethods) Quit() *dbus.Error  { return r.h.send(MediaCommand{Kind: MediaQuit}) }

type playerMethods struct{ h mprisHandler }

func (p playerMethods) Next() *dbus.Error      { return p.h.send(MediaCommand{Kind: MediaNext}) }
func (p playerMethods) Previous() *dbus.Error  { return p.h.send(MediaCommand{Kind: MediaPrevious}) }
func (p playerMethods) Pause() *dbus.Error     { return p.h.send(MediaCommand{Kind: MediaPause}) }
func (p playerMethods) PlayPause() *dbus.Error { return p.h.send(MediaCommand{Kind: MediaPlayPause}) }
func (p playerMethods) Stop() *dbus.Error      { return p.h.send(MediaCommand{Kind: MediaStop}) }
func (p playerMethods) Play() *dbus.Error      { return p.h.send(MediaCommand{Kind: MediaPlay}) }

// SeekBy is Seek (vet wants a Seek to be io.Seeker's).
func (p playerMethods) SeekBy(us int64) *dbus.Error {
	return p.h.send(MediaCommand{Kind: MediaSeek, Offset: time.Duration(us) * time.Microsecond})
}

// SetPosition is ignored unless it's for the track playing, as the spec
// says (it was sent before the track changed).
func (p playerMethods) SetPosition(track dbus.ObjectPath, us int64) *dbus.Error {
	s := p.h.current()
	if s.Track == nil || track != trackPath(s.Track.ID) || us < 0 {
		return nil
	}
	return p.h.send(MediaCommand{Kind: MediaSetPosition, Position: time.Duration(us) * time.Microsecond})
}

func (p playerMethods) OpenUri(uri string) *dbus.Error {
	if len(p.h.m.opts.URISchemes) == 0 {
		return dbus.MakeFailedError(fmt.Errorf("opening addresses isn't supported"))
	}
	return p.h.send(MediaCommand{Kind: MediaOpenURI, URI: uri})
}

type propMethods struct{ h mprisHandler }

var errNoProperty = dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", []any{"no such property"})

func (p propMethods) all(iface string) (map[string]dbus.Variant, *dbus.Error) {
	m := p.h.m
	m.mu.Lock()
	ps, ok := m.props[iface]
	ps = maps.Clone(ps)
	m.mu.Unlock()
	if !ok {
		return nil, dbus.NewError("org.freedesktop.DBus.Error.UnknownInterface", []any{iface})
	}
	if iface == mprisPlayer {
		var pos time.Duration
		if m.opts.Position != nil {
			pos = m.opts.Position()
		}
		ps["Position"] = dbus.MakeVariant(pos.Microseconds())
	}
	return ps, nil
}

func (p propMethods) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	ps, err := p.all(iface)
	if err != nil {
		return dbus.Variant{}, err
	}
	v, ok := ps[name]
	if !ok {
		return dbus.Variant{}, errNoProperty
	}
	return v, nil
}

func (p propMethods) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	return p.all(iface)
}

// Set takes the player's writable properties: LoopStatus, Shuffle and
// Volume (the player says in its next Set whether it took them).
func (p propMethods) Set(iface, name string, v dbus.Variant) *dbus.Error {
	if iface != mprisPlayer {
		return errNoProperty
	}
	bad := dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"bad value for " + name})
	switch name {
	case "LoopStatus":
		s, _ := v.Value().(string)
		l, ok := parseLoop(s)
		if !ok {
			return bad
		}
		return p.h.send(MediaCommand{Kind: MediaSetLoop, Loop: l})
	case "Shuffle":
		b, ok := v.Value().(bool)
		if !ok {
			return bad
		}
		return p.h.send(MediaCommand{Kind: MediaSetShuffle, Shuffle: b})
	case "Volume":
		f, ok := v.Value().(float64)
		if !ok {
			return bad
		}
		return p.h.send(MediaCommand{Kind: MediaSetVolume, Volume: max(0, min(1, f))})
	case "Rate":
		return nil // only 1 is offered
	}
	return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", []any{name})
}

// mprisIntrospection describes the object, for tools that look.
const mprisIntrospection = `<node>
 <interface name="org.mpris.MediaPlayer2">
  <method name="Raise"/><method name="Quit"/>
  <property name="CanQuit" type="b" access="read"/>
  <property name="CanRaise" type="b" access="read"/>
  <property name="HasTrackList" type="b" access="read"/>
  <property name="Identity" type="s" access="read"/>
  <property name="DesktopEntry" type="s" access="read"/>
  <property name="SupportedUriSchemes" type="as" access="read"/>
  <property name="SupportedMimeTypes" type="as" access="read"/>
 </interface>
 <interface name="org.mpris.MediaPlayer2.Player">
  <method name="Next"/><method name="Previous"/><method name="Pause"/>
  <method name="PlayPause"/><method name="Stop"/><method name="Play"/>
  <method name="Seek"><arg name="Offset" type="x" direction="in"/></method>
  <method name="SetPosition"><arg name="TrackId" type="o" direction="in"/><arg name="Position" type="x" direction="in"/></method>
  <method name="OpenUri"><arg name="Uri" type="s" direction="in"/></method>
  <signal name="Seeked"><arg name="Position" type="x"/></signal>
  <property name="PlaybackStatus" type="s" access="read"/>
  <property name="LoopStatus" type="s" access="readwrite"/>
  <property name="Rate" type="d" access="readwrite"/>
  <property name="Shuffle" type="b" access="readwrite"/>
  <property name="Metadata" type="a{sv}" access="read"/>
  <property name="Volume" type="d" access="readwrite"/>
  <property name="Position" type="x" access="read"/>
  <property name="MinimumRate" type="d" access="read"/>
  <property name="MaximumRate" type="d" access="read"/>
  <property name="CanGoNext" type="b" access="read"/>
  <property name="CanGoPrevious" type="b" access="read"/>
  <property name="CanPlay" type="b" access="read"/>
  <property name="CanPause" type="b" access="read"/>
  <property name="CanSeek" type="b" access="read"/>
  <property name="CanControl" type="b" access="read"/>
 </interface>
 <interface name="org.freedesktop.DBus.Properties">
  <method name="Get"><arg name="interface" type="s" direction="in"/><arg name="name" type="s" direction="in"/><arg name="value" type="v" direction="out"/></method>
  <method name="GetAll"><arg name="interface" type="s" direction="in"/><arg name="props" type="a{sv}" direction="out"/></method>
  <method name="Set"><arg name="interface" type="s" direction="in"/><arg name="name" type="s" direction="in"/><arg name="value" type="v" direction="in"/></method>
  <signal name="PropertiesChanged"><arg name="interface" type="s"/><arg name="changed" type="a{sv}"/><arg name="invalidated" type="as"/></signal>
 </interface>
 <interface name="org.freedesktop.DBus.Introspectable">
  <method name="Introspect"><arg name="data" type="s" direction="out"/></method>
 </interface>
</node>`
