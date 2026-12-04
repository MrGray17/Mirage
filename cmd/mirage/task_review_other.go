//go:build !linux

package main

import (
	"errors"
	"io"
)

func showTaskReviewTerminal(taskReviewModel, io.Writer) error {
	return errors.New("full-screen task review requires Linux or WSL")
}
