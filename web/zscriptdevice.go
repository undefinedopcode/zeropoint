package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupDevice runs the device script (zscript_device.js: deviceMemory,
// navigator.storage, navigator.connection), with its operations
// (device.go's).
func (e *scriptEnv) setupDevice() {
	if e.hostObj == nil {
		return
	}
	host, vm := e.hostObj, e.vm
	host.SetOperation("devMemory", 0, func(c js.Call) js.Value { return js.Float(deviceMemory()) })
	host.SetOperation("devStorage", 0, func(c js.Call) js.Value {
		q := e.devStorage()
		return vm.ToValue([]any{q[0], q[1], q[2]})
	})
	e.setupLocks(host)
	host.SetOperation("devNet", 0, func(c js.Call) js.Value { return vm.ToValue(e.devNet()) })
	e.vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("device")
	e.builtin("device", scriptDeviceJS)
}
