package qwenagent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"unicode/utf8"
)

// The local model's complete-file response is bounded so it cannot silently
// truncate a larger source file. Larger files use the existing exact batch.
const (
	maxWholeFileInputBytes = 1 << 10
	maxWholeFileEditBytes  = 2 << 10
)

const wholeFileInstructions = "Apply the user's instruction to the given file content. Return the complete updated content in the JSON content field. Copy every unchanged byte exactly, including the final newline. Never add a filename, heading, explanation, or extra lines. Preserve all text outside the smallest requested change."

func runWholeFileEdit(ctx context.Context, root *os.Root, client *http.Client, config Config, original []byte) error {
	if !utf8.Valid(original) || bytes.IndexByte(original, 0) >= 0 || len(original) == 0 {
		return fmt.Errorf("%w: whole-file edit requires nonempty UTF-8 text", ErrPolicy)
	}
	selectAction := func(tool string, arguments any) (action, error) {
		encoded, err := json.Marshal(arguments)
		return action{Tool: tool, Arguments: encoded}, err
	}
	for step, selected := range []action{{Tool: "list_files", Arguments: json.RawMessage("{}")}, {Tool: "read_file", Arguments: json.RawMessage(fmt.Sprintf("{\"path\":%q}", config.TargetPath))}} {
		if _, _, err := execute(root, selected, config); err != nil {
			return err
		}
		logAction(config.Output, step+1, selected)
	}
	prompt, err := json.Marshal(struct {
		Before string `json:"before"`
		Task   string `json:"task"`
	}{Before: string(original), Task: config.Task})
	if err != nil {
		return err
	}
	schema := map[string]any{
		"format": map[string]any{
			"type": "json_schema", "name": "mirage_edited_file", "strict": true,
			"schema": map[string]any{
				"type": "object", "properties": map[string]any{"content": map[string]any{"type": "string"}},
				"required": []string{"content"}, "additionalProperties": false,
			},
		},
	}
	encoded, err := requestModelWithFormat(ctx, client, config.Model, string(prompt), wholeFileInstructions, schema)
	if err != nil {
		return err
	}
	var proposed struct {
		Content string `json:"content"`
	}
	if err := decodeStrict(encoded, &proposed); err != nil {
		return fmt.Errorf("%w: invalid complete-file response", ErrProtocol)
	}
	candidate := []byte(proposed.Content)
	if !utf8.Valid(candidate) || bytes.IndexByte(candidate, 0) >= 0 {
		return fmt.Errorf("%w: complete-file response is not UTF-8 text", ErrProtocol)
	}
	// An omitted final newline is a common model formatting slip. Preserve the
	// original newline when the user did not supply a different final newline.
	if bytes.HasSuffix(original, []byte("\r\n")) && !bytes.HasSuffix(candidate, []byte("\n")) {
		candidate = append(candidate, '\r', '\n')
	} else if bytes.HasSuffix(original, []byte("\n")) && !bytes.HasSuffix(candidate, []byte("\n")) {
		candidate = append(candidate, '\n')
	}
	if len(candidate) == 0 || len(candidate) > maxWholeFileEditBytes || bytes.Equal(candidate, original) {
		return fmt.Errorf("%w: complete-file response is empty, unchanged, or oversized", ErrProtocol)
	}
	old, replacement := string(original), string(candidate)
	edits := []textEdit{{Search: old, Replace: replacement}}
	patch, err := selectAction("patch_file", patchArguments{Path: config.TargetPath, Mode: "batch", Edits: &edits})
	if err != nil {
		return err
	}
	if _, _, err := execute(root, patch, config); err != nil {
		return err
	}
	logAction(config.Output, 3, patch)
	finish := action{Tool: "finish", Arguments: json.RawMessage("{}")}
	if _, _, err := execute(root, finish, config); err != nil {
		return err
	}
	logAction(config.Output, 4, finish)
	return nil
}
