package model

import "time"

// FormatTime renders a timestamp the way the Python API does (ISO 8601 with +00:00).
func FormatTime(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05") + "+00:00"
	}
	return t.Format("2006-01-02T15:04:05.000000") + "+00:00"
}

// Timestamp is a UTC time that marshals like the Python API and prints like str(datetime).
type Timestamp time.Time

func (t Timestamp) MarshalJSON() ([]byte, error) {
	return []byte(`"` + FormatTime(time.Time(t)) + `"`), nil
}

// PyString renders the value the way Python's str(datetime) does.
func (t Timestamp) PyString() string {
	u := time.Time(t).UTC()
	if u.Nanosecond()/1000 == 0 {
		return u.Format("2006-01-02 15:04:05")
	}
	return u.Format("2006-01-02 15:04:05.000000")
}
