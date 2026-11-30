package runtime

import (
	"context"
	"errors"
	"fmt"

	"github.com/MrGray17/Mirage/internal/runtime/realcommit"
	"github.com/MrGray17/Mirage/internal/runtime/tree"
	"github.com/MrGray17/Mirage/internal/runtime/workspace"
)

// CommitExternalProposal commits bytes proposed by an external harness model.
// It makes no claim about how that model ran. Mirage owns only the bounded
// snapshot, exact one-file review, freshness check, and durable replacement.
func CommitExternalProposal(ctx context.Context, binding workspace.Binding, plan *tree.Plan, authority string) error {
	if plan == nil || authority == "" || plan.Hash() == "" || binding.RealBaseline() == nil {
		return errors.New("external proposal authority is incomplete")
	}
	mutations := plan.Mutations()
	if len(mutations) != 1 || mutations[0].Operation != tree.OperationModify ||
		mutations[0].BeforeKind != tree.KindFile || mutations[0].AfterKind != tree.KindFile ||
		mutations[0].BeforeMode != mutations[0].AfterMode ||
		plan.BaselineIdentity() != binding.DisposableBaseline().Identity() {
		return errors.New("external proposal must modify exactly one existing regular file")
	}
	lock, err := acquireWorkspaceCommitLock(binding.RealWorkspace())
	if err != nil {
		return err
	}
	defer lock.Close()
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		observed, err := binding.ObserveReal()
		if err != nil {
			return err
		}
		if observed.Identity() != binding.RealBaseline().Identity() {
			return errors.New("real workspace changed since proposal snapshot")
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	m := mutations[0]
	var realMode uint32
	found := false
	for _, entry := range binding.RealBaseline().Entries() {
		if entry.Resource == m.Resource {
			if entry.Kind != tree.KindFile || entry.Digest != m.BeforeDigest {
				return errors.New("external proposal does not match the real source file")
			}
			realMode, found = entry.Mode, true
			break
		}
	}
	if !found {
		return errors.New("external proposal real source file is missing")
	}
	realPlan, err := realcommit.New(realcommit.Spec{
		ManifestHash: authority, AuthorityHash: authority,
		RealBaselineIdentity: binding.RealBaseline().Identity(),
		RealWorkspace:        binding.RealWorkspace(), Resource: m.Resource,
		BeforeDigest: m.BeforeDigest, AfterDigest: m.AfterDigest,
		RealMode: realMode, Contents: m.Content(),
	})
	if err != nil {
		return err
	}
	journal, err := realcommit.DefaultJournalStore()
	if err != nil {
		return err
	}
	// The applier has staged a temporary file by this point, so a whole-tree
	// scan would see Mirage's own staging entry. It revalidates the rooted
	// target immediately before replacement.
	if err := realcommit.ApplyWithJournal(realPlan, ctx.Err, journal); err != nil {
		return fmt.Errorf("commit external proposal: %w", err)
	}
	return nil
}
