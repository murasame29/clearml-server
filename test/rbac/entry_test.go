//go:build integration

// Package rbac checks the RBAC entry decisions of docs/auth/rbac.md §3.2 against a running stack with rbac.enabled.
// Set RBAC_API_URL, RBAC_ACCESS_KEY, RBAC_SECRET_KEY (the webserver credential) and RBAC_SCIM_TOKEN; the stack of
// test/sso/compose.yaml with CLEARML__apiserver__rbac__enabled=true and SCIM_ENABLED=true provides all of them.
package rbac

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

const company = "d1bd92a3b039400cbafc60a7a5b1e52b"

type stack struct {
	t          *testing.T
	api, scimT string
	admin      string
}

type result struct {
	Code    int
	Subcode int
	Data    map[string]any
}

func env(t *testing.T, key string) string {
	t.Helper()
	v := os.Getenv(key)
	if v == "" {
		t.Skipf("set %s to run the RBAC entry test", key)
	}
	return strings.TrimRight(v, "/")
}

func (s *stack) call(auth, endpoint string, body map[string]any) result {
	s.t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, s.api+"/"+endpoint, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", auth)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	var env struct {
		Meta struct {
			Code    int `json:"result_code"`
			Subcode int `json:"result_subcode"`
		} `json:"meta"`
		Data map[string]any `json:"data"`
	}
	b, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(b, &env)
	return result{Code: env.Meta.Code, Subcode: env.Meta.Subcode, Data: env.Data}
}

func (s *stack) must(auth, endpoint string, body map[string]any) map[string]any {
	s.t.Helper()
	r := s.call(auth, endpoint, body)
	if r.Code != 200 {
		s.t.Fatalf("%s: %d/%d %v", endpoint, r.Code, r.Subcode, r.Data)
	}
	return r.Data
}

func (s *stack) scim(method, path string, body map[string]any) map[string]any {
	s.t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, s.api+"/scim/v2"+path, bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+s.scimT)
	req.Header.Set("Content-Type", "application/scim+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		s.t.Fatalf("scim %s %s: %d %s", method, path, resp.StatusCode, b)
	}
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

