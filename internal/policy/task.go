package policy

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/MrGray17/Mirage/internal/contracts"
)

// RestrictTask intersects a complete requested resource set with the existing
// exact-path policy. Any denied resource rejects the entire set. It does not
// expand wildcard syntax or authorize execution.
func (p *Policy) RestrictTask(resources []string, requested time.Duration) (contracts.AccessRules, time.Duration, error) {
	if p == nil || len(resources) == 0 || len(resources) > MaxRules || requested <= 0 {
		return contracts.AccessRules{}, 0, ErrInvalidPolicy
	}
	allow := slices.Clone(resources)
	slices.Sort(allow)
	for i, resource := range allow {
		if i > 0 && resource == allow[i-1] {
			return contracts.AccessRules{}, 0, ErrInvalidPolicy
		}
		if _, _, err := p.Restrict(resource, requested); err != nil {
			return contracts.AccessRules{}, 0, err
		}
	}
	deny := slices.Clone(p.deny)
	slices.Sort(deny)
	return contracts.AccessRules{Allow: allow, Deny: deny}, min(requested, p.maxAuthority), nil
}

// Identity binds the complete immutable parsed policy, not just matching rules.
// It is an identity, not an authorization signature.
func (p *Policy) Identity() string {
	if p == nil {
		return ""
	}
	allow, deny := slices.Clone(p.allow), slices.Clone(p.deny)
	slices.Sort(allow)
	slices.Sort(deny)
	data, err := json.Marshal(struct {
		Version string   `json:"version"`
		Allow   []string `json:"write_allow"`
		Deny    []string `json:"write_deny"`
		Seconds int64    `json:"max_authority_seconds"`
	}{Schema, allow, deny, int64(p.maxAuthority / time.Second)})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(append([]byte("mirage.task-policy/v1\x00"), data...)))
}
