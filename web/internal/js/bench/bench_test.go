package bench

import "testing"

// engines are the engines whose kernels are all checked.
var engines = []Engine{Fork{}}

// benchEngines are the engines benchmarked (the new one fails the
// kernels it can't run yet).
var benchEngines = []Engine{Fork{}, New{}}

func TestKernels(t *testing.T) {
	for _, e := range engines {
		if err := Check(e); err != nil {
			t.Error(err)
		}
	}
}

func Benchmark(b *testing.B) {
	for _, e := range benchEngines {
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
