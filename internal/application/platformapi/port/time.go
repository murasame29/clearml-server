// Package port holds the entities and repository interfaces shared by the platform API services.
package port

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/clearml/clearml-server/internal/model"
)

// Time marshals as ISO 8601 UTC like the Python rapidjson encoder and parses both zone-aware and naive values.
type Time struct{ time.Time }

func NewTime(t time.Time) Time { return Time{t.UTC()} }

// Stamp selects the entry timestamps a store sets to its current time while saving.
type Stamp uint8

const (
	StampRegister Stamp = 1 << iota
	StampActivity
	StampReport
)

// Has reports whether s includes every flag in f.
func (s Stamp) Has(f Stamp) bool { return s&f == f }

var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999",
}

func (t Time) MarshalJSON() ([]byte, error) {
	return json.Marshal(model.FormatTime(t.Time))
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
