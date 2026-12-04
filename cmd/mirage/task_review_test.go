package main

import (
	"strings"
	"testing"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

func TestTaskReviewEscapesAndPaginatesSavedContent(t *testing.T) {
	model := taskReviewModel{plan: taskPublicationPlan{Batch: batchPreview{Effects: []batchEffect{
		{Operation: tree.OperationModify, File: "a.txt", Diff: strings.Repeat("x", 1200) + "\x1b[2J\u202e"},
		{Operation: tree.OperationCreate, File: "b.txt", Diff: "new"},
	}}}}
	model.key('\n')
	content := strings.Join(model.content(), "\n")
	if strings.ContainsRune(content, '\x1b') || strings.ContainsRune(content, '\u202e') {
		t.Fatal("untrusted control characters reached terminal")
	}
	first := strings.Join(model.screen(60, 12), "\n")
	for i := 0; i < 24; i++ {
		model.key('j')
	}
	last := strings.Join(model.screen(60, 12), "\n")
	if first == last || !strings.Contains(last, "\\x1b[2J\\u202e") {
		t.Fatal("long diff was not navigable")
	}
	model.key('n')
	if model.selected != 1 || model.offset != 0 {
		t.Fatal("file selection did not reset scroll")
	}
	if model.key('q') {
		t.Fatal("quit did not terminate")
	}
}
