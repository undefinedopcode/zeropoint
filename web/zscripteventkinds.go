package web

// The event interfaces: each kind's fields, as accessors on its
// prototype (as WebIDL makes them), reading what the engine gave the
// event or the dictionary a script made it with, else the default.

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// evField is an event field: its default (a value whose Go type is the
// field's: bool, float64, string, or nil for an object), or derive for
// one that follows from others. init: a script's dictionary may give it.
type evField struct {
	name   string
	of     string // the kind it's in (kindFields says)
	def    any
	derive func(e *scriptEnv, x *jsEvent) any
	init   bool
	hide   bool // a dictionary's, and no attribute of the event
}

func ef(name string, def any) evField { return evField{name: name, def: def, init: true} }

// modField is a field only getModifierState tells of.
func modField(name string) evField { return evField{name: name, def: false, init: true, hide: true} }

// derived is a field that follows from others (pageX from clientX…).
func derived(name string, d func(e *scriptEnv, x *jsEvent) any) evField {
	return evField{name: name, derive: d}
}

type evKind struct {
	name, parent string
	fields       []evField
	consts       []evConst
	methods      []string // the kind's own methods, made in setupEventKinds
}

type evConst struct {
	name string
	v    int
}

var modifierFields = []evField{ef("ctrlKey", false), ef("shiftKey", false), ef("altKey", false), ef("metaKey", false),
	modField("modifierAltGraph"), modField("modifierCapsLock"), modField("modifierFn"), modField("modifierNumLock"), modField("modifierScrollLock"), modField("modifierSymbol")}

func withMods(fs ...evField) []evField { return append(fs, modifierFields...) }

// evNum is an event's number field as the engine or a script gave it.
func evNum(x *jsEvent, k string) float64 {
	switch v := x.init[k].(type) {
	case int:
		return float64(v)
	case float64:
		return v
	case float32:
		return float64(v)
	case js.Value:
		return v.ToNumber()
	}
	return 0
}

// placeFields are where a mouse event was. Scripts see whole pixels, but
// for a pointer event's that isn't of a click.
var placeFields = map[string]bool{"clientX": true, "clientY": true, "screenX": true, "screenY": true, "pageX": true, "pageY": true, "x": true, "y": true}

// wholePlaces says whether x's places are in whole pixels.
func wholePlaces(x *jsEvent) bool {
	return x.kind != "PointerEvent" || x.typ == "click" || x.typ == "auxclick" || x.typ == "contextmenu"
}

// placed is field k of placeFields as scripts see it.
func placed(k string) func(*scriptEnv, *jsEvent) any {
	return func(_ *scriptEnv, x *jsEvent) any {
		if f := evNum(x, k); wholePlaces(x) {
			return math.Floor(f)
		} else {
			return f
		}
	}
}

