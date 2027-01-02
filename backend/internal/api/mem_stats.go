package api

import (
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

var (
	heapAllocCache     atomic.Uint64
	heapAllocStartOnce sync.Once
)

func cachedHeapAllocBytes() uint64 {
	heapAllocStartOnce.Do(func() {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		heapAllocCache.Store(ms.HeapAlloc)
		go func() {
			ticker := time.NewTicker(1500 * time.Millisecond)
			defer ticker.Stop()
			for range ticker.C {
				var sample runtime.MemStats
				runtime.ReadMemStats(&sample)
				heapAllocCache.Store(sample.HeapAlloc)
			}
		}()
	})
	return heapAllocCache.Load()
}
