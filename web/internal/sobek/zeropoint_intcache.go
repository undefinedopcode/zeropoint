package sobek

import "unsafe"

// Small ints' values (zeropoint), made once: an int made a Value is
// otherwise boxed (allocated), apart from 0…255. The values point into
// one array, which never changes. (1.5MB: up to 65535 takes in most
// loops' counters and indexes, and is worth 4% of jsbench; up to 4095
// isn't worth anything.)
const (
	intCacheMin = -1024
	intCacheMax = 1 << 16 // exclusive
)

// intBox holds them: ints, which the GC needn't look through. (A table
// of the Values themselves would be a megabyte of pointers for it to
// scan at every collection.)
var intBox [intCacheMax - intCacheMin]valueInt

// intTab is valueInt's Value itab.
var intTab unsafe.Pointer

// iface is a non-empty interface's layout.
type iface struct {
	tab  unsafe.Pointer
	data unsafe.Pointer
}

func init() {
	var v Value = valueInt(0)
	intTab = (*iface)(unsafe.Pointer(&v)).tab
	for i := range intBox {
		intBox[i] = valueInt(i + intCacheMin)
	}
}

// intValue is the cached Value of intBox[idx].
func intValue(idx uint64) (v Value) {
	*(*iface)(unsafe.Pointer(&v)) = iface{intTab, unsafe.Pointer(&intBox[idx])}
	return v
}
