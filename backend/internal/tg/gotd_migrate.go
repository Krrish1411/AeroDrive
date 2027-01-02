package tg

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

const dcInvokerIdleTTL = 2 * time.Minute

type dcInvokerKey struct {
	client *telegram.Client
	dc     int
}

type cachedDCInvoker struct {
	inv              telegram.CloseInvoker
	lastUsedUnixNano atomic.Int64
	inFlight         atomic.Int64
	evicted          atomic.Bool
	closeOnce        sync.Once
}

func (e *cachedDCInvoker) release() {
	if e == nil {
		return
	}
	if e.inFlight.Add(-1) == 0 && e.evicted.Load() && e.inv != nil {
		e.closeOnce.Do(func() { _ = e.inv.Close() })
	}
}

func (e *cachedDCInvoker) markEvictedAndCloseIfIdle() {
	if e == nil {
		return
	}
	e.evicted.Store(true)
	if e.inFlight.Load() == 0 && e.inv != nil {
		e.closeOnce.Do(func() { _ = e.inv.Close() })
	}
}

var (
	fileMigrateDCMu sync.Map // map[int]*sync.Mutex (scoped per target DC, never global)
	dcInvokerCache  sync.Map // map[dcInvokerKey]*cachedDCInvoker
)

func dcMigrateMutex(dc int) *sync.Mutex {
	if mu, ok := fileMigrateDCMu.Load(dc); ok {
		return mu.(*sync.Mutex)
	}
	mu := &sync.Mutex{}
	actual, _ := fileMigrateDCMu.LoadOrStore(dc, mu)
	return actual.(*sync.Mutex)
}

func getOrDialDCInvoker(ctx context.Context, client *telegram.Client, targetDC int) (telegram.CloseInvoker, error) {
	inv, release, err := acquireDCInvoker(ctx, client, targetDC)
	if err != nil {
		return nil, err
	}
	release()
	return inv, nil
}

func acquireDCInvoker(ctx context.Context, client *telegram.Client, targetDC int) (telegram.CloseInvoker, func(), error) {
	key := dcInvokerKey{client: client, dc: targetDC}
	nowNano := time.Now().UnixNano()
	ttlNano := dcInvokerIdleTTL.Nanoseconds()
	if v, ok := dcInvokerCache.Load(key); ok {
		entry := v.(*cachedDCInvoker)
		if !entry.evicted.Load() && nowNano-entry.lastUsedUnixNano.Load() < ttlNano && entry.inv != nil {
			entry.inFlight.Add(1)
			if !entry.evicted.Load() {
				entry.lastUsedUnixNano.Store(nowNano)
				var once sync.Once
				return entry.inv, func() { once.Do(entry.release) }, nil
			}
			entry.release()
		}
		if dcInvokerCache.CompareAndDelete(key, entry) {
			entry.markEvictedAndCloseIfIdle()
		}
	}
	mu := dcMigrateMutex(targetDC)
	mu.Lock()
	defer mu.Unlock()
	if v, ok := dcInvokerCache.Load(key); ok {
		entry := v.(*cachedDCInvoker)
		nowNano = time.Now().UnixNano()
		if !entry.evicted.Load() && nowNano-entry.lastUsedUnixNano.Load() < ttlNano && entry.inv != nil {
			entry.inFlight.Add(1)
			if !entry.evicted.Load() {
				entry.lastUsedUnixNano.Store(nowNano)
				var once sync.Once
				return entry.inv, func() { once.Do(entry.release) }, nil
			}
			entry.release()
		}
	}
	inv, dcErr := client.DC(ctx, targetDC, 1)
	if dcErr != nil {
		return nil, func() {}, dcErr
	}
	entry := &cachedDCInvoker{inv: inv}
	entry.lastUsedUnixNano.Store(time.Now().UnixNano())
	entry.inFlight.Add(1)
	dcInvokerCache.Store(key, entry)
	var once sync.Once
	return inv, func() { once.Do(entry.release) }, nil
}

func evictDCInvoker(client *telegram.Client, targetDC int) {
	key := dcInvokerKey{client: client, dc: targetDC}
	if v, ok := dcInvokerCache.LoadAndDelete(key); ok {
		v.(*cachedDCInvoker).markEvictedAndCloseIfIdle()
	}
}

func evictDCInvokersForClient(client *telegram.Client) {
	if client == nil {
		return
	}
	dcInvokerCache.Range(func(k, v any) bool {
		if key, ok := k.(dcInvokerKey); ok && key.client == client {
			if dcInvokerCache.CompareAndDelete(k, v) {
				v.(*cachedDCInvoker).markEvictedAndCloseIfIdle()
			}
		}
		return true
	})
}

func uploadGetFileWithMigrate(
	ctx context.Context,
	client *telegram.Client,
	loc *tg.InputDocumentFileLocation,
	offset int64,
	limit int,
) (tg.UploadFileClass, error) {
	req := &tg.UploadGetFileRequest{
		Precise:  true,
		Location: loc,
		Offset:   offset,
		Limit:    limit,
	}
	var res tg.UploadFileClass
	err := withFloodWaitRetry(ctx, func() error {
		var e error
		res, e = client.API().UploadGetFile(ctx, req)
		return e
	})
	if err == nil {
		return res, nil
	}
	visited := make(map[int]bool)
	for hop := 0; hop < 2; hop++ {
		if !tgerr.Is(err, "FILE_MIGRATE") && !strings.Contains(err.Error(), "FILE_MIGRATE") {
			return nil, err
		}
		targetDC := parseFileMigrateDC(err.Error())
		if targetDC <= 0 || visited[targetDC] {
			return nil, err
		}
		visited[targetDC] = true
		inv, release, dcErr := acquireDCInvoker(ctx, client, targetDC)
		if dcErr != nil {
			return nil, fmt.Errorf("%w (dial dc %d: %v)", err, targetDC, dcErr)
		}
		dcClient := tg.NewClient(inv)
		var migRes tg.UploadFileClass
		migErr := withFloodWaitRetry(ctx, func() error {
			var e error
			migRes, e = dcClient.UploadGetFile(ctx, req)
			return e
		})
		release()
		if migErr == nil {
			return migRes, nil
		}
		if isBrokenConnErr(migErr) {
			evictDCInvoker(client, targetDC)
		}
		err = migErr
	}
	return nil, err
}

func parseFileMigrateDC(msg string) int {
	idx := strings.Index(msg, "FILE_MIGRATE_")
	if idx < 0 {
		return 0
	}
	tail := msg[idx+len("FILE_MIGRATE_"):]
	end := 0
	for end < len(tail) && tail[end] >= '0' && tail[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	dc, _ := strconv.Atoi(tail[:end])
	return dc
}
