package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"

	"github.com/MrGray17/Mirage/internal/observatory"
)

func runShareSummary(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("share-summary", flag.ContinueOnError)
	flags.SetOutput(stderr)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: mirage share-summary <receipt.json>")
	}
	path, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return errors.New("cannot resolve receipt path")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("receipt must be a regular file")
	}
	encoded, err := readBoundedRegular(path, 4<<20)
	if err != nil {
		return errors.New("cannot read a bounded regular receipt")
	}
	summary, err := observatory.RenderShareSummary(encoded)
	if err != nil {
		return err
	}
	n, err := stdout.Write(summary)
	if err == nil && n != len(summary) {
		return io.ErrShortWrite
	}
	return err
}
