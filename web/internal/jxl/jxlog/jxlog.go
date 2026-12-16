// Package jxlog stands for the logger the decoder was written with: it
// logs nothing (a page's broken image is its error, not the browser's
// output).
package jxlog

// Level is a logging level.
type Level int

// DebugLevel is the level debugging output needs.
const DebugLevel Level = 5

// GetLevel is the level logged at: none.
func GetLevel() Level { return 0 }

func Errorf(string, ...any) {}
func Debugf(string, ...any) {}
