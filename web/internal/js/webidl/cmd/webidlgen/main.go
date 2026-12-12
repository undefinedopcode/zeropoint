// Command webidlgen generates Go bindings for Web IDL files on the
// engine's API:
//
//	webidlgen -config bindings.json -o bindings_gen.go a.idl b.idl...
//
// The config is a webidl.Config as JSON.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/undefinedopcode/zeropoint/web/internal/js/webidl"
)

func main() {
	config := flag.String("config", "", "the config (JSON)")
	out := flag.String("o", "", "the output file")
	flag.Parse()
	if *config == "" || *out == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: webidlgen -config bindings.json -o out.go file.idl...")
		os.Exit(2)
	}
	b, err := webidl.GenerateFiles(*config, flag.Args()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
