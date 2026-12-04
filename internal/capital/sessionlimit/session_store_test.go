package sessionlimit

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionStoreSharesOneSessionAcrossConcurrentCallers(t *testing.T) {
	store := &SessionStore{path: filepath.Join(t.TempDir(), "session.json")}
	var creates atomic.Int32
	const n = 12
	results := make(chan SessionTokens, n)
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			tokens, err := store.GetOrCreate(time.Minute, "", func() (SessionTokens, error) {
				creates.Add(1)
				return SessionTokens{CST: "cst-token", Security: "security-token"}, nil
			})
			results <- tokens
			errs <- err
		}()
	}
	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
		if got := <-results; got.CST != "cst-token" || got.Security != "security-token" {
			t.Fatalf("unexpected tokens: %#v", got)
		}
	}
	if got := creates.Load(); got != 1 {
		t.Fatalf("session creations = %d, want 1", got)
	}
}

func TestSessionStoreRefreshesExpiredAndConditionallyInvalidatedTokens(t *testing.T) {
	store := &SessionStore{path: filepath.Join(t.TempDir(), "session.json")}
	var creates int
	create := func() (SessionTokens, error) {
		creates++
		return SessionTokens{CST: "cst-" + string(rune('0'+creates)), Security: "sec"}, nil
	}
	first, err := store.GetOrCreate(time.Millisecond, "", create)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	second, err := store.GetOrCreate(time.Minute, first.CST, create)
	if err != nil {
		t.Fatal(err)
	}
	if second.CST != "cst-2" || creates != 2 {
		t.Fatalf("conditional refresh = %#v, creates=%d; want cst-2 and 2", second, creates)
	}
	third, err := store.GetOrCreate(time.Minute, first.CST, create)
	if err != nil {
		t.Fatal(err)
	}
	if third.CST != second.CST || creates != 2 {
		t.Fatalf("stale invalidation replaced newer tokens: %#v, creates=%d", third, creates)
	}
}

func TestSessionStorePathIsCredentialScoped(t *testing.T) {
	root := t.TempDir()
	a, err := NewSessionStore("key-a", "https://demo-a.example", root)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewSessionStore("key-b", "https://demo-a.example", root)
	if err != nil {
		t.Fatal(err)
	}
	if a.path == b.path {
		t.Fatal("different API keys share a session cache path")
	}
	tokens, err := a.GetOrCreate(time.Minute, "", func() (SessionTokens, error) {
		return SessionTokens{CST: "secret-cst", Security: "secret-security"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = tokens
	info, err := os.Stat(a.path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("session cache permissions = %o, want 600", info.Mode().Perm())
	}
	info, err = os.Stat(filepath.Dir(a.path))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("session directory permissions = %o, want 700", info.Mode().Perm())
	}
}
