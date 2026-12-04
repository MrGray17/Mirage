//go:build !linux

package main

import "errors"

func lockTaskLedger(string) (func(), error) {
	return nil, errors.New("task ledger locking requires Linux")
}
