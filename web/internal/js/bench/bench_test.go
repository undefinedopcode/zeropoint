package bench

import "testing"

// engines are the engines benchmarked; a new engine adds itself here.
var engines = []Engine{Fork{}}

func TestKernels(t *testing.T) {
	for _, e := range engines {
		if err := Check(e); err != nil {
			t.Error(err)
		}
	}
}

func Benchmark(b *testing.B) {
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