// member creates a SCIM user and returns its bearer token.
func (s *stack) member(name string) (id, auth string) {
	s.t.Helper()
	u := s.scim(http.MethodPost, "/Users", map[string]any{
		"schemas":  []string{"urn:ietf:params:scim:schemas:core:2.0:User"},
		"userName": name + "@example.test", "active": true,
		"emails": []map[string]any{{"value": name + "@example.test", "primary": true}},
	})
	id, _ = u["id"].(string)
	raw, _ := json.Marshal(map[string]any{})
	req, _ := http.NewRequest(http.MethodPost, s.api+"/auth.login", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", s.admin)
	req.Header.Set("X-Clearml-Impersonate-As", id)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	var result struct {
		Meta struct {
			Code int `json:"result_code"`
		} `json:"meta"`
		Data map[string]any `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || result.Meta.Code != 200 {
		s.t.Fatalf("impersonated auth.login: HTTP %d, code %d, err %v", resp.StatusCode, result.Meta.Code, err)
	}
	return id, "Bearer " + result.Data["token"].(string)
}

func (s *stack) group(name string, members ...string) {
	s.t.Helper()
	items := make([]map[string]any, 0, len(members))
	for _, m := range members {
		items = append(items, map[string]any{"value": m})
	}
	s.scim(http.MethodPost, "/Groups", map[string]any{
		"schemas":     []string{"urn:ietf:params:scim:schemas:core:2.0:Group"},
		"displayName": name, "members": items,
	})
}

func (s *stack) project(name, parent string) string {
	s.t.Helper()
	body := map[string]any{"name": name}
	if parent != "" {
		body["parent"] = parent
	}
	return s.must(s.admin, "projects.create", body)["id"].(string)
}

func (s *stack) task(name, project string) string {
	s.t.Helper()
	body := map[string]any{"name": name, "type": "training"}
	if project != "" {
		body["project"] = project
	}
	return s.must(s.admin, "tasks.create", body)["id"].(string)
}

func want(t *testing.T, label string, r result, code, subcode int) {
	t.Helper()
	if r.Code != code || (code != 200 && r.Subcode != subcode) {
		t.Errorf("%s: got %d/%d %v, want %d/%d", label, r.Code, r.Subcode, r.Data, code, subcode)
	}
}

func TestEntryDecisions(t *testing.T) {
	s := &stack{t: t, api: env(t, "RBAC_API_URL"), scimT: env(t, "RBAC_SCIM_TOKEN")}
	s.admin = "Basic " + base64.StdEncoding.EncodeToString([]byte(env(t, "RBAC_ACCESS_KEY")+":"+env(t, "RBAC_SECRET_KEY")))
	run := fmt.Sprint(time.Now().UnixNano())

	secret := s.project("rbac-secret-"+run, "")
	child := s.project("rbac-secret-"+run+"/child", "")
	free := s.project("rbac-free-"+run, "")
	tSecret, tChild, tFree := s.task("t-secret", secret), s.task("t-child", child), s.task("t-free", free)

	aliceID, alice := s.member("alice" + run)
	bobID, bob := s.member("bob" + run)
	_, carol := s.member("carol" + run)
	s.group("viewers-"+run, aliceID)
	s.group("editors-"+run, bobID)
	s.must(s.admin, "access_rules.create", map[string]any{"project": secret, "groups": []string{"viewers-" + run}, "level": "view"})
	s.must(s.admin, "access_rules.create", map[string]any{"project": secret, "groups": []string{"editors-" + run}, "level": "edit"})
	time.Sleep(2 * time.Second)

	t.Run("no grant means not found", func(t *testing.T) {
		want(t, "get_by_id", s.call(carol, "tasks.get_by_id", map[string]any{"task": tSecret}), 400, 101)
		want(t, "child task", s.call(carol, "tasks.get_by_id", map[string]any{"task": tChild}), 400, 101)
		want(t, "stop", s.call(carol, "tasks.stop", map[string]any{"task": tSecret}), 400, 101)
		want(t, "events", s.call(carol, "events.get_task_log", map[string]any{"task": tSecret}), 400, 101)
		want(t, "project", s.call(carol, "projects.get_by_id", map[string]any{"project": secret}), 400, 401)
		want(t, "free task", s.call(carol, "tasks.get_by_id", map[string]any{"task": tFree}), 200, 0)
	})

	t.Run("view reads but cannot write", func(t *testing.T) {
		want(t, "get_by_id", s.call(alice, "tasks.get_by_id", map[string]any{"task": tChild}), 200, 0)
		want(t, "events", s.call(alice, "events.get_task_log", map[string]any{"task": tSecret}), 200, 0)
		want(t, "edit", s.call(alice, "tasks.edit", map[string]any{"task": tSecret, "comment": "x"}), 403, 21)
		want(t, "create", s.call(alice, "tasks.create", map[string]any{"name": "n", "type": "training", "project": secret}), 403, 21)
		want(t, "move out", s.call(alice, "tasks.move", map[string]any{"ids": []string{tSecret}, "project": free}), 403, 21)
	})

	t.Run("many reports failures", func(t *testing.T) {
		r := s.call(alice, "tasks.delete_many", map[string]any{"ids": []string{tSecret, tFree}})
		want(t, "delete_many", r, 200, 0)
		failed, _ := r.Data["failed"].([]any)
		if len(failed) != 1 || failed[0].(map[string]any)["id"] != tSecret {
			t.Fatalf("failed = %v", r.Data["failed"])
		}
		codes := failed[0].(map[string]any)["error"].(map[string]any)["codes"].([]any)
		if codes[0].(float64) != 403 {
			t.Fatalf("codes = %v", codes)
		}
		if succeeded, _ := r.Data["succeeded"].([]any); len(succeeded) != 1 {
			t.Fatalf("succeeded = %v", r.Data["succeeded"])
		}
	})

	t.Run("edit writes but cannot manage", func(t *testing.T) {
		want(t, "edit", s.call(bob, "tasks.edit", map[string]any{"task": tChild, "comment": "x"}), 200, 0)
		want(t, "create child", s.call(bob, "projects.create", map[string]any{"name": "rbac-secret-" + run + "/sub"}), 200, 0)
		want(t, "delete project", s.call(bob, "projects.delete", map[string]any{"project": secret}), 403, 21)
		want(t, "update project", s.call(bob, "projects.update", map[string]any{"project": secret, "description": "d"}), 403, 21)
	})

	t.Run("moves need edit on both sides", func(t *testing.T) {
		moved := s.task("t-moving", free)
		want(t, "move in", s.call(bob, "tasks.move", map[string]any{"ids": []string{moved}, "project": secret}), 200, 0)
		want(t, "alice moves out", s.call(alice, "tasks.move", map[string]any{"ids": []string{moved}, "project": free}), 403, 21)
		want(t, "carol cannot see it", s.call(carol, "tasks.get_by_id", map[string]any{"task": moved}), 400, 101)
	})

	t.Run("moving a project under a grant hides it at once", func(t *testing.T) {
		loose := s.project("rbac-loose-"+run, "")
		tLoose := s.task("t-loose", loose)
		want(t, "before", s.call(carol, "tasks.get_by_id", map[string]any{"task": tLoose}), 200, 0)
		s.must(s.admin, "projects.move", map[string]any{"project": loose, "new_location": "rbac-secret-" + run})
		want(t, "after", s.call(carol, "tasks.get_by_id", map[string]any{"task": tLoose}), 400, 101)
		want(t, "viewer sees it", s.call(alice, "tasks.get_by_id", map[string]any{"task": tLoose}), 200, 0)
	})
}

func ids(t *testing.T, data map[string]any, key string) []string {
	t.Helper()
	items, _ := data[key].([]any)
	out := make([]string, 0, len(items))
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			out = append(out, fmt.Sprint(m["id"]))
		}
	}
	return out
}

// TestListFiltering checks that lists and pages drop projects the caller cannot read (docs/auth/rbac.md §3.3).
func TestListFiltering(t *testing.T) {
	s := &stack{t: t, api: env(t, "RBAC_API_URL"), scimT: env(t, "RBAC_SCIM_TOKEN")}
	s.admin = "Basic " + base64.StdEncoding.EncodeToString([]byte(env(t, "RBAC_ACCESS_KEY")+":"+env(t, "RBAC_SECRET_KEY")))
	run := fmt.Sprint(time.Now().UnixNano())

	secret := s.project("rbac-list-secret-"+run, "")
	child := s.project("rbac-list-secret-"+run+"/child", "")
	free := s.project("rbac-list-free-"+run, "")
	tSecret, tChild, tFree := s.task("l-secret", secret), s.task("l-child", child), s.task("l-free", free)
	viewerID, viewer := s.member("lview" + run)
	_, outsider := s.member("lout" + run)
	s.group("lviewers-"+run, viewerID)
	s.must(s.admin, "access_rules.create", map[string]any{"project": secret, "groups": []string{"lviewers-" + run}, "level": "view"})
	time.Sleep(2 * time.Second)
	projects := []string{secret, child, free}

	t.Run("task list drops unreadable projects", func(t *testing.T) {
		got := ids(t, s.must(outsider, "tasks.get_all_ex", map[string]any{"project": projects, "only_fields": []string{"id"}}), "tasks")
		if len(got) != 1 || got[0] != tFree {
			t.Fatalf("outsider tasks = %v, want only %s", got, tFree)
		}
		got = ids(t, s.must(viewer, "tasks.get_all_ex", map[string]any{"project": projects, "only_fields": []string{"id"}}), "tasks")
		if len(got) != 3 {
			t.Fatalf("viewer tasks = %v, want %s, %s and %s", got, tSecret, tChild, tFree)
		}
	})

	t.Run("pages are counted after filtering", func(t *testing.T) {
		first := ids(t, s.must(outsider, "tasks.get_all_ex", map[string]any{
			"project": projects, "only_fields": []string{"id"}, "page": 0, "page_size": 1, "order_by": []string{"name"},
		}), "tasks")
		second := ids(t, s.must(outsider, "tasks.get_all_ex", map[string]any{
			"project": projects, "only_fields": []string{"id"}, "page": 1, "page_size": 1, "order_by": []string{"name"},
		}), "tasks")
		if len(first) != 1 || first[0] != tFree || len(second) != 0 {
			t.Fatalf("pages = %v then %v, want [%s] then []", first, second, tFree)
		}
	})

	t.Run("project list drops unreadable projects", func(t *testing.T) {
		got := ids(t, s.must(outsider, "projects.get_all_ex", map[string]any{"id": projects, "only_fields": []string{"id"}}), "projects")
		if len(got) != 1 || got[0] != free {
			t.Fatalf("outsider projects = %v, want only %s", got, free)
		}
		got = ids(t, s.must(viewer, "projects.get_all_ex", map[string]any{"id": projects, "only_fields": []string{"id"}}), "projects")
		if len(got) != 3 {
			t.Fatalf("viewer projects = %v, want all three", got)
		}
	})
}
