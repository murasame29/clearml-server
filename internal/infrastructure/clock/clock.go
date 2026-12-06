// Package clock supplies the time source repositories use to stamp created, last_update and last_change.
package clock

import "time"

// NowFunc returns the current time. A nil NowFunc reads the wall clock.
type NowFunc func() time.Time

// Now returns the time in UTC truncated to milliseconds, the precision Mongo stores.
func (f NowFunc) Now() time.Time {
	now := time.Now()
	if f != nil {
		now = f()
	}
	return now.UTC().Truncate(time.Millisecond)
}

// NowMicro returns the time in UTC truncated to microseconds, like Python's datetime.utcnow().
func (f NowFunc) NowMicro() time.Time {
	now := time.Now()
	if f != nil {
		now = f()
	}
	return now.UTC().Truncate(time.Microsecond)
}
