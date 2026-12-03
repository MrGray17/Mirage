package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
)

func runValidateBatch(args []string, input io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("validate-batch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("workspace", "", "trusted project directory")
	policyPath := flags.String("policy", "", "trusted exact-path policy outside workspace")
	image := flags.String("image", "", "trusted digest-pinned validation image")
	helper := flags.String("helper-image", "", "trusted digest-pinned workspace helper")
	timeout := flags.Duration("timeout", time.Minute, "maximum preparation and execution time (up to five minutes)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if runtime.GOOS != "linux" {
		return errors.New("validation requires Linux or a separate WSL terminal")
	}
	if *root == "" || *policyPath == "" || *image == "" || *helper == "" || flags.NArg() == 0 || *timeout < time.Second || *timeout > 5*time.Minute {
		return errors.New("usage: mirage validate-batch --workspace DIR --policy FILE --image DIGEST --helper-image DIGEST -- /absolute/command [args]")
	}
	// The operator chooses images and argv. Never expose this entrypoint
	// as an untrusted agent command-execution tool.
	policy, err := loadWritePolicy(*root, *policyPath)
	if err != nil {
		return err
	}
	request, err := readBatchRequest(input)
	if err != nil {
		return err
	}
	resources := make([]string, 0, len(request.Changes))
	for _, change := range request.Changes {
		if !validBatchPath(change.File) {
			return errors.New("invalid validation path")
		}
		resources = append(resources, "/workspace/"+change.File)
	}
	_, duration, err := policy.RestrictTask(resources, *timeout)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var plan hostileruntime.BatchPlan
	if _, err := buildBatchPreview(ctx, *root, request, &plan); err != nil {
		return err
	}
	report, err := hostileruntime.ValidateBatchCopy(ctx, plan, hostileruntime.BatchValidationRecipe{
		Image: *image, HelperImage: *helper, Command: flags.Args(), Timeout: duration,
		PolicyHash: policy.Identity(),
	})
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(report)
}
