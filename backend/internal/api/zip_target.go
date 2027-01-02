package api

import (
	"archive/zip"
	"fmt"
	"io"
	"os"

	"github.com/google/uuid"
)

type zipSpoolTarget struct {
	writer   io.Writer
	tmpFile  *os.File
	ramBuf   *cappedRAMZipBuf
	closeFn  func()
	readerFn func() (io.ReaderAt, int64, io.ReadSeeker, error)
}

// newZipSpoolTarget returns a 0600 disk-backed temp file inside dataDir/spools for
// Normal Drive, or a bounded chunked RAM-only buffer (zeroed on cleanup) for Encrypted Vault.
func newZipSpoolTarget(drive, pattern string, ramCapMB int, dataDir ...string) (*zipSpoolTarget, error) {
	if drive == "vault" {
		capMB := ramCapMB
		if capMB < 32 {
			capMB = 32
		}
		if capMB > 128 {
			capMB = 128
		}
		rb := &cappedRAMZipBuf{max: int64(capMB) << 20}
		return &zipSpoolTarget{
			writer:  rb,
			ramBuf:  rb,
			closeFn: rb.clearAll,
			readerFn: func() (io.ReaderAt, int64, io.ReadSeeker, error) {
				r := &chunkedRAMReader{buf: rb}
				return r, rb.length, r, nil
			},
		}, nil
	}
	spoolBase := ""
	if len(dataDir) > 0 && dataDir[0] != "" {
		spoolBase = zipSpoolDir(dataDir[0])
		if err := os.MkdirAll(spoolBase, 0o700); err != nil {
			return nil, err
		}
	}
	tf, err := os.CreateTemp(spoolBase, pattern)
	if err != nil {
		return nil, err
	}
	p := tf.Name()
	_ = os.Chmod(p, 0o600)
	return &zipSpoolTarget{
		writer:  tf,
		tmpFile: tf,
		closeFn: func() {
			_ = tf.Close()
			_ = os.Remove(p)
		},
		readerFn: func() (io.ReaderAt, int64, io.ReadSeeker, error) {
			st, err := tf.Stat()
			if err != nil {
				return nil, 0, nil, err
			}
			if _, err := tf.Seek(0, io.SeekStart); err != nil {
				return nil, 0, nil, err
			}
			return tf, st.Size(), tf, nil
		},
	}, nil
}

type zipCountingWriter struct {
	w io.Writer
	n int64
}

func (c *zipCountingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func createZipHeaderWithOffset(zw *zip.Writer, cw *zipCountingWriter, hdr *zip.FileHeader) (io.Writer, int64, error) {
	fw, err := zw.CreateHeader(hdr)
	if err != nil {
		return nil, 0, err
	}
	if err := zw.Flush(); err != nil {
		return nil, 0, err
	}
	return fw, cw.n, nil
}

func readSpoolZipEntries(spool *zipSpoolTarget, skipName string, prior ...[]zipEntryMeta) ([]zipEntryMeta, int64, io.ReadSeeker, error) {
	rAt, zipFileSize, seekR, err := spool.readerFn()
	if err != nil {
		return nil, 0, nil, err
	}
	zr, err := zip.NewReader(rAt, zipFileSize)
	if err != nil {
		return nil, zipFileSize, nil, err
	}
	if len(zr.File) > maxZipEntries {
		return nil, zipFileSize, nil, fmt.Errorf("archive exceeds max %d entries", maxZipEntries)
	}
	idByName := make(map[string][]string)
	if len(prior) > 0 {
		for _, p := range prior[0] {
			if p.name != "" && p.nodeID != "" {
				idByName[p.name] = append(idByName[p.name], p.nodeID)
			}
		}
	}
	seenNames := make(map[string]int, len(zr.File))
	entries := make([]zipEntryMeta, 0, len(zr.File))
	for _, zf := range zr.File {
		if skipName != "" && zf.Name == skipName {
			continue
		}
		off, oErr := zf.DataOffset()
		if oErr != nil {
			return nil, zipFileSize, nil, oErr
		}
		var nodeID string
		if queue := idByName[zf.Name]; len(queue) > 0 {
			nodeID = queue[0]
			idByName[zf.Name] = queue[1:]
		}
		if nodeID == "" {
			nodeID = uuid.NewString()
		}
		entryName := zf.Name
		if n := seenNames[entryName]; n > 0 {
			entryName = fmt.Sprintf("%s_%d", entryName, n+1)
		}
		seenNames[zf.Name]++
		entries = append(entries, zipEntryMeta{
			nodeID: nodeID,
			name:   entryName,
			size:   int64(zf.CompressedSize64),
			offset: off,
			method: zf.Method,
		})
	}
	if _, err := seekR.Seek(0, io.SeekStart); err != nil {
		return nil, zipFileSize, nil, err
	}
	return entries, zipFileSize, seekR, nil
}
