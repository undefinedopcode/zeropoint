package h264

import "os"

// Sequence and picture parameter sets (7.3.2.1, 7.3.2.2).

type sps struct {
	id                   int
	profile, level       int
	constraints          int
	chromaFormat         int
	bitDepthY, bitDepthC int
	transformBypass      bool
	hasScaling           bool         // seq_scaling_matrix_present_flag
	scaling4             [6][16]uint8 // weightScale4x4 by list (raster order)
	scaling8             [2][64]uint8
	log2MaxFrameNum      int
	pocType              int
	log2MaxPocLsb        int
	deltaPicOrderZero    bool
	offsetNonRef         int
	offsetTopBottom      int
	offsetRefFrame       []int
	maxRefFrames         int
	gapsAllowed          bool
	mbW, mbH             int // the frame's size in macroblocks
	frameMbsOnly, mbaff  bool
	direct8x8            bool
	crop                 [4]int // left, right, top, bottom (luma samples)
	fullRange            bool
	matrix               int // matrix_coefficients (2: unspecified)
	maxReorder           int // max_num_reorder_frames (-1: not said)
	maxDecFrameBuffering int // (-1: not said)
	sarW, sarH           int
}

var flat16 = func() (f [64]uint8) {
	for i := range f {
		f[i] = 16
	}
	return
}()

// scalingList reads a scaling_list into l (raster order): false if it
// says to use the default.
func scalingList(r *bitReader, l []uint8, scan []uint8) bool {
	last, next := 8, 8
	for j := range scan {
		if next != 0 {
			delta := r.se()
			if delta < -128 || delta > 127 {
				panic(ErrCorrupt)
			}
			next = (last + delta + 256) % 256
			if j == 0 && next == 0 {
				return false
			}
		}
		if next != 0 {
			last = next
		}
		l[scan[j]] = uint8(last)
	}
	return true
}

// scalingLists reads n scaling lists (seq_ or pic_scaling_list_present
// flags and lists): fall back (rule A for a sequence's; B for a
// picture's) to fb4/fb8 for lists 0, 3 (4x4) and 6, 7 (8x8).
func scalingLists(r *bitReader, n int, s4 *[6][16]uint8, s8 *[2][64]uint8, fb4 [2][16]uint8, fb8 [2][64]uint8) {
	for i := 0; i < n; i++ {
		present := r.flag()
		if i < 6 {
			l := s4[i][:]
			switch {
			case present:
				if !scalingList(r, l, zigzag4x4[:]) {
					copy(l, default4x4[i/3][:])
				}
			case i == 0 || i == 3:
				copy(l, fb4[i/3][:])
			default:
				copy(l, s4[i-1][:])
			}
			continue
		}
		l := s8[i-6][:]
		switch {
		case present:
			if !scalingList(r, l, zigzag8x8[:]) {
				copy(l, default8x8[i-6][:])
			}
		default:
			copy(l, fb8[i-6][:])
		}
	}
}

func parseSPS(b []byte) (s *sps, err error) {
	defer recoverErr(&err)
	r := newBitReader(b)
	s = &sps{chromaFormat: 1, bitDepthY: 8, bitDepthC: 8, maxReorder: -1, maxDecFrameBuffering: -1, matrix: 2}
	s.profile = int(r.u(8))
	s.constraints = int(r.u(8))
	s.level = int(r.u(8))
	s.id = r.uei(31)
	for i := range s.scaling4 {
		copy(s.scaling4[i][:], flat16[:16])
	}
	for i := range s.scaling8 {
		copy(s.scaling8[i][:], flat16[:])
	}
	switch s.profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		s.chromaFormat = r.uei(3)
		if s.chromaFormat == 3 {
			r.flag() // separate_colour_plane_flag
		}
		s.bitDepthY = 8 + r.uei(6)
		s.bitDepthC = 8 + r.uei(6)
		s.transformBypass = r.flag()
		if s.hasScaling = r.flag(); s.hasScaling {
			n := 8
			if s.chromaFormat == 3 {
				n = 12
			}
			scalingLists(&r, min(n, 8), &s.scaling4, &s.scaling8, default4x4, default8x8)
		}
	}
	s.log2MaxFrameNum = 4 + r.uei(12)
	s.pocType = r.uei(2)
	switch s.pocType {
	case 0:
		s.log2MaxPocLsb = 4 + r.uei(12)
	case 1:
		s.deltaPicOrderZero = r.flag()
		s.offsetNonRef = r.se()
		s.offsetTopBottom = r.se()
		n := r.uei(255)
		for i := 0; i < n; i++ {
			s.offsetRefFrame = append(s.offsetRefFrame, r.se())
		}
	}
	s.maxRefFrames = r.uei(16)
	s.gapsAllowed = r.flag()
	s.mbW = 1 + r.uei(1023)
	mapH := 1 + r.uei(1023)
	s.frameMbsOnly = r.flag()
	s.mbH = mapH
	if !s.frameMbsOnly {
		s.mbH *= 2
		s.mbaff = r.flag()
	}
	if s.mbW*s.mbH > 139264 { // (level 6.2's most: 8192×4320)
		return nil, ErrUnsupported
	}
	s.direct8x8 = r.flag()
	if r.flag() {
		cx, cy := 2, 2 // (4:2:0)
		if !s.frameMbsOnly {
			cy *= 2
		}
		s.crop = [4]int{r.uei(1<<16) * cx, r.uei(1<<16) * cx, r.uei(1<<16) * cy, r.uei(1<<16) * cy}
		if s.crop[0]+s.crop[1] >= s.mbW*16 || s.crop[2]+s.crop[3] >= s.mbH*16 {
			s.crop = [4]int{}
		}
	}
	if r.flag() {
		func() {
			defer func() { recover() }() // (a VUI cut short isn't the SPS's end)
			s.vui(&r)
		}()
	}
	return s, nil
}

