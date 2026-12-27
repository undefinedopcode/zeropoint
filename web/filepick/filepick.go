// Package filepick asks the user for the files a page wants, in the
// desktop's own dialogs (web.ZeroOptions.ChooseFiles).
package filepick

import (
	"context"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/undefinedopcode/zeropoint/desktop"
	"github.com/undefinedopcode/zeropoint/web"
)

// Choose shows the desktop's dialog for ask, and gives the paths chosen.
// Whether a page may have a file again (ask.Path) is the app's to ask:
// here, it's no.
func Choose(ctx context.Context, ask web.FileAsk) []string {
	if ask.Path != "" {
		return nil
	}
	d := dialog(ask)
	if ask.Save {
		p, err := desktop.SaveFile(ctx, d)
		if err != nil {
			return nil
		}
		return []string{p}
	}
	paths, err := desktop.OpenFiles(ctx, d)
	if err != nil {
		return nil
	}
	return paths
}

// dialog is the dialog for ask. It says which site asks.
func dialog(ask web.FileAsk) desktop.FileDialog {
	d := desktop.FileDialog{Multiple: ask.Multiple, Directory: ask.Folder, Folder: ask.Start, Name: ask.Name}
	what := "Choose a File"
	switch {
	case ask.Save:
		what, d.AcceptLabel = "Save a File", "Save"
	case ask.Folder:
		what, d.AcceptLabel = "Choose a Folder", "Choose"
	case ask.Multiple:
		what = "Choose Files"
	}
	d.Title = what
	if _, host, ok := strings.Cut(ask.Page, "://"); ok && host != "" {
		d.Title += " for " + host
	}
	if ask.Refused {
		d.Title = "That holds system files or settings: choose another"
	}
	for _, k := range ask.Kinds {
		f := desktop.FileFilter{Name: k.Name}
		for _, t := range k.Types {
			if ext, ok := strings.CutPrefix(t, "."); ok {
				f.Patterns = append(f.Patterns, "*."+anyCase(ext))
			} else {
				f.Types = append(f.Types, t)
			}
		}
		if f.Name == "" {
			f.Name = name(k.Types)
		}
		d.Filters = append(d.Filters, f)
	}
	if len(d.Filters) > 0 && !ask.OnlyKinds {
		d.Filters = append(d.Filters, desktop.FileFilter{Name: "All Files", Patterns: []string{"*"}})
	}
	return d
}

// name is what to call files of types.
func name(types []string) string {
	kind := ""
	for i, t := range types {
		k, _, _ := strings.Cut(t, "/")
		if i > 0 && k != kind {
			return "Accepted Files"
		}
		kind = k
	}
	switch kind {
	case "image":
		return "Images"
	case "video":
		return "Videos"
	case "audio":
		return "Audio"
	}
	if len(types) <= 4 && strings.HasPrefix(kind, ".") {
		return strings.ToUpper(kind[1:]) + " Files"
	}
	return "Accepted Files"
}

// anyCase is a pattern for ext in any case, as the dialogs match by it.
func anyCase(ext string) string {
	var b strings.Builder
	for _, r := range ext {
		if l, u := unicode.ToLower(r), unicode.ToUpper(r); l != u {
			b.WriteString("[" + string(l) + string(u) + "]")
		} else if strings.ContainsRune(`*?[\`, r) {
			b.WriteByte('?')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Question is what to ask the person when a page wants a file of theirs
// again (ask.Path): a title and a note.
func Question(ask web.FileAsk) (title, note string) {
	site := ask.Page
	if _, host, ok := strings.Cut(site, "://"); ok && host != "" {
		site = host
	}
	name := filepath.Base(ask.Path)
	switch {
	case ask.Folder && ask.Write:
		return site + " wants to change files in " + name, "It could change or delete anything in " + ask.Path + ", till you close the site"
	case ask.Write:
		return site + " wants to save changes to " + name, "In " + filepath.Dir(ask.Path) + ", till you close the site"
	case ask.Folder:
		return site + " wants to see the files in " + name, "Everything in " + ask.Path + ", till you close the site"
	}
	return site + " wants to open " + name + " again", "In " + filepath.Dir(ask.Path) + ", till you close the site"
}
