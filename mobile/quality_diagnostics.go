//go:build android && cryonquality

package mobile

import (
	"encoding/json"
	"runtime"
)

// QualityMemoryStats is available only in explicitly instrumented audit builds.
// It contains no account, library or network data.
func QualityMemoryStats(collect bool) string {
	if collect {
		runtime.GC()
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	b, _ := json.Marshal(map[string]any{
		"heapAllocBytes": m.HeapAlloc, "heapInuseBytes": m.HeapInuse,
		"heapIdleBytes": m.HeapIdle, "heapReleasedBytes": m.HeapReleased,
		"sysBytes": m.Sys, "numGC": m.NumGC, "pauseTotalNs": m.PauseTotalNs,
		"goroutines": runtime.NumGoroutine(),
	})
	return string(b)
}
