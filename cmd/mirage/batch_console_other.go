//go:build !linux

package main

import "errors"

func requireBatchConsole() error {
	return errors.New("batch confirmation requires Linux")
}
