package frame

import (
	"github.com/undefinedopcode/zeropoint/web/internal/jxl/entropy"
	"github.com/undefinedopcode/zeropoint/web/internal/jxl/jxlio"
	"github.com/undefinedopcode/zeropoint/web/internal/jxl/util"
)

type Patch struct {
	Width         int32
	Height        int32
	Bounds        util.Rectangle
	Ref           int32
	Origin        util.Point
	Positions     []util.Point
	BlendingInfos [][]BlendingInfo
}

func NewPatchWithStreamAndReader(stream entropy.EntropyStreamer, reader jxlio.BitReader, extraChannelCount int, alphaChannelCount int) (Patch, error) {

	return Patch{}, nil
}
