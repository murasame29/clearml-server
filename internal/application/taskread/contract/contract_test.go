package contract

import (
	"encoding/json"
	"errors"
	"github.com/clearml/clearml-server/internal/model/apierr"
	"reflect"
	"testing"
	"time"
)

func TestNewErrorMessageAndData(t *testing.T) {
	tests := []struct {
		name string
		err  *Error
		msg  string
		data map[string]any
	}{
		{"default only", apierr.ValidationError.New(""), "validation error", map[string]any{}},
		{"extra", ValidationError("bad"), "validation error (bad)", map[string]any{}},
		{"list kwarg", InvalidTaskID([]string{"a", "b"}), "invalid task id: ids=(a, b)", map[string]any{"ids": []string{"a", "b"}}},
		{"extra and kwargs", FieldsValueError("oops", KV{"field", "tags"}, KV{"value", 5}), "invalid value for fields (oops): field=tags, value=5",
			map[string]any{"field": "tags", "value": 5}},
		{"bool kwarg", apierr.New(400, 1, "x", "", "flag", true), "x: flag=True", map[string]any{"flag": true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err.Msg != tc.msg || !reflect.DeepEqual(tc.err.Data, tc.data) {
				t.Fatalf("got %q %v, want %q %v", tc.err.Msg, tc.err.Data, tc.msg, tc.data)
			}
			var target *Error
			if !errors.As(error(tc.err), &target) || target.Error() != tc.msg {
				t.Fatalf("Error() must return the message")
			}
		})
	}
}

func TestErrorCodes(t *testing.T) {
	for _, tc := range []struct {
		err           *Error
		code, subcode int
	}{
		{InvalidTaskID(nil), 400, 101},
		{ValidationError(""), 400, 12},
		{MissingRequiredFields([]string{"id"}), 400, 11},
		{InvalidFields(""), 400, 14},
		{FieldsValueError(""), 400, 16},
		{InvalidRegexError(""), 400, 21},
		{InternalError(""), 500, 1},
	} {
		if tc.err.Code != tc.code || tc.err.Subcode != tc.subcode {
			t.Errorf("%q: got %d/%d, want %d/%d", tc.err.Msg, tc.err.Code, tc.err.Subcode, tc.code, tc.subcode)
		}
	}
}

func TestJSONTime(t *testing.T) {
	for _, tc := range []struct {
		in   time.Time
		want string
	}{
		{time.Date(2021, 3, 4, 5, 6, 7, 0, time.UTC), `"2021-03-04T05:06:07+00:00"`},
		{time.Date(2021, 3, 4, 5, 6, 7, 512000000, time.UTC), `"2021-03-04T05:06:07.512000+00:00"`},
		{time.Date(2021, 3, 4, 7, 6, 7, 0, time.FixedZone("x", 7200)), `"2021-03-04T05:06:07+00:00"`},
	} {
		got, err := json.Marshal(map[string]any{"t": JSONTime(tc.in)})
		if err != nil || string(got) != `{"t":`+tc.want+`}` {
			t.Errorf("marshal %v = %s, %v; want %s", tc.in, got, err, tc.want)
		}
	}
}
