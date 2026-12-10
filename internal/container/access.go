package container

import (
	"context"
	"fmt"
	"time"

	"github.com/clearml/clearml-server/internal/application/access"
	"github.com/clearml/clearml-server/internal/infrastructure/clock"
	accessmongo "github.com/clearml/clearml-server/internal/infrastructure/mongo/access"
	"github.com/clearml/clearml-server/internal/model"
)

// AccessStack is the RBAC wiring. Policy is access.Disabled, and Engine and Service are nil, unless rbac.enabled is set.
type AccessStack struct {
	Policy  access.Policy
	Engine  *access.Engine
	Service *access.Service
	// Guard checks the entry of each endpoint; nil when RBAC is off.
	Guard *access.Guard
}

func newAccessStack(deps Dependencies) (*AccessStack, error) {
	cfg := deps.Config.APIServer.RBAC
	if !cfg.Enabled {
		return &AccessStack{Policy: access.Disabled{}}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := accessmongo.EnsureIndexes(ctx, deps.Backend); err != nil {
		return nil, fmt.Errorf("ensure access indexes: %w", err)
	}
	now := clock.NowFunc(deps.Now)
	grants := accessmongo.NewGrants(deps.Backend, now)
	projects := accessmongo.NewProjects(deps.Backend)
	groups := accessmongo.NewGroups(deps.Auth)
	engine := &access.Engine{
		Grants: grants, Projects: projects, Groups: groups, TTL: time.Duration(cfg.CacheSec) * time.Second,
		MaxDenied: cfg.MaxDeniedProjects, Logger: deps.Logger, Now: deps.Now,
	}
	service := &access.Service{
		Engine: engine, Grants: grants, Projects: projects, Groups: groups, Logger: deps.Logger, Now: deps.Now,
	}
	guard := &access.Guard{
		Policy: engine, Resolver: accessmongo.NewEntities(deps.Backend), Reshaper: engine,
		TTL: time.Duration(cfg.CacheSec) * time.Second, Now: deps.Now,
	}
	return &AccessStack{Policy: engine, Engine: engine, Service: service, Guard: guard}, nil
}

// newAccessRegistration registers access_rules.* and user_groups.* only when RBAC is enabled.
func newAccessRegistration(deps Dependencies) model.Registration {
	return model.Registration{Register: func(registry model.Registry) error {
		if deps.Access == nil || deps.Access.Service == nil {
			return nil
		}
		return deps.Access.Service.Register(registry)
	}}
}

// accessPolicy returns the RBAC policy, or access.Disabled when the stack is absent (tests build Dependencies by hand).
func accessPolicy(deps Dependencies) access.Policy {
	if deps.Access == nil || deps.Access.Policy == nil {
		return access.Disabled{}
	}
	return deps.Access.Policy
}
