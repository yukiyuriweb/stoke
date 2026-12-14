package main

import (
	"strings"
	"sync"
	"sync/atomic"
)

// dirty is set whenever any log or state changes, so the UI only redraws
// when there is something new.
var dirty atomic.Bool

// LogBuffer keeps the last lines written to it.
type LogBuffer struct {
	mu      sync.Mutex
	lines   []string
	limit   int
	partial string
}

// NewLogBuffer returns a buffer holding at most limit lines.
func NewLogBuffer(limit int) *LogBuffer {
	return &LogBuffer{limit: limit}
}

// Write splits p into lines; a trailing partial line waits for the rest.
func (b *LogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	text := b.partial + string(p)
	parts := strings.Split(text, "\n")
	b.partial = parts[len(parts)-1]
	for _, line := range parts[:len(parts)-1] {
		b.appendLine(line)
	}
	dirty.Store(true)
	return len(p), nil
}

// Println adds one line.
func (b *LogBuffer) Println(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, l := range strings.Split(strings.TrimRight(line, "\n"), "\n") {
		b.appendLine(l)
	}
	dirty.Store(true)
}

func (b *LogBuffer) appendLine(line string) {
	// Keep only what follows the last carriage return, as a terminal would.
	if i := strings.LastIndexByte(strings.TrimRight(line, "\r"), '\r'); i >= 0 {
		line = line[i+1:]
	}
	b.lines = append(b.lines, strings.TrimRight(line, "\r"))
	// Trim in batches so a chatty process does not copy the buffer per line.
	if len(b.lines) > b.limit+b.limit/4 {
		b.lines = append(b.lines[:0:0], b.lines[len(b.lines)-b.limit:]...)
	}
}

// Clear removes every line.
func (b *LogBuffer) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lines = nil
	b.partial = ""
	dirty.Store(true)
}

// String returns the buffered lines joined by newlines.
func (b *LogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	lines := b.lines
	if b.partial != "" {
		lines = append(lines[:len(lines):len(lines)], b.partial)
	}
	return strings.Join(lines, "\n")
}