// eventKinds are the event interfaces, parents first.
var eventKinds = []evKind{
	{name: "CustomEvent", parent: "Event", fields: []evField{ef("detail", nil)}, methods: []string{"initCustomEvent"}},
	{name: "UIEvent", parent: "Event", fields: []evField{ef("view", nil), ef("detail", 0.0), ef("sourceCapabilities", nil), ef("pseudoTarget", nil),
		derived("which", func(_ *scriptEnv, x *jsEvent) any {
			switch x.kind {
			case "KeyboardEvent":
				return evNum(x, "keyCode")
			case "MouseEvent", "PointerEvent", "WheelEvent", "DragEvent":
				return evNum(x, "button") + 1
			}
			return 0.0
		})}, methods: []string{"initUIEvent"}},
	{name: "MouseEvent", parent: "UIEvent", fields: withMods(ef("screenX", 0.0), ef("screenY", 0.0), ef("clientX", 0.0), ef("clientY", 0.0),
		ef("button", 0.0), ef("buttons", 0.0), ef("relatedTarget", nil), ef("movementX", 0.0), ef("movementY", 0.0),
		derived("pageX", placed("clientX")), derived("pageY", placed("clientY")), derived("x", placed("clientX")),
		derived("y", placed("clientY")), derived("offsetX", inTarget(0)), derived("offsetY", inTarget(1)),
		derived("layerX", inLayer(0)), derived("layerY", inLayer(1)),
		derived("fromElement", func(e *scriptEnv, x *jsEvent) any {
			if x.kind == "PointerEvent" {
				return nil
			}
			if x.typ == "mouseover" || x.typ == "mouseenter" {
				return x.init["relatedTarget"]
			}
			return e.targetValue(seenTarget(x))
		}),
		derived("toElement", func(e *scriptEnv, x *jsEvent) any {
			if x.kind == "PointerEvent" {
				return nil
			}
			if x.typ == "mouseout" || x.typ == "mouseleave" {
				return x.init["relatedTarget"]
			}
			return e.targetValue(seenTarget(x))
		})), methods: []string{"getModifierState", "initMouseEvent"}},
	{name: "WheelEvent", parent: "MouseEvent", fields: []evField{ef("deltaX", 0.0), ef("deltaY", 0.0), ef("deltaZ", 0.0), ef("deltaMode", 0.0), ef("momentum", false),
		derived("wheelDelta", func(_ *scriptEnv, x *jsEvent) any { return math.Trunc(-evNum(x, "deltaY")) }),
		derived("wheelDeltaX", func(_ *scriptEnv, x *jsEvent) any { return math.Trunc(-evNum(x, "deltaX")) }),
		derived("wheelDeltaY", func(_ *scriptEnv, x *jsEvent) any { return math.Trunc(-evNum(x, "deltaY")) })},
		consts: []evConst{{"DOM_DELTA_PIXEL", 0}, {"DOM_DELTA_LINE", 1}, {"DOM_DELTA_PAGE", 2}}},
	{name: "PointerEvent", parent: "MouseEvent", fields: []evField{ef("pointerId", 0.0), ef("width", 1.0), ef("height", 1.0),
		ef("pressure", 0.0), ef("tangentialPressure", 0.0), ef("tiltX", 0.0), ef("tiltY", 0.0), ef("twist", 0.0),
		ef("altitudeAngle", math.Pi/2), ef("azimuthAngle", 0.0), ef("pointerType", ""), ef("isPrimary", false), ef("persistentDeviceId", 0.0)},
		methods: []string{"getCoalescedEvents", "getPredictedEvents"}},
	{name: "DragEvent", parent: "MouseEvent", fields: []evField{ef("dataTransfer", nil)}},
	{name: "KeyboardEvent", parent: "UIEvent", fields: withMods(ef("key", ""), ef("code", ""), ef("location", 0.0), ef("repeat", false),
		ef("isComposing", false), ef("charCode", 0.0), ef("keyCode", 0.0)),
		consts:  []evConst{{"DOM_KEY_LOCATION_STANDARD", 0}, {"DOM_KEY_LOCATION_LEFT", 1}, {"DOM_KEY_LOCATION_RIGHT", 2}, {"DOM_KEY_LOCATION_NUMPAD", 3}},
		methods: []string{"getModifierState", "initKeyboardEvent"}},
	{name: "FocusEvent", parent: "UIEvent", fields: []evField{ef("relatedTarget", nil)}},
	{name: "InputEvent", parent: "UIEvent", fields: []evField{ef("data", nil), ef("inputType", ""), ef("isComposing", false), ef("dataTransfer", nil)},
		methods: []string{"getTargetRanges"}},
	{name: "TextUpdateEvent", parent: "Event", fields: []evField{ef("updateRangeStart", 0.0), ef("updateRangeEnd", 0.0), ef("text", ""), ef("selectionStart", 0.0), ef("selectionEnd", 0.0)}},
	{name: "TextFormatUpdateEvent", parent: "Event", methods: []string{"getTextFormats"}},
	{name: "CharacterBoundsUpdateEvent", parent: "Event", fields: []evField{ef("rangeStart", 0.0), ef("rangeEnd", 0.0)}},
	{name: "CompositionEvent", parent: "UIEvent", fields: []evField{ef("data", "")}, methods: []string{"initCompositionEvent"}},
	{name: "TextEvent", parent: "UIEvent", fields: []evField{ef("data", "")}, methods: []string{"initTextEvent"}},
	{name: "TouchEvent", parent: "UIEvent", fields: withMods(ef("touches", nil), ef("targetTouches", nil), ef("changedTouches", nil))},
	{name: "HashChangeEvent", parent: "Event", fields: []evField{ef("oldURL", ""), ef("newURL", "")}},
	{name: "PopStateEvent", parent: "Event", fields: []evField{ef("state", nil), ef("hasUAVisualTransition", false)}},
	{name: "ProgressEvent", parent: "Event", fields: []evField{ef("lengthComputable", false), ef("loaded", 0.0), ef("total", 0.0)}},
	{name: "SubmitEvent", parent: "Event", fields: []evField{ef("submitter", nil)}},
	{name: "ErrorEvent", parent: "Event", fields: []evField{ef("message", ""), ef("filename", ""), ef("lineno", 0.0), ef("colno", 0.0), ef("error", js.Undefined)}},
	{name: "AnimationEvent", parent: "Event", fields: []evField{ef("animationName", ""), ef("elapsedTime", 0.0), ef("pseudoElement", ""), ef("animation", nil), ef("pseudoTarget", nil)}},
	{name: "TransitionEvent", parent: "Event", fields: []evField{ef("propertyName", ""), ef("elapsedTime", 0.0), ef("pseudoElement", ""), ef("animation", nil), ef("pseudoTarget", nil)}},
	{name: "PageTransitionEvent", parent: "Event", fields: []evField{ef("persisted", false)}},
	{name: "TrackEvent", parent: "Event", fields: []evField{ef("track", nil)}},
	{name: "IDBVersionChangeEvent", parent: "Event", fields: []evField{ef("oldVersion", 0.0), ef("newVersion", nil), ef("dataLoss", "none"), ef("dataLossMessage", "")}},
	{name: "PromiseRejectionEvent", parent: "Event", fields: []evField{ef("promise", nil), ef("reason", js.Undefined)}},
	{name: "StorageEvent", parent: "Event", fields: []evField{ef("key", nil), ef("oldValue", nil), ef("newValue", nil), ef("url", ""), ef("storageArea", nil)}, methods: []string{"initStorageEvent"}},
	{name: "BeforeUnloadEvent", parent: "Event"},
	{name: "CloseEvent", parent: "Event", fields: []evField{ef("wasClean", false), ef("code", 0.0), ef("reason", "")}},
	{name: "ClipboardEvent", parent: "Event", fields: []evField{ef("clipboardData", nil)}},
	{name: "ClipboardChangeEvent", parent: "Event", fields: []evField{ef("types", nil), ef("changeId", nil)}},
	{name: "SecurityPolicyViolationEvent", parent: "Event", fields: []evField{ef("documentURI", ""), ef("referrer", ""), ef("blockedURI", ""),
		ef("violatedDirective", ""), ef("effectiveDirective", ""), ef("originalPolicy", ""), ef("sourceFile", ""), ef("sample", ""),
		ef("disposition", "enforce"), ef("statusCode", 0.0), ef("lineNumber", 0.0), ef("columnNumber", 0.0)}},
	{name: "ToggleEvent", parent: "Event", fields: []evField{ef("oldState", ""), ef("newState", ""), ef("source", nil)}},
	{name: "CommandEvent", parent: "Event", fields: []evField{ef("command", ""), ef("source", nil)}},
	{name: "InterestEvent", parent: "Event", fields: []evField{ef("source", nil)}},
	{name: "FormDataEvent", parent: "Event", fields: []evField{ef("formData", nil)}},
	{name: "MessageEvent", parent: "Event", fields: []evField{ef("data", nil), ef("origin", ""), ef("lastEventId", ""), ef("source", nil), ef("ports", nil), ef("userActivation", nil)},
		methods: []string{"initMessageEvent"}},
	{name: "PageRevealEvent", parent: "Event", fields: []evField{ef("viewTransition", nil)}},
	{name: "PageSwapEvent", parent: "Event", fields: []evField{ef("activation", nil), ef("viewTransition", nil)}},
	{name: "ContentVisibilityAutoStateChangeEvent", parent: "Event", fields: []evField{ef("skipped", false)}},
	{name: "SnapEvent", parent: "Event", fields: []evField{ef("snapTargetBlock", nil), ef("snapTargetInline", nil)}},
	{name: "MediaStreamEvent", parent: "Event", fields: []evField{ef("stream", nil)}},
	{name: "MediaQueryListEvent", parent: "Event", fields: []evField{ef("media", ""), ef("matches", false)}},
}

