// Package archtest checks the layer rules of docs/architecture/dependency-direction.md.
package archtest

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/clearml/clearml-server"

// driverPrefixes are the external technologies that only infrastructure may import.
var driverPrefixes = []string{
	"go.mongodb.org/",
	"github.com/elastic/",
	"github.com/aws/",
	"github.com/Azure/",
	"cloud.google.com/",
	"google.golang.org/",
}

// testImportAllowlist lists test files that exercise application code against the real infrastructure.
var testImportAllowlist = map[string][]string{
	module + "/internal/application/auth": {module + "/internal/infrastructure/auth"},
	module + "/internal/application/user": {module + "/internal/infrastructure/auth"},
	// The identity tests run the real auth service on the in-memory auth stores.
	module + "/internal/application/identity": {module + "/internal/infrastructure/auth"},
}

type pkg struct {
	ImportPath   string
	Standard     bool
	Imports      []string
	Deps         []string
	TestImports  []string
	XTestImports []string
}

func listPackages(t *testing.T, deps bool, patterns ...string) []pkg {
	t.Helper()
	args := []string{"list", "-json"}
	if deps {
		args = append(args, "-deps")
	}
	args = append(args, patterns...)
	cmd := exec.CommandContext(t.Context(), "go", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	var pkgs []pkg
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p pkg
		if err := dec.Decode(&p); err != nil {
			t.Fatalf("decode go list output: %v", err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

func hasPrefix(path string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

func moduleInternal(name string) string { return module + "/internal/" + name }

// forbidden returns the imports of p (transitively, via its dependency list) that the layer must not reach.
func forbidden(dep string, extra []string) bool {
	return hasPrefix(dep, driverPrefixes) || hasPrefix(dep, extra)
}

func TestLayerDependencies(t *testing.T) {
	infraAndConfig := []string{
		moduleInternal("infrastructure"), moduleInternal("config"), moduleInternal("container"),
	}
	layers := []struct {
		name     string
		patterns []string
		extra    []string
		// onlyStd forbids every non-standard dependency outside the layer itself.
		onlyStd bool
	}{
		{"model", []string{module + "/internal/model/..."}, infraAndConfig, true},
		{"application", []string{module + "/internal/application/..."}, infraAndConfig, false},
	}
	for _, layer := range layers {
		t.Run(layer.name, func(t *testing.T) {
			prefix := moduleInternal(layer.name)
			for _, p := range listPackages(t, true, layer.patterns...) {
				if !strings.HasPrefix(p.ImportPath, prefix) {
					continue
				}
				for _, dep := range p.Deps {
					switch {
					case forbidden(dep, layer.extra):
						t.Errorf("%s imports %s (forbidden for the %s layer)", p.ImportPath, dep, layer.name)
					case layer.onlyStd && !isStandard(dep) && !strings.HasPrefix(dep, prefix):
						t.Errorf("%s depends on %s; internal/model may use only the standard library", p.ImportPath, dep)
					}
				}
			}
		})
	}
}

func isStandard(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

func TestApplicationTestsDoNotImportDrivers(t *testing.T) {
	infra := []string{moduleInternal("infrastructure"), moduleInternal("config"), moduleInternal("container")}
	for _, p := range listPackages(t, false, module+"/internal/model/...", module+"/internal/application/...") {
		for _, imp := range append(append([]string{}, p.TestImports...), p.XTestImports...) {
			if !forbidden(imp, infra) {
				continue
			}
			if !slices.Contains(testImportAllowlist[p.ImportPath], imp) {
				t.Errorf("tests of %s import %s", p.ImportPath, imp)
			}
		}
	}
}

func TestInfrastructureDoesNotImportContainer(t *testing.T) {
	for _, p := range listPackages(t, true, module+"/internal/infrastructure/...") {
		if !strings.HasPrefix(p.ImportPath, moduleInternal("infrastructure")) {
			continue
		}
		for _, dep := range p.Deps {
			if dep == moduleInternal("container") {
				t.Errorf("%s imports the composition root", p.ImportPath)
			}
		}
	}
}
