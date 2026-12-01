package gles

// macOS has desktop GL 4.1 core, whose GLSL 4.10 takes the ES 3.0
// shaders as they are (precision qualifiers are allowed, and ignored).
const glslVersion = "#version 410 core"
