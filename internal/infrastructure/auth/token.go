package auth

import (
	"time"

	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
)

type Token = contract.Token

var (
	ErrTokenSignature = contract.ErrTokenSignature
	ErrTokenExpired   = contract.ErrTokenExpired
	ErrTokenNotYet    = contract.ErrTokenNotYet
	ErrTokenFormat    = contract.ErrTokenFormat
)

func DecodeToken(encoded, secret string, now time.Time) (*Token, error) {
	return contract.DecodeToken(encoded, secret, now)
}

func DecodeTokenUnverified(encoded string) (*Token, error) {
	return contract.DecodeTokenUnverified(encoded)
}

func NewSessionID() (string, error) {
	return contract.NewSessionID()
}
