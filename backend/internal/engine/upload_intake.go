package engine

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	UploadModeIndividual = "individual"
	UploadModeZipFolder  = "zip_folder"
	AutoZipFileThreshold = 20
)

// UploadItem abstracts all 3 zero-SSD upload intakes (Desktop path, Browser stream, Android SAF).
type UploadItem interface {
	Name() string
	RelPath() string
	Size() int64
	Open() (io.ReadCloser, error)
	ClientThumbWebP() []byte
}

// ResolveEffectiveMode enforces mandatory zip_folder bundling when > 20 files are selected.
func ResolveEffectiveMode(itemCount int, requestedMode string) (effectiveMode string, autoZipped bool) {
	if requestedMode == UploadModeZipFolder {
		return UploadModeZipFolder, false
	}
	if itemCount > AutoZipFileThreshold {
		return UploadModeZipFolder, true
	}
	return UploadModeIndividual, false
}

// LocalFileItem implements UploadItem for native Desktop filesystem paths.
type LocalFileItem struct {
	FullPath string
	Rel      string
	FileSize int64
	Thumb    []byte
}

// NewLocalFileItem stats FullPath and returns a LocalFileItem.
func NewLocalFileItem(fullPath, relPath string, thumbWebP []byte) (*LocalFileItem, error) {
	info, err := os.Stat(fullPath)
	if err != nil {
		return nil, fmt.Errorf("engine.intake.local: stat %s: %w", fullPath, err)
	}
	if relPath == "" {
		relPath = filepath.Base(fullPath)
	}
	return &LocalFileItem{
		FullPath: fullPath,
		Rel:      filepath.ToSlash(relPath),
		FileSize: info.Size(),
		Thumb:    thumbWebP,
	}, nil
}

func (l *LocalFileItem) Name() string            { return filepath.Base(l.Rel) }
func (l *LocalFileItem) RelPath() string         { return l.Rel }
func (l *LocalFileItem) Size() int64             { return l.FileSize }
func (l *LocalFileItem) Open() (io.ReadCloser, error) { return os.Open(l.FullPath) }
func (l *LocalFileItem) ClientThumbWebP() []byte { return l.Thumb }

// StreamUploadItem implements UploadItem for Browser HTTP streams and Android SAF pipes.
type StreamUploadItem struct {
	FileName string
	Rel      string
	FileSize int64
	Reader   io.ReadCloser
	Thumb    []byte
}

func (s *StreamUploadItem) Name() string            { return s.FileName }
func (s *StreamUploadItem) RelPath() string         { return s.Rel }
func (s *StreamUploadItem) Size() int64             { return s.FileSize }
func (s *StreamUploadItem) Open() (io.ReadCloser, error) { return s.Reader, nil }
func (s *StreamUploadItem) ClientThumbWebP() []byte { return s.Thumb }
