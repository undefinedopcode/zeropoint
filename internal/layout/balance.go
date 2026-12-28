package layout

import "math"

// Balanced lines (flex-wrap: balance, css-flexbox-2 9.7): the items divided
// among so many lines, in order, that the squares of the room left over on
// each add up to the least.

// share is what an item has of the room v across a wrapping container:
// what its lines, if it's to have more than one, leave each.
func (c *flexConsts) share(v f32) f32 {
	if !c.isWrap || c.lines <= 1 {
		return v
	}
	n := f32(c.lines)
	return fmax(0, (v-c.gap[c.cross]*(n-1))/n)
}

// balanced divides items into lines along space: as many as they'd wrap
// into, or c.lines if that's more, but none empty.
func balanced(c *flexConsts, items []*flexItem, space AvailableSpace) []*flexLine {
	n := len(items)
	gap := float64(c.gap[c.main])
	sizes := make([]float64, n)
	for i, it := range items {
		sizes[i] = float64(fmax(0, it.hypoOuter[c.main]))
	}
	room := float64(space.v)
	if space.kind != definite {
		room = leastRoom(sizes, gap, min(c.lines, n))
	}
	k := min(n, max(c.lines, len(fill(sizes, gap, room))))
	ends := balance(sizes, gap, room, k)
	lines := make([]*flexLine, len(ends))
	from := 0
	for i, to := range ends {
		lines[i] = &flexLine{items: items[from:to]}
		from = to
	}
	return lines
}

// over is how much more than room counts as not fitting: sums of the
// same sizes may differ in their last bits.
const over = 1.0 / 128

// fill is where lines end that are each filled in turn.
func fill(sizes []float64, gap, room float64) []int {
	var ends []int
	for i := 0; i < len(sizes); {
		length := sizes[i]
		for i++; i < len(sizes) && length+gap+sizes[i] <= room+over; i++ {
			length += gap + sizes[i]
		}
		ends = append(ends, i)
	}
	return ends
}

// leastRoom is the least room that sizes go in on k lines.
func leastRoom(sizes []float64, gap float64, k int) float64 {
	lo, hi := 0.0, -gap
	for _, v := range sizes {
		lo = max(lo, v)
		hi += v + gap
	}
	if len(fill(sizes, gap, lo)) <= k {
		return lo
	}
	for hi-lo > over {
		if mid := (lo + hi) / 2; len(fill(sizes, gap, mid)) <= k {
			hi = mid
		} else {
			lo = mid
		}
	}
	// (as long as the longest line then is)
	most, from := 0.0, 0
	for _, to := range fill(sizes, gap, hi) {
		length := -gap
		for _, v := range sizes[from:to] {
			length += v + gap
		}
		most, from = max(most, length), to
	}
	return most
}

// balance is where each of k lines of sizes ends in room, the squares of
// what's left over on each adding up to the least; as many as can be on the
// first line if that can be had more than one way, then on the second. Only
// an item alone may be longer than the room.
func balance(sizes []float64, gap, room float64, k int) []int {
	n := len(sizes)
	if k <= 1 || k >= n || n*k > 1<<22 {
		if k >= n {
			ends := make([]int, n)
			for i := range ends {
				ends[i] = i + 1
			}
			return ends
		}
		return fill(sizes, gap, room) // (too many to weigh up, or no choice)
	}
	// cost[i] is the least that sizes[i:] come to on the lines so far (from
	// the last), and to[l][i] where the first of those l+1 lines ends.
	cost, next := make([]float64, n+1), make([]float64, n+1)
	to := make([][]int32, k)
	for i := range cost {
		cost[i] = math.Inf(1)
	}
	cost[n] = 0
	for l := range k {
		to[l] = make([]int32, n)
		next[n] = math.Inf(1)
		for i := n - 1; i >= 0; i-- {
			best, at := math.Inf(1), 0
			length := -gap
			for j := i; j < n; j++ {
				length += gap + sizes[j]
				if j > i && length > room+over {
					break
				}
				free := room - length
				if v := free*free + cost[j+1]; !math.IsInf(v, 1) && v <= best+over {
					best, at = min(best, v), j+1
				}
			}
			next[i], to[l][i] = best, int32(at)
		}
		cost, next = next, cost
	}
	ends := make([]int, 0, k)
	for l, i := k-1, 0; l >= 0 && i < n; l-- {
		if i = int(to[l][i]); i == 0 {
			return fill(sizes, gap, room) // (no such lines)
		}
		ends = append(ends, i)
	}
	return ends
}