// kindFields is a kind's fields, its ancestors' with its own.
func kindFields(kind string) map[string]evField {
	out := map[string]evField{}
	for kind != "" && kind != "Event" {
		var k *evKind
		for i := range eventKinds {
			if eventKinds[i].name == kind {
				k = &eventKinds[i]
			}
		}
		if k == nil {
			break
		}
		for _, fl := range k.fields {
			if _, ok := out[fl.name]; !ok {
				fl.of = k.name
				out[fl.name] = fl
			}
		}
		kind = k.parent
	}
	return out
}

// dictFields are the fields a dictionary may give for kind, in the order
// they're read: its ancestors' first, each kind's by name.
func dictFields(kind string) []evField {
	if fs, ok := dictOrders.Load(kind); ok {
		return fs.([]evField)
	}
	depth := func(k string) (n int) {
		for k != "" {
			i := slices.IndexFunc(eventKinds, func(x evKind) bool { return x.name == k })
			if i < 0 {
				break
			}
			k = eventKinds[i].parent
			n++
		}
		return n
	}
	var out []evField
	for _, fl := range kindFields(kind) {
		if fl.init {
			out = append(out, fl)
		}
	}
	slices.SortFunc(out, func(a, b evField) int {
		return cmp.Or(cmp.Compare(depth(a.of), depth(b.of)), strings.Compare(a.name, b.name))
	})
	dictOrders.Store(kind, out)
	return out
}

