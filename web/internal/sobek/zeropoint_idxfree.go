package sobek

import "math"

// noIndexes (zeropoint) says whether no object of the prototype chain
// from p has an indexed property (a name that's an array index): an
// array's new element needn't be looked for there first (a setter for
// it), which turns the index into a name and looks it up in each. It's
// worked out again only when a property's added to or taken from an
// object of the chain, or a prototype's changed (a new epoch: they're
// watched, as for inline caches).
func (r *Runtime) noIndexes(p *Object) bool {
	if p != r.idxFreeProto || r.idxFreeEpoch != r.protoEpoch {
		r.idxFreeProto, r.idxFreeEpoch = p, r.protoEpoch
		r.idxFree = chainHasNoIndexes(p)
		r.idxFreeEpoch = r.protoEpoch // (watching can't have made one, but)
	}
	return r.idxFree
}

func chainHasNoIndexes(p *Object) bool {
	for ; p != nil; p = p.self.proto() {
		b, tmpl := icChain(p.self)
		if b == nil || b.values.dict != nil {
			return false
		}
		b.values.watched = true
		if s := b.values.shape; s != nil {
			for _, k := range s.keys {
				if strToArrayIdx(k) != math.MaxUint32 {
					return false
				}
			}
		}
		if tmpl != nil {
			for k := range tmpl.props {
				if strToArrayIdx(k) != math.MaxUint32 {
					return false
				}
			}
		}
	}
	return true
}
