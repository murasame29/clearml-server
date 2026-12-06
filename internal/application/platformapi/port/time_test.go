package port

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTimeMarshal(t *testing.T) {
	tests := []struct {
		name string
		in   time.Time
		want string
	}{
		{"whole seconds", time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC), `"2024-01-02T03:04:05+00:00"`},
		{"microseconds", time.Date(2024, 1, 2, 3, 4, 5, 123456000, time.UTC), `"2024-01-02T03:04:05.123456+00:00"`},
		{"converted to utc", time.Date(2024, 1, 2, 12, 0, 0, 0, time.FixedZone("x", 9*3600)), `"2024-01-02T03:00:00+00:00"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(NewTime(tt.in))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestTimeUnmarshalAcceptsPythonFormats(t *testing.T) {
	want := time.Date(2024, 1, 2, 3, 4, 5, 123456000, time.UTC)
	for _, in := range []string{
		`"2024-01-02T03:04:05.123456Z"`, `"2024-01-02T03:04:05.123456+00:00"`, `"2024-01-02T03:04:05.123456"`,
		`"2024-01-02 03:04:05.123456"`,
	} {
		var got Time
		if err := json.Unmarshal([]byte(in), &got); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if !got.Equal(want) {
			t.Fatalf("%s: got %v, want %v", in, got.Time, want)
		}
	}
	var bad Time
	if err := json.Unmarshal([]byte(`"yesterday"`), &bad); err == nil {
		t.Fatal("expected an error for an unsupported format")
	}
}

func TestFlexString(t *testing.T) {
	var data struct {
		Size *FlexString `json:"size"`
	}
	for in, want := range map[string]string{`{"size": 12}`: "12", `{"size": "[1, 3]"}`: "[1, 3]", `{"size": "7"}`: "7"} {
		data.Size = nil
		if err := json.Unmarshal([]byte(in), &data); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if data.Size == nil || string(*data.Size) != want {
			t.Fatalf("%s: got %v, want %q", in, data.Size, want)
		}
	}
}
