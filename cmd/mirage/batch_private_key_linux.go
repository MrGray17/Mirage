//go:build linux

package main

import (
	"errors"
	"os"
	"syscall"

	"github.com/MrGray17/Mirage/internal/attestation"
)

// readBatchPrivateKey accepts only a singly-linked, owner-only key file.
// The executor must still protect the file's parent directories and account.
func readBatchPrivateKey(path string) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	stat, ok := before.Sys().(*syscall.Stat_t)
	if !ok || !before.Mode().IsRegular() || before.Mode().Perm()&0o077 != 0 ||
		stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
		return nil, errors.New("private approval key must be a singly-linked regular file owned by this user with no group or other permissions")
	}
	encoded, err := readBoundedRegular(path, attestation.MaxKeyBytes)
	if err != nil {
		return nil, err
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() ||
		!before.ModTime().Equal(after.ModTime()) || before.Size() != after.Size() {
		clear(encoded)
		return nil, errors.New("private approval key changed during acquisition")
	}
	stat, ok = after.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 || after.Mode().Perm()&0o077 != 0 {
		clear(encoded)
		return nil, errors.New("private approval key ownership or permissions changed")
	}
	return encoded, nil
}
