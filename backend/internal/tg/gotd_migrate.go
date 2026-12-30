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

var fileMigrateMu sync.Mutex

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
	res, err := client.API().UploadGetFile(ctx, req)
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
	fileMigrateMu.Lock()
	defer fileMigrateMu.Unlock()
	inv, dcErr := client.DC(ctx, targetDC, 1)
	if dcErr != nil {
		return nil, err
	}
	defer func() { _ = inv.Close() }()
	return tg.NewClient(inv).UploadGetFile(ctx, req)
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
