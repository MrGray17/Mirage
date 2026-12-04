package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"

	"github.com/MrGray17/Mirage/internal/runtime/realcommit"
)

// History projects the existing durable single-file commit journal. It does
// not inspect live files, invent records for proposals or restore old bytes.
func runHistory(args []string, stdout, stderr io.Writer) error {
	const usage = "usage: mirage history [--json] [--journal-dir DIR] | mirage history show [--journal-dir DIR] TRANSACTION_ID"
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(stdout, usage)
		return err
	}
	if runtime.GOOS == "windows" {
		return errors.New("history requires the Linux/WSL journal backend")
	}
	if len(args) == 0 || args[0] != "show" {
		return runJournal(append([]string{"list"}, args...), stdout, stderr)
	}
	flags := flag.NewFlagSet("history show", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("journal-dir", "", "override the existing commit journal directory")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 1 || flags.Arg(0) == "" || len(flags.Arg(0)) > 256 {
		return errors.New(usage)
	}
	store, err := openJournalStore(*dir)
	if err != nil {
		return err
	}
	entries, err := store.List()
	if err != nil {
		return err
	}
	entry, err := selectHistoryEntry(entries, flags.Arg(0))
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(entry)
}

func selectHistoryEntry(entries []realcommit.JournalEntry, id string) (realcommit.JournalEntry, error) {
	var result realcommit.JournalEntry
	found := false
	for _, entry := range entries {
		if entry.TransactionID != id {
			continue
		}
		if found {
			return realcommit.JournalEntry{}, errors.New("ambiguous journal transaction identity")
		}
		result, found = entry, true
	}
	if !found {
		return realcommit.JournalEntry{}, errors.New("transaction not found in retained journal")
	}
	return result, nil
}
