package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
)

func runReviewBatch(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("review-batch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	workspace := flags.String("workspace", "", "explicit project directory")
	requestPath := flags.String("request", "", "JSON proposal file outside the project")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *workspace == "" || *requestPath == "" {
		return errors.New("usage: mirage review-batch --workspace DIR --request FILE")
	}
	if runtime.GOOS != "linux" {
		return errors.New("experimental batch review requires Linux; on Windows use a separate terminal inside WSL on a Linux filesystem")
	}
	if err := requireBatchConsole(); err != nil {
		return err
	}
	fixed, err := resolveMCPWorkspace(*workspace)
	if err != nil {
		return err
	}
	initial, err := os.Lstat(*requestPath)
	if err != nil {
		return err
	}
	if !initial.Mode().IsRegular() || initial.Size() > mcpCommandOutputLimit {
		return errors.New("request must be a regular file no larger than 1 MiB")
	}
	file, err := os.Open(*requestPath)
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(initial, opened) || !opened.Mode().IsRegular() {
		return errors.New("request changed during acquisition")
	}
	return reviewBatch(context.Background(), fixed, file, os.Stdin, stdout, stderr, hostileruntime.CommitBatch)
}

func reviewBatch(ctx context.Context, workspace string, input, confirmation io.Reader, stdout, stderr io.Writer, commit func(context.Context, hostileruntime.BatchPlan) error) error {
	plan, err := reviewedBatchPlan(ctx, workspace, input, confirmation, stderr, "Type apply and press Enter to commit these exact effects: ", "apply")
	if err != nil {
		return err
	}
	if err := commit(ctx, plan); err != nil {
		return err
	}
	return writeBatchCommitResult(stdout, plan)
}

func writeBatchCommitResult(stdout io.Writer, plan hostileruntime.BatchPlan) error {
	return json.NewEncoder(stdout).Encode(struct {
		Schema   string `json:"schema"`
		Outcome  string `json:"outcome"`
		PlanHash string `json:"plan_hash"`
		Files    int    `json:"files"`
	}{"mirage.batch-result/v1", "COMMITTED", plan.PlanHash, len(plan.Effects)})
}

func reviewedBatchPlan(ctx context.Context, workspace string, input, confirmation io.Reader, stderr io.Writer, prompt, answer string) (hostileruntime.BatchPlan, error) {
	if workspace == "" {
		return hostileruntime.BatchPlan{}, errors.New("operator must choose a workspace")
	}
	request, err := readBatchRequest(input)
	if err != nil {
		return hostileruntime.BatchPlan{}, err
	}
	var plan hostileruntime.BatchPlan
	preview, err := buildBatchPreview(ctx, workspace, request, &plan)
	if err != nil {
		return hostileruntime.BatchPlan{}, err
	}
	var review strings.Builder
	fmt.Fprintf(&review, "Experimental batch review\nProject: %q\nPlan: %s\n%d file effects. Changes can become visible individually; interruption requires recovery.\n", preview.Workspace, preview.PlanHash, len(preview.Effects))
	for _, effect := range preview.Effects {
		review.WriteString(effect.Diff)
	}
	review.WriteString(prompt)
	if err := writeBatchReview(stderr, review.String()); err != nil {
		return hostileruntime.BatchPlan{}, err
	}
	if err := confirmBatch(confirmation, answer); err != nil {
		return hostileruntime.BatchPlan{}, err
	}
	return plan, nil
}

func writeBatchReview(writer io.Writer, text string) error {
	n, err := io.WriteString(writer, text)
	if err != nil {
		return err
	}
	if n != len(text) {
		return io.ErrShortWrite
	}
	return nil
}

func confirmBatch(input io.Reader, expected string) error {
	answer, err := bufio.NewReader(io.LimitReader(input, 32)).ReadString('\n')
	if err != nil || (answer != expected+"\n" && answer != expected+"\r\n") {
		return errors.New("operator did not confirm")
	}
	return nil
}

func runInspectBatch(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("inspect-batch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	workspace := flags.String("workspace", "", "explicit project directory")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *workspace == "" {
		return errors.New("usage: mirage inspect-batch --workspace DIR")
	}
	fixed, err := resolveMCPWorkspace(*workspace)
	if err != nil {
		return err
	}
	report, err := hostileruntime.InspectBatch(fixed)
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(report)
}

func runResolveBatch(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("resolve-batch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	workspace := flags.String("workspace", "", "explicit project directory")
	state := flags.String("state", "", "acknowledge all-before or all-after")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *workspace == "" || (*state != "before" && *state != "after") {
		return errors.New("usage: mirage resolve-batch --workspace DIR --state before|after")
	}
	if runtime.GOOS != "linux" {
		return errors.New("batch resolution requires a Linux terminal")
	}
	if err := requireBatchConsole(); err != nil {
		return err
	}
	fixed, err := resolveMCPWorkspace(*workspace)
	if err != nil {
		return err
	}
	report, err := hostileruntime.InspectBatch(fixed)
	if err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := writeBatchReview(stderr, string(encoded)+"\nThis acknowledges observed state, not commit attribution. No source files will be repaired. Type resolve and press Enter: "); err != nil {
		return err
	}
	if err := confirmBatch(os.Stdin, "resolve"); err != nil {
		return err
	}
	if err := hostileruntime.ResolveBatch(fixed, report.PlanHash, *state); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, "Observed batch state acknowledged; recovery marker removed. No source files modified.")
	return err
}
