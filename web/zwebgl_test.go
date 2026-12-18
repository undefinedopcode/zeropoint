//go:build linux

package web

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/angle"
)

// Every method of the IDL's has an implementation.
func TestWebGLMethodsAllThere(t *testing.T) {
	impls := webglImpls()
	n := 0
	for mx, ms := range webglMethods {
		for _, m := range ms {
			n++
			if impls[m.name] == nil {
				t.Errorf("%s.%s: not implemented", mx, m.name)
			}
		}
	}
	if n < 200 {
		t.Errorf("only %d methods in the IDL", n)
	}
}

// WebGL from script: a triangle drawn and read back, as GL sees it
// (readPixels, bottom row first) and as the page does (drawImage, top
// first); textures from a canvas, ImageData and a view, flipped as asked;
// the errors and objects WebGL gives.
func TestWebGL(t *testing.T) {
	if !angle.Available() {
		t.Skip("no ANGLE (scripts/angle/fetch.sh, or set ZEROPOINT_ANGLE_DIR)")
	}
	z := scripted(t, onePage(`<!doctype html><body><script>
function ctx(v) { var c = document.createElement("canvas"); c.width = 40; c.height = 30; return c.getContext(v); }
function px(g, x, y) { var b = new Uint8Array(4); g.readPixels(x, y, 1, 1, g.RGBA, g.UNSIGNED_BYTE, b); return Array.from(b).join(" "); }
function program(g, vs, fs) {
  var v = g.createShader(g.VERTEX_SHADER); g.shaderSource(v, vs); g.compileShader(v);
  var f = g.createShader(g.FRAGMENT_SHADER); g.shaderSource(f, fs); g.compileShader(f);
  var p = g.createProgram(); g.attachShader(p, v); g.attachShader(p, f); g.linkProgram(p);
  if (!g.getProgramParameter(p, g.LINK_STATUS)) throw new Error(g.getShaderInfoLog(v) + g.getShaderInfoLog(f) + g.getProgramInfoLog(p));
  return p;
}
function triangle(v) {
  var g = ctx(v), es3 = v === "webgl2";
  var p = es3 ? program(g, "#version 300 es\nin vec2 p; void main() { gl_Position = vec4(p, 0.0, 1.0); }",
      "#version 300 es\nprecision mediump float; uniform vec4 col; out vec4 o; void main() { o = col; }")
    : program(g, "attribute vec2 p; void main() { gl_Position = vec4(p, 0.0, 1.0); }",
      "precision mediump float; uniform vec4 col; void main() { gl_FragColor = col; }");
  g.useProgram(p);
  g.bindBuffer(g.ARRAY_BUFFER, g.createBuffer());
  g.bufferData(g.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1]), g.STATIC_DRAW);
  var a = g.getAttribLocation(p, "p"); g.enableVertexAttribArray(a); g.vertexAttribPointer(a, 2, g.FLOAT, false, 0, 0);
  var col = g.getUniformLocation(p, "col"); g.uniform4f(col, 1, 0, 0, 1);
  g.clearColor(0, 0, 1, 1); g.clear(g.COLOR_BUFFER_BIT); g.drawArrays(g.TRIANGLES, 0, 3);
  var d = document.createElement("canvas"); d.width = 40; d.height = 30; var x = d.getContext("2d"); x.drawImage(g.canvas, 0, 0);
  return [px(g, 2, 2), px(g, 37, 27), g.getError(), Array.from(x.getImageData(37, 2, 1, 1).data).join(" "),
    Array.from(x.getImageData(2, 27, 1, 1).data).join(" "), Array.from(g.getUniform(p, col)).join(" "), g.canvas.toDataURL().length > 100].join();
}
// A 2×2 texture's pixels, read back through a framebuffer (GL's row 0 first).
function texRead(g) {
  var fb = g.createFramebuffer(); g.bindFramebuffer(g.FRAMEBUFFER, fb);
  g.framebufferTexture2D(g.FRAMEBUFFER, g.COLOR_ATTACHMENT0, g.TEXTURE_2D, g.getParameter(g.TEXTURE_BINDING_2D), 0);
  var b = new Uint8Array(16); g.readPixels(0, 0, 2, 2, g.RGBA, g.UNSIGNED_BYTE, b);
  g.bindFramebuffer(g.FRAMEBUFFER, null); g.deleteFramebuffer(fb);
  return [b[0], b[1], b[2], b[3]].join(" ") + "/" + [b[8], b[9], b[10], b[11]].join(" ");
}
function textures() {
  var g = ctx("webgl"), out = [];
  var s = document.createElement("canvas"); s.width = s.height = 2; var sx = s.getContext("2d");
  sx.fillStyle = "red"; sx.fillRect(0, 0, 2, 1); sx.fillStyle = "lime"; sx.fillRect(0, 1, 2, 1);
  var t = g.createTexture(); g.bindTexture(g.TEXTURE_2D, t);
  g.texImage2D(g.TEXTURE_2D, 0, g.RGBA, g.RGBA, g.UNSIGNED_BYTE, s); out.push(texRead(g));
  g.pixelStorei(g.UNPACK_FLIP_Y_WEBGL, true);
  g.texImage2D(g.TEXTURE_2D, 0, g.RGBA, g.RGBA, g.UNSIGNED_BYTE, s); out.push(texRead(g));
  g.pixelStorei(g.UNPACK_FLIP_Y_WEBGL, false);
  var id = new ImageData(2, 2); id.data.set([0, 0, 255, 255, 0, 0, 255, 255, 9, 9, 9, 255, 9, 9, 9, 255]);
  g.texImage2D(g.TEXTURE_2D, 0, g.RGBA, g.RGBA, g.UNSIGNED_BYTE, id); out.push(texRead(g));
  g.texImage2D(g.TEXTURE_2D, 0, g.RGBA, 2, 2, 0, g.RGBA, g.UNSIGNED_BYTE, new Uint8Array([1, 2, 3, 4, 1, 2, 3, 4, 5, 6, 7, 8, 5, 6, 7, 8]));
  out.push(texRead(g));
  g.texImage2D(g.TEXTURE_2D, 0, g.RGBA, 2, 2, 0, g.RGBA, g.UNSIGNED_BYTE, new Float32Array(16)); out.push(g.getError() === g.INVALID_OPERATION);
  out.push(g.getError());
  return out.join();
}
function errors() {
  var g = ctx("webgl"), out = [];
  g.enable(0x1234); out.push(g.getError() === g.INVALID_ENUM, g.getError());
  try { g.clearColor(1); } catch (e) { out.push(e.name); }
  try { g.useProgram({}); } catch (e) { out.push(e.name); }
  var s = g.createShader(g.FRAGMENT_SHADER); g.shaderSource(s, "void main() { /* \u00e9 */ }"); out.push(g.getError());
  g.shaderSource(s, "void main() { \u00e9 }"); out.push(g.getError() === g.INVALID_VALUE);
  out.push(g.getShaderSource(s), g.isShader(s), (g.deleteShader(s), g.isShader(s)), g.getParameter(g.CURRENT_PROGRAM));
  var o = ctx("webgl2"); out.push(g.createBuffer() instanceof WebGLBuffer, g.createBuffer() instanceof WebGLObject);
  g.bindBuffer(g.ARRAY_BUFFER, o.createBuffer()); out.push(g.getError() === g.INVALID_OPERATION);
  return out.join();
}
</script>`), "https://e.com/")
	for js, want := range map[string]string{
		`var g = ctx("webgl"), c = g.canvas; [g instanceof WebGLRenderingContext, c.getContext("webgl") === g, c.getContext("experimental-webgl") === g, c.getContext("2d"), c.getContext("webgl2"), String(g), g.drawingBufferWidth, g.drawingBufferHeight].join()`:                                                                                                                       "true,true,true,,,[object WebGLRenderingContext],40,30",
		`var g = ctx("webgl2"); [g instanceof WebGL2RenderingContext, g.getParameter(g.VERSION), g.getParameter(g.SHADING_LANGUAGE_VERSION), WebGL2RenderingContext.TRIANGLES, g.TEXTURE_2D_ARRAY, g.texImage3D.length, typeof ctx("webgl").texImage3D].join()`:                                                                                                                            "true,WebGL 2.0 (OpenGL ES 3.0 Chromium),WebGL GLSL ES 3.00 (OpenGL ES GLSL ES 3.0 Chromium),4,35866,10,undefined",
		`var g = ctx("webgl"); [g.getParameter(g.VERSION), Array.from(g.getParameter(g.VIEWPORT)).join(" "), g.getParameter(g.MAX_TEXTURE_SIZE) >= 2048, g.getParameter(g.BLEND), Array.from(g.getParameter(g.COLOR_CLEAR_VALUE)).join(" "), g.getParameter(g.ARRAY_BUFFER_BINDING), g.getParameter(g.UNPACK_FLIP_Y_WEBGL), g.getContextAttributes().antialias, g.isContextLost()].join()`: "WebGL 1.0 (OpenGL ES 2.0 Chromium),0 0 40 30,true,false,0 0 0 0,,false,true,false",
		`triangle("webgl")`:  "255 0 0 255,0 0 255 255,0,0 0 255 255,255 0 0 255,1 0 0 1,true",
		`triangle("webgl2")`: "255 0 0 255,0 0 255 255,0,0 0 255 255,255 0 0 255,1 0 0 1,true",
		`textures()`:         "255 0 0 255/0 255 0 255,0 255 0 255/255 0 0 255,0 0 255 255/9 9 9 255,1 2 3 4/5 6 7 8,true,0",
		`errors()`:           "true,0,TypeError,TypeError,0,true,void main() { /* é */ },true,false,,true,true,true",
		`var g = ctx("webgl"), e = g.getSupportedExtensions(), x = g.getExtension("oes_texture_float"); [Array.isArray(e), e.indexOf("OES_texture_float") >= 0, String(x), x === g.getExtension("OES_texture_float"), g.getExtension("nope"), g.getExtension("WEBGL_debug_renderer_info").UNMASKED_RENDERER_WEBGL].join()`:                                                                                                                                                                                                                                     "true,true,[object OES_texture_float],true,,37446",
		`var g = ctx("webgl2"), b = g.createBuffer(); g.bindBuffer(g.COPY_READ_BUFFER, b); g.bufferData(g.COPY_READ_BUFFER, new Uint8Array([1, 2, 3, 4, 5]), g.STATIC_READ); var r = new Uint8Array(3); g.getBufferSubData(g.COPY_READ_BUFFER, 1, r); var s = g.fenceSync(g.SYNC_GPU_COMMANDS_COMPLETE, 0); g.finish(); [Array.from(r).join(" "), g.getBufferParameter(g.COPY_READ_BUFFER, g.BUFFER_SIZE), s instanceof WebGLSync, g.clientWaitSync(s, 0, 0) !== g.WAIT_FAILED, g.createVertexArray() instanceof WebGLVertexArrayObject, g.getError()].join()`: "2 3 4,5,true,true,true,0",
	} {
		if got := eval(t, z, js); got != want {
			t.Errorf("%s:\n got %s\nwant %s", js, got, want)
		}
	}
}

