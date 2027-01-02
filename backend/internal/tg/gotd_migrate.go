package tg

import (
	"context"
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
	key := dcInvokerKey{client: client, dc: targetDC}
	nowNano := time.Now().UnixNano()
	ttlNano := dcInvokerIdleTTL.Nanoseconds()
	if v, ok := dcInvokerCache.Load(key); ok {
		entry := v.(*cachedDCInvoker)
		if nowNano-entry.lastUsedUnixNano.Load() < ttlNano && entry.inv != nil {
			entry.lastUsedUnixNano.Store(nowNano)
			return entry.inv, nil
		}
		dcInvokerCache.Delete(key)
		if entry.inv != nil {
			_ = entry.inv.Close()
		}
	}
	mu := dcMigrateMutex(targetDC)
	mu.Lock()
	defer mu.Unlock()
	if v, ok := dcInvokerCache.Load(key); ok {
		entry := v.(*cachedDCInvoker)
		nowNano = time.Now().UnixNano()
		if nowNano-entry.lastUsedUnixNano.Load() < ttlNano && entry.inv != nil {
			entry.lastUsedUnixNano.Store(nowNano)
			return entry.inv, nil
		}
	}
	inv, dcErr := client.DC(ctx, targetDC, 1)
	if dcErr != nil {
		return nil, dcErr
	}
	entry := &cachedDCInvoker{inv: inv}
	entry.lastUsedUnixNano.Store(time.Now().UnixNano())
	dcInvokerCache.Store(key, entry)
	return inv, nil
}

func evictDCInvoker(client *telegram.Client, targetDC int) {
	key := dcInvokerKey{client: client, dc: targetDC}
	if v, ok := dcInvokerCache.LoadAndDelete(key); ok {
		if entry := v.(*cachedDCInvoker); entry.inv != nil {
			_ = entry.inv.Close()
		}
	}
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
	if !tgerr.Is(err, "FILE_MIGRATE") && !strings.Contains(err.Error(), "FILE_MIGRATE") {
		return nil, err
	}
	targetDC := parseFileMigrateDC(err.Error())
	if targetDC <= 0 {
		return nil, err
	}
	inv, dcErr := getOrDialDCInvoker(ctx, client, targetDC)
	if dcErr != nil {
		return nil, err
	}
	dcClient := tg.NewClient(inv)
	var migRes tg.UploadFileClass
	migErr := withFloodWaitRetry(ctx, func() error {
		var e error
		migRes, e = dcClient.UploadGetFile(ctx, req)
		return e
	})
	if migErr != nil {
		if isBrokenConnErr(migErr) {
			evictDCInvoker(client, targetDC)
		}
		return nil, migErr
	}
	return migRes, nil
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
