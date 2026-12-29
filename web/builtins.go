package web

import (
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// builtinBase is the engine's own scripts, compiled once for the whole
// process: compiling them is most of what a page, a frame of another
// origin or a worker takes to start.
var builtinBase = sync.OnceValue(func() *js.Base { return js.NewBase(builtinScripts()) })

// builtinScripts is each of them, by the name it's run by (runBuiltin). One
// that isn't here works, but is compiled again by each page
// (TestBuiltinBase).
func builtinScripts() []js.BaseScript {
	return []js.BaseScript{
		{Name: "prelude", Src: scriptPrelude},
		{Name: "interfaces", Src: scriptIfaces},
		{Name: "interfaces", Src: scriptIfaceTags},
		{Name: "webapis", Src: scriptWebAPIs},
		{Name: "typedom", Src: scriptTypedOM},
		{Name: "crypto", Src: scriptCrypto},
		{Name: "geometry clones", Src: scriptGeometryClones},
		{Name: "members", Src: scriptMembers},
		{Name: "highlight", Src: scriptHighlights},
		{Name: "sanitizer", Src: scriptSanitizer},
		{Name: "more", Src: scriptMore},
		{Name: "mediasession", Src: scriptMediaSession},
		{Name: "pointerlock", Src: scriptPointerLock},
		{Name: "anim", Src: scriptAnimJS},
		{Name: "device", Src: scriptDeviceJS},
		{Name: "idb", Src: scriptIDB},
		{Name: "gamepad", Src: scriptGamepad},
		{Name: "worklet", Src: scriptWorkletScope},
		{Name: "worker", Src: scriptWorkerScope},
		{Name: "fullscreen", Src: scriptFullscreen},
		{Name: "pip", Src: scriptPiP},
		{Name: "credentials", Src: scriptCredentials},
		{Name: "webcodecs", Src: scriptWebCodecs},
		{Name: "webaudio", Src: scriptWebAudio},
		{Name: "clipboard", Src: scriptClipboard},
		{Name: "opfs", Src: scriptOPFS},
		{Name: "webrtc", Src: scriptWebRTC},
		{Name: "urlpattern", Src: scriptURLPatternJS},
		{Name: "observable", Src: scriptObservableJS},
		{Name: "sw", Src: scriptSWJS},
		{Name: "svg", Src: scriptSVG},
		{Name: "wasm", Src: scriptWasm},
		{Name: "notification", Src: scriptNotification},
		{Name: "editing commands", Src: scriptCommands},
		{Name: "editing", Src: scriptEditing},
		{Name: "editcontext", Src: scriptEditContext},
		{Name: "intl", Src: scriptIntl},
		{Name: "capture", Src: scriptCapture},
		{Name: "webgl", Src: scriptWebGLEvent},
		{Name: "speech", Src: scriptSpeech},
		{Name: "recognition", Src: scriptRecognition},
		{Name: "tracks", Src: scriptTracks},
	}
}

// scriptWebGLEvent makes WebGLContextEvent.
const scriptWebGLEvent = `(function () {
			class WebGLContextEvent extends Event {
				#sm;
				constructor(type, init) { super(type, init); this.#sm = init && init.statusMessage !== undefined ? String(init.statusMessage) : ""; }
				get statusMessage() { return this.#sm; }
			}
			Object.defineProperty(globalThis, "WebGLContextEvent", {value: WebGLContextEvent, writable: true, configurable: true});
		})()`
