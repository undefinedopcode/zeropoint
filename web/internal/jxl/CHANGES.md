# Changes from jxl-go

The packages here are jxl-go's (github.com/kpfaulkner/jxl-go at
d6826b04db87, MIT: LICENSE), with import paths rewritten and these
changes:

- Every worker goroutine (frame/Frame.go) recovers its panic and the
  goroutine waiting for it raises it again, where jxl.DecodeBytes turns
  it into an error: a panic in a worker would otherwise end the program.
- jxlio's ShowBits reads bits past the end of the data as zeros (as
  libjxl's reader does), so small images whose last symbol is near the
  end decode; with no bits left at all it's still the end.
- The decoder reads through the bit reader itself, not the test
  recorder (testcommon), which kept every value read.
- Image and frame sizes are bounded by bundle.MaxPixels (2^26), and the
  check multiplies in 64 bits.
- logrus is replaced by jxlog, which logs nothing; golang.org/x/exp's
  constraints by util.Integer.
- Test helpers, fakes and the PNG/PFM writers are left out.
