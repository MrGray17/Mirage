//go:build linux

package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// Lock the physical ledger directory itself, not an agent-controlled lock
// pathname. A concurrent operation fails without waiting. The lock is
// advisory: the executor and ledger ancestors must be trusted.
func lockTaskLedger(dir string) (func(), error) {
	root, err := openTaskHistoryLedger(dir)
	if err != nil {
		return nil, err
	}
	file, err := root.Open(".")
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	fail := func(err error) (func(), error) {
		_ = file.Close()
		_ = root.Close()
		return nil, err
	}
	var stat unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &stat); err != nil || stat.Uid != uint32(os.Geteuid()) || stat.Mode&0o7777 != 0o700 {
		return fail(errors.New("task ledger must be owned by the executor with mode 0700"))
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fail(errors.New("task ledger is busy or locking is unavailable"))
	}
	opened, err := file.Stat()
	named, namedErr := os.Lstat(dir)
	if err != nil || namedErr != nil || !os.SameFile(opened, named) {
		return fail(errors.New("task ledger changed during lock acquisition"))
	}
	return func() {
		_ = file.Close()
		_ = root.Close()
	}, nil
}
