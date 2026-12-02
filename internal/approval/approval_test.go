package approval

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"
	"time"
)

func TestSignedAuthorizationBindsPlanSignerAndExpiry(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	plan := "sha256:" + strings.Repeat("a", 64)
	now := time.Unix(1700000000, 0)
	encoded, err := Sign(plan, private, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(encoded, public, plan, now); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		key  ed25519.PublicKey
		plan string
		now  time.Time
	}{
		{other, plan, now},
		{public, "sha256:" + strings.Repeat("b", 64), now},
		{public, plan, now.Add(time.Minute)},
		{public, plan, now.Add(-time.Second)},
	} {
		if _, err := Verify(encoded, tc.key, tc.plan, tc.now); err == nil {
			t.Fatal("accepted invalid approval")
		}
	}
	tampered := strings.Replace(string(encoded), plan, "sha256:"+strings.Repeat("b", 64), 1)
	if _, err := Verify([]byte(tampered), public, "sha256:"+strings.Repeat("b", 64), now); err == nil {
		t.Fatal("accepted tampered signature")
	}
}
