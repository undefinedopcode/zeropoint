module github.com/undefinedopcode/zeropoint

go 1.27.4

require (
	github.com/alecthomas/chroma/v2 v2.24.1
	github.com/andybalholm/brotli v1.1.1
	github.com/creack/pty v1.1.24
	github.com/dlclark/regexp2/v2 v2.13.2
	github.com/ebitengine/oto/v3 v3.5.1
	github.com/go-avkit/av1 v0.9.4
	github.com/go-avkit/h265 v0.24.2
	github.com/go-sourcemap/sourcemap v2.1.4+incompatible
	github.com/go-text/typesetting v0.3.6-0.20261226135024-3ff6526bb861
	github.com/godbus/dbus/v5 v5.2.2
	github.com/google/pprof v0.0.0-20261207092506-5fc685c84086
	github.com/gtsteffaniak/go-vpx v1.0.1
	github.com/hajimehoshi/go-mp3 v0.3.4
	github.com/jfreymuth/oggvorbis v1.0.6
	github.com/jfreymuth/pulse v0.1.3
	github.com/klauspost/compress v1.21.0
	github.com/klippa-app/go-pdfium v1.22.0
	github.com/mewkiz/flac v1.0.14
	github.com/pion/ice/v4 v4.4.10
	github.com/pion/interceptor v0.1.53
	github.com/pion/logging v0.2.4
	github.com/pion/rtcp v1.2.21
	github.com/pion/rtp v1.10.6
	github.com/pion/webrtc/v4 v4.2.30
	github.com/refraction-networking/utls v1.8.2
	github.com/tetratelabs/wazero v1.12.0
	github.com/tphakala/go-opus v1.4.0
	github.com/yuin/goldmark v1.8.7
	go.mitchellh.com/libghostty v0.0.0-20261123035439-5bbe1d0d0990
	golang.org/x/crypto v0.61.0
	golang.org/x/image v0.48.0
	golang.org/x/net v0.65.0
	golang.org/x/sys v0.51.0
	golang.org/x/text v0.45.0
)

require (
	github.com/dlclark/regexp2 v1.12.0 // indirect
	github.com/ebitengine/purego v0.11.0 // indirect
	github.com/go-avkit/bitstream v0.4.0 // indirect
	github.com/go-videodsp/kernels v0.29.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/icza/bitio v1.1.0 // indirect
	github.com/jolestar/go-commons-pool/v2 v2.1.2 // indirect
	github.com/mewkiz/pkg v0.0.0-20250417130911-3f050ff8c56d // indirect
	github.com/mewpkg/term v0.0.0-20241026122259-37a80af23985 // indirect
	github.com/pion/datachannel v1.6.4 // indirect
	github.com/pion/dtls/v3 v3.1.16 // indirect
	github.com/pion/mdns/v2 v2.2.2 // indirect
	github.com/pion/randutil v0.1.0 // indirect
	github.com/pion/sctp v1.12.3 // indirect
	github.com/pion/sdp/v3 v3.0.20 // indirect
	github.com/pion/srtp/v3 v3.1.3 // indirect
	github.com/pion/stun/v4 v4.0.1 // indirect
	github.com/pion/transport/v5 v5.1.7 // indirect
	github.com/pion/turn/v5 v5.1.4 // indirect
	github.com/tphakala/simd v1.14.0 // indirect
	github.com/wlynxg/anet v0.0.5 // indirect
	golang.org/x/time v0.14.0 // indirect
)

// WebAssembly loops look whether to stop every 10,000 iterations, not each
// one (see the fork's FORK.md). A module using this one needs the line too:
// without it all works, but WebAssembly and PDFs are several times slower.
replace github.com/tetratelabs/wazero => github.com/undefinedopcode/wazero v1.12.0-zp.3
