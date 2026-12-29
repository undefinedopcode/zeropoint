package value

import "testing"

// Only the sentinels' values aren't on the heap, whatever a header's size.
func TestSentinelsNotHeap(t *testing.T) {
	for _, v := range []Value{Undefined, Null, True, False, Hole, NaN, Int(3), Float(5), Float(7)} {
		if v.IsHeap() || v.HeapKind() != KindUndefined || v.IsTwin() {
			t.Errorf("%v taken for a heap value", v.Kind())
		}
	}
}
