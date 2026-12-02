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
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/MrGray17/Mirage/internal/limits"
	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
	"github.com/MrGray17/Mirage/internal/runtime/tree"
	"github.com/MrGray17/Mirage/internal/runtime/workspace"
)

const maxBatchFiles = 16

type batchChange struct {
	Operation tree.Operation `json:"operation" jsonschema:"CREATE, MODIFY or DELETE"`
	File      string         `json:"file" jsonschema:"canonical relative file path"`
	Content   *string        `json:"content,omitempty" jsonschema:"complete UTF-8 text for CREATE or MODIFY; omit for DELETE"`
}

type batchRequest struct {
	Changes []batchChange `json:"changes"`
}

type batchEffect struct {
	Operation    tree.Operation `json:"operation"`
	File         string         `json:"file"`
	BeforeSHA256 string         `json:"before_sha256,omitempty"`
	AfterSHA256  string         `json:"after_sha256,omitempty"`
	BeforeMode   uint32         `json:"before_mode,omitempty"`
	AfterMode    uint32         `json:"after_mode,omitempty"`
	Diff         string         `json:"diff"`
}

type batchPreview struct {
	Schema           string        `json:"schema"`
	Outcome          string        `json:"outcome"`
	Workspace        string        `json:"workspace"`
	BackendWorkspace string        `json:"backend_workspace,omitempty"`
	Baseline         string        `json:"baseline_sha256"`
	PlanHash         string        `json:"plan_hash"`
	Effects          []batchEffect `json:"effects"`
	ApplyAvailable   bool          `json:"apply_available"`
}

func runBatchPreview(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	flags := flag.NewFlagSet("preview-batch", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	root := flags.String("workspace", ".", "project directory")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err = io.WriteString(stdout, "Usage: mirage preview-batch [--workspace DIR] < request.json\nRead-only multi-file plan preview; no apply operation.\n")
			return err
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("preview-batch accepts options only")
	}
	request, err := readBatchRequest(stdin)
	if err != nil {
		return err
	}
	result, err := previewBatch(ctx, *root, request)
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(result)
}

func readBatchRequest(stdin io.Reader) (batchRequest, error) {
	data, err := io.ReadAll(io.LimitReader(stdin, mcpCommandOutputLimit+1))
	if err != nil {
		return batchRequest{}, err
	}
	if len(data) > mcpCommandOutputLimit || !utf8.Valid(data) {
		return batchRequest{}, errors.New("batch request exceeds 1 MiB or is not UTF-8")
	}
	var request batchRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return batchRequest{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return batchRequest{}, errors.New("trailing batch input")
	}
	return request, nil
}

func batchTextDigest(content string) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(content)))
}

func validBatchPath(file string) bool {
	if !utf8.ValidString(file) || strings.ContainsAny(file, ":\\") || len("/workspace/"+file) > limits.MaxResourceIdentifierBytes ||
		strings.Count(file, "/")+1 > limits.MaxTreeDepth || !workspace.ProposalPathAllowed(file) {
		return false
	}
	for _, ch := range file {
		if unicode.IsControl(ch) {
			return false
		}
	}
	for _, part := range strings.Split(file, "/") {
		if strings.TrimRight(part, " .") != part {
			return false
		}
	}
	return true
}

func validBatchText(content string) bool {
	return utf8.ValidString(content) && !strings.ContainsRune(content, 0)
}

// previewBatch derives exact effects from the trusted baseline. It has no
// commit capability; neither the real tree nor a disposable tree is modified.
func previewBatch(ctx context.Context, root string, request batchRequest) (batchPreview, error) {
	return buildBatchPreview(ctx, root, request, nil)
}

