package engine

import (
	"archive/zip"
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
)

// ErrFileExceedsZipVolume is returned when a single file cannot fit inside a <=1.88 GB ZIP volume.
var ErrFileExceedsZipVolume = errors.New("ERR_FILE_EXCEEDS_ZIP_VOLUME")

// DefaultZipVolumeMaxBytes leaves 20 MB headroom below Telegram's 1.9 GB ceiling for the central directory.
const DefaultZipVolumeMaxBytes int64 = 1_880_000_000

// ZipEntryMeta records the exact compressed byte location of an inner file inside a streamed ZIP volume.
type ZipEntryMeta struct {
	RelPath     string `json:"rel_path"`
	Name        string `json:"name"`
	SizeBytes   int64  `json:"size_bytes"`
	DataOffset  int64  `json:"zip_offset"`
	CompSize    int64  `json:"zip_comp_size"`
	Method      uint16 `json:"zip_comp_method"`
	VolumeIndex int    `json:"volume_index"`
}

// ChooseZipMethod selects STORE (0% compression, O(1) seek) for already-compressed media
// and DEFLATE for compressible text/code/office formats.
func ChooseZipMethod(filename string) uint16 {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".heic",
		".mp4", ".mkv", ".mov", ".webm",
		".mp3", ".aac", ".flac",
		".pdf", ".zip", ".gz", ".7z", ".rar", ".apk":
		return zip.Store
	case ".txt", ".md", ".json", ".csv",
		".js", ".ts", ".go", ".html", ".css", ".xml", ".sql",
		".docx", ".xlsx", ".pptx":
		return zip.Deflate
	default:
		return zip.Store
	}
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	written, err := c.w.Write(p)
	c.n += int64(written)
	return written, err
}

func sanitizeZipEntryRelPath(raw string) (string, error) {
	norm := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if norm == "" || strings.HasPrefix(norm, "/") {
		return "", fmt.Errorf("engine.zip: invalid entry path %q", raw)
	}
	if len(norm) >= 2 && norm[1] == ':' && ((norm[0] >= 'a' && norm[0] <= 'z') || (norm[0] >= 'A' && norm[0] <= 'Z')) {
		return "", fmt.Errorf("engine.zip: drive-letter entry path rejected %q", raw)
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", fmt.Errorf("engine.zip: path traversal rejected %q", raw)
		}
	}
	return norm, nil
}

// VolumeConsumer receives a live io.Reader for a single streamed ZIP volume and calls
// finalize after EOF to retrieve exact entry byte offsets and total volume size.
type VolumeConsumer func(ctx context.Context, volIndex int, r io.Reader, finalize func() ([]ZipEntryMeta, int64, error)) error

