// Package migration ports apiserver/mongo/initialize and apiserver/mongo/migrations.
package migration

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Version is a dotted numeric server version such as 1.9.0.
type Version [3]int

func ParseVersion(s string) (Version, error) {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) == 0 || len(parts) > 3 {
		return Version{}, fmt.Errorf("invalid version %q", s)
	}
	var v Version
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return Version{}, fmt.Errorf("invalid version %q", s)
		}
		v[i] = n
	}
	return v, nil
}

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// Compare returns -1, 0 or 1.
func (v Version) Compare(o Version) int {
	for i := range v {
		switch {
		case v[i] < o[i]:
			return -1
		case v[i] > o[i]:
			return 1
		}
	}
	return 0
}

// Migration is the set of upgrade steps introduced by one server version.
// Auth steps run before backend steps, as in the Python runner.
type Migration struct {
	Version string
	Auth    func(ctx context.Context, db Database) error
	Backend func(ctx context.Context, db Database, auth Database) error
}

// State gives the runner access to the recorded versions and the emptiness of the databases.
type State interface {
	IsEmpty(ctx context.Context) (bool, error)
	LastVersion(ctx context.Context) (Version, error)
	Record(ctx context.Context, v Version, at time.Time) error
}

// Runner applies migrations newer than the last recorded version in ascending order.
type Runner struct {
	State      State
	Auth       Database
	Backend    Database
	Migrations []Migration
	Logger     *slog.Logger
	Now        func() time.Time
}

// Run applies pending migrations. On a failure it stops without recording the failed version.
func (r *Runner) Run(ctx context.Context) error {
	r.Logger.Info("started mongodb migrations")
	empty, err := r.State.IsEmpty(ctx)
	if err != nil {
		return err
	}
	last, err := r.State.LastVersion(ctx)
	if err != nil {
		return err
	}

	type entry struct {
		v Version
		m Migration
	}
	var pending []entry
	for _, m := range r.Migrations {
		v, err := ParseVersion(m.Version)
		if err != nil {
			return fmt.Errorf("parse migration version: %w", err)
		}
		if v.Compare(last) > 0 {
			pending = append(pending, entry{v, m})
		}
	}
	sort.SliceStable(pending, func(i, j int) bool { return pending[i].v.Compare(pending[j].v) < 0 })

	for _, e := range pending {
		if empty {
			r.Logger.Info("skipping migration (empty databases)", "version", e.v.String())
		} else {
			if e.m.Auth != nil {
				r.Logger.Info("applying migration", "version", e.v.String(), "db", "auth")
				if err := e.m.Auth(ctx, r.Auth); err != nil {
					return fmt.Errorf("migration %s (auth) failed, restore a backup: %w", e.v, err)
				}
			}
			if e.m.Backend != nil {
				r.Logger.Info("applying migration", "version", e.v.String(), "db", "backend")
				if err := e.m.Backend(ctx, r.Backend, r.Auth); err != nil {
					return fmt.Errorf("migration %s (backend) failed, restore a backup: %w", e.v, err)
				}
			}
		}
		now := time.Now().UTC()
		if r.Now != nil {
			now = r.Now()
		}
		if err := r.State.Record(ctx, e.v, now); err != nil {
			return err
		}
	}
	r.Logger.Info("finished mongodb migrations")
	return nil
}
