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

func TestSoftwareGL(t *testing.T) {
	for name, want := range map[string]bool{
		"Apple Software Renderer":                   true,
		"llvmpipe (LLVM 19.1.7, 256 bits)":          true,
		"Google SwiftShader":                        true,
		"Mesa Intel(R) Graphics (ADL GT2)":          false,
		"AMD Radeon RX 7900 XTX (radeonsi, navi31)": false,
		"Apple M2": false,
	} {
		if softwareGL(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
}
