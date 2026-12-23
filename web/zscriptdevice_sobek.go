//go:build sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/sobek"

// setupDevice runs the device script (zscript_device.js: deviceMemory,
// navigator.storage, navigator.connection), with its operations
// (device.go's).
func (e *scriptEnv) setupDevice() {
	if e.hostObj == nil {
		return
	}
	host, vm := e.hostObj, e.vm
	host.Set("devMemory", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(deviceMemory()) })
	host.Set("devStorage", func(c sobek.FunctionCall) sobek.Value {
		q := e.devStorage()
		return vm.ToValue([]any{q[0], q[1], q[2]})
	})
	host.Set("devNet", func(c sobek.FunctionCall) sobek.Value { return vm.ToValue(e.devNet()) })
	e.vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("device")
	e.builtin("device", scriptDeviceJS)
}
