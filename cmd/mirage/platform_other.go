//go:build !windows

package main

import (
	"context"
	"errors"
	"io"
)

func runEntrypoint(args []string, stdout, stderr io.Writer) error { return run(args, stdout, stderr) }
func runEntrypointWithStdin(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "propose" {
		return runProposal(args[1:], stdin, stdout)
	}
	if len(args) > 0 && args[0] == "preview-batch" {
		return runBatchPreview(context.Background(), args[1:], stdin, stdout)
	}
	return run(args, stdout, stderr)
}
func runMCPProposalContext(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "preview-batch" {
		return runBatchPreview(ctx, args[1:], stdin, stdout)
	}
	if len(args) == 0 || args[0] != "propose" {
		return errors.New("invalid proposal command")
	}
	return runProposalContext(ctx, args[1:], stdin, stdout)
}

func runAutomationEntrypoint(args []string, stdout, stderr io.Writer) error {
	return run(args, stdout, stderr)
}

func runAutomationEntrypointContext(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(args) != 0 {
		switch args[0] {
		case "edit":
			return runQuickEditContext(ctx, args[1:], stdout, stderr)
		case "doctor":
			return runDoctorContext(ctx, args[1:], stdout, stderr)
		}
	}
	return run(args, stdout, stderr)
}
