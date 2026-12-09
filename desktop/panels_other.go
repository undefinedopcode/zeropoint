//go:build !darwin

package desktop

import zp "github.com/undefinedopcode/zeropoint"

func nativeColorPanel(zp.Color, bool, func(zp.Color)) (func(), bool) { return nil, false }
func nativeFontPanel(Font, func(Font)) (func(), bool)                { return nil, false }
