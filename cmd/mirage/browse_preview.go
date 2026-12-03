package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

func runBrowsePreview(args []string, input io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("browse-preview", flag.ContinueOnError)
	flags.SetOutput(stderr)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: mirage browse-preview <batch-preview.json>")
	}
	path, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return errors.New("cannot resolve preview path")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("preview must be a regular file")
	}
	data, err := readBoundedRegular(path, 1<<20)
	if err != nil {
		return errors.New("cannot read bounded preview file")
	}
	return browseBatchPreview(data, input, stdout)
}

// A saved preview is untrusted, possibly stale display data. Browsing it never
// computes authority, opens a workspace, or dispatches a mutation.
func browseBatchPreview(data []byte, input io.Reader, output io.Writer) error {
	preview, err := decodeBrowsePreview(data)
	if err != nil {
		return err
	}
	write := func(format string, args ...any) error {
		_, err := fmt.Fprintf(output, format, args...)
		return err
	}
	if err := write("MIRAGE | Read-only saved preview (unverified, may be stale)\nWorkspace: %s\nPlan: %s\nNo apply or approval is available here.\n", strconv.QuoteToASCII(preview.Workspace), preview.PlanHash); err != nil {
		return err
	}
	if preview.BackendWorkspace != "" {
		if err := write("Backend: %s\n", strconv.QuoteToASCII(preview.BackendWorkspace)); err != nil {
			return err
		}
	}
	index := 0
	list := func() error {
		for i, effect := range preview.Effects {
			marker := " "
			if i == index {
				marker = ">"
			}
			if err := write("%s %d %s %s\n", marker, i+1, effect.Operation, strconv.QuoteToASCII(effect.File)); err != nil {
				return err
			}
		}
		return nil
	}
	show := func() error {
		effect := preview.Effects[index]
		if err := write("\n[%d/%d] %s %s\n", index+1, len(preview.Effects), effect.Operation, strconv.QuoteToASCII(effect.File)); err != nil {
			return err
		}
		for _, line := range strings.Split(strings.TrimSuffix(effect.Diff, "\n"), "\n") {
			// Quote again at the presentation boundary: never emit control
			// characters, bidi formatting or ANSI from a saved artifact.
			if err := write("%s\n", strconv.QuoteToASCII(line)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := list(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 128), 256)
	for {
		if err := write("\n[n] next [p] previous [s] show [l] list [q] quit > "); err != nil {
			return err
		}
		if !scanner.Scan() {
			return scanner.Err()
		}
		switch strings.TrimSpace(scanner.Text()) {
		case "q":
			return nil
		case "n":
			if index+1 < len(preview.Effects) {
				index++
			}
			err = show()
		case "p":
			if index > 0 {
				index--
			}
			err = show()
		case "s":
			err = show()
		case "l":
			err = list()
		default:
			err = write("Unknown command. This viewer cannot approve or apply.\n")
		}
		if err != nil {
			return err
		}
	}
}

func decodeBrowsePreview(data []byte) (batchPreview, error) {
	var preview batchPreview
	if len(data) == 0 || len(data) > 1<<20 {
		return preview, errors.New("preview exceeds input budget")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&preview); err != nil {
		return preview, errors.New("invalid saved batch preview")
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return preview, errors.New("trailing preview data")
	}
	if preview.Schema != "mirage.batch-preview/v1" || preview.Outcome != "PREVIEW" || preview.ApplyAvailable ||
		preview.Workspace == "" || !validSHA256Digest(preview.Baseline) || !validSHA256Digest(preview.PlanHash) ||
		len(preview.Effects) == 0 || len(preview.Effects) > maxBatchFiles {
		return preview, errors.New("invalid saved batch preview")
	}
	total := 0
	seen := make(map[string]bool)
	for _, effect := range preview.Effects {
		switch effect.Operation {
		case tree.OperationCreate, tree.OperationModify, tree.OperationDelete:
		default:
			return preview, errors.New("unsupported preview operation")
		}
		if !validBatchPath(effect.File) || seen[strings.ToLower(effect.File)] || effect.Diff == "" {
			return preview, errors.New("invalid preview effect")
		}
		seen[strings.ToLower(effect.File)] = true
		total += len(effect.Diff)
		if total > maxProposalReviewBytes {
			return preview, errors.New("preview exceeds review budget")
		}
	}
	return preview, nil
}
