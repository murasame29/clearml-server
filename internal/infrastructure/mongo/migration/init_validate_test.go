package migration

import "testing"

func TestValidateCredentials(t *testing.T) {
	good := "0123456789abcdef0123456789abcdef"
	cases := map[string]struct {
		c       Credential
		wantErr bool
	}{
		"empty is allowed": {Credential{Name: "a"}, false},
		"fresh":            {Credential{Name: "a", Key: "k1", Secret: good}, false},
		"missing secret":   {Credential{Name: "a", Key: "k1"}, true},
		"short secret":     {Credential{Name: "a", Key: "k1", Secret: "s"}, true},
		"shipped key":      {Credential{Name: "a", Key: "EYVQ385RW7Y2QQUH88CZ7DWIQ1WUHP", Secret: good}, true},
		"shipped secret":   {Credential{Name: "a", Key: "k1", Secret: "tuBXcGQBECsEhcNiK2kiWi750z9r8Z85XrQ9V0c24huTuCb2xf2X1nKG"}, true},
	}
	for name, tc := range cases {
		if err := validateCredentials([]Credential{tc.c}); (err != nil) != tc.wantErr {
			t.Errorf("%s: err=%v wantErr=%v", name, err, tc.wantErr)
		}
	}
}
