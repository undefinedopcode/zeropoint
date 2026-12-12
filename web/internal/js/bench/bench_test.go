package bench

import (
	"debug/elf"
	"os"
	"testing"
)

// engines are the engines whose kernels are all checked, and
// benchmarked.
var engines = []Engine{Fork{}, New{}}

func TestKernels(t *testing.T) {
	for _, e := range engines {
		if err := Check(e); err != nil {
			t.Error(err)
		}
	}
}

func Benchmark(b *testing.B) {
	if off, ok := runOffset(); ok && off != 32 {
		// (byte-identical code runs numeric ~4% slower at 0 mod 64 on
		// Zen 4; a //go:noinline func() {} called from interp.New and
		// put just before run moves it 32 bytes)
		b.Logf("interp's run is at %d mod 64, not 32: numeric runs ~4%% slower, from layout alone", off)
	}
	for _, e := range engines {
		for _, k := range Kernels {
			b.Run(e.Name()+"/"+k.Name, func(b *testing.B) {
				src, err := Source(k)
				if err != nil {
					b.Fatal(err)
				}
				run, err := e.Load(k.Name, src, NewDoc())
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if _, err := run(k.N); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// runOffset is the new engine's run loop's address mod 64 in this binary
// (ELF only).
func runOffset() (int, bool) {
	exe, err := os.Executable()
	if err != nil {
		return 0, false
	}
	f, err := elf.Open(exe)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	syms, err := f.Symbols()
	if err != nil {
		return 0, false
	}
	for _, s := range syms {
		if s.Name == "github.com/undefinedopcode/zeropoint/web/internal/js/interp.(*Runtime).run" {
			return int(s.Value % 64), true
		}
	}
	return 0, false
}
