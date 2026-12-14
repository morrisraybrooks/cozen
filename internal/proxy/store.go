package proxy

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/sirupsen/logrus"
)

// captureFileName is the append-only log of captures inside StoragePath.
const captureFileName = "captures.jsonl"

// captureStore persists captures to disk as JSON Lines.
//
// StoragePath was configured ("data/captures") and the directory was created,
// but nothing was ever written to it: captures lived only in an in-memory
// slice and were lost on every restart, including the ones systemd does.
type captureStore struct {
	mu     sync.Mutex
	path   string
	file   *os.File
	logger *logrus.Entry
}

// newCaptureStore opens the capture log under dir. A blank dir disables
// persistence and returns nil, which every method tolerates.
func newCaptureStore(dir string, logger *logrus.Entry) (*captureStore, error) {
	if dir == "" {
		return nil, nil
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create capture directory: %w", err)
	}

	path := filepath.Join(dir, captureFileName)
	// 0600: captures hold request bodies, headers and cookies.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open capture log: %w", err)
	}

	return &captureStore{path: path, file: f, logger: logger}, nil
}

// Append writes one capture. Errors are logged, never fatal: losing the proxy
// because a disk filled up would be worse than losing the record.
func (c *captureStore) Append(capture Capture) {
	if c == nil {
		return
	}

	line, err := json.Marshal(capture)
	if err != nil {
		c.logger.WithError(err).Warn("Could not encode capture for storage")
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, err := c.file.Write(append(line, '\n')); err != nil {
		c.logger.WithError(err).Warn("Could not write capture to storage")
	}
}

// Load reads back every stored capture, newest last, keeping at most max.
func (c *captureStore) Load(max int) ([]Capture, error) {
	if c == nil {
		return nil, nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	f, err := os.Open(c.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var captures []Capture
	scanner := bufio.NewScanner(f)
	// Bodies can be large; allow generous lines before giving up on one.
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	skipped := 0
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var capture Capture
		if err := json.Unmarshal(line, &capture); err != nil {
			// A half-written final line from a hard kill must not stop us
			// reading the rest.
			skipped++
			continue
		}
		captures = append(captures, capture)
		if max > 0 && len(captures) > max {
			captures = captures[1:]
		}
	}
	if err := scanner.Err(); err != nil {
		return captures, err
	}
	if skipped > 0 {
		c.logger.WithField("skipped", skipped).Warn("Skipped unreadable capture records")
	}

	return captures, nil
}

// Close closes the capture log.
func (c *captureStore) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.file.Close()
}

// Truncate empties the capture log, for "clear all captures".
func (c *captureStore) Truncate() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.file.Truncate(0); err != nil {
		return err
	}
	_, err := c.file.Seek(0, 0)
	return err
}
