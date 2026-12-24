// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasets

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Limits bound the data sets (docs/explanation/data-sets.md, "Limits").
type Limits struct{ PerChannel, Rows, WritesPerMinute int }

// DefaultLimits are a policy's until an admin sets one.
var DefaultLimits = Limits{PerChannel: 50, Rows: 10_000, WritesPerMinute: 60}

// DefaultCeilings are the operator's (DATASETS_MAX_*) unless the
// configuration sets others.
var DefaultCeilings = Limits{PerChannel: 500, Rows: 100_000, WritesPerMinute: 600}

type limitField struct {
	name string
	of   func(*Limits) *int
}

var limitFields = []limitField{
	{"perChannel", func(l *Limits) *int { return &l.PerChannel }},
	{"rows", func(l *Limits) *int { return &l.Rows }},
	{"writesPerMinute", func(l *Limits) *int { return &l.WritesPerMinute }},
}

// Within is l with every limit held to its ceiling.
func (l Limits) Within(c Limits) Limits {
	for _, f := range limitFields {
		*f.of(&l) = min(*f.of(&l), *f.of(&c))
	}
	return l
}

// Policy is the workspace's policy for data sets.
type Policy struct {
	// Version counts the changes; 0 is the default, which no admin set.
	Version int
	Limits  Limits
	// Tools are the reading tools released for AudienceOwn, sorted.
	Tools []string
	// UpdatedBy is the admin who set it; zero for the default or once they
	// were erased.
	UpdatedBy uuid.UUID
	UpdatedAt time.Time
}

// DefaultPolicy holds until an admin sets one.
func DefaultPolicy() Policy { return Policy{Limits: DefaultLimits, Tools: []string{}} }

const maxTools = 100

// Ceilings are the operator's ceilings on every limit.
func (s *Service) Ceilings() Limits { return s.ceilings }

// Policy is the workspace's policy as stored, for admins alone.
func (s *Service) Policy(ctx context.Context) (Policy, error) {
	if _, err := admin(ctx); err != nil {
		return Policy{}, err
	}
	return s.store.Policy(ctx)
}

// SetPolicy replaces the policy at in.Version; admins alone.
func (s *Service) SetPolicy(ctx context.Context, in Policy) (Policy, error) {
	p, err := admin(ctx)
	if err != nil {
		return Policy{}, err
	}
	in.Tools = slices.Compact(slices.Sorted(slices.Values(in.Tools)))
	if len(in.Tools) > maxTools || slices.ContainsFunc(in.Tools, func(t string) bool { return !toolName.MatchString(t) }) {
		return Policy{}, fmt.Errorf("%w: tools: at most %d names", ErrInvalidInput, maxTools)
	}
	details := map[string]string{"version": strconv.Itoa(in.Version + 1), "tools": strings.Join(in.Tools, ",")}
	for _, f := range limitFields {
		v, most := *f.of(&in.Limits), *f.of(&s.ceilings)
		if v < 1 || v > most {
			return Policy{}, fmt.Errorf("%w: limits.%s: 1 to %d", ErrInvalidInput, f.name, most)
		}
		details[f.name] = strconv.Itoa(v)
	}
	from := in.Version
	in.Version, in.UpdatedBy, in.UpdatedAt = from+1, p.UserID, s.now()
	if err := s.store.SetPolicy(ctx, in, from); err != nil {
		return Policy{}, err
	}
	s.record(ctx, p, audit.DataSetPolicyUpdated, "data-set-policy", details)
	return in, nil
}

// effective is the policy with every limit held to the operator's ceiling.
func (s *Service) effective(ctx context.Context) (Policy, error) {
	p, err := s.store.Policy(ctx)
	p.Limits = p.Limits.Within(s.ceilings)
	return p, err
}

func admin(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if !p.ActsAsAdmin() {
		return identity.Principal{}, ErrForbidden
	}
	return p, nil
}
