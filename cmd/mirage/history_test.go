package main

import (
	"bytes"
	"testing"

	"github.com/MrGray17/Mirage/internal/runtime/realcommit"
)

func TestSelectHistoryEntryRequiresExactUniqueIdentity(t *testing.T) {
	entries := []realcommit.JournalEntry{
		{TransactionID: "abc", Workspace: "/one"},
		{TransactionID: "abcd", Workspace: "/two"},
	}
	got, err := selectHistoryEntry(entries, "abc")
	if err != nil || got.Workspace != "/one" {
		t.Fatalf("history = %#v %v", got, err)
	}
	if _, err := selectHistoryEntry(entries, "ab"); err == nil {
		t.Fatal("partial identity accepted")
	}
	if _, err := selectHistoryEntry(append(entries, entries[0]), "abc"); err == nil {
		t.Fatal("ambiguous identity accepted")
	}
}

func TestHistoryHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := runHistory([]string{"--help"}, &stdout, &stderr); err != nil || stdout.Len() == 0 {
		t.Fatalf("history help = %s %v", stdout.String(), err)
	}
}
