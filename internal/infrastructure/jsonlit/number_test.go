package jsonlit

import (
	"encoding/json"
	"testing"
)

func TestValidNumberMatchesEncodingJSON(t *testing.T) {
	for _, s := range []string{"0", "-0", "1", "-12", "01", "1.", ".5", "1.5", "1e5", "1E+5", "1e-05", "1e", "1e+", "-", "+1", "", " 1", "1 ", "0x10", "1.5.2", "9007199254740993", "-0.0e-0"} {
		want := json.Valid([]byte(s)) && s != "" && (s[0] == '-' || (s[0] >= '0' && s[0] <= '9')) && s[len(s)-1] != ' ' && s[0] != ' '
		if got := ValidNumber(s); got != want {
			t.Errorf("%q: got %v want %v", s, got, want)
		}
	}
}

func FuzzValidNumber(f *testing.F) {
	f.Add("1.5e-3")
	f.Fuzz(func(t *testing.T, s string) {
		var n json.Number
		err := json.Unmarshal([]byte(s), &n)
		isNum := err == nil && string(n) == s
		if ValidNumber(s) != isNum {
			t.Fatalf("%q: ValidNumber %v, encoding/json %v", s, ValidNumber(s), isNum)
		}
	})
}
