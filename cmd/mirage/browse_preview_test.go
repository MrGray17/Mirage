package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

func TestBrowsePreviewNavigationAndEscaping(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	preview := batchPreview{
		Schema: "mirage.batch-preview/v1", Outcome: "PREVIEW", Workspace: "/project\x1b[2J",
		Baseline: digest, PlanHash: digest,
		Effects: []batchEffect{
			{Operation: tree.OperationModify, File: "a.txt", Diff: "FIRST\n\x1b[31m\u202e"},
			{Operation: tree.OperationCreate, File: "b.txt", Diff: "SECOND"},
		},
	}
	data, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := browseBatchPreview(data, strings.NewReader("s\nn\np\napply\nl\nq\n"), &output); err != nil {
		t.Fatal(err)
	}
	rendered := output.String()
	for _, expected := range []string{"unverified, may be stale", "FIRST", "SECOND", "cannot approve or apply", "[2/2]", "[1/2]"} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("missing %q: %s", expected, rendered)
		}
	}
	if strings.ContainsAny(rendered, "\x1b\u202e") {
		t.Fatal("unsafe terminal text")
	}
	preview.ApplyAvailable = true
	data, err = json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := browseBatchPreview(data, strings.NewReader("q\n"), &output); err == nil || output.Len() != 0 {
		t.Fatal("unexpected apply-capable preview accepted")
	}
}

func TestBrowsePreviewRejectsMalformedInput(t *testing.T) {
	for _, input := range [][]byte{nil, []byte("{} {}"), []byte(`{"unexpected":"x"}`), make([]byte, (1<<20)+1)} {
		var output bytes.Buffer
		if err := browseBatchPreview(input, strings.NewReader("q\n"), &output); err == nil || output.Len() != 0 {
			t.Fatal("malformed preview was rendered")
		}
	}
}