var dictOrders sync.Map // dictFields' answers

// typedFields are the fields that take only one interface's objects (or
// null).
var typedFields = map[string]string{"view": "Window", "relatedTarget": "EventTarget", "sourceCapabilities": "InputDeviceCapabilities",
	"submitter": "HTMLElement"}

// neededFields are the fields a kind's dictionary must have.
var neededFields = map[string]string{"FormDataEvent": "formData"}

// takes says whether v, a script's, is of the interface name.
func (e *scriptEnv) takes(name string, v js.Value) bool {
	o := v.Object()
	if o == nil {
		return false
	}
	switch name {
	case "Window":
		return js.IsWindow(v)
	case "HTMLElement":
		n := e.nodeOf(v)
		return n != nil && n.Type == dom.ElementNode && n.Namespace == ""
	case "EventTarget":
		if js.IsWindow(v) || e.nodeOf(v) != nil {
			return true
		}
	}
	proto := e.vm.Global().Get(name).Object()
	if proto != nil {
		proto = proto.Get("prototype").Object()
	}
	for p := o.Proto(); p != nil; p = p.Proto() {
		if p == proto || p == e.protos[name] {
			return true
		}
		for _, x := range e.agent.envs {
			if p == x.protos[name] {
				return true
			}
		}
	}
	return false
}

// wholeFields are the number fields that are whole numbers: how many
// bits, less than 0 for signed ones.
var wholeFields = map[string]int{"detail": -32, "movementX": -32, "movementY": -32, "button": -16, "buttons": 16, "location": 32, "charCode": -32, "keyCode": -32,
	"deltaMode": 32, "pointerId": -32, "tiltX": -32, "tiltY": -32, "twist": -32}

// inBits is f as WebIDL's whole numbers of those bits have it.
func inBits(f float64, bits int) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	n := int64(math.Mod(math.Trunc(f), 1<<32))
	switch bits {
	case -32:
		return float64(int32(n))
	case -16:
		return float64(int16(n))
	case 16:
		return float64(uint16(n))
	}
	return float64(uint32(n))
}

