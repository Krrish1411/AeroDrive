package tg

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

var fileMigrateDCMu sync.Map // map[int]*sync.Mutex (scoped per target DC, never global)

func dcMigrateMutex(dc int) *sync.Mutex {
	if mu, ok := fileMigrateDCMu.Load(dc); ok {
		return mu.(*sync.Mutex)
	}
	mu := &sync.Mutex{}
	actual, _ := fileMigrateDCMu.LoadOrStore(dc, mu)
	return actual.(*sync.Mutex)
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
	mu := dcMigrateMutex(targetDC)
	mu.Lock()
	inv, dcErr := client.DC(ctx, targetDC, 1)
	mu.Unlock()
	if dcErr != nil {
		return nil, err
	}
	defer func() { _ = inv.Close() }()
	dcClient := tg.NewClient(inv)
	var migRes tg.UploadFileClass
	migErr := withFloodWaitRetry(ctx, func() error {
		var e error
		migRes, e = dcClient.UploadGetFile(ctx, req)
		return e
	})
	if migErr != nil {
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
