package domain

import "testing"

func TestErrorMessageAndData(t *testing.T) {
	err := InvalidTaskID("extra", A("ids", []string{"a", "b"}), A("flag", true), A("none", nil))
	want := "invalid task id (extra): ids=(a, b), flag=True, none=None"
	if err.Msg != want {
		t.Fatalf("msg = %q, want %q", err.Msg, want)
	}
	if err.Code != 400 || err.Subcode != 101 {
		t.Fatalf("codes = %d/%d", err.Code, err.Subcode)
	}
	if got := err.Data["flag"]; got != true {
		t.Fatalf("data flag = %v", got)
	}
	if err.Error() != want {
		t.Fatal("Error() must return the message")
	}
}

func TestForbiddenAndInternal(t *testing.T) {
	err := NoWritePermission("cannot modify public task(s)")
	if err.Code != 403 || err.Subcode != 21 {
		t.Fatalf("codes = %d/%d", err.Code, err.Subcode)
	}
	if got := InternalError("", A("err", "x")); got.Code != 500 || got.Msg != "internal server error: err=x" {
		t.Fatalf("internal = %d %q", got.Code, got.Msg)
	}
	if got := ValidationError("oops").WithReplacement("custom"); got.Msg != "custom" || got.Subcode != 12 {
		t.Fatalf("replacement = %+v", got)
	}
}
