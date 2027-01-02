package api

import (
	"log"
	"os"
	"path/filepath"
	"strings"
)

func (s *Server) tryAcquireRepackLock(drive, targetID string) (release func(), ok bool) {
	if drive == "" {
		drive = "normal"
	}
	key := drive + ":" + targetID
	s.repackMu.Lock()
	if s.repackInFlight == nil {
		s.repackInFlight = make(map[string]struct{})
	}
	if _, exists := s.repackInFlight[key]; exists {
		s.repackMu.Unlock()
		return nil, false
	}
	s.repackInFlight[key] = struct{}{}
	s.repackMu.Unlock()
	return func() {
		s.repackMu.Lock()
		delete(s.repackInFlight, key)
		s.repackMu.Unlock()
	}, true
}

func zipSpoolDir(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, "spools")
}

func cleanupOrphanZipSpools(dataDir string) {
	dir := zipSpoolDir(dataDir)
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "aerodrive-") && strings.HasSuffix(name, ".zip") {
			if rErr := os.Remove(filepath.Join(dir, name)); rErr != nil {
				log.Printf("aerodrive: cleanup orphan spool %s: %v", name, rErr)
			}
		}
	}
}
