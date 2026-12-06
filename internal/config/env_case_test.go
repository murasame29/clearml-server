package config

import (
	"maps"
	"os"
	"testing"
)

func TestNormalizeEnvOverrides(t *testing.T) {
	tests := []struct {
		name    string
		environ []string
		want    map[string]string
	}{
		{
			name:    "大文字のパスを小文字にする",
			environ: []string{"CLEARML__SECURE__CREDENTIALS__APISERVER__USER_SECRET=s1", "PATH=/bin"},
			want:    map[string]string{"CLEARML__secure__credentials__apiserver__user_secret": "s1"},
		},
		{
			name: "同じパスはソート順で後のキーが勝つ",
			environ: []string{
				"CLEARML__secure__credentials__apiserver__user_secret=lower",
				"CLEARML__SECURE__CREDENTIALS__APISERVER__USER_SECRET=upper",
			},
			want: map[string]string{"CLEARML__secure__credentials__apiserver__user_secret": "lower"},
		},
		{
			name:    "接頭辞の大文字小文字は区別する",
			environ: []string{"clearml__secure__x=1", "CLEARML_MONGODB_BACKEND_URI=mongodb://m"},
			want:    map[string]string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeEnvOverrides(tt.environ); !maps.Equal(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestApplyEnvOverrideCaseSetsLowercaseNames(t *testing.T) {
	const lower = "CLEARML__secure__credentials__apiserver__user_secret"
	// t.Setenv registers a cleanup that restores lower after applyEnvOverrideCase sets it.
	t.Setenv(lower, "")
	if err := os.Unsetenv(lower); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLEARML__SECURE__CREDENTIALS__APISERVER__USER_SECRET", "s1")
	if err := applyEnvOverrideCase(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv(lower); got != "s1" {
		t.Fatalf("%s = %q, want s1", lower, got)
	}
}
