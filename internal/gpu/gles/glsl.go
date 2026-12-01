package gles

import "strings"

const esVersion = "#version 300 es"

// glsl is a shader for this GL: written for ES 3.0, with its version line
// swapped for glslVersion's (desktop GL's on macOS).
func glsl(src string) string {
	if glslVersion == esVersion {
		return src
	}
	return strings.Replace(src, esVersion, glslVersion, 1)
}
