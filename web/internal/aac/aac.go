// Package aac is a streaming AAC decoder (ISO/IEC 14496-3) in pure Go:
// AAC-LC, and HE-AAC (SBR, and Parametric Stereo).
//
// It's aac-go v0.1.0's decoder (github.com/arabian9ts/aac-go, Apache-2.0:
// see LICENSE and NOTICE), changed here: its encoder taken out, and SBR
// and PS added (sbr*.go, ps*.go). Files changed from aac-go's say so.
package aac

const (
	// SamplesPerFrame is the AAC-LC frame length for a long window.
	SamplesPerFrame = 1024

	idSCE = 0
	idEND = 7

	onlyLongSequence = 0
	zeroHCB          = 0
)
