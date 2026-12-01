//go:build !linux

package approval

import (
	"context"
	"crypto/ed25519"
	"errors"
	"time"
)

func Consume(context.Context, []byte, ed25519.PublicKey, string, string, time.Time) (Token, error) {
	return Token{}, errors.New("durable approval consumption requires Linux")
}
