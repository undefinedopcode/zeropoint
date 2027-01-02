package interp

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// timSort sorts vals stably by less, as V8's sort does (which is CPython's:
// https://github.com/python/cpython/blob/main/Objects/listsort.txt): runs in
// order already are found and merged, with room of their own to merge in, so
// that less, which mostly is a page's function, is asked as seldom as may be.
// It's asked the same questions in the same order, which pages can see, and
// whose answers needn't make sense. Once it stops (ok is false), so does the
// sort.
func timSort(vals []value.Value, less func(x, y value.Value) (is, ok bool)) bool {
	if len(vals) < 2 {
		return true
	}
	t := &timSorter{a: vals, less: less, gallop: minGallop}
	if len(vals) <= shortSort {
		t.insertion(0, len(vals), 1)
		return !t.stop
	}
	// Short runs are made as long as an even share of the whole, 32 to 63.
	e := 0
	for len(vals)>>e >= 64 {
		e++
	}
	for lo, share := 0, 0; lo < len(vals); {
		n := t.countRun(lo)
		share += len(vals)
		if least := share >> e; n < least {
			to := min(least, len(vals)-lo)
			t.insertion(lo, lo+to, lo+n)
			n = to
		}
		share &= 1<<e - 1
		if i := len(t.runs) - 1; i >= 0 && !t.stop {
			p := t.power(t.runs[i], n)
			for ; i > 0 && t.runs[i-1].power > p && !t.stop; i-- {
				t.mergeAt(i - 1)
			}
			t.runs[i].power = p
		}
		if t.stop {
			return false
		}
		t.runs = append(t.runs, timRun{at: lo, n: n})
		lo += n
	}
	for len(t.runs) > 1 && !t.stop {
		i := len(t.runs) - 2
		if i > 0 && t.runs[i-1].n < t.runs[i+1].n {
			i--
		}
		t.mergeAt(i)
	}
	return !t.stop
}

// shortSort is how long a list is put in order without looking for runs.
const shortSort = 15

// minGallop is how often in a row one run wins before merging leaps.
const minGallop = 7

// timRun is a run: where, how long, and how deep in the merging it meets the
// next (power).
type timRun struct{ at, n, power int }

type timSorter struct {
	a, tmp []value.Value
	less   func(x, y value.Value) (is, ok bool)
	gallop int
	runs   []timRun
	stop   bool
}

func (t *timSorter) lt(x, y value.Value) bool {
	if t.stop {
		return false
	}
	is, ok := t.less(x, y)
	t.stop = !ok
	return is && ok
}

// power is how deep in an even tree of merges run r meets the next, n long
// (powersort's: https://arxiv.org/abs/1805.04154).
func (t *timSorter) power(r timRun, n int) int {
	a, all := 2*r.at+r.n, len(t.a)
	b := a + r.n + n
	for p := 1; ; p++ {
		if a >= all {
			a, b = a-all, b-all
		} else if b >= all {
			return p
		}
		a, b = a<<1, b<<1
	}
}

// countRun is how long the run from lo is, turned round if it goes down.
func (t *timSorter) countRun(lo int) int {
	a := t.a[lo:]
	if len(a) == 1 {
		return 1
	}
	n, down := 2, t.lt(a[1], a[0])
	for ; n < len(a) && t.lt(a[n], a[n-1]) == down && !t.stop; n++ {
	}
	if down {
		for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
			a[i], a[j] = a[j], a[i]
		}
	}
	return n
}

// insertion sorts lo to hi, in order up to start.
func (t *timSorter) insertion(lo, hi, start int) {
	for ; start < hi && !t.stop; start++ {
		x := t.a[start]
		l, r := lo, start
		for l < r {
			if m := l + (r-l)>>1; t.lt(x, t.a[m]) {
				r = m
			} else {
				l = m + 1
			}
		}
		if t.stop {
			return
		}
		copy(t.a[l+1:start+1], t.a[l:start])
		t.a[l] = x
	}
}

func (t *timSorter) mergeAt(i int) {
	x, y := t.runs[i], t.runs[i+1]
	t.runs[i].n += y.n
	t.runs = append(t.runs[:i+1], t.runs[i+2:]...)
	// What's in place already, at either end.
	k := t.right(t.a[y.at], t.a[x.at:x.at+x.n], 0)
	x.at, x.n = x.at+k, x.n-k
	if x.n == 0 || t.stop {
		return
	}
	y.n = t.left(t.a[x.at+x.n-1], t.a[y.at:y.at+y.n], y.n-1)
	if y.n == 0 || t.stop {
		return
	}
	if x.n <= y.n {
		t.mergeLow(x, y)
	} else {
		t.mergeHigh(x, y)
	}
}

// left is where x goes in a, which is in order, before what's equal to it;
// looked for by leaps from hint.
func (t *timSorter) left(x value.Value, a []value.Value, hint int) int {
	last, at := 0, 1
	if t.lt(a[hint], x) {
		most := len(a) - hint
		for at < most && t.lt(a[hint+at], x) {
			last, at = at, at<<1+1
		}
		last, at = last+hint, min(at, most)+hint
	} else {
		most := hint + 1
		for at < most && !t.lt(a[hint-at], x) {
			last, at = at, at<<1+1
		}
		last, at = hint-min(at, most), hint-last
	}
	for last++; last < at; {
		if m := last + (at-last)>>1; t.lt(a[m], x) {
			last = m + 1
		} else {
			at = m
		}
	}
	return at
}

