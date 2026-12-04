// Package port holds the entities and repository interfaces shared by the platform API services.
package port

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Time marshals as ISO 8601 UTC like the Python rapidjson encoder and parses both zone-aware and naive values.
type Time struct{ time.Time }

func NewTime(t time.Time) Time { return Time{t.UTC()} }

var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999",
}

func (t Time) MarshalJSON() ([]byte, error) {
	u := t.UTC()
	layout := "2006-01-02T15:04:05Z"
	if u.Nanosecond()/1000 != 0 {
		layout = "2006-01-02T15:04:05.000000Z"
	}
	return json.Marshal(u.Format(layout))
}

func (t *Time) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("parse time: %w", err)
	}
	raw = strings.TrimSpace(raw)
	for _, layout := range timeLayouts {
		if parsed, err := time.Parse(layout, raw); err == nil {
			t.Time = parsed.UTC()
			return nil
		}
	}
	return fmt.Errorf("parse time: unsupported format %q", raw)
}

// FlexString accepts a JSON string or number and keeps it as a string.
type FlexString string

func (s *FlexString) UnmarshalJSON(data []byte) error {
	var number json.Number
	if err := json.Unmarshal(data, &number); err == nil {
		*s = FlexString(number.String())
		return nil
	}
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("expected string or number: %w", err)
	}
	*s = FlexString(raw)
	return nil
}
