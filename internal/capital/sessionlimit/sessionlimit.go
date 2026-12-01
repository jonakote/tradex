// Package sessionlimit enforces a per-API-key, cross-process spacing between
// Capital.com session-creation requests.
package sessionlimit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const MinimumSessionInterval = 1100 * time.Millisecond

type Limiter struct {
	path string
	min  time.Duration
}

func New(path string, minimumInterval time.Duration) *Limiter {
	return &Limiter{path: path, min: minimumInterval}
}

// ForAPIKey returns the shared limiter used by all local processes that use
// the same API key and base URL. Only a SHA-256 digest is present in the path.
func ForAPIKey(apiKey, baseURL string) (*Limiter, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("session limit: cache directory: %w", err)
	}
	digest := sha256.Sum256([]byte(apiKey + "\x00" + strings.TrimRight(baseURL, "/")))
	path := filepath.Join(cacheDir, "tradex", "capital-session-"+hex.EncodeToString(digest[:12])+".lock")
	return New(path, MinimumSessionInterval), nil
}

// Wait reserves the next request slot. The file lock and last-reservation
// timestamp coordinate independent tradex processes sharing the API key.
func (l *Limiter) Wait() error {
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return fmt.Errorf("session limit: create lock directory: %w", err)
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("session limit: open lock: %w", err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("session limit: acquire lock: %w", err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	contents, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if len(contents) > 0 {
		lastNanos, parseErr := strconv.ParseInt(string(contents), 10, 64)
		if parseErr == nil {
			wait := time.Duration(lastNanos + int64(l.min) - time.Now().UnixNano())
			if wait > 0 {
				time.Sleep(wait)
			}
		}
	}

	reservedAt := time.Now().UnixNano()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := fmt.Fprint(f, reservedAt); err != nil {
		return err
	}
	return f.Sync()
}
