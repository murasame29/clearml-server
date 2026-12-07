package container

import (
	"strings"
	"testing"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/application/registry"
)

func accessEndpoints(t *testing.T, deps Dependencies) []string {
	t.Helper()
	reg := registry.New()
	if err := newAccessRegistration(deps).Register(reg); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range reg.List() {
		names = append(names, e.Name)
	}
	return names
}

func TestAccessEndpointsAreRegisteredOnlyWhenEnabled(t *testing.T) {
	t.Parallel()
	if got := accessEndpoints(t, Dependencies{}); len(got) != 0 {
		t.Errorf("nil stack registered %v", got)
	}
	disabled, err := newAccessStack(Dependencies{})
	if err != nil {
		t.Fatal(err)
	}
	if disabled.Policy.Enabled() || disabled.Engine != nil || disabled.Service != nil {
		t.Fatalf("disabled stack = %+v", disabled)
	}
	if got := accessEndpoints(t, Dependencies{Access: disabled}); len(got) != 0 {
		t.Errorf("disabled stack registered %v", got)
	}
	enabled := &AccessStack{Policy: &access.Engine{}, Service: &access.Service{}}
	got := accessEndpoints(t, Dependencies{Access: enabled})
	if len(got) != 6 {
		t.Fatalf("enabled stack registered %v", got)
	}
	for _, n := range got {
		if !strings.HasPrefix(n, "access_rules.") && !strings.HasPrefix(n, "user_groups.") {
			t.Errorf("unexpected endpoint %s", n)
		}
	}
}
