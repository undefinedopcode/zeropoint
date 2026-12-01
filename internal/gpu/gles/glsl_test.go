package gles

import (
	"strings"
	"testing"
)

// Every shader starts with the ES version line, which glsl swaps for
// this GL's.
func TestGLSLVersion(t *testing.T) {
	for _, s := range []string{quadVert, quadFrag, shadowVert, shadowFrag, glyphVert, glyphFrag, imageVert, imageFrag, blurVert, blurFrag} {
		if !strings.HasPrefix(s, esVersion+"\n") {
			t.Fatalf("shader doesn't start with %q: %.40q", esVersion, s)
		}
		if g := glsl(s); !strings.HasPrefix(g, glslVersion+"\n") || strings.Count(g, "#version") != 1 {
			t.Fatalf("glsl: %.40q", g)
		}
	}
}
