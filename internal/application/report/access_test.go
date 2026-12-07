package report

import (
	"context"
	"reflect"
	"testing"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/model"
)

type denyPolicy struct {
	access.Disabled
	enabled bool
	denied  []string
}

func (p denyPolicy) Enabled() bool { return p.enabled }

func (p denyPolicy) DeniedProjects(context.Context, *model.Identity) ([]string, error) {
	return p.denied, nil
}

func TestListingsReceiveDeniedProjects(t *testing.T) {
	endpoints := map[string]func(s *Service) handlerFunc{
		"get_all_ex":    func(s *Service) handlerFunc { return s.GetAllEx },
		"get_task_data": func(s *Service) handlerFunc { return s.GetTaskData },
		"get_tags":      func(s *Service) handlerFunc { return s.GetTags },
	}
	for name, pick := range endpoints {
		t.Run(name, func(t *testing.T) {
			for _, tc := range []struct {
				name   string
				policy access.Policy
				want   []string
			}{
				{"enabled", denyPolicy{enabled: true, denied: []string{"p1", "p2"}}, []string{"p1", "p2"}},
				{"disabled policy is not called", denyPolicy{denied: []string{"p1"}}, nil},
				{"nil policy", nil, nil},
			} {
				repo := &fakeRepo{denied: []string{"unset"}}
				s := &Service{Repo: repo, Access: tc.policy}
				if resp := call(t, s, pick(s), map[string]any{}); resp.Code != 200 {
					t.Fatalf("%s: %d %q", tc.name, resp.Code, resp.Message)
				}
				if !reflect.DeepEqual(repo.denied, tc.want) {
					t.Fatalf("%s: denied = %v, want %v", tc.name, repo.denied, tc.want)
				}
			}
		})
	}
}