func (s *sps) vui(r *bitReader) {
	if r.flag() { // aspect_ratio_info_present_flag
		idc := int(r.u(8))
		if idc == 255 {
			s.sarW, s.sarH = int(r.u(16)), int(r.u(16))
		} else if idc > 0 && idc < len(sarTab) {
			s.sarW, s.sarH = sarTab[idc][0], sarTab[idc][1]
		}
	}
	if r.flag() { // overscan_info_present_flag
		r.flag()
	}
	if r.flag() { // video_signal_type_present_flag
		r.u(3)
		s.fullRange = r.flag()
		if r.flag() {
			r.u(8)
			r.u(8)
			s.matrix = int(r.u(8))
		}
	}
	if r.flag() { // chroma_loc_info_present_flag
		r.ue()
		r.ue()
	}
	if r.flag() { // timing_info_present_flag
		r.u(32)
		r.u(32)
		r.flag()
	}
	nal, vcl := r.flag(), false
	if nal {
		hrd(r)
	}
	vcl = r.flag()
	if vcl {
		hrd(r)
	}
	if nal || vcl {
		r.flag() // low_delay_hrd_flag
	}
	r.flag()      // pic_struct_present_flag
	if r.flag() { // bitstream_restriction_flag
		r.flag()
		r.ue()
		r.ue()
		r.ue()
		r.ue()
		s.maxReorder = r.uei(16)
		s.maxDecFrameBuffering = r.uei(16)
	}
}

var sarTab = [][2]int{{0, 0}, {1, 1}, {12, 11}, {10, 11}, {16, 11}, {40, 33}, {24, 11}, {20, 11}, {32, 11}, {80, 33}, {18, 11}, {15, 11}, {64, 33}, {160, 99}, {4, 3}, {3, 2}, {2, 1}}

func hrd(r *bitReader) {
	n := r.uei(31) + 1
	r.u(4)
	r.u(4)
	for i := 0; i < n; i++ {
		r.ue()
		r.ue()
		r.flag()
	}
	r.u(20)
}

type pps struct {
	id, spsID         int
	sps               *sps // what it was read against
	cabac             bool
	bottomFieldPOC    bool
	sliceGroups       int
	numRefIdxActive   [2]int
	weightedPred      bool
	weightedBipred    int
	initQP            int
	chromaQPOffset    [2]int
	deblockingControl bool
	constrainedIntra  bool
	redundantPicCnt   bool
	transform8x8      bool
	scaling4          [6][16]uint8
	scaling8          [2][64]uint8
}

func parsePPS(b []byte, spss *[32]*sps) (p *pps, err error) {
	defer recoverErr(&err)
	r := newBitReader(b)
	p = &pps{}
	p.id = r.uei(255)
	p.spsID = r.uei(31)
	s := spss[p.spsID]
	if s == nil {
		return nil, ErrCorrupt
	}
	p.sps = s
	p.cabac = r.flag()
	p.bottomFieldPOC = r.flag()
	p.sliceGroups = 1 + r.uei(7)
	if p.sliceGroups > 1 {
		return nil, ErrUnsupported
	}
	p.numRefIdxActive[0] = 1 + r.uei(31)
	p.numRefIdxActive[1] = 1 + r.uei(31)
	p.weightedPred = r.flag()
	p.weightedBipred = int(r.u(2))
	p.initQP = 26 + r.se()
	r.se() // pic_init_qs_minus26
	p.chromaQPOffset[0] = clip3(-12, 12, r.se())
	p.deblockingControl = r.flag()
	p.constrainedIntra = r.flag()
	p.redundantPicCnt = r.flag()
	p.chromaQPOffset[1] = p.chromaQPOffset[0]
	p.scaling4, p.scaling8 = s.scaling4, s.scaling8
	if r.more() {
		p.transform8x8 = r.flag()
		if r.flag() {
			n := 6
			if p.transform8x8 {
				n += 2
			}
			// (Fall-back rule A without a sequence's lists, else B.)
			fb4, fb8 := default4x4, default8x8
			if s.hasScaling {
				fb4, fb8 = [2][16]uint8{s.scaling4[0], s.scaling4[3]}, s.scaling8
			}
			scalingLists(&r, n, &p.scaling4, &p.scaling8, fb4, fb8)
		}
		p.chromaQPOffset[1] = clip3(-12, 12, r.se())
	}
	return p, nil
}

// recoverErr turns a panic while reading a NAL unit into *err: the
// reader's (ErrCorrupt, ErrUnsupported), and any other (a stream broken
// in a way that's not caught sooner is corrupt too).
func recoverErr(err *error) {
	if x := recover(); x != nil {
		if e, ok := x.(error); ok && (e == ErrCorrupt || e == ErrUnsupported) {
			*err = e
			return
		}
		if os.Getenv("ZP_H264_PANIC") != "" {
			panic(x)
		}
		*err = ErrCorrupt
	}
}