// finite are the number fields that take no infinity (nor NaN).
var finite = map[string]bool{"elapsedTime": true, "clientX": true, "clientY": true, "screenX": true, "screenY": true,
	"deltaX": true, "deltaY": true, "deltaZ": true, "pressure": true, "tangentialPressure": true, "width": true, "height": true}

// singles are the number fields that are float32s.
var singles = map[string]bool{"pressure": true, "tangentialPressure": true}

// coerce is a dictionary member as its field's type (WebIDL's
// conversions: a boolean of 1 is true).
func coerce(fl evField, v js.Value) any {
	if v.IsUndefined() {
		return fl.def
	}
	if fl.of == "InputEvent" && fl.name == "data" && !v.IsNull() {
		return v.String()
	}
	switch fl.def.(type) {
	case bool:
		return v.Truthy()
	case float64:
		if bits := wholeFields[fl.name]; bits != 0 {
			return inBits(v.ToNumber(), bits)
		}
		return v.ToNumber()
	case string:
		return v.String()
	}
	return v
}

// fieldGetter reads field fl of the event it's called on.
func (e *scriptEnv) fieldGetter(fl evField) js.Value {
	return e.vm.ToValue(func(c js.Call) js.Value {
		x := eventOf(c.This)
		if x == nil {
			panic(e.vm.TypeError("Illegal invocation"))
		}
		if v, ok := x.init[fl.name]; ok {
			if later, ok := v.(func() any); ok { // (made once it's read)
				v = later()
				x.init[fl.name] = v
			}
			if placeFields[fl.name] {
				return e.value(placed(fl.name)(e, x))
			}
			if x.dispatching && fl.name == "relatedTarget" && x.at < len(x.steps) {
				if n := x.steps[x.at].related; n != nil {
					return e.value(n)
				}
			} else if x.dispatching && (fl.name == "relatedTarget" || fl.name == "source" && sourced[x.kind] || fl.name == "submitter") {
				if n := e.initNode(x, fl.name); n != nil {
					cur, _ := x.current.(*dom.Node)
					return e.value(retarget(n, cur))
				}
			}
			return e.value(v)
		}
		if fl.derive != nil {
			return e.value(fl.derive(e, x))
		}
		if fl.name == "ports" || fl.name == "touches" || fl.name == "targetTouches" || fl.name == "changedTouches" {
			a := e.vm.NewArray().Value()
			if fl.name == "ports" && e.links.freeze != nil {
				e.links.freeze(js.Undefined, a)
			}
			return a
		}
		return e.value(fl.def)
	})
}

// setupEventKinds makes the interfaces in eventKinds, with ctor making
// each kind's constructor.
func (e *scriptEnv) setupEventKinds(ctor func(kind string, parent *js.Object)) {
	vm := e.vm
	for _, k := range eventKinds {
		ctor(k.name, e.protos[k.parent])
		p := e.protos[k.name]
		for _, fl := range k.fields {
			if fl.hide {
				continue
			}
			p.DefineAccessor(fl.name, e.fieldGetter(fl).Object(), nil, js.Enumerable|js.Configurable)
		}
		ctorObj := vm.Global().Get(k.name).Object()
		for _, c := range k.consts {
			p.Define(c.name, vm.ToValue(c.v), js.Enumerable)
			ctorObj.Define(c.name, vm.ToValue(c.v), js.Enumerable)
		}
		for _, m := range k.methods {
			if m == "getCoalescedEvents" && !e.secureContext() {
				continue
			}
			p.Set(m, vm.ToValue(e.eventMethod(k.name, m)))
		}
	}
}

