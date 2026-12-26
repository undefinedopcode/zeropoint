package wasm

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

// legacyCase is a random module with the first form's instructions, and
// what V8 makes of it: for each argument, what its f gives (=n), throws
// (x: its tag, and values; !: a trap or a script's error), and how often
// and with what it called the script (testdata/legacy.js made them).
type legacyCase struct {
	M   []byte   `json:"m"`
	R   []string `json:"r"`
	Bad string   `json:"bad"`
}

// TestLegacyExceptions runs them (ZP_LEGACY: another file of them).
func TestLegacyExceptions(t *testing.T) {
	b, err := os.ReadFile("testdata/legacy.jsonl.gz")
	if err != nil {
		t.Fatal(err)
	}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	in := bufio.NewScanner(z)
	if f := os.Getenv("ZP_LEGACY"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		in = bufio.NewScanner(bytes.NewReader(b))
	}
	in.Buffer(nil, 1<<24)
	n, bad := 0, 0
	for ; in.Scan() && bad < 5; n++ {
		var c legacyCase
		if err := json.Unmarshal(in.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		got, ok := runLegacy(c.M)
		if c.Bad != "" && !ok { // (it isn't a module, to either)
			continue
		}
		if got != strings.Join(c.R, " ") {
			t.Errorf("module %d (%d bytes): %s\nnot %s %s", n, len(c.M), got, strings.Join(c.R, " "), c.Bad)
			bad++
		}
	}
	t.Log(n, "modules")
}

func runLegacy(b []byte) (result string, compiled bool) {
	s := NewStore("")
	defer s.Close()
	m, err := s.Compile(b)
	if err != nil {
		return err.Error(), false
	}
	var inst *Instance
	calls, logged, hash := 0, 0, int32(0)
	h := HostFunc(func(_ context.Context, st []uint64) {
		x := int32(uint32(st[0]))
		logged++
		hash = hash*31 + x
		if calls++; calls > 3000 {
			panic(NewException(testTag, nil, "stop"))
		}
		switch ((x % 7) + 7) % 7 {
		case 1:
			panic(NewException(testTag, nil, fmt.Sprint("js", x)))
		case 2:
			panic(NewException(inst.Tag("b", FuncType{}).T, []uint64{uint64(uint32(x))}, nil))
		}
	})
	inst, err = s.Instantiate(m, []Extern{h})
	if err != nil {
		return err.Error(), true
	}
	f := NewFunc(inst.Mod, "f")
	var out []string
	for _, a := range []int32{0, 1, -3, 17} {
		calls, logged, hash = 0, 0, 0
		st := []uint64{uint64(uint32(a))}
		r := ""
		err := s.CallFunc(f, st)
		var x *Exception
		switch {
		case err == nil:
			r = fmt.Sprint("=", int32(uint32(st[0])))
		case errors.As(err, &x) && x.Host != nil:
			r = "!" + x.Host.(string)
		case x != nil:
			for i, n := range []string{"a", "b", "c"} {
				if inst.Tag(n, FuncType{}).T != x.Tag {
					continue
				}
				r = fmt.Sprint("x", i)
				if i > 0 {
					r += fmt.Sprint(",", int32(uint32(x.Params[0])))
				}
				if i == 1 {
					break
				}
				if i == 2 {
					r = fmt.Sprint("x2,", int64(x.Params[0]), ",", int32(uint32(x.Params[1])))
				}
			}
		default:
			r = "!" + err.Error()
		}
		out = append(out, fmt.Sprintf("%s#%d#%d", r, logged, hash))
	}
	return strings.Join(out, " "), true
}

// testTag is a script's exceptions' (no module has it).
var testTag = NewTagType()
