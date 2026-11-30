package main

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

func TestVerifiedEditReviewUsesSecondAnswerAndEscapesModelOutput(t *testing.T) {
	beforeDir, afterDir := t.TempDir(), t.TempDir()
	before := "same\nold\nlast\n"
	after := "same\nnew\x1b[31m\nlast\n"
	for dir, content := range map[string]string{beforeDir: before, afterDir: after} {
		if err := os.WriteFile(filepath.Join(dir, "target.txt"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	baseline, err := tree.Scan(beforeDir, tree.ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	final, err := tree.Scan(afterDir, tree.ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := tree.Diff(baseline, final)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, answers string
		want          bool
	}{
		{"approved", "yes\nyes\n", true},
		{"declined", "yes\nno\n", false},
		{"missing second answer", "yes\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := bufio.NewReader(strings.NewReader(tc.answers))
			var output bytes.Buffer
			first, err := confirmQuickEdit(input, &output, quickEditPlan{File: "target.txt"})
			if err != nil || !first {
				t.Fatalf("first confirmation = %t, %v", first, err)
			}
			approved, err := confirmVerifiedEdit(&editReview{input: input, resource: "/workspace/target.txt"}, &output, baseline, plan)
			if err != nil || approved != tc.want {
				t.Fatalf("review approval = %t, %v; want %t", approved, err, tc.want)
			}
			shown := output.String()
			if !strings.Contains(shown, "- \"old\\n\"") || !strings.Contains(shown, "+ \"new\\x1b[31m\\n\"") || strings.Contains(shown, "\x1b") {
				t.Fatalf("unsafe or missing review preview: %q", shown)
			}
		})
	}
}

func TestVerifiedEditReviewRejectsWrongTarget(t *testing.T) {
	beforeDir, afterDir := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(beforeDir, "target.txt"), []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(afterDir, "target.txt"), []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	baseline, err := tree.Scan(beforeDir, tree.ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	final, err := tree.Scan(afterDir, tree.ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := tree.Diff(baseline, final)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	approved, err := confirmVerifiedEdit(&editReview{input: bufio.NewReader(strings.NewReader("yes\n")), resource: "/workspace/other.txt"}, &output, baseline, plan)
	if err == nil || approved || output.Len() != 0 {
		t.Fatalf("wrong target review = %t, %v, %q", approved, err, output.String())
	}
	approved, err = confirmVerifiedEdit(&editReview{input: bufio.NewReader(strings.NewReader("yes\n")), resource: "/workspace/target.txt"}, failingReviewWriter{}, baseline, plan)
	if err == nil || approved {
		t.Fatalf("undisplayed review must not approve: %t, %v", approved, err)
	}
}

func TestExpectedDigestRequiresCanonicalSHA256(t *testing.T) {
	valid := "sha256:" + strings.Repeat("a", 64)
	if !validSHA256Digest(valid) {
		t.Fatal("canonical digest was rejected")
	}
	for _, value := range []string{"", strings.Repeat("a", 64), "sha256:" + strings.Repeat("A", 64), "sha256:" + strings.Repeat("0", 63), valid + "x"} {
		if validSHA256Digest(value) {
			t.Fatalf("invalid expected digest was accepted: %q", value)
		}
	}
}

type failingReviewWriter struct{}

func (failingReviewWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
