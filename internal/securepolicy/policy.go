// Package securepolicy rejects weak or historically shipped secrets at startup.
package securepolicy

import "fmt"

// MinSecretLen is the minimum length of a deployment secret.
const MinSecretLen = 32

// known are values once shipped in source; they are public and must never be accepted.
var known = map[string]struct{}{
	"Rq8FW84sSqVgq7WvBB_4EzNl9y8z8IGiDXX3C345_a5AZfcwZcwCIA":              {},
	"V8gcW3EneNDcNfO7G_TSUsWe7uLozyacc9_I33o7bxUo8rCN31VLRg":              {},
	"62T8CP7HGBC6647XF9314C2VY67RJO":                                      {},
	"gaOfhDX2-bpkeI7-cwEcaMuGijxaG2UG3jbIvg4DxmVGF0LNI7rgvCb1-ne38IlBo1w": {},
	"GSQWPEKSKNKF354LC9V6BHXKTYFD5I":                                      {},
	"tuBXcGQBECsEhcNiK2kiWi750z9r8Z85XrQ9V0c24huTuCb2xf2X1nKG":            {},
	"EYVQ385RW7Y2QQUH88CZ7DWIQ1WUHP":                                      {},
	"XhkH6a6ds9JBnM_MrahYyYdO-wS2bqFSm8gl-V0UZXH26Ydd6Eyi28TeBEoSr6Z3Bes": {},
	"EGRTCO8JMSIGI6S39GTP43NFWXDQOW":                                      {},
	"LPEJbGJ6bK4tujQcmrD3i1dbMBDdwUwelVa-LG0K0FFmY9bzH_H0Sw":              {},
}

// IsKnownDefault reports whether v is a value that was shipped in source.
func IsKnownDefault(v string) bool {
	_, ok := known[v]
	return ok
}

// CheckSecret requires a non-default secret of at least MinSecretLen characters.
func CheckSecret(name, v string) error {
	if v == "" {
		return fmt.Errorf("%s is required", name)
	}
	if IsKnownDefault(v) {
		return fmt.Errorf("%s uses a publicly known default value; generate a new one", name)
	}
	if len(v) < MinSecretLen {
		return fmt.Errorf("%s must be at least %d characters", name, MinSecretLen)
	}
	return nil
}

// CheckKey rejects an access key that is a known default (empty is allowed by the caller).
func CheckKey(name, v string) error {
	if IsKnownDefault(v) {
		return fmt.Errorf("%s uses a publicly known default value; generate a new one", name)
	}
	return nil
}