// eventMethod is one of the kinds' own methods.
func (e *scriptEnv) eventMethod(kind, name string) func(js.Call) js.Value {
	vm := e.vm
	this := func(c js.Call) *jsEvent {
		x := eventOf(c.This)
		if x == nil {
			panic(vm.TypeError("Illegal invocation"))
		}
		if x.init == nil {
			x.init = map[string]any{}
		}
		return x
	}
	// initXEvent(type, bubbles, cancelable, then the fields in order).
	legacyInit := func(fields ...string) func(js.Call) js.Value {
		return func(c js.Call) js.Value {
			x := this(c)
			if x.dispatching {
				return js.Undefined
			}
			x.typ, x.bubbles, x.cancelable = c.Arg(0).String(), c.Arg(1).Truthy(), c.Arg(2).Truthy()
			x.reinit()
			fs := kindFields(x.kind)
			if name == "initTextEvent" || name == "initCompositionEvent" {
				x.init["data"] = "undefined" // (what Chrome makes of none)
			}
			for i, k := range fields {
				if fl, ok := fs[k]; ok && i+3 < len(c.Args) {
					x.init[k] = coerce(fl, c.Arg(i+3))
					if f, ok := x.init[k].(float64); ok && placeFields[k] {
						x.init[k] = inBits(f, -32)
					}
				}
			}
			return js.Undefined
		}
	}
	switch name {
	case "getModifierState":
		return func(c js.Call) js.Value {
			x := this(c)
			k := map[string]string{"Control": "ctrlKey", "Shift": "shiftKey", "Alt": "altKey", "Meta": "metaKey",
				"AltGraph": "modifierAltGraph", "CapsLock": "modifierCapsLock", "Fn": "modifierFn", "NumLock": "modifierNumLock",
				"ScrollLock": "modifierScrollLock", "Symbol": "modifierSymbol"}[c.Arg(0).String()]
			b, _ := x.init[k].(bool)
			if v, ok := x.init[k].(js.Value); ok {
				b = v.Truthy()
			}
			return vm.ToValue(b)
		}
	case "getCoalescedEvents":
		return func(c js.Call) js.Value {
			x := this(c)
			if l, ok := x.init[coalescedKey].([]js.Value); ok { // (a script's own)
				return vm.NewArray(l...).Value()
			}
			if x.coalescedEvs == nil {
				for _, in := range x.coalesced {
					x.coalescedEvs = append(x.coalescedEvs, &jsEvent{typ: x.typ, kind: x.kind, trusted: x.trusted, target: x.target, ts: x.ts, init: in})
				}
			}
			var out []js.Value
			for _, ev := range x.coalescedEvs {
				out = append(out, e.eventObj(ev).Value())
			}
			return vm.NewArray(out...).Value()
		}
	case "getPredictedEvents":
		return func(c js.Call) js.Value {
			l, _ := this(c).init[predictedKey].([]js.Value)
			return vm.NewArray(l...).Value()
		}
	case "getTargetRanges", "getTextFormats":
		return func(c js.Call) js.Value {
			x := this(c)
			if x.trusted && !x.dispatching && name == "getTargetRanges" {
				return vm.NewArray().Value() // (it's over, and the document may have changed)
			}
			if f, ok := x.init[targetsKey].(func() any); ok {
				x.init[targetsKey] = f()
			}
			if x.ranges != nil {
				return vm.NewArray(e.targetRanges(x.ranges, x)...).Value()
			}
			l, _ := x.init[targetsKey].([]js.Value)
			if name == "getTargetRanges" && x.dispatching && len(l) > 0 {
				if o := l[0].Object(); o != nil && !seesNode(x, e.nodeOf(o.Get("startContainer"))) {
					l = nil
				}
			}
			return vm.NewArray(l...).Value()
		}
	case "initCustomEvent":
		return legacyInit("detail")
	case "initStorageEvent":
		return legacyInit("key", "oldValue", "newValue", "url", "storageArea")
	case "initTextEvent", "initCompositionEvent":
		return legacyInit("view", "data")
	case "initUIEvent":
		return legacyInit("view", "detail")
	case "initMouseEvent":
		return legacyInit("view", "detail", "screenX", "screenY", "clientX", "clientY", "ctrlKey", "altKey", "shiftKey", "metaKey", "button", "relatedTarget")
	case "initKeyboardEvent":
		return legacyInit("view", "key", "location", "ctrlKey", "altKey", "shiftKey", "metaKey")
	case "initMessageEvent":
		return legacyInit("data", "origin", "lastEventId", "source", "ports")
	}
	panic("no event method " + kind + "." + name)
}
