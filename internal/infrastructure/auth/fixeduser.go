package auth

import (
	contract "github.com/clearml/clearml-server/internal/application/auth/contract"
)

type FixedUser = contract.FixedUser

func NewFixedUser(username, password, name, company string, guest bool) FixedUser {
	return contract.NewFixedUser(username, password, name, company, guest)
}

func CompareSecretHash(secret, hashed string) bool {
	return contract.CompareSecretHash(secret, hashed)
}

func HashSecret(secret string) (string, error) {
	return contract.HashSecret(secret)
}