// right is left, after what's equal to it.
func (t *timSorter) right(x value.Value, a []value.Value, hint int) int {
	last, at := 0, 1
	if t.lt(x, a[hint]) {
		most := hint + 1
		for at < most && t.lt(x, a[hint-at]) {
			last, at = at, at<<1+1
		}
		last, at = hint-min(at, most), hint-last
	} else {
		most := len(a) - hint
		for at < most && !t.lt(x, a[hint+at]) {
			last, at = at, at<<1+1
		}
		last, at = last+hint, min(at, most)+hint
	}
	for last++; last < at; {
		if m := last + (at-last)>>1; t.lt(x, a[m]) {
			at = m
		} else {
			last = m + 1
		}
	}
	return at
}

// mergeLow merges runs x and y, beside each other, x the shorter: what's
// first is y's first, and x's last is last.
func (t *timSorter) mergeLow(x, y timRun) {
	t.tmp = append(t.tmp[:0], t.a[x.at:x.at+x.n]...)
	p, q, out := t.tmp, t.a[y.at:y.at+y.n], t.a[x.at:y.at+y.n]
	put := func(from *[]value.Value, n int) {
		copy(out, (*from)[:n])
		out, *from = out[n:], (*from)[n:]
	}
	defer func() { // (p is empty, or what's left of q is before its last)
		if !t.stop {
			copy(out, q)
			copy(out[len(q):], p)
		}
	}()
	put(&q, 1)
	if len(q) == 0 || len(p) == 1 {
		return
	}
	g := t.gallop
	for !t.stop {
		ps, qs := 0, 0
		for !t.stop {
			if t.lt(q[0], p[0]) {
				put(&q, 1)
				qs, ps = qs+1, 0
				if len(q) == 0 {
					return
				}
				if qs >= g {
					break
				}
			} else {
				put(&p, 1)
				ps, qs = ps+1, 0
				if len(p) == 1 {
					return
				}
				if ps >= g {
					break
				}
			}
		}
		g++
		for first := true; !t.stop && (first || ps >= minGallop || qs >= minGallop); first = false {
			g = max(1, g-1)
			t.gallop = g
			if ps = t.right(q[0], p, 0); ps > 0 {
				put(&p, ps)
				if len(p) <= 1 {
					return
				}
			}
			put(&q, 1)
			if len(q) == 0 {
				return
			}
			if qs = t.left(p[0], q, 0); qs > 0 {
				put(&q, qs)
				if len(q) == 0 {
					return
				}
			}
			put(&p, 1)
			if len(p) == 1 {
				return
			}
		}
		g++
		t.gallop = g
	}
}

// mergeHigh is mergeLow from the other end, y being the shorter.
func (t *timSorter) mergeHigh(x, y timRun) {
	t.tmp = append(t.tmp[:0], t.a[y.at:y.at+y.n]...)
	p, q, out := t.a[x.at:x.at+x.n], t.tmp, t.a[x.at:y.at+y.n]
	put := func(from *[]value.Value, n int) {
		f := *from
		copy(out[len(out)-n:], f[len(f)-n:])
		out, *from = out[:len(out)-n], f[:len(f)-n]
	}
	defer func() {
		if !t.stop {
			copy(out[len(q):], p)
			copy(out, q)
		}
	}()
	put(&p, 1)
	if len(p) == 0 || len(q) == 1 {
		return
	}
	g := t.gallop
	for !t.stop {
		ps, qs := 0, 0
		for !t.stop {
			if t.lt(q[len(q)-1], p[len(p)-1]) {
				put(&p, 1)
				ps, qs = ps+1, 0
				if len(p) == 0 {
					return
				}
				if ps >= g {
					break
				}
			} else {
				put(&q, 1)
				qs, ps = qs+1, 0
				if len(q) == 1 {
					return
				}
				if qs >= g {
					break
				}
			}
		}
		g++
		for first := true; !t.stop && (first || ps >= minGallop || qs >= minGallop); first = false {
			g = max(1, g-1)
			t.gallop = g
			if ps = len(p) - t.right(q[len(q)-1], p, len(p)-1); ps > 0 {
				put(&p, ps)
				if len(p) == 0 {
					return
				}
			}
			put(&q, 1)
			if len(q) == 1 {
				return
			}
			if qs = len(q) - t.left(p[len(p)-1], q, len(q)-1); qs > 0 {
				put(&q, qs)
				if len(q) <= 1 {
					return
				}
			}
			put(&p, 1)
			if len(p) == 0 {
				return
			}
		}
		g++
		t.gallop = g
	}
}

// mergeSort sorts vals stably as V8 sorts typed arrays: halves, each sorted,
// then merged, asking whether the left's next is more than the right's.
func mergeSort(vals []value.Value, more func(x, y value.Value) (is, ok bool)) bool {
	ok := true
	var sort func(from, to []value.Value)
	sort = func(from, to []value.Value) { // (alike; to is left sorted)
		m := len(to) / 2
		if len(to) < 2 || !ok {
			return
		}
		sort(to[:m], from[:m])
		sort(to[m:], from[m:])
		l, r := from[:m], from[m:]
		for i := range to {
			right := len(l) == 0
			if !right && len(r) > 0 && ok {
				right, ok = more(l[0], r[0])
			}
			if right && len(r) > 0 {
				to[i], r = r[0], r[1:]
			} else if len(l) > 0 {
				to[i], l = l[0], l[1:]
			}
		}
	}
	sort(slices.Clone(vals), vals)
	return ok
}
