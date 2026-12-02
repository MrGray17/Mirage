package observatory

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/MrGray17/Mirage/internal/effectgraph"
	"github.com/MrGray17/Mirage/internal/receipt"
)

func TestShareSummaryContainsOnlyAllowlistedAggregates(t *testing.T) {
	const secret = "PRIVATE-EXAMPLE"
	resource := "/workspace/" + secret
	graph, err := effectgraph.New(effectgraph.Spec{
		RunID: secret, Task: secret, Agent: secret, Verification: "PASSED", VerificationPlan: "sha256:plan",
		Committed: true, CommitPlan: "sha256:commit", CommittedResource: resource,
		Effects:   []effectgraph.Effect{{Operation: "WRITE", Resource: resource, Disposition: "AUTHORIZED", EnforcedBy: "contract"}},
		Mutations: []effectgraph.Mutation{{Operation: "MODIFY", Resource: resource, AfterDigest: "sha256:after"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	effect := receipt.Effect{Operation: "WRITE", Resource: resource, EnforcedBy: "contract"}
	mutation := receipt.Mutation{Operation: "MODIFY", Resource: resource, BeforeDigest: "sha256:before", AfterDigest: "sha256:after"}
	start := time.Date(2026, 9, 2, 12, 0, 0, 0, time.UTC)
	evidence, err := receipt.New(receipt.Spec{
		RunID: secret, ContractHash: "sha256:contract", StartedAt: start, CompletedAt: start.Add(time.Second),
		AttemptedEffects: []receipt.Effect{effect}, AuthorizedEffects: []receipt.Effect{effect},
		ObservedMutations: []receipt.Mutation{mutation}, Verification: "PASSED", VerificationPlan: "sha256:plan",
		CommittedMutations: []receipt.Mutation{mutation}, CommitPlan: "sha256:commit", Graph: graph,
	})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := receipt.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	data, err := RenderShareSummary(encoded)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{secret, "/workspace/", "sha256:", "2026-09-02", "run_id", "effect_graph"} {
		if bytes.Contains(data, []byte(forbidden)) {
			t.Fatalf("summary leaked %q: %s", forbidden, data)
		}
	}
	var got ShareSummary
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Schema != "mirage.share-summary/v1" || got.Outcome != "COMMITTED" ||
		got.AttemptedEffects != 1 || got.AuthorizedEffects != 1 || got.DeniedEffects != 0 ||
		got.ObservedMutations != 1 || got.CommittedMutations != 1 {
		t.Fatalf("unexpected summary: %+v", got)
	}
	again, err := RenderShareSummary(encoded)
	if err != nil || !bytes.Equal(data, again) {
		t.Fatal("summary was not deterministic")
	}
	tampered := bytes.Replace(encoded, []byte(secret), []byte("CHANGED-EXAMPLE"), 1)
	if output, err := RenderShareSummary(tampered); err == nil || output != nil {
		t.Fatal("tampered receipt was exported")
	}
}

func TestShareSummaryRejectsInvalidAndOversizedInput(t *testing.T) {
	for _, input := range [][]byte{nil, []byte(`{"secret":"PRIVATE-EXAMPLE"}`), make([]byte, (4<<20)+1)} {
		output, err := RenderShareSummary(input)
		if err == nil || output != nil || bytes.Contains([]byte(err.Error()), []byte("PRIVATE-EXAMPLE")) {
			t.Fatal("invalid input yielded a summary or exposed input text")
		}
	}
}

func TestShareSummaryPreservesRejectedAndDeniedOutcomes(t *testing.T) {
	for _, tc := range []struct {
		evidence  *receipt.Receipt
		outcome   string
		denied    int
		committed int
	}{
		{rejectedAgentEvidence(t), "REJECTED", 1, 0},
		{testEvidence(t, "private task", "/workspace/README.md", true), "COMMITTED", 3, 1},
	} {
		encoded, err := receipt.Marshal(tc.evidence)
		if err != nil {
			t.Fatal(err)
		}
		data, err := RenderShareSummary(encoded)
		if err != nil {
			t.Fatal(err)
		}
		var got ShareSummary
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got.Outcome != tc.outcome || got.DeniedEffects != tc.denied ||
			got.CommittedMutations != tc.committed || got.ObservedMutations != 1 {
			t.Fatalf("wrong effect accounting: %+v", got)
		}
	}
}
