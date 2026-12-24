// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Creators is who creates documents in a conversation.
type Creators string

const (
	// CreatorsMembers is whoever may post there.
	CreatorsMembers Creators = "members"
	// CreatorsManagers are its owners and the workspace's admins.
	CreatorsManagers Creators = "managers"
)

// Limits bound the documents (docs/explanation/documents-and-polls.md,
// "Limits").
type Limits struct {
	PerConversation, Blocks, StateBytes, CommitBytes int
}

// DefaultLimits are a policy's until an admin sets one.
var DefaultLimits = Limits{PerConversation: 200, Blocks: 2000, StateBytes: 2 << 20, CommitBytes: 256 << 10}

// DefaultCeilings are the operator's (DOCUMENTS_MAX_*) unless the
// configuration sets others.
var DefaultCeilings = Limits{PerConversation: 1000, Blocks: 10000, StateBytes: 8 << 20, CommitBytes: 1 << 20}

// The largest ceilings a release keeps: sendDocumentCommit's body limit,
// and a tree the api reads whole for each commit.
const (
	mostCommitBytes = 1 << 20
	mostStateBytes  = 16 << 20
	leastBytes      = 1 << 10
)

type limitField struct {
	name  string
	of    func(*Limits) *int
	least int
}

var limitFields = []limitField{
	{"perConversation", func(l *Limits) *int { return &l.PerConversation }, 1},
	{"blocks", func(l *Limits) *int { return &l.Blocks }, 1},
	{"stateBytes", func(l *Limits) *int { return &l.StateBytes }, leastBytes},
	{"commitBytes", func(l *Limits) *int { return &l.CommitBytes }, leastBytes},
}

// Within is l with every limit held to its ceiling.
func (l Limits) Within(c Limits) Limits {
	for _, f := range limitFields {
		*f.of(&l) = min(*f.of(&l), *f.of(&c))
	}
	return l
}

// CheckCeilings reports operator ceilings the release cannot keep.
func (l Limits) CheckCeilings() error {
	var errs []error
	if l.CommitBytes < leastBytes || l.CommitBytes > mostCommitBytes {
		errs = append(errs, redact.Safef("DOCUMENTS_MAX_COMMIT_BYTES must be %d to %d", leastBytes, mostCommitBytes))
	}
	if l.StateBytes < leastBytes || l.StateBytes > mostStateBytes {
		errs = append(errs, redact.Safef("DOCUMENTS_MAX_STATE_BYTES must be %d to %d", leastBytes, mostStateBytes))
	}
	return errors.Join(errs...)
}

// Policy is the workspace's policy for documents.
type Policy struct {
	// Version counts the changes; 0 is the default, which no admin set.
	Version  int
	Creators Creators
	Limits   Limits
	// UpdatedBy is the admin who set it; zero for the default or once they
	// were erased.
	UpdatedBy uuid.UUID
	UpdatedAt time.Time
}

// DefaultPolicy holds until an admin sets one.
func DefaultPolicy() Policy { return Policy{Creators: CreatorsMembers, Limits: DefaultLimits} }

// Ceilings are the operator's ceilings on every limit.
func (s *Service) Ceilings() Limits { return s.ceilings }

// Policy is the workspace's policy as stored, for everyone, as it says what
// they may do; who set it and when for admins alone.
func (s *Service) Policy(ctx context.Context) (Policy, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Policy{}, err
	}
	pol, err := s.store.Policy(ctx)
	if !p.ActsAsAdmin() {
		pol.UpdatedBy, pol.UpdatedAt = uuid.UUID{}, time.Time{}
	}
	return pol, err
}

// SetPolicy replaces the policy at in.Version; admins alone.
func (s *Service) SetPolicy(ctx context.Context, in Policy) (Policy, error) {
	p, err := admin(ctx)
	if err != nil {
		return Policy{}, err
	}
	if in.Creators != CreatorsMembers && in.Creators != CreatorsManagers {
		return Policy{}, fmt.Errorf("%w: creators: members or managers", ErrInvalidInput)
	}
	details := map[string]string{"version": strconv.Itoa(in.Version + 1), "creators": string(in.Creators)}
	for _, f := range limitFields {
		v, most := *f.of(&in.Limits), *f.of(&s.ceilings)
		if v < f.least || v > most {
			return Policy{}, fmt.Errorf("%w: limits.%s: %d to %d", ErrInvalidInput, f.name, f.least, most)
		}
		details[f.name] = strconv.Itoa(v)
	}
	from := in.Version
	in.Version, in.UpdatedBy, in.UpdatedAt = from+1, p.UserID, s.now()
	if err := s.store.SetPolicy(ctx, in, from); err != nil {
		return Policy{}, err
	}
	s.record(ctx, p, audit.DocumentPolicyUpdated, "document-policy", details)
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
