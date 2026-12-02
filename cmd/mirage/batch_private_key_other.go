//go:build !linux

package main

import "errors"

func readBatchPrivateKey(string) ([]byte, error) {
	return nil, errors.New("protected batch private keys require Linux")
}
