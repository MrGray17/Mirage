package policy

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestRestrictTaskAllOrNothingAndCanonicalIdentity(t *testing.T) {
	a, err := Parse([]byte(`{"version":"mirage.write-policy/v1","write_allow":["/workspace/b","/workspace/a","/workspace/c"],"write_deny":["/workspace/c"],"max_authority_seconds":60}`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Parse([]byte(`{"version":"mirage.write-policy/v1","write_allow":["/workspace/c","/workspace/a","/workspace/b"],"write_deny":["/workspace/c"],"max_authority_seconds":60}`))
	if err != nil || a.Identity() == "" || a.Identity() != b.Identity() {
		t.Fatal("equivalent policy identity differs")
	}
	resources := []string{"/workspace/b", "/workspace/a"}
	rules, duration, err := a.RestrictTask(resources, time.Hour)
	if err != nil || duration != time.Minute || !reflect.DeepEqual(rules.Allow, []string{"/workspace/a", "/workspace/b"}) {
		t.Fatalf("restriction = %#v %v %v", rules, duration, err)
	}
	if resources[0] != "/workspace/b" {
		t.Fatal("caller input was mutated")
	}
	rules.Allow[0], rules.Deny[0] = "/workspace/x", "/workspace/x"
	for _, denied := range []string{"/workspace/c", "/workspace/d"} {
		result, duration, err := a.RestrictTask([]string{"/workspace/a", denied}, time.Hour)
		if !errors.Is(err, ErrDenied) || duration != 0 || len(result.Allow) != 0 {
			t.Fatalf("partial authority returned: %#v %v %v", result, duration, err)
		}
	}
	if _, _, err := a.RestrictTask([]string{"/workspace/a", "/workspace/a"}, time.Hour); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatal("duplicate requested resource accepted")
	}
}
