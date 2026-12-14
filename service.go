package main

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

// Service is a Homebrew service shown in the list.
type Service struct {
	Formula string
	// Needed is true when the project's .env or config points at it.
	Needed bool
	Info   BrewService
	Busy   string
	Log    *LogBuffer

	tailing bool
}

// NewService returns a service row for formula.
func NewService(formula string, needed bool) *Service {
	return &Service{Formula: formula, Needed: needed, Log: NewLogBuffer(2000)}
}

// LogPaths returns the service's log files, without duplicates.
func (s *Service) LogPaths() []string {
	var paths []string
	for _, path := range []string{s.Info.LogPath, s.Info.ErrorLogPath} {
		if path != "" && !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	return paths
}

// EmptyLogFiles truncates the service's log files. They are emptied rather
// than removed, because the running service keeps writing to the file it
// opened, and a removed file would swallow that output.
func (s *Service) EmptyLogFiles() error {
	for _, path := range s.LogPaths() {
		err := os.Truncate(path, 0)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	s.Log.Clear()
	return nil
}

// TailLog follows the service's error log, if Homebrew knows one, starting
// from its last few kilobytes.
func (s *Service) TailLog(stop <-chan struct{}) {
	path := s.Info.ErrorLogPath
	if path == "" {
		path = s.Info.LogPath
	}
	if s.tailing || path == "" {
		return
	}
	s.tailing = true
	go func() {
		var offset int64 = -1
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			offset = s.readFrom(path, offset)
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
		}
	}()
}

// readFrom appends what was written to path since offset and returns the
// new offset. A negative offset starts near the end of the file.
func (s *Service) readFrom(path string, offset int64) int64 {
	f, err := os.Open(path)
	if err != nil {
		return offset
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return offset
	}
	size := info.Size()
	if offset < 0 || offset > size {
		const tail = 8 * 1024
		offset = max(0, size-tail)
		if offset > 0 {
			// Skip the partial first line.
			buf := make([]byte, min(tail, size-offset))
			n, _ := f.ReadAt(buf, offset)
			if i := strings.IndexByte(string(buf[:n]), '\n'); i >= 0 {
				offset += int64(i + 1)
			}
		}
		s.Log.Println(styleDim.Render("--- " + path + " ---"))
	}
	if offset == size {
		return offset
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return offset
	}
	n, _ := io.Copy(s.Log, f)
	return offset + n
}
