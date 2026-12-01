package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/MrGray17/Mirage/internal/limits"
	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
	"github.com/MrGray17/Mirage/internal/runtime/tree"
	"github.com/MrGray17/Mirage/internal/runtime/workspace"
)

const (
	maxMCPProposalBytes    = 256 << 10
	maxProposalReviewBytes = 128 << 10
)

type proposalRequest struct {
	Mode         string `json:"mode"`
	File         string `json:"file"`
	Content      string `json:"content"`
	BeforeSHA256 string `json:"before_sha256,omitempty"`
	AfterSHA256  string `json:"after_sha256,omitempty"`
	PlanHash     string `json:"plan_hash,omitempty"`
	Approved     bool   `json:"approved,omitempty"`
}

type proposalResult struct {
	Schema  string             `json:"schema"`
	Outcome string             `json:"outcome"`
	Preview editPreviewSummary `json:"preview"`
	Source  string             `json:"source"`
}

func runProposal(args []string, stdin io.Reader, stdout io.Writer) error {
	return runProposalContext(context.Background(), args, stdin, stdout)
}

func runProposalContext(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	flags := flag.NewFlagSet("propose", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	root := flags.String("workspace", ".", "project directory")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = io.WriteString(stdout, "Usage: mirage propose [--workspace DIR] < request.json\n\nReads one JSON proposal from stdin and writes one JSON result. Use mode=preview before mode=apply; apply requires approval and the preview hashes.\n")
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: mirage propose [--workspace DIR] < request.json")
	}
	encoded, err := io.ReadAll(io.LimitReader(stdin, mcpCommandOutputLimit+1))
	if err != nil {
		return err
	}
	if len(encoded) > mcpCommandOutputLimit {
		return errors.New("proposal request exceeds safety limit")
	}
	var request proposalRequest
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("trailing proposal input")
	}
	result, err := processProposal(ctx, *root, request)
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(result)
}

func processProposal(ctx context.Context, root string, request proposalRequest) (proposalResult, error) {
	if request.Mode != "preview" && request.Mode != "apply" {
		return proposalResult{}, errors.New("proposal mode must be preview or apply")
	}
	if request.Mode == "apply" && (!request.Approved || !validSHA256Digest(request.BeforeSHA256) || !validSHA256Digest(request.AfterSHA256) || !validSHA256Digest(request.PlanHash)) {
		return proposalResult{}, errors.New("apply requires approval and exact preview hashes")
	}
	if request.File == "" || strings.HasPrefix(request.File, "/") || strings.Contains(request.File, "\\") || path.Clean(request.File) != request.File || request.File == "." || strings.HasPrefix(request.File, "../") || request.File == ".." {
		return proposalResult{}, errors.New("file must be a canonical relative path")
	}
	if len(request.Content) > maxMCPProposalBytes || !utf8.ValidString(request.Content) || strings.ContainsRune(request.Content, 0) {
		return proposalResult{}, errors.New("proposal must be valid UTF-8 text of at most 256 KiB without NUL")
	}
	if err := ctx.Err(); err != nil {
		return proposalResult{}, err
	}
	disposable, err := workspace.Prepare(root)
	if err != nil {
		return proposalResult{}, err
	}
	defer disposable.Cleanup()
	binding, err := disposable.Binding()
	if err != nil {
		return proposalResult{}, err
	}
	resource := "/workspace/" + request.File
	var entry tree.Entry
	found := false
	for _, candidate := range binding.RealBaseline().Entries() {
		if candidate.Resource == resource {
			entry, found = candidate, true
			break
		}
	}
	if !found || entry.Kind != tree.KindFile {
		return proposalResult{}, errors.New("proposal target must be one existing regular file")
	}
	if int64(len(request.Content)) > limits.MaxTreeFileBytes {
		return proposalResult{}, errors.New("proposal exceeds file budget")
	}
	fileRoot, err := os.OpenRoot(disposable.Path())
	if err != nil {
		return proposalResult{}, err
	}
	file, err := fileRoot.OpenFile(request.File, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		fileRoot.Close()
		return proposalResult{}, err
	}
	written, writeErr := io.WriteString(file, request.Content)
	if writeErr == nil && written != len(request.Content) {
		writeErr = io.ErrShortWrite
	}
	closeErr := file.Close()
	rootCloseErr := fileRoot.Close()
	if err := errors.Join(writeErr, closeErr, rootCloseErr); err != nil {
		return proposalResult{}, err
	}
	final, err := binding.ObserveDisposable()
	if err != nil {
		return proposalResult{}, err
	}
	plan, err := tree.Diff(binding.DisposableBaseline(), final)
	if err != nil {
		return proposalResult{}, err
	}
	preview, err := buildVerifiedEditPreview(resource, binding.DisposableBaseline(), plan)
	if err != nil {
		return proposalResult{}, err
	}
	preview.Workspace = binding.RealWorkspace()
	// Bind the approval to the resolved project path as well as the
	// baseline and exact bytes. Independent copies of the same project
	// must not share an approval identity.
	identity := sha256.Sum256([]byte("mirage.external-proposal/v2\x00" + preview.Workspace + "\x00" + binding.RealBaseline().Identity() + "\x00" + resource + "\x00" + preview.BeforeSHA256 + "\x00" + preview.AfterSHA256))
	preview.PlanHash = fmt.Sprintf("sha256:%x", identity)
	preview.Diff = fmt.Sprintf("Workspace: %q\n", preview.Workspace) + strings.Replace(preview.Diff, plan.Hash(), preview.PlanHash, 1)
	if len(preview.Diff) > maxProposalReviewBytes {
		return proposalResult{}, errors.New("proposal diff exceeds 128 KiB review limit")
	}
	result := proposalResult{Schema: "mirage.external-proposal/v1", Outcome: "PREVIEW", Preview: preview, Source: "caller-supplied-content"}
	if request.Mode == "preview" {
		return result, nil
	}
	if request.BeforeSHA256 != preview.BeforeSHA256 || request.AfterSHA256 != preview.AfterSHA256 || request.PlanHash != preview.PlanHash {
		return proposalResult{}, errors.New("proposal differs from the approved preview or the workspace changed")
	}
	if err := hostileruntime.CommitExternalProposal(ctx, binding, plan, preview.PlanHash); err != nil {
		return proposalResult{}, err
	}
	result.Outcome = "COMMITTED"
	return result, nil
}
