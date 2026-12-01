//go:build !ghostty

package main

import "github.com/undefinedopcode/zeropoint"

// topPane is static text; build with -tags ghostty (see scripts/build.sh)
// for a real shell.
func topPane(s *state) *zeropoint.El { return pane("p1", "zsh · ~", helpLines()) }

func restartShell() {}

func shellPreview() *zeropoint.El { return nil }
