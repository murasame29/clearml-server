// Package project implements the projects.* API endpoints.
package project

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/application/project/domain"
	"github.com/clearml/clearml-server/internal/model"
)

const defaultMaxDepth = 10

// Service holds the projects business logic on top of a repository.
type Service struct {
	repo      domain.Repository
	cleaner   domain.ContentCleaner
	scheduler domain.URLScheduler
	kv        KV
	state     StateStore
	nowFn     func() time.Time
	newID     func() string
	maxDepth  int
	access    access.Policy
}

// Option customizes a Service.
type Option func(*Service)

// WithClock overrides the time source.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.nowFn = now } }

// WithIDGenerator overrides the project id generator.
func WithIDGenerator(f func() string) Option { return func(s *Service) { s.newID = f } }

// WithKV sets the cache used for tags and parameter values.
func WithKV(kv KV) Option { return func(s *Service) { s.kv = kv } }

// WithStateStore sets the store of the scroll states.
func WithStateStore(st StateStore) Option { return func(s *Service) { s.state = st } }

// WithCleaner sets the cleaner of event data removed with project contents.
func WithCleaner(c domain.ContentCleaner) Option { return func(s *Service) { s.cleaner = c } }

// WithURLScheduler sets the scheduler for external artifact deletion.
func WithURLScheduler(scheduler domain.URLScheduler) Option {
	return func(s *Service) { s.scheduler = scheduler }
}

// WithMaxDepth sets the maximum sub project depth.
func WithMaxDepth(n int) Option { return func(s *Service) { s.maxDepth = n } }

// NewService creates a service; repo may be nil, in which case every handler fails at call time.
func NewService(repo domain.Repository, opts ...Option) *Service {
	s := &Service{
		repo:     repo,
		kv:       noKV{},
		state:    noState{},
		nowFn:    time.Now,
		maxDepth: defaultMaxDepth,
		newID: func() string {
			return hexID()
		},
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// hexID returns a random uuid4 formatted without dashes.
func hexID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return hex.EncodeToString(b[:])
}

func (s *Service) now() time.Time { return s.nowFn() }

var errNoRepository = errors.New("projects repository is not configured")

// handler is an endpoint implementation returning response data or an error.
type handler func(ctx context.Context, req *model.Request) (any, error)

func (s *Service) wrap(h handler) model.Handler {
	return func(ctx context.Context, req *model.Request) *model.Response {
		if s.repo == nil {
			return toResponse(errNoRepository)
		}
		if req.Identity == nil {
			return toResponse(errors.New("missing identity"))
		}
		data, err := h(ctx, req)
		if err != nil {
			return toResponse(err)
		}
		return model.OK(data)
	}
}
