//go:build linux

package approval

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestConsumeOneTimeAcrossConcurrentExecutors(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	plan := "sha256:" + strings.Repeat("a", 64)
	encoded, err := Sign(plan, private, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ledger := t.TempDir()
	if err := os.Chmod(ledger, 0o700); err != nil {
		t.Fatal(err)
	}
	var success atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Consume(context.Background(), encoded, public, plan, ledger, now); err == nil {
				success.Add(1)
			}
		}()
	}
	wg.Wait()
	if success.Load() != 1 {
		t.Fatalf("approval spent %d times", success.Load())
	}
	if _, err := Consume(context.Background(), encoded, public, plan, ledger, now); err == nil {
		t.Fatal("replayed approval")
	}
}
