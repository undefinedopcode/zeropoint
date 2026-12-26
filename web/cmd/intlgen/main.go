// Command intlgen makes web/intldata/*.json.gz, the locale data behind
// zeropoint's Intl, by asking Chrome's Intl (ICU's CLDR data) for it: it
// runs dump.js in headless Chrome and keeps what it reports, one file per
// locale. It needs Chrome, so it is run by hand (go generate would need
// it everywhere):
//
//	go run ./web/cmd/intlgen -profile DIR
//
// DIR is a Chrome profile directory of its own (it is created).
package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed dump.js
var dumpJS string

//go:embed tags.js
var tagsJS string

//go:embed cases.js
var casesJS string

// CaseLocales are what TestIntlChrome checks against Chrome: all we have
// data for, and some that fall back to another's.
var CaseLocales = append(append([]string{}, Locales...), "en", "de", "pt", "no", "en-PH", "en-MT", "es-CL", "de-LU", "fr-LU", "zh-MO")

// Locales are what zeropoint has data for; others get their nearest
// (en-MT en-GB's, es-CL es-MX's, de-LU de-DE's), as zscript_intl.js's
// dataLocale picks.
var Locales = []string{
	"en-US", "en-GB", "en-AU", "en-CA", "en-IN",
	"de-DE", "de-AT", "de-CH", "fr-FR", "fr-CA", "es-ES", "es-MX", "it-IT", "pt-BR", "pt-PT", "nl-NL",
	"sv-SE", "da-DK", "nb-NO", "fi-FI", "pl-PL", "cs-CZ", "tr-TR", "ru-RU", "uk-UA",
	"ja-JP", "zh-CN", "zh-TW", "ko-KR", "ar-EG", "he-IL", "hi-IN", "id-ID", "th-TH", "vi-VN",
	"en-NZ", "en-IE", "en-ZA", "en-SG", "es-AR", "es-CO", "es-US", "fr-BE", "fr-CH", "it-CH", "nl-BE", "zh-HK",
}

func main() {
	profile := flag.String("profile", "", "Chrome profile directory (its own; created)")
	out := flag.String("o", "web/intldata", "output directory")
	only := flag.String("locales", "", "comma-separated locales (default: all)")
	cases := flag.String("cases", "", "instead, write Chrome's results for cases.js to this file")
	tags := flag.Bool("tags", false, "instead, record locale tags' aliases and likely subtags")
	flag.Parse()
	if *profile == "" {
		log.Fatal("-profile is required")
	}
	locs := Locales
	if *only != "" {
		locs = strings.Split(*only, ",")
	}
	chrome := ""
	for _, c := range []string{"google-chrome-stable", "google-chrome", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(c); err == nil {
			chrome = p
			break
		}
	}
	if chrome == "" {
		log.Fatal("no Chrome")
	}
	if err := os.MkdirAll(*profile, 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	if *tags {
		b, err := run(chrome, *profile, tagsJS, nil)
		if err != nil {
			log.Fatal(err)
		}
		write(filepath.Join(*out, "locale", "tags.json.gz"), b)
		return
	}
	if *cases != "" {
		b, err := run(chrome, *profile, casesJS, CaseLocales)
		if err != nil {
			log.Fatal(err)
		}
		var list []any
		if err := json.Unmarshal(b, &list); err != nil {
			log.Fatal(err)
		}
		var buf bytes.Buffer
		buf.WriteString("[\n")
		for i, c := range list {
			line, _ := json.Marshal(c)
			buf.Write(line)
			if i < len(list)-1 {
				buf.WriteByte(',')
			}
			buf.WriteByte('\n')
		}
		buf.WriteString("]\n")
		if err := os.WriteFile(*cases, buf.Bytes(), 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%d cases\n", len(list))
		return
	}
	for _, loc := range locs {
		data, err := dump(chrome, *profile, loc)
		if err != nil {
			log.Fatalf("%s: %v", loc, err)
		}
		// (the other calendars, seldom used, in a file of their own)
		var all map[string]json.RawMessage
		if err := json.Unmarshal(data, &all); err != nil {
			log.Fatal(err)
		}
		cal := all["calendars"]
		delete(all, "calendars")
		if data, err = json.Marshal(all); err != nil {
			log.Fatal(err)
		}
		write(filepath.Join(*out, loc+".json.gz"), data)
		write(filepath.Join(*out, "calendars", loc+".json.gz"), cal)
	}
}

func write(file string, data []byte) {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		log.Fatal(err)
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	zw.Write(data)
	zw.Close()
	if err := os.WriteFile(file, buf.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s: %d bytes, %d gzipped\n", file, len(data), buf.Len())
}

var attr = regexp.MustCompile(`data-intl="([^"]*)"`)

// dump runs dump.js for loc in Chrome and returns its JSON for loc.
func dump(chrome, profile, loc string) ([]byte, error) {
	b, err := run(chrome, profile, dumpJS, []string{loc})
	if err != nil {
		return nil, err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, err
	}
	var one any
	if err := json.Unmarshal(all[loc], &one); err != nil {
		return nil, err
	}
	return json.Marshal(one)
}

// run runs script (its __LOCALES__ replaced) in Chrome and returns what
// it put in <html data-intl>.
func run(chrome, profile, script string, locs []string) ([]byte, error) {
	page := filepath.Join(profile, "intl.html")
	l, _ := json.Marshal(locs)
	js := strings.Replace(script, "__LOCALES__", string(l), 1)
	if err := os.WriteFile(page, []byte("<!doctype html><script>"+js+"</script>"), 0o644); err != nil {
		return nil, err
	}
	cmd := exec.Command(chrome, "--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check",
		"--user-data-dir="+profile, "--lang=en-US", "--dump-dom", "file://"+page)
	cmd.Env = append(os.Environ(), "TZ=UTC", "LANG=en_US.UTF-8")
	b, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	m := attr.FindSubmatch(b)
	if m == nil {
		return nil, fmt.Errorf("no data-intl in Chrome's output (%d bytes)", len(b))
	}
	return []byte(html.UnescapeString(string(m[1]))), nil
}
