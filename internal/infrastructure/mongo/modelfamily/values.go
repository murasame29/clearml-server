package modelfamily

import (
	"math"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// normalizeIn converts decoded JSON values into BSON-friendly ones (integral floats become int64).
func normalizeIn(v any) any {
	switch t := v.(type) {
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1e15 {
			return int64(t)
		}
		return t
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalizeIn(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalizeIn(val)
		}
		return out
	}
	return v
}

// FormatTime renders a time the way ClearML's JSON encoder renders UTC datetimes.
func FormatTime(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond() == 0 {
		return t.Format("2006-01-02T15:04:05") + "+00:00"
	}
	return t.Format("2006-01-02T15:04:05.000000") + "+00:00"
}

// normalizeOut converts BSON values into JSON-friendly Go values.
func normalizeOut(v any) any {
	switch t := v.(type) {
	case bson.DateTime:
		return FormatTime(t.Time())
	case time.Time:
		return FormatTime(t)
	case bson.ObjectID:
		return t.Hex()
	case bson.D:
		out := make(map[string]any, len(t))
		for _, e := range t {
			out[e.Key] = normalizeOut(e.Value)
		}
		return out
	case bson.M:
		return normalizeOut(map[string]any(t))
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalizeOut(val)
		}
		return out
	case bson.A:
		return normalizeOut([]any(t))
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalizeOut(val)
		}
		return out
	case int32:
		return int64(t)
	}
	return v
}

// toDoc converts a raw document into an API doc: "_id" becomes "id", private keys are dropped.
func toDoc(raw bson.M) Doc {
	out := Doc{}
	for k, v := range raw {
		if k == "_id" {
			out["id"] = normalizeOut(v)
			continue
		}
		if strings.HasPrefix(k, "_") {
			continue
		}
		out[k] = normalizeOut(v)
	}
	return out
}

// toRaw converts an API doc into a document to store ("id" becomes "_id").
func toRaw(doc Doc) bson.M {
	out := bson.M{}
	for k, v := range doc {
		if k == "id" {
			out["_id"] = v
			continue
		}
		out[k] = toBSONValue(v)
	}
	return out
}

func toBSONValue(v any) any {
	switch t := v.(type) {
	case time.Time:
		return bson.NewDateTimeFromTime(t.UTC())
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = toBSONValue(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = toBSONValue(val)
		}
		return out
	}
	return normalizeIn(v)
}

// ParseTime parses the datetime formats accepted in request filters and fields.
func ParseTime(s string) (time.Time, error) { return parseTime(s) }
