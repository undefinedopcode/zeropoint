package sobek

import "github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"

// copyOwnProps copies src's own enumerable properties to dst (zeropoint):
// as Object.assign does (set) or object spread (define, else), when src
// is an ordinary object with no symbol keys, without the iterators a
// general object needs. False: src isn't one, and nothing's copied.
//
// Its keys are taken first, as the spec has it, and each looked up when
// it's copied: a setter of dst's that deletes one of src's skips it.
func (r *Runtime) copyOwnProps(dst, src *Object, set bool) bool {
	s, ok := src.self.(*baseObject)
	if !ok || (s.symValues != nil && s.symValues.size > 0) {
		return false
	}
	s.ensurePropOrder()
	var buf [24]unistring.String
	names := append(buf[:0], s.propNames...)
	d, plain := dst.self.(*baseObject)
	if plain && !set && d.values.len() == 0 && len(names) > 8 {
		d.values.reset(len(names))
		d.propNames = make([]unistring.String, 0, len(names))
	}
	for _, name := range names {
		v := s.values.get(name)
		if v == nil {
			continue
		}
		if p, ok := v.(*valueProperty); ok {
			if !p.enumerable {
				continue
			}
			v = p.get(src)
		}
		if set {
			dst.self.setOwnStr(name, v, true)
			continue
		}
		if plain && d.extensible {
			if old, has := d.values.lookup(name); !has {
				d._put(name, v)
				continue
			} else if _, ok := old.(*valueProperty); !ok {
				d.values.set(d.val.runtime, name, v)
				continue
			}
		}
		createDataPropertyOrThrow(dst, stringValueFromRaw(name), v)
	}
	return true
}
