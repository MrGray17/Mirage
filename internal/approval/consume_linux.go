//go:build linux

package approval

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Consume verifies and durably spends an approval before any effects. Failure
// after spending requires fresh approval, never automatic retry. The trusted
// executor must control the ledger and its ancestors; it cannot be agent-writable.
func Consume(ctx context.Context, encoded []byte, public ed25519.PublicKey, expectedPlan, ledger string, now time.Time) (Token, error) {
	token, err := Verify(encoded, public, expectedPlan, now)
	if err != nil {
		return Token{}, err
	}
	if err := ctx.Err(); err != nil {
		return Token{}, err
	}
	if !filepath.IsAbs(ledger) {
		return Token{}, errors.New("approval ledger must be an absolute trusted directory")
	}
	info, err := os.Lstat(ledger)
	if err != nil {
		return Token{}, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode().Perm() != 0o700 || stat.Uid != uint32(os.Geteuid()) {
		return Token{}, errors.New("approval ledger must be a private executor-owned directory")
	}
	root, err := os.OpenRoot(ledger)
	if err != nil {
		return Token{}, err
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return Token{}, errors.New("approval ledger changed during acquisition")
	}
	name := token.KeyID[7:] + "-" + token.Nonce + ".spent"
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Token{}, fmt.Errorf("approval cannot be spent (already used or ledger unavailable): %w", err)
	}
	// Retain a failed/torn spend marker. Its existence blocks replay.
	n, writeErr := file.Write(encoded)
	if writeErr == nil && n != len(encoded) {
		writeErr = io.ErrShortWrite
	}
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return Token{}, err
	}
	dir, err := root.Open(".")
	if err != nil {
		return Token{}, err
	}
	if err := errors.Join(dir.Sync(), dir.Close()); err != nil {
		return Token{}, err
	}
	named, err := os.Lstat(ledger)
	if err != nil || !os.SameFile(info, named) {
		return Token{}, errors.New("approval ledger path changed")
	}
	return token, nil
}
