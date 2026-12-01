//go:build linux

package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func requireBatchConsole() error {
	for _, file := range []*os.File{os.Stdin, os.Stderr} {
		if _, err := unix.IoctlGetTermios(int(file.Fd()), unix.TCGETS); err != nil {
			return errors.New("batch confirmation requires an interactive Linux terminal for input and review output")
		}
	}
	return nil
}