func buildBatchPreview(ctx context.Context, root string, request batchRequest, execution *hostileruntime.BatchPlan) (batchPreview, error) {
	if len(request.Changes) == 0 || len(request.Changes) > maxBatchFiles {
		return batchPreview{}, errors.New("batch must contain 1 to 16 file changes")
	}
	changes := append([]batchChange(nil), request.Changes...)
	sort.Slice(changes, func(i, j int) bool { return changes[i].File < changes[j].File })
	seen := make(map[string]bool)
	totalContent := 0
	for _, change := range changes {
		folded := strings.ToLower(change.File)
		if !validBatchPath(change.File) || seen[folded] {
			return batchPreview{}, fmt.Errorf("unsafe or duplicate batch path %q", change.File)
		}
		seen[folded] = true
		switch change.Operation {
		case tree.OperationCreate, tree.OperationModify:
			if change.Content == nil || !validBatchText(*change.Content) {
				return batchPreview{}, errors.New("create and modify require complete UTF-8 text without NUL")
			}
			totalContent += len(*change.Content)
			if totalContent > maxMCPProposalBytes {
				return batchPreview{}, errors.New("batch content exceeds 256 KiB")
			}
		case tree.OperationDelete:
			if change.Content != nil {
				return batchPreview{}, errors.New("delete must omit content")
			}
		default:
			return batchPreview{}, errors.New("unsupported batch operation")
		}
	}
	for _, change := range changes {
		for parent := path.Dir(change.File); parent != "."; parent = path.Dir(parent) {
			if seen[strings.ToLower(parent)] {
				return batchPreview{}, errors.New("batch paths overlap")
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return batchPreview{}, err
	}
	initial, err := os.Stat(root)
	if err != nil {
		return batchPreview{}, err
	}
	real, baseline, err := workspace.SnapshotForProposal(root)
	if err != nil {
		return batchPreview{}, err
	}
	identity, err := hostileruntime.BatchWorkspaceIdentity(real, initial)
	if err != nil {
		return batchPreview{}, err
	}
	plan := hostileruntime.BatchPlan{Workspace: real, WorkspaceIdentity: identity, Baseline: baseline.Identity()}
	entries := make(map[string]tree.Entry)
	foldedEntries := make(map[string]bool)
	for _, entry := range baseline.Entries() {
		name := strings.TrimPrefix(entry.Resource, "/workspace/")
		entries[name] = entry
		foldedEntries[strings.ToLower(name)] = true
	}
	result := batchPreview{
		Schema: "mirage.batch-preview/v1", Outcome: "PREVIEW",
		Workspace: real, Baseline: baseline.Identity(),
	}
	reviewBytes := 0
	for _, change := range changes {
		if err := ctx.Err(); err != nil {
			return batchPreview{}, err
		}
		entry, exists := entries[change.File]
		parent := path.Dir(change.File)
		if parent != "." && entries[parent].Kind != tree.KindDirectory {
			return batchPreview{}, fmt.Errorf("parent must be an existing visible directory: %q", parent)
		}
		effect := batchEffect{Operation: change.Operation, File: change.File}
		var before, after string
		switch change.Operation {
		case tree.OperationCreate:
			if exists || foldedEntries[strings.ToLower(change.File)] {
				return batchPreview{}, fmt.Errorf("create target already exists: %q", change.File)
			}
			after = *change.Content
			effect.AfterMode = 0o644
			effect.AfterSHA256 = batchTextDigest(after)
		case tree.OperationModify, tree.OperationDelete:
			if !exists || entry.Kind != tree.KindFile {
				return batchPreview{}, fmt.Errorf("target must be an existing visible regular file: %q", change.File)
			}
			before = string(entry.Content())
			if !validBatchText(before) || len(before) > maxMCPProposalBytes || entry.Digest != batchTextDigest(before) {
				return batchPreview{}, fmt.Errorf("source is not bounded reviewable UTF-8 text: %q", change.File)
			}
			effect.BeforeMode = entry.Mode
			effect.BeforeSHA256 = entry.Digest
			if change.Operation == tree.OperationModify {
				after = *change.Content
				effect.AfterMode = entry.Mode
				effect.AfterSHA256 = batchTextDigest(after)
				if effect.BeforeSHA256 == effect.AfterSHA256 {
					return batchPreview{}, fmt.Errorf("no-op modification: %q", change.File)
				}
			}
		}
		var review strings.Builder
		fmt.Fprintf(&review, "%s %q\n", effect.Operation, effect.File)
		if effect.Operation != tree.OperationCreate {
			fmt.Fprintf(&review, "Before mode %04o, %s\n- %q\n", effect.BeforeMode, effect.BeforeSHA256, before)
		}
		if effect.Operation != tree.OperationDelete {
			fmt.Fprintf(&review, "After mode %04o, %s\n+ %q\n", effect.AfterMode, effect.AfterSHA256, after)
		}
		effect.Diff = review.String()
		reviewBytes += len(effect.Diff)
		if reviewBytes > maxProposalReviewBytes {
			return batchPreview{}, errors.New("batch review exceeds 128 KiB; split the proposal")
		}
		exact := hostileruntime.BatchEffect{Operation: change.Operation, File: change.File, Mode: effect.BeforeMode}
		if change.Operation != tree.OperationCreate {
			exact.Before = &before
		} else {
			exact.Mode = effect.AfterMode
		}
		if change.Operation != tree.OperationDelete {
			exact.After = &after
		}
		plan.Effects = append(plan.Effects, exact)
		result.Effects = append(result.Effects, effect)
	}
	// The hash binds exact operations, real path, source snapshot and bytes.
	// It is a preview identity, never an apply credential.
	plan.PlanHash, err = hostileruntime.BatchPlanIdentity(plan)
	if err != nil {
		return batchPreview{}, err
	}
	result.PlanHash = plan.PlanHash
	if execution != nil {
		*execution = plan
	}
	return result, nil
}
