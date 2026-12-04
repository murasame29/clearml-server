package auth

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

type FixedUser struct {
	Username string
	Password string
	Name     string
	Company  string
	ID       string
	Email    string
	Role     string
	IsGuest  bool
}

func NewFixedUser(username, password, name, company string, guest bool) FixedUser {
	sum := md5.Sum([]byte(company + ":" + username))
	id := hex.EncodeToString(sum[:])
	role := RoleUser
	if guest {
		role = RoleGuest
	}
	return FixedUser{
		Username: username, Password: password, Name: name, Company: company,
		ID: id, Email: id + "@example.com", Role: role, IsGuest: guest,
	}
}

// CompareSecretHash checks a secret against a base64-encoded bcrypt hash.
func CompareSecretHash(secret, hashed string) bool {
	raw, err := base64.StdEncoding.DecodeString(hashed)
	if err != nil {
		return false
	}
	return bcrypt.CompareHashAndPassword(raw, []byte(secret)) == nil
}

// HashSecret returns a base64-encoded bcrypt hash compatible with the Python server.
func HashSecret(secret string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(secret), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash secret: %w", err)
	}
	return base64.StdEncoding.EncodeToString(h), nil
}
