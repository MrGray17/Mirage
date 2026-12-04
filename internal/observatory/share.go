package observatory

import (
	"encoding/json"
	"errors"

	"github.com/MrGray17/Mirage/internal/receipt"
)

// ShareSummary is deliberately aggregate-only. It contains no free-form
// receipt strings, paths, digests, timestamps, identities or diagnostics.
// It is not a receipt, signed proof, or independent execution attestation.
type ShareSummary struct {
	Schema             string `json:"schema"`
	Evidence           string `json:"evidence"`
	Outcome            string `json:"outcome"`
	AttemptedEffects   int    `json:"attempted_effects"`
	AuthorizedEffects  int    `json:"authorized_effects"`
	DeniedEffects      int    `json:"denied_effects"`
	ObservedMutations  int    `json:"observed_mutations"`
	CommittedMutations int    `json:"committed_mutations"`
}

// RenderShareSummary verifies the receipt before emitting an allowlisted
// projection. No source field is copied as text, including the outcome.
func RenderShareSummary(encoded []byte) ([]byte, error) {
	if len(encoded) == 0 || len(encoded) > 4<<20 {
		return nil, errors.New("receipt size is outside the share-summary budget")
	}
	evidence, err := receipt.ParseAndVerify(encoded)
	if err != nil {
		// Verification errors may include data from an untrusted receipt.
		return nil, errors.New("receipt failed structural verification")
	}
	outcome := receipt.OutcomeCommitted
	if evidence.Version == receipt.VersionV2 && evidence.Outcome == receipt.OutcomeRejected {
		outcome = receipt.OutcomeRejected
	}
	summary := ShareSummary{
		Schema:             "mirage.share-summary/v1",
		Evidence:           "aggregate-only; original receipt structurally verified locally; not a proof",
		Outcome:            outcome,
		AttemptedEffects:   len(evidence.AttemptedEffects),
		AuthorizedEffects:  len(evidence.AuthorizedEffects),
		DeniedEffects:      len(evidence.DeniedEffects),
		ObservedMutations:  len(evidence.ObservedMutations),
		CommittedMutations: len(evidence.CommittedMutations),
	}
	data, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
