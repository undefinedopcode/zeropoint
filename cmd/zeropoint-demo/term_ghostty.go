//go:build ghostty

package main

import (
	"log"

	"github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/ghostty"
)

// shell is the top pane's terminal, started on first use.
var shell *ghostty.Terminal

// topPane is a real shell, in a terminal emulated by libghostty-vt.
func topPane(s *state) *zeropoint.El {
	if shell == nil {
		var err error
		if shell, err = ghostty.Start(ghostty.Options{}); err != nil {
			log.Printf("terminal: %v", err)
			return pane("p1", "zsh · ~", helpLines())
		}
	}
	title := s.termTitle
	if title == "" {
		title = "shell"
	}
	return paneWith("p1", title, zeropoint.Terminal(t, "term", shell).
		Bg(zeropoint.Hex("#1f232b")).Size(13).Padding(4, 8).Grow(1))
}

// restartShell replaces a shell that has exited.
func restartShell() {
	if shell != nil {
		shell.Close()
		shell = nil
	}
}

// shellPreview is a live thumbnail of the shell, for a toast.
func shellPreview() *zeropoint.El {
	if shell == nil {
		return nil
	}
	return zeropoint.TerminalPreview(t, shell).PreviewTail(4)
}
