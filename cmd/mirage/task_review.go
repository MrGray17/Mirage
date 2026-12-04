package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

type taskReviewModel struct {
	plan     taskPublicationPlan
	report   *taskValidationApproval
	tab      int
	selected int
	offset   int
}

func runTaskReview(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("task-publication review", flag.ContinueOnError)
	flags.SetOutput(stderr)
	planPath := flags.String("plan", "", "saved canonical plan")
	approvalPath := flags.String("approval", "", "optional saved validation envelope")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *planPath == "" {
		return errors.New("usage: mirage task-publication review --plan FILE [--approval FILE]")
	}
	data, err := readBoundedRegular(*planPath, mcpCommandOutputLimit)
	if err != nil {
		return err
	}
	var envelope []byte
	if *approvalPath != "" {
		envelope, err = readBoundedRegular(*approvalPath, maxTaskValidationApprovalBytes)
		if err != nil {
			return err
		}
	}
	model, err := decodeTaskReview(data, envelope)
	if err != nil {
		return err
	}
	return showTaskReviewTerminal(model, stdout)
}

func decodeTaskReview(data, envelope []byte) (taskReviewModel, error) {
	plan, err := parseTaskPublication(data)
	if err != nil {
		return taskReviewModel{}, err
	}
	if plan.Batch.Schema != "mirage.batch-preview/v1" || plan.Batch.Outcome != "PREVIEW" ||
		len(plan.Batch.Effects) == 0 || len(plan.Batch.Effects) > maxBatchFiles {
		return taskReviewModel{}, errors.New("invalid task review effects")
	}
	total := 0
	seen := make(map[string]bool)
	for _, effect := range plan.Batch.Effects {
		switch effect.Operation {
		case tree.OperationCreate, tree.OperationModify, tree.OperationDelete:
		default:
			return taskReviewModel{}, errors.New("unsupported task review operation")
		}
		key := strings.ToLower(effect.File)
		total += len(effect.Diff)
		if !validBatchPath(effect.File) || seen[key] || effect.Diff == "" || total > maxProposalReviewBytes {
			return taskReviewModel{}, errors.New("invalid or oversized task review")
		}
		seen[key] = true
	}
	model := taskReviewModel{plan: plan}
	if len(envelope) != 0 {
		var approval taskValidationApproval
		if err := json.Unmarshal(envelope, &approval); err != nil {
			return taskReviewModel{}, err
		}
		canonical, err := json.Marshal(approval)
		if err != nil || !bytes.Equal(bytes.TrimSpace(envelope), canonical) || len(approval.Token) == 0 ||
			approval.Report.PlanHash != plan.Batch.PlanHash || approval.Report.CandidateTree != plan.Tree ||
			approval.Report.PolicyHash != plan.PolicyHash {
			return taskReviewModel{}, errors.New("saved validation envelope differs from task")
		}
		model.report = &approval
	}
	return model, nil
}

// Quote every untrusted string at the rendering boundary. Only the terminal
// driver may emit control sequences; saved data never becomes terminal code.
func reviewQuote(value string) string { return strconv.QuoteToASCII(value) }

