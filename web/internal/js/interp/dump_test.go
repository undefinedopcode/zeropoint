package interp

import (
	"os"
	"testing"
)

func TestDump(t *testing.T) {
	src := os.Getenv("ZP_DUMP")
	if src == "" {
		t.Skip()
	}
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	rt := New()
	f, err := rt.Compile("x.js", string(b))
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range f.Inner {
		t.Logf("%s: regs %d\n%s", in.Name, in.NRegs, in.Disassemble())
	}
}
