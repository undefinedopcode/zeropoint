package web

import (
	"fmt"
	"io"
)

// scriptMax is the most of one script read: sites' bundles run past
// 8MB (a video site's main one is near 10MB), and one cut short fails
// to parse with nothing to say why.
const scriptMax = 64 << 20

// readScript reads a script's body, or says it's too big to run.
func readScript(r io.Reader) (string, error) {
	b, err := io.ReadAll(io.LimitReader(r, scriptMax+1))
	if len(b) > scriptMax {
		return "", fmt.Errorf("the script is over %dMB", scriptMax>>20)
	}
	return string(b), err
}
