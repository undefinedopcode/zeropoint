package gentest

import (
	"bytes"
	"os"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/js/webidl"
)

//go:generate go run ../cmd/webidlgen -config bindings.json -o bindings_gen_test.go test.idl

// TestGenerated checks bindings_gen_test.go is what the generator makes of
// test.idl now (go generate rewrites it).
func TestGenerated(t *testing.T) {
	out, err := webidl.GenerateFiles("bindings.json", "test.idl")
	if err != nil {
		t.Fatal(err)
	}
	old, _ := os.ReadFile("bindings_gen_test.go")
	if !bytes.Equal(old, out) {
		t.Error("bindings_gen_test.go is stale: go generate")
	}
}
