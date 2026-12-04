package auth

import (
	"crypto/rand"
	"encoding/base64"
	"math/big"
	"strings"
)

const clientIDChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// NewClientID returns a random 30 character access key of upper case letters and digits.
func NewClientID() (string, error) {
	out := make([]byte, 30)
	max := big.NewInt(int64(len(clientIDChars)))
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = clientIDChars[n.Int64()]
	}
	return string(out), nil
}

// NewSecretKey returns a random URL-safe secret that starts with an alphanumeric character.
func NewSecretKey() (string, error) {
	var token string
	for i := 0; i < 11; i++ {
		buf := make([]byte, 50)
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		token = base64.RawURLEncoding.EncodeToString(buf)
		if !strings.HasPrefix(token, "-") && !strings.HasPrefix(token, "_") {
			break
		}
	}
	return token, nil
}
