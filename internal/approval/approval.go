// Package approval implements detached, expiring authorizations for an exact
// batch execution identity. Trust is supplied by the executor, not the token.
// Deployment must protect the trusted key, replay ledger and executor itself.
package approval

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/MrGray17/Mirage/internal/attestation"
)

const (
	Schema   = "mirage.batch-authorization/v1"
	MaxBytes = 4096
	MaxTTL   = 5 * time.Minute
	domain   = "MIRAGE BATCH AUTHORIZATION V1\x00"
)

type Token struct {
	Schema    string `json:"schema"`
	KeyID     string `json:"key_id"`
	PlanHash  string `json:"plan_hash"`
	Nonce     string `json:"nonce"`
	IssuedAt  int64  `json:"issued_at"`
	ExpiresAt int64  `json:"expires_at"`
	Signature string `json:"signature"`
}

func validHash(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	data, err := hex.DecodeString(value[7:])
	return err == nil && hex.EncodeToString(data) == value[7:]
}

func message(token Token) ([]byte, error) {
	token.Signature = ""
	data, err := json.Marshal(token)
	if err != nil {
		return nil, err
	}
	return append([]byte(domain), data...), nil
}

func Sign(planHash string, private ed25519.PrivateKey, now time.Time, ttl time.Duration) ([]byte, error) {
	if !validHash(planHash) || len(private) != ed25519.PrivateKeySize ||
		!bytes.Equal(private, ed25519.NewKeyFromSeed(private[:ed25519.SeedSize])) ||
		ttl < time.Second || ttl > MaxTTL || now.Unix() <= 0 {
		return nil, errors.New("invalid batch approval input")
	}
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	token := Token{
		Schema: Schema, KeyID: attestation.KeyID(private.Public().(ed25519.PublicKey)), PlanHash: planHash,
		Nonce: hex.EncodeToString(nonce), IssuedAt: now.Unix(), ExpiresAt: now.Add(ttl).Unix(),
	}
	data, err := message(token)
	if err != nil {
		return nil, err
	}
	token.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, data))
	encoded, err := json.Marshal(token)
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}

// Verify requires a trusted public key and expected exact plan identity. It
// accepts only canonical JSON, rejects expired/future/overlong authorizations,
// and verifies the domain-separated signature. Replay prevention is separate.
func Verify(encoded []byte, public ed25519.PublicKey, expectedPlan string, now time.Time) (Token, error) {
	if len(public) != ed25519.PublicKeySize || !validHash(expectedPlan) || len(encoded) == 0 || len(encoded) > MaxBytes {
		return Token{}, errors.New("invalid approval input")
	}
	var token Token
	if err := json.Unmarshal(encoded, &token); err != nil {
		return Token{}, err
	}
	canonical, err := json.Marshal(token)
	if err != nil || !bytes.Equal(bytes.TrimSpace(encoded), canonical) {
		return Token{}, errors.New("approval must be canonical JSON")
	}
	nonce, err := hex.DecodeString(token.Nonce)
	if err != nil || len(nonce) != 32 || hex.EncodeToString(nonce) != token.Nonce ||
		token.Schema != Schema || token.KeyID != attestation.KeyID(public) || token.PlanHash != expectedPlan ||
		token.IssuedAt <= 0 || token.IssuedAt > now.Unix() || token.ExpiresAt <= now.Unix() ||
		token.ExpiresAt <= token.IssuedAt || token.ExpiresAt-token.IssuedAt > int64(MaxTTL/time.Second) {
		return Token{}, errors.New("approval identity, scope or validity period is invalid")
	}
	signature, err := base64.StdEncoding.Strict().DecodeString(token.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize || base64.StdEncoding.EncodeToString(signature) != token.Signature {
		return Token{}, errors.New("invalid approval signature encoding")
	}
	data, err := message(token)
	if err != nil || !ed25519.Verify(public, data, signature) {
		return Token{}, errors.New("approval signature does not match the trusted key")
	}
	return token, nil
}
