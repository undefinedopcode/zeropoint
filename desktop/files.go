package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"

	"github.com/godbus/dbus/v5"
)

// FileDialog describes a file chooser.
type FileDialog struct {
	Title       string
	AcceptLabel string // the button: "Open", "Save", "Import"…
	Multiple    bool   // open: more than one file
	Directory   bool   // open: choose a folder instead
	Filters     []FileFilter
	Folder      string // where it starts
	Name        string // save: the suggested file name
	// Parent is the window it belongs to, as the portal names it
	// ("wayland:HANDLE" from xdg-foreign); empty: none.
	Parent string
}

// FileFilter is a named set of glob patterns ("*.colorscheme") or MIME
// types ("image/png" with Mime).
type FileFilter struct {
	Name     string
	Patterns []string
	Mime     bool
	// Types are MIME types it takes besides.
	Types []string
}

// ErrCancelled is returned when the user closes a dialog without choosing.
var ErrCancelled = errors.New("cancelled")

// OpenFiles shows a file chooser for opening and returns the paths chosen
// (one unless Multiple): the portal's, or on macOS NSOpenPanel. It blocks until the user chooses, cancels
// (ErrCancelled) or ctx ends: call it from a goroutine, not the event
// loop.
func OpenFiles(ctx context.Context, d FileDialog) ([]string, error) {
	if paths, err, ok := nativeChoose(ctx, false, d); ok {
		return paths, err
	}
	opts := d.options()
	if d.Multiple {
		opts["multiple"] = dbus.MakeVariant(true)
	}
	if d.Directory {
		opts["directory"] = dbus.MakeVariant(true)
	}
	return chooser(ctx, "OpenFile", d, opts)
}

// SaveFile shows a file chooser for saving and returns the path chosen:
// the portal's, or on macOS NSSavePanel.
func SaveFile(ctx context.Context, d FileDialog) (string, error) {
	if paths, err, ok := nativeChoose(ctx, true, d); ok {
		if err == nil && len(paths) == 0 {
			err = ErrCancelled
		}
		if err != nil {
			return "", err
		}
		return paths[0], nil
	}
	opts := d.options()
	if d.Name != "" {
		opts["current_name"] = dbus.MakeVariant(d.Name)
	}
	paths, err := chooser(ctx, "SaveFile", d, opts)
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", ErrCancelled
	}
	return paths[0], nil
}

type filterRule struct {
	Kind    uint32
	Pattern string
}

type filter struct {
	Name  string
	Rules []filterRule
}

func (d FileDialog) options() map[string]dbus.Variant {
	opts := map[string]dbus.Variant{"modal": dbus.MakeVariant(true)}
	if d.AcceptLabel != "" {
		opts["accept_label"] = dbus.MakeVariant(d.AcceptLabel)
	}
	if len(d.Filters) > 0 {
		fs := make([]filter, len(d.Filters))
		for i, f := range d.Filters {
			fs[i].Name = f.Name
			for _, p := range f.Patterns {
				kind := uint32(0)
				if f.Mime {
					kind = 1
				}
				fs[i].Rules = append(fs[i].Rules, filterRule{kind, p})
			}
			for _, t := range f.Types {
				fs[i].Rules = append(fs[i].Rules, filterRule{1, t})
			}
		}
		opts["filters"] = dbus.MakeVariant(fs)
	}
	if d.Folder != "" {
		// A byte string with its NUL.
		opts["current_folder"] = dbus.MakeVariant(append([]byte(d.Folder), 0))
	}
	return opts
}

// chooser makes a portal FileChooser request and waits for its Response.
func chooser(ctx context.Context, method string, d FileDialog, opts map[string]dbus.Variant) ([]string, error) {
	conn, err := session()
	if err != nil {
		return nil, err
	}
	// The request's object path is known before the call (from our bus
	// name and a token), so its Response can't be missed.
	var b [8]byte
	rand.Read(b[:])
	token := "zeropoint_" + hex.EncodeToString(b[:])
	opts["handle_token"] = dbus.MakeVariant(token)
	sender := strings.NewReplacer(":", "", ".", "_").Replace(conn.Names()[0])
	path := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + sender + "/" + token)

	type result struct {
		code uint32
		res  map[string]dbus.Variant
	}
	got := make(chan result, 1)
	stop, err := signals([]dbus.MatchOption{
		dbus.WithMatchInterface("org.freedesktop.portal.Request"),
		dbus.WithMatchMember("Response"),
		dbus.WithMatchObjectPath(path),
	}, func(s *dbus.Signal) {
		if s.Path != path || len(s.Body) != 2 {
			return
		}
		code, _ := s.Body[0].(uint32)
		res, _ := s.Body[1].(map[string]dbus.Variant)
		select {
		case got <- result{code, res}:
		default:
		}
	})
	if err != nil {
		return nil, err
	}
	defer stop()

	var handle dbus.ObjectPath
	err = conn.Object(portalName, portalPath).CallWithContext(ctx,
		"org.freedesktop.portal.FileChooser."+method, 0, d.Parent, d.Title, opts).Store(&handle)
	if err != nil {
		return nil, err
	}
	if handle != path { // an old portal: it chose the path
		stop()
		return nil, errors.New("desktop: the file chooser portal is too old")
	}
	select {
	case <-ctx.Done():
		conn.Object(portalName, handle).Call("org.freedesktop.portal.Request.Close", 0)
		return nil, ctx.Err()
	case r := <-got:
		if r.code != 0 {
			return nil, ErrCancelled
		}
		var uris []string
		if v, ok := r.res["uris"]; ok {
			uris, _ = v.Value().([]string)
		}
		paths := make([]string, 0, len(uris))
		for _, u := range uris {
			if p, err := url.Parse(u); err == nil && p.Scheme == "file" {
				paths = append(paths, p.Path)
			}
		}
		return paths, nil
	}
}

// macExts are the extensions the filters allow, newline-separated, or
// "" for any file: when any filter takes more than "*.ext" patterns (a
// MIME type, "*"), as a panel has no choice of filter to fall back on.
func macExts(fs []FileFilter) string {
	var exts []string
	for _, f := range fs {
		if len(f.Types) > 0 {
			return ""
		}
		for _, p := range f.Patterns {
			e, ok := strings.CutPrefix(p, "*.")
			if f.Mime || !ok || e == "" || strings.ContainsAny(e, "*?[") {
				return ""
			}
			exts = append(exts, e)
		}
	}
	return strings.Join(exts, "\n")
}
