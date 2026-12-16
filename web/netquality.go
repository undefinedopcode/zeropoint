package web

import (
	"io"
	"math"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
)

// netQuality estimates the network's quality from what the fetcher sees
// (as Chromium's network quality estimator does, for
// navigator.connection): HTTP round trips (a request sent to its answer's
// first byte) and throughput (bodies of 32KB or more, first byte to
// last), the median of the latest of each.
type netQuality struct {
	mu          sync.Mutex
	rtts, downs []float64 // ms; kilobits a second
}

const qualitySamples = 20

func (q *netQuality) add(list *[]float64, v float64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	*list = append(*list, v)
	if len(*list) > qualitySamples {
		*list = (*list)[len(*list)-qualitySamples:]
	}
}

func (q *netQuality) rtt(d time.Duration) { q.add(&q.rtts, float64(d)/float64(time.Millisecond)) }

// estimate is the round trip (ms) and throughput (kbps) estimated; NaN
// for one with nothing seen yet.
func (q *netQuality) estimate() (rtt, kbps float64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return median(q.rtts), median(q.downs)
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return math.NaN()
	}
	s := slices.Clone(v)
	slices.Sort(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

// NetQuality is the network's quality as f has seen it: the round trip
// in ms and throughput in kbps (NaN where nothing's been seen).
func (f *NetFetcher) NetQuality() (rtt, kbps float64) { return f.net.estimate() }

// sampledHost says whether requests to host tell of the network: not
// those to this machine or a private network (as Chromium leaves out).
func sampledHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified())
	}
	return true
}

// throughputReader counts a body's bytes as they come, and at its end,
// if there were enough, adds its throughput to q.
type throughputReader struct {
	io.ReadCloser
	from time.Time
	n    int
	done bool
	q    *netQuality
}

const minThroughputBytes = 32 << 10

func (r *throughputReader) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.n += n
	if err == io.EOF && !r.done {
		r.done = true
		if d := time.Since(r.from); r.n >= minThroughputBytes && d > 0 {
			r.q.add(&r.q.downs, float64(r.n)*8/1000/d.Seconds())
		}
	}
	return n, err
}

// connection is navigator.connection's rtt (ms), downlink (Mbps) and
// effectiveType, from estimates rtt (ms) and kbps (NaN: unknown), as the
// Network Information API has them: rtt to 25ms (3000 at most), downlink
// to 25kbps (10Mbps at most), and the type the slower of them says.
func connection(rtt, kbps float64) (float64, float64, string) {
	r, d := 0.0, 10.0
	if !math.IsNaN(rtt) {
		r = min(math.Round(rtt/25)*25, 3000)
	}
	if !math.IsNaN(kbps) {
		d = min(math.Round(kbps/25)*25/1000, 10)
	}
	et := "4g"
	switch {
	case math.IsNaN(rtt) && math.IsNaN(kbps):
	case rtt >= 2000 || kbps <= 50:
		et = "slow-2g"
	case rtt >= 1400 || kbps <= 70:
		et = "2g"
	case rtt >= 270 || kbps <= 700:
		et = "3g"
	}
	return r, d, et
}
