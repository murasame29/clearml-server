package apierr

import (
	"errors"
	"testing"
)

type codedErr struct{}

func (codedErr) Error() string { return "coded" }
func (codedErr) APICode() (int, int, string, map[string]any) {
	return 400, 101, "invalid task id", map[string]any{"id": "t"}
}

func TestNewFormatsMessageLikePython(t *testing.T) {
	tests := []struct {
		name    string
		err     *Error
		msg     string
		code    int
		subcode int
	}{
		{"plain", InvalidWorkerID.New(""), "invalid worker id", 400, 1001},
		{"extra", WorkerRegistrationFailed.New("invalid timeout", "timeout", -1, "worker", "w1"), "worker registration failed (invalid timeout): timeout=-1, worker=w1", 400, 1002},
		{"collection", InvalidQueueID.New("", "ids", []string{"a", "b"}), "invalid queue id: ids=(a, b)", 400, 701},
		{"none value", NoContainersForURL.New("", "url", nil), "no container instances found for service url: url=None", 400, 1052},
		{"bool value", ValidationError.New("x", "flag", true), "validation error (x): flag=True", 400, 12},
		{"server", DataError.New("failed", "err", "boom"), "general data error (failed): err=boom", 500, 100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.err.Msg != tt.msg || tt.err.Code != tt.code || tt.err.Subcode != tt.subcode {
				t.Fatalf("got (%d,%d,%q), want (%d,%d,%q)", tt.err.Code, tt.err.Subcode, tt.err.Msg, tt.code, tt.subcode, tt.msg)
			}
		})
	}
}

func TestErrorDataKeepsKwargs(t *testing.T) {
	err := InvalidUserID.New("", "id", "u1", "company", "c1")
	if err.Data["id"] != "u1" || err.Data["company"] != "c1" {
		t.Fatalf("unexpected data %v", err.Data)
	}
}

func TestRespond(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		code    int
		subcode int
	}{
		{"api error", CannotRemoveAllRuns.New("", "project", "p"), 400, 160},
		{"wrapped", errors.Join(errors.New("ctx"), InvalidTaskID.New("")), 400, 101},
		{"coded", codedErr{}, 400, 101},
		{"unknown", errors.New("boom"), 500, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := Respond(tt.err)
			if resp.Code != tt.code || resp.Subcode != tt.subcode {
				t.Fatalf("got (%d,%d), want (%d,%d)", resp.Code, resp.Subcode, tt.code, tt.subcode)
			}
		})
	}
}

func TestDefTable(t *testing.T) {
	if got := InvalidCredentials.New(""); got.Code != 401 || got.Subcode != 22 || got.Msg != "unauthorized (invalid credentials)" {
		t.Fatalf("InvalidCredentials = %+v", got)
	}
	if !InvalidTaskID.Is(errors.Join(errors.New("ctx"), InvalidTaskID.New(""))) {
		t.Fatal("Is must see through wrapping")
	}
	if InvalidTaskID.Is(InvalidModelID.New("")) {
		t.Fatal("Is must compare code and subcode")
	}
	if got := ExpectedUniqueData.WithMessage("Project with the same name already exists", "", "name", "x"); got.Msg != "Project with the same name already exists: name=x" || got.Subcode != 801 {
		t.Fatalf("WithMessage = %+v", got)
	}
}
