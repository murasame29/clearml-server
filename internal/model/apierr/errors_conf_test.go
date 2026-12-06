package apierr

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	classPattern = regexp.MustCompile(`^(\d+):?\s*\{`)
	entryPattern = regexp.MustCompile(`^\s*(\d+):\s*\["[^"]+",\s*"((?:[^"\\]|\\.)*)"\]`)
)

// TestCodesMatchErrorsConf fails when codes.go drifts from apiserver/apierrors/errors.conf.
func TestCodesMatchErrorsConf(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "apiserver", "apierrors", "errors.conf"))
	if err != nil {
		t.Skipf("errors.conf is not available: %v", err)
	}
	defined := map[[2]int]string{}
	code := 0
	for line := range strings.SplitSeq(string(raw), "\n") {
		line, _, _ = strings.Cut(line, "#")
		if m := classPattern.FindStringSubmatch(line); m != nil {
			code, _ = strconv.Atoi(m[1])
			continue
		}
		if m := entryPattern.FindStringSubmatch(line); m != nil && code != 0 {
			sub, _ := strconv.Atoi(m[1])
			defined[[2]int{code, sub}] = m[2]
		}
	}
	if len(defined) == 0 {
		t.Fatal("no error definitions parsed from errors.conf")
	}
	have := map[[2]int]string{}
	for _, d := range allDefs {
		have[[2]int{d.Code, d.Subcode}] = d.Msg
	}
	for key, msg := range defined {
		if have[key] != msg {
			t.Errorf("%d/%d: codes.go has %q, errors.conf has %q (run go generate ./internal/model/apierr)", key[0], key[1], have[key], msg)
		}
	}
	if len(have) != len(defined) {
		t.Errorf("codes.go defines %d errors, errors.conf %d", len(have), len(defined))
	}
}