func (m *taskReviewModel) content() []string {
	switch m.tab {
	case 0:
		lines := []string{"Changed files (select with j/k; Enter opens diff)"}
		for i, effect := range m.plan.Batch.Effects {
			marker := "  "
			if i == m.selected {
				marker = "> "
			}
			lines = append(lines, fmt.Sprintf("%s%02d %s %s", marker, i+1, effect.Operation, reviewQuote(effect.File)))
		}
		return lines
	case 1:
		effect := m.plan.Batch.Effects[m.selected]
		lines := []string{fmt.Sprintf("File %d/%d: %s", m.selected+1, len(m.plan.Batch.Effects), reviewQuote(effect.File))}
		for _, line := range strings.Split(strings.TrimSuffix(effect.Diff, "\n"), "\n") {
			lines = append(lines, reviewQuote(line))
		}
		return lines
	case 2:
		if m.report == nil {
			return []string{"No saved validation envelope supplied.", "This review does not execute validation."}
		}
		r := m.report.Report
		return []string{"Saved report (signature NOT verified here)", "Outcome: " + reviewQuote(r.Outcome),
			"Candidate tree: " + reviewQuote(r.CandidateTree), "Policy: " + reviewQuote(r.PolicyHash),
			"Recipe: " + reviewQuote(r.RecipeHash), "Snapshot: " + reviewQuote(r.SnapshotHash),
			"Sandbox: " + reviewQuote(r.SandboxIdentity), "Report: " + reviewQuote(r.ReportHash)}
	default:
		return []string{"Saved plan identity (not an authorization or freshness proof)",
			"Workspace: " + reviewQuote(m.plan.Batch.Workspace), "Policy: " + reviewQuote(m.plan.PolicyHash),
			"Baseline: " + reviewQuote(m.plan.Batch.Baseline), "Base ref: " + reviewQuote(m.plan.BaseRef),
			"Base commit: " + reviewQuote(m.plan.BaseCommit), "Tree: " + reviewQuote(m.plan.Tree),
			"Commit: " + reviewQuote(m.plan.Commit), "Target: " + reviewQuote(m.plan.TargetRef),
			"Publication: " + reviewQuote(m.plan.Hash), fmt.Sprintf("Expires (Unix): %d", m.plan.ExpiresAt),
			"No approve/apply action is available in this viewer."}
	}
}

func wrapTaskReview(lines []string, width int) []string {
	var wrapped []string
	for _, line := range lines {
		// All content is ASCII after quoting. Wrap, never silently truncate.
		for len(line) > width {
			wrapped = append(wrapped, line[:width])
			line = line[width:]
		}
		wrapped = append(wrapped, line)
	}
	return wrapped
}

func (m *taskReviewModel) screen(width, height int) []string {
	if width < 50 || height < 10 {
		return []string{"Terminal too small. Resize or press q."}
	}
	tabs := []string{"Files", "Diff", "Validation", "Security"}
	for i := range tabs {
		if i == m.tab {
			tabs[i] = "[" + tabs[i] + "]"
		}
	}
	content := wrapTaskReview(m.content(), width)
	page := height - 5
	m.offset = max(0, min(m.offset, max(0, len(content)-page)))
	end := min(len(content), m.offset+page)
	lines := []string{"MIRAGE | READ-ONLY TASK REVIEW (saved, unverified)", strings.Join(tabs, "  "), strings.Repeat("-", width)}
	lines = append(lines, content[m.offset:end]...)
	for len(lines) < height-2 {
		lines = append(lines, "")
	}
	lines = append(lines, fmt.Sprintf("Lines %d-%d of %d", m.offset+1, end, len(content)),
		"Tab views | j/k scroll/select | n/p file | Enter diff | q quit")
	// Footer may wrap on a narrow terminal; keep it within the viewport.
	if len(lines[len(lines)-1]) > width {
		lines[len(lines)-1] = "Tab views | j/k | n/p file | Enter diff | q quit"
	}
	return lines
}

func (m *taskReviewModel) key(key byte) bool {
	switch key {
	case 'q', 3:
		return false
	case '\t':
		m.tab = (m.tab + 1) % 4
		m.offset = 0
	case '\r', '\n':
		m.tab, m.offset = 1, 0
	case 'n':
		m.selected = min(m.selected+1, len(m.plan.Batch.Effects)-1)
		m.offset = 0
	case 'p':
		m.selected = max(m.selected-1, 0)
		m.offset = 0
	case 'j':
		if m.tab == 0 {
			m.selected = min(m.selected+1, len(m.plan.Batch.Effects)-1)
		}
		m.offset++
	case 'k':
		if m.tab == 0 {
			m.selected = max(m.selected-1, 0)
		}
		m.offset = max(m.offset-1, 0)
	case ' ':
		m.offset += 8
	}
	return true
}
