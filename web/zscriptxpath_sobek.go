//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// xpathOps: none on sobek (the prelude leaves XPath out without them).
func (e *scriptEnv) xpathOps(host *sobek.Object) {}
