package h264

// Slice headers (7.3.3).

const (
	sliceP = iota
	sliceB
	sliceI
	sliceSP
	sliceSI
)

type refMod struct {
	idc int // modification_of_pic_nums_idc
	val int // abs_diff_pic_num_minus1 or long_term_pic_num
}

type mmco struct {
	op                          int
	diffPicNums, longTermPicNum int
	longTermFrameIdx            int
	maxLongTermFrameIdxPlus1    int
}

type sliceHeader struct {
	nalType, nalRefIdc int
	idr                bool
	firstMb            int
	typ                int // sliceP, ...
	ppsID              int
	pps                *pps
	sps                *sps
	frameNum           int
	idrPicID           int
	pocLsb             int
	deltaPocBottom     int
	deltaPoc           [2]int
	redundantPicCnt    int
	directSpatial      bool
	numRefIdxActive    [2]int
	refMods            [2][]refMod
	// pred_weight_table
	weighted       bool // explicit weights
	lumaLog2WD     int
	chromaLog2WD   int
	lumaW, lumaO   [2][32]int
	chromaW        [2][32][2]int
	chromaO        [2][32][2]int
	noOutputPrior  bool
	longTermRef    bool
	adaptive       bool
	mmcos          []mmco
	cabacInitIdc   int
	qp             int // SliceQPY
	disableDeblock int
	alphaOffset    int // FilterOffsetA
	betaOffset     int // FilterOffsetB
	dataBit        int // where slice_data starts
}

func parseSliceHeader(r *bitReader, nalType, nalRefIdc int, ppss *[256]*pps) (h *sliceHeader, err error) {
	defer recoverErr(&err)
	h = &sliceHeader{nalType: nalType, nalRefIdc: nalRefIdc, idr: nalType == 5}
	h.firstMb = int(r.ue())
	t := r.uei(9)
	h.typ = t % 5
	h.ppsID = r.uei(255)
	p := ppss[h.ppsID]
	if p == nil {
		return nil, ErrCorrupt
	}
	s := p.sps
	h.pps, h.sps = p, s
	if !s.frameMbsOnly || s.chromaFormat != 1 || s.bitDepthY != 8 || s.bitDepthC != 8 || s.transformBypass {
		return nil, ErrUnsupported
	}
	if h.typ == sliceSP || h.typ == sliceSI {
		return nil, ErrUnsupported
	}
	if h.firstMb >= s.mbW*s.mbH {
		return nil, ErrCorrupt
	}
	h.frameNum = int(r.u(s.log2MaxFrameNum))
	if h.idr {
		h.idrPicID = r.uei(65535)
	}
	if s.pocType == 0 {
		h.pocLsb = int(r.u(s.log2MaxPocLsb))
		if p.bottomFieldPOC {
			h.deltaPocBottom = r.se()
		}
	}
	if s.pocType == 1 && !s.deltaPicOrderZero {
		h.deltaPoc[0] = r.se()
		if p.bottomFieldPOC {
			h.deltaPoc[1] = r.se()
		}
	}
	if p.redundantPicCnt {
		h.redundantPicCnt = r.uei(127)
	}
	if h.typ == sliceB {
		h.directSpatial = r.flag()
	}
	h.numRefIdxActive = p.numRefIdxActive
	if h.typ == sliceP || h.typ == sliceB {
		if r.flag() {
			h.numRefIdxActive[0] = 1 + r.uei(31)
			if h.typ == sliceB {
				h.numRefIdxActive[1] = 1 + r.uei(31)
			}
		}
	}
	if h.typ != sliceB {
		h.numRefIdxActive[1] = 0
	}
	if h.typ == sliceI {
		h.numRefIdxActive[0] = 0
	}
	// ref_pic_list_modification
	for l := 0; l < 2; l++ {
		if l >= 1 && h.typ != sliceB || h.typ == sliceI {
			break
		}
		if r.flag() {
			for {
				idc := r.uei(5)
				if idc == 3 {
					break
				}
				if idc > 2 {
					panic(ErrCorrupt)
				}
				h.refMods[l] = append(h.refMods[l], refMod{idc, int(r.ue())})
				if len(h.refMods[l]) > 100 {
					panic(ErrCorrupt)
				}
			}
		}
	}
	if p.weightedPred && h.typ == sliceP || p.weightedBipred == 1 && h.typ == sliceB {
		h.weighted = true
		h.lumaLog2WD = r.uei(7)
		h.chromaLog2WD = r.uei(7)
		for l := 0; l < 2; l++ {
			if l == 1 && h.typ != sliceB {
				break
			}
			for i := 0; i < h.numRefIdxActive[l]; i++ {
				h.lumaW[l][i], h.lumaO[l][i] = 1<<h.lumaLog2WD, 0
				if r.flag() {
					h.lumaW[l][i], h.lumaO[l][i] = clip3(-128, 127, r.se()), clip3(-128, 127, r.se())
				}
				h.chromaW[l][i] = [2]int{1 << h.chromaLog2WD, 1 << h.chromaLog2WD}
				h.chromaO[l][i] = [2]int{}
				if r.flag() {
					for c := 0; c < 2; c++ {
						h.chromaW[l][i][c], h.chromaO[l][i][c] = clip3(-128, 127, r.se()), clip3(-128, 127, r.se())
					}
				}
			}
		}
	}
	if nalRefIdc != 0 {
		if h.idr {
			h.noOutputPrior = r.flag()
			h.longTermRef = r.flag()
		} else if h.adaptive = r.flag(); h.adaptive {
			for {
				m := mmco{op: r.uei(6)}
				if m.op == 0 {
					break
				}
				if m.op == 1 || m.op == 3 {
					m.diffPicNums = int(r.ue()) + 1
				}
				if m.op == 2 {
					m.longTermPicNum = int(r.ue())
				}
				if m.op == 3 || m.op == 6 {
					m.longTermFrameIdx = r.uei(31)
				}
				if m.op == 4 {
					m.maxLongTermFrameIdxPlus1 = r.uei(32)
				}
				h.mmcos = append(h.mmcos, m)
				if len(h.mmcos) > 100 {
					panic(ErrCorrupt)
				}
			}
		}
	}
	if p.cabac && h.typ != sliceI {
		h.cabacInitIdc = r.uei(2)
	}
	h.qp = p.initQP + r.se()
	if h.qp < 0 || h.qp > 51 {
		panic(ErrCorrupt)
	}
	if p.deblockingControl {
		h.disableDeblock = r.uei(2)
		if h.disableDeblock != 1 {
			h.alphaOffset = 2 * clip3(-6, 6, r.se())
			h.betaOffset = 2 * clip3(-6, 6, r.se())
		}
	}
	h.dataBit = r.pos
	return h, nil
}
