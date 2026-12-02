//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadBatchPrivateKeyRequiresOwnerOnlySingleLink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "private.pem")
	content := []byte("test private key bytes")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readBatchPrivateKey(path)
	if err != nil || string(got) != string(content) {
		t.Fatalf("secure key rejected: %q %v", got, err)
	}
	clear(got)
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := readBatchPrivateKey(path); err == nil {
		t.Fatal("accepted group-readable private key")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "private-hardlink.pem")
	if err := os.Link(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readBatchPrivateKey(path); err == nil {
		t.Fatal("accepted multiply-linked private key")
	}
	symlink := filepath.Join(dir, "private-symlink.pem")
	if err := os.Symlink(path, symlink); err != nil {
		t.Fatal(err)
	}
	if _, err := readBatchPrivateKey(symlink); err == nil {
		t.Fatal("accepted symlink private key")
	}
}
