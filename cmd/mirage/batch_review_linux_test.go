//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
)

const batchReviewFixture = `{"changes":[{"operation":"MODIFY","file":"a.txt","content":"new"},{"operation":"DELETE","file":"b.txt"},{"operation":"CREATE","file":"c.txt","content":"created"}]}`

func TestOperatorBatchReviewMatchesPreviewAndApplies(t *testing.T) {
	root := batchFixture(t)
	request, err := readBatchRequest(strings.NewReader(batchReviewFixture))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := previewBatch(context.Background(), root, request)
	if err != nil {
		t.Fatal(err)
	}
	var review, output bytes.Buffer
	err = reviewBatch(context.Background(), root, strings.NewReader(batchReviewFixture), strings.NewReader("apply\n"), &output, &review, func(ctx context.Context, plan hostileruntime.BatchPlan) error {
		if plan.PlanHash != preview.PlanHash || !strings.Contains(review.String(), plan.PlanHash) || len(plan.Effects) != 3 {
			return errors.New("review and execution differ")
		}
		return hostileruntime.CommitBatch(ctx, plan)
	})
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(output.Bytes(), &result); err != nil || result["outcome"] != "COMMITTED" || result["plan_hash"] != preview.PlanHash {
		t.Fatalf("bad result: %v %v", result, err)
	}
	for name, want := range map[string]string{"a.txt": "new", "c.txt": "created"} {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q %v", name, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "b.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("delete did not apply")
	}
}

func TestOperatorBatchReviewDeclinesAndRejectsStaleState(t *testing.T) {
	for _, answer := range []string{"", "no\n", "apply"} {
		root := batchFixture(t)
		called := false
		err := reviewBatch(context.Background(), root, strings.NewReader(batchReviewFixture), strings.NewReader(answer), io.Discard, io.Discard, func(context.Context, hostileruntime.BatchPlan) error {
			called = true
			return nil
		})
		if err == nil || called {
			t.Fatal("unconfirmed batch was executed")
		}
	}
	root := batchFixture(t)
	err := reviewBatch(context.Background(), root, strings.NewReader(batchReviewFixture), strings.NewReader("apply\n"), io.Discard, io.Discard, func(ctx context.Context, plan hostileruntime.BatchPlan) error {
		if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("external"), 0o644); err != nil {
			return err
		}
		return hostileruntime.CommitBatch(ctx, plan)
	})
	if err == nil {
		t.Fatal("stale approved batch succeeded")
	}
	got, err := os.ReadFile(filepath.Join(root, "a.txt"))
	if err != nil || string(got) != "external" {
		t.Fatal("external change lost")
	}
}