// WEBGL_lose_context: the context lost (methods doing nothing, a
// webglcontextlost event), and restored fresh once that's cancelled.
func TestWebGLLoseContext(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><canvas id=c width=4 height=4></canvas><script>
var c = document.getElementById("c"), gl = c.getContext("webgl2"), x = gl.getExtension("WEBGL_lose_context"), log = [];
c.addEventListener("webglcontextlost", function (e) { log.push(e.type + ":" + (e instanceof WebGLContextEvent)); e.preventDefault(); });
c.addEventListener("webglcontextrestored", function (e) { log.push(e.type); });
</script>`), "https://e.com/")
	got := eval(t, z, `var b = gl.createBuffer(); x.restoreContext(); var e1 = gl.getError(); x.loseContext();
[String(x), gl.isContextLost(), gl.createBuffer(), gl.getError() === gl.CONTEXT_LOST_WEBGL || gl.getError() === 0, e1 === gl.INVALID_OPERATION, log.length].join()`)
	if want := "[object WEBGL_lose_context],true,,true,true,0"; got != want {
		t.Errorf("losing it: got %s, want %s", got, want)
	}
	waitFor(t, z, `log.length == 1`)
	eval(t, z, `x.restoreContext()`)
	waitFor(t, z, `log.length == 2`)
	got = eval(t, z, `gl.clearColor(0, 1, 0, 1); gl.clear(gl.COLOR_BUFFER_BIT); var p = new Uint8Array(4); gl.readPixels(0, 0, 1, 1, gl.RGBA, gl.UNSIGNED_BYTE, p);
[log.join(), gl.isContextLost(), gl.isBuffer(b), Array.from(p).join(" "), gl.getExtension("WEBGL_lose_context") === x].join()`)
	if want := "webglcontextlost:true,webglcontextrestored,false,false,0 255 0 255,true"; got != want {
		t.Errorf("restored: got %s, want %s", got, want)
	}
}