// StreamZipVolumes packs items into live-streamed ZIP volumes capped near maxVolumeBytes.
// Zero temp files touch disk; byte 0 begins flowing into consumer immediately via io.Pipe.
func StreamZipVolumes(ctx context.Context, items []UploadItem, maxVolumeBytes int64, consumer VolumeConsumer) error {
	if len(items) == 0 {
		return nil
	}
	if maxVolumeBytes <= 0 {
		maxVolumeBytes = DefaultZipVolumeMaxBytes
	}

	idx := 0
	volIndex := 0

	for idx < len(items) {
		if err := ctx.Err(); err != nil {
			return err
		}

		// Estimate which items fit into this volume and reject single files > maxVolumeBytes.
		batchStart := idx
		var projected int64
		for idx < len(items) {
			sz := items[idx].Size()
			if sz < 0 || maxVolumeBytes <= 256 || sz > maxVolumeBytes-256 {
				return fmt.Errorf("engine.zipStreamer: %w: %s (%d bytes)", ErrFileExceedsZipVolume, items[idx].RelPath(), sz)
			}
			itemEst := sz + 256
			if idx > batchStart && projected+itemEst > maxVolumeBytes {
				break
			}
			projected += itemEst
			idx++
		}
		batch := items[batchStart:idx]

		pr, pw := io.Pipe()
		cw := &countingWriter{w: pw}
		zw := zip.NewWriter(cw)

		var (
			metaMu       sync.Mutex
			entries      []ZipEntryMeta
			writeErr     error
			doneCh       = make(chan struct{})
			lastFlateOut *countingWriter
		)
		zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
			fc := &countingWriter{w: out}
			lastFlateOut = fc
			fw, err := flate.NewWriter(fc, flate.DefaultCompression)
			if err != nil {
				return nil, err
			}
			return fw, nil
		})

		go func(vIdx int, volItems []UploadItem) {
			defer close(doneCh)
			for _, item := range volItems {
				if err := ctx.Err(); err != nil {
					writeErr = err
					_ = pw.CloseWithError(err)
					return
				}

				safeName, pathErr := sanitizeZipEntryRelPath(item.RelPath())
				if pathErr != nil {
					writeErr = pathErr
					_ = pw.CloseWithError(writeErr)
					return
				}
				method := ChooseZipMethod(item.Name())
				hdr := &zip.FileHeader{
					Name:   safeName,
					Method: method,
				}
				prevFlate := lastFlateOut
				entryWriter, err := zw.CreateHeader(hdr)
				if err != nil {
					writeErr = fmt.Errorf("engine.zip.createHeader %s: %w", item.RelPath(), err)
					_ = pw.CloseWithError(writeErr)
					return
				}
				// Finalize previous Deflate entry's exact compressed byte count after CreateHeader closed it.
				if prevFlate != nil && len(entries) > 0 && entries[len(entries)-1].Method == zip.Deflate {
					metaMu.Lock()
					entries[len(entries)-1].CompSize = prevFlate.n
					metaMu.Unlock()
				}
				if err := zw.Flush(); err != nil {
					writeErr = fmt.Errorf("engine.zip.flushHeader %s: %w", item.RelPath(), err)
					_ = pw.CloseWithError(writeErr)
					return
				}

				dataOffset := cw.n
				rc, err := item.Open()
				if err != nil {
					writeErr = fmt.Errorf("engine.zip.open %s: %w", item.RelPath(), err)
					_ = pw.CloseWithError(writeErr)
					return
				}
				limit := max(1, maxVolumeBytes-cw.n)
				written, copyErr := io.Copy(entryWriter, io.LimitReader(rc, limit+1))
				_ = rc.Close()
				if copyErr != nil {
					writeErr = fmt.Errorf("engine.zip.copy %s: %w", safeName, copyErr)
					_ = pw.CloseWithError(writeErr)
					return
				}
				if written > limit || cw.n > maxVolumeBytes {
					writeErr = fmt.Errorf("engine.zipStreamer: %w: %s exceeded volume cap (%d > %d)", ErrFileExceedsZipVolume, safeName, cw.n, maxVolumeBytes)
					_ = pw.CloseWithError(writeErr)
					return
				}
				if err := zw.Flush(); err != nil {
					writeErr = fmt.Errorf("engine.zip.flushData %s: %w", item.RelPath(), err)
					_ = pw.CloseWithError(writeErr)
					return
				}
				compSize := written
				if method == zip.Deflate && lastFlateOut != nil {
					compSize = lastFlateOut.n
				}

				metaMu.Lock()
				entries = append(entries, ZipEntryMeta{
					RelPath:     item.RelPath(),
					Name:        item.Name(),
					SizeBytes:   written,
					DataOffset:  dataOffset,
					CompSize:    compSize,
					Method:      method,
					VolumeIndex: vIdx,
				})
				metaMu.Unlock()
			}

			if err := zw.Close(); err != nil {
				writeErr = fmt.Errorf("engine.zip.close: %w", err)
				_ = pw.CloseWithError(writeErr)
				return
			}
			// Finalize last entry's exact deflated byte count after zw.Close().
			if lastFlateOut != nil && len(entries) > 0 && entries[len(entries)-1].Method == zip.Deflate {
				metaMu.Lock()
				entries[len(entries)-1].CompSize = lastFlateOut.n
				metaMu.Unlock()
			}
			_ = pw.Close()
		}(volIndex, batch)

		finalize := func() ([]ZipEntryMeta, int64, error) {
			<-doneCh
			if writeErr != nil {
				return nil, 0, writeErr
			}
			metaMu.Lock()
			defer metaMu.Unlock()
			out := make([]ZipEntryMeta, len(entries))
			copy(out, entries)
			return out, cw.n, nil
		}

		if err := consumer(ctx, volIndex, pr, finalize); err != nil {
			_ = pr.CloseWithError(err)
			<-doneCh
			return err
		}
		_ = pr.Close()
		<-doneCh
		if writeErr != nil {
			return writeErr
		}
		volIndex++
	}
	return nil
}
