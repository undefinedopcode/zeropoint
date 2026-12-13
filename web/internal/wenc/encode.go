package wenc

// Encode encodes s in encoding name as the standard's encoder does,
// giving f, in order, each run of bytes it makes (ok) and each code
// point it can't encode (not ok), as "percent-encode after encoding"
// and forms need them (they write an error as &#N;).
func Encode(name, s string, f func(b []byte, r rune, ok bool)) {
	var buf []byte
	fail := func(r rune) {
		if len(buf) > 0 {
			f(buf, 0, true)
			buf = buf[:0]
		}
		f(nil, r, false)
	}
	switch name {
	case "iso-2022-jp":
		encodeISO2022JP(s, &buf, fail)
	default:
		var one func(r rune, buf []byte) ([]byte, bool)
		switch name {
		case "shift_jis":
			one = encodeShiftJIS
		case "euc-jp":
			one = encodeEUCJP
		case "euc-kr":
			one = encodeEUCKR
		case "big5":
			one = encodeBig5
		case "gbk":
			one = func(r rune, buf []byte) ([]byte, bool) { return encodeGB18030(r, buf, true) }
		case "gb18030":
			one = func(r rune, buf []byte) ([]byte, bool) { return encodeGB18030(r, buf, false) }
		default:
			f([]byte(s), 0, true)
			return
		}
		for _, r := range s {
			if r < 0x80 {
				buf = append(buf, byte(r))
				continue
			}
			var ok bool
			if buf, ok = one(r, buf); !ok {
				fail(r)
			}
		}
	}
	if len(buf) > 0 {
		f(buf, 0, true)
	}
}

func encodeShiftJIS(r rune, buf []byte) ([]byte, bool) {
	switch {
	case r == 0x80:
		return append(buf, 0x80), true
	case r == 0xa5:
		return append(buf, 0x5c), true
	case r == 0x203e:
		return append(buf, 0x7e), true
	case r >= 0xff61 && r <= 0xff9f:
		return append(buf, byte(r-0xff61+0xa1)), true
	case r == 0x2212:
		r = 0xff0d
	}
	p, ok := shiftJISPointer(r)
	if !ok {
		return buf, false
	}
	lead, trail := p/188, p%188
	leadOff, off := int32(0xc1), int32(0x41)
	if lead < 0x1f {
		leadOff = 0x81
	}
	if trail < 0x3f {
		off = 0x40
	}
	return append(buf, byte(lead+leadOff), byte(trail+off)), true
}

func encodeEUCJP(r rune, buf []byte) ([]byte, bool) {
	switch {
	case r == 0xa5:
		return append(buf, 0x5c), true
	case r == 0x203e:
		return append(buf, 0x7e), true
	case r >= 0xff61 && r <= 0xff9f:
		return append(buf, 0x8e, byte(r-0xff61+0xa1)), true
	case r == 0x2212:
		r = 0xff0d
	}
	p, ok := jis0208Index().ptr[r]
	if !ok {
		return buf, false
	}
	return append(buf, byte(p/94+0xa1), byte(p%94+0xa1)), true
}

func encodeEUCKR(r rune, buf []byte) ([]byte, bool) {
	p, ok := euckrIndex().ptr[r]
	if !ok {
		return buf, false
	}
	return append(buf, byte(p/190+0x81), byte(p%190+0x41)), true
}

func encodeBig5(r rune, buf []byte) ([]byte, bool) {
	p, ok := big5Index().ptr[r]
	if !ok {
		return buf, false
	}
	trail, off := p%157, int32(0x62)
	if trail < 0x3f {
		off = 0x40
	}
	return append(buf, byte(p/157+0x81), byte(trail+off)), true
}

// gb18030PUA are the private-use code points GB18030-2022 moved off the
// two-byte codes that are now theirs, encoded as they were.
var gb18030PUA = map[rune]uint16{
	0xe78d: 0xa6d9, 0xe78e: 0xa6da, 0xe78f: 0xa6db, 0xe790: 0xa6dc, 0xe791: 0xa6dd,
	0xe792: 0xa6de, 0xe793: 0xa6df, 0xe794: 0xa6ec, 0xe795: 0xa6ed, 0xe796: 0xa6f3,
	0xe81e: 0xfe59, 0xe826: 0xfe61, 0xe82b: 0xfe66, 0xe82c: 0xfe67, 0xe832: 0xfe6d,
	0xe843: 0xfe7e, 0xe854: 0xfe90, 0xe864: 0xfea0,
}

func encodeGB18030(r rune, buf []byte, gbk bool) ([]byte, bool) {
	switch {
	case r == 0xe5e5:
		return buf, false
	case gbk && r == 0x20ac:
		return append(buf, 0x80), true
	}
	if b, ok := gb18030PUA[r]; ok {
		return append(buf, byte(b>>8), byte(b)), true
	}
	if p, ok := gb18030Index().ptr[r]; ok {
		trail, off := p%190, int32(0x41)
		if trail < 0x3f {
			off = 0x40
		}
		return append(buf, byte(p/190+0x81), byte(trail+off)), true
	}
	if gbk {
		return buf, false
	}
	p := gb18030RangesPointer(r)
	return append(buf, byte(p/(10*126*10)+0x81), byte(p%(10*126*10)/(10*126)+0x30),
		byte(p%(10*126)/10+0x81), byte(p%10+0x30)), true
}

// ISO-2022-JP's encoder states.
const (
	encASCII = iota
	encRoman
	encJIS0208
)

func encodeISO2022JP(s string, buf *[]byte, fail func(rune)) {
	ix := jis0208Index()
	state := encASCII
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		isASCII := r < 0x80
		switch {
		case state != encJIS0208 && (r == 0x0e || r == 0x0f || r == 0x1b):
			fail(0xfffd)
			continue
		case state == encASCII && isASCII:
			*buf = append(*buf, byte(r))
			continue
		case state == encRoman && (isASCII && r != 0x5c && r != 0x7e || r == 0xa5 || r == 0x203e):
			switch r {
			case 0xa5:
				*buf = append(*buf, 0x5c)
			case 0x203e:
				*buf = append(*buf, 0x7e)
			default:
				*buf = append(*buf, byte(r))
			}
			continue
		case isASCII:
			// (state isn't ASCII)
			state = encASCII
			*buf = append(*buf, 0x1b, 0x28, 0x42)
			i--
			continue
		case r == 0xa5 || r == 0x203e:
			state = encRoman
			*buf = append(*buf, 0x1b, 0x28, 0x4a)
			i--
			continue
		}
		c := r
		if c == 0x2212 {
			c = 0xff0d
		}
		if c >= 0xff61 && c <= 0xff9f {
			c = iso2022jpKatakana[c-0xff61]
		}
		p, ok := ix.ptr[c]
		if !ok {
			if state == encJIS0208 {
				state = encASCII
				*buf = append(*buf, 0x1b, 0x28, 0x42)
				i--
				continue
			}
			fail(r)
			continue
		}
		if state != encJIS0208 {
			state = encJIS0208
			*buf = append(*buf, 0x1b, 0x24, 0x42)
		}
		*buf = append(*buf, byte(p/94+0x21), byte(p%94+0x21))
	}
	if state != encASCII {
		*buf = append(*buf, 0x1b, 0x28, 0x42)
	}
}
