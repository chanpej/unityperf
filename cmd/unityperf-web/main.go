//go:build js

// Command unityperf-web is the replay part of UnityPerf for a browser worker.
// It runs the same service as the desktop program; only devices are missing.
package main

import (
	"encoding/json"
	"runtime/debug"
	"syscall/js"

	"unityperf/internal/webbridge"
	"unityperf/services"
)

func main() {
	debug.SetGCPercent(50)
	// WebAssembly memory ends at 4 GiB and never shrinks.
	debug.SetMemoryLimit(3 << 30)
	host := js.Global().Get("unityperfHost")
	service := services.NewPerfService()
	service.SetEmitter(func(name string, data any) {
		if encoded, err := json.Marshal(data); err == nil {
			host.Call("emit", name, string(encoded))
		}
	})
	bridge := webbridge.New(service)
	// call(id, argsJSON, done(error, resultJSON))
	host.Set("call", js.FuncOf(func(_ js.Value, args []js.Value) any {
		id, input, done := uint32(args[0].Float()), args[1].String(), args[2]
		go func() {
			result, err := bridge.Call(id, []byte(input))
			if err != nil {
				done.Invoke(err.Error(), nil)
				return
			}
			done.Invoke(nil, string(result))
		}()
		return nil
	}))
	host.Call("ready")
	select {}
}
