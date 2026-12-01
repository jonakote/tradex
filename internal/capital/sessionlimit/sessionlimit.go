// Package sessionlimit enforces a per-API-key, cross-process spacing between
// Capital.com session-creation requests.
package sessionlimit

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

const MinimumSessionInterval = 2 * time.Second

// RetryAfter parses the HTTP Retry-After header as delta-seconds or an HTTP
// date, returning zero for absent, malformed, or past values.
func RetryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds > 0 {
			return time.Duration(seconds) * time.Second
		}
		return 0
	}
	when, err := http.ParseTime(value)
	if err != nil || !when.After(now) {
		return 0
	}
	return when.Sub(now)
}

type Limiter struct {
	path string
	min  time.Duration
}

func New(path string, minimumInterval time.Duration) *Limiter {
	return &Limiter{path: path, min: minimumInterval}
}

// ForAPIKey returns one machine-wide limiter for Capital.com session calls.
// A single local queue is intentionally more conservative than the server's
// per-key limit, and also covers feed/broker clients with slightly different
// endpoint configuration.
func ForAPIKey(_, _ string) (*Limiter, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("session limit: cache directory: %w", err)
	}
	path := filepath.Join(cacheDir, "tradex", "capital-session-rate.lock")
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
