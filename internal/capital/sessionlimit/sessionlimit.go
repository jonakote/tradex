// Package sessionlimit coordinates Capital.com session creation across local
// tradex processes and securely shares the short-lived session tokens.
package sessionlimit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

type SessionTokens struct {
	CST      string    `json:"cst"`
	Security string    `json:"security"`
	IssuedAt time.Time `json:"issued_at"`
}

type SessionStore struct{ path string }

// NewSessionStore creates a credential-scoped, private on-disk session cache.
// Session tokens are secrets, so the directory and file are restricted to the
// current user and filenames contain only a one-way credential hash.
func NewSessionStore(apiKey, baseURL, root string) (*SessionStore, error) {
	if root == "" {
		cacheDir, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("session store: cache directory: %w", err)
		}
		root = cacheDir
	}
	sum := sha256.Sum256([]byte(apiKey + "\x00" + baseURL))
	dir := filepath.Join(root, "tradex", "capital-sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("session store: create directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("session store: secure directory: %w", err)
	}
	return &SessionStore{path: filepath.Join(dir, hex.EncodeToString(sum[:])+".json")}, nil
}

// GetOrCreate returns a still-valid shared session or creates and securely
// caches one while holding a cross-process lock. forceCST invalidates only that
// exact token, so a 401 from an old process cannot evict a newer session.
func (s *SessionStore) GetOrCreate(validFor time.Duration, forceCST string, create func() (SessionTokens, error)) (SessionTokens, error) {
	if validFor <= 0 || create == nil {
		return SessionTokens{}, fmt.Errorf("session store: valid duration and create callback are required")
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return SessionTokens{}, fmt.Errorf("session store: create directory: %w", err)
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return SessionTokens{}, fmt.Errorf("session store: open cache: %w", err)
	}
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		return SessionTokens{}, fmt.Errorf("session store: secure cache: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return SessionTokens{}, fmt.Errorf("session store: acquire lock: %w", err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return SessionTokens{}, err
	}
	contents, err := io.ReadAll(f)
	if err != nil {
		return SessionTokens{}, err
	}
	var cached SessionTokens
	if json.Unmarshal(contents, &cached) == nil && cached.CST != "" && cached.Security != "" {
		age := time.Since(cached.IssuedAt)
		if age >= 0 && age < validFor && (forceCST == "" || cached.CST != forceCST) {
			return cached, nil
		}
	}
	tokens, err := create()
	if err != nil {
		return SessionTokens{}, err
	}
	if tokens.CST == "" || tokens.Security == "" {
		return SessionTokens{}, fmt.Errorf("session store: creator returned incomplete tokens")
	}
	tokens.IssuedAt = time.Now()
	encoded, err := json.Marshal(tokens)
	if err != nil {
		return SessionTokens{}, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return SessionTokens{}, err
	}
	if err := f.Truncate(0); err != nil {
		return SessionTokens{}, err
	}
	if _, err := f.Write(encoded); err != nil {
		return SessionTokens{}, err
	}
	if err := f.Sync(); err != nil {
		return SessionTokens{}, err
	}
	return tokens, nil
}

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

// ForAPIKey returns the machine-wide queue used by all local Capital.com
// session calls. The session cache below is credential-scoped; only pacing is
// global, so distinct accounts cannot reuse each other's tokens.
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
