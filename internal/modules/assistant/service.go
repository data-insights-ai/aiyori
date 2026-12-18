// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"context"
	"log/slog"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Service manages assistants. Everyone signed in sees the organization's
// assistants; a person's assistant only its owner and admins. Admins
// manage the organization's, owners and admins a person's.
type Service struct {
	store      Store
	accounts   Accounts
	models     Models
	keys       Keys
	audit      Audit
	menus      Menus
	answers    CommandAnswers
	translator Translator
	reviser    Reviser
	workspace  WorkspaceSearcher
	stopper    AnswerStopper
	skills     SkillFormat
	skillParts SkillParts
	now        func() time.Time
}

// SkillFormat refuses files that are no skill in the Agent Skills format,
// as an assistant.ErrInvalidInput naming the reason. internal/skills
// implements it; the root cannot import it, as skills builds on the root.
type SkillFormat func(files map[string][]byte) error

// WithSkillFormat sets the format CheckSkill holds files to.
func WithSkillFormat(f SkillFormat) Option { return func(s *Service) { s.skills = f } }

// Option changes a Service.
type Option func(*Service)

// WithClock sets the clock; tests use it.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithMenus tells browsers through m when the assistants' commands may
// have changed.
func WithMenus(m Menus) Option { return func(s *Service) { s.menus = m } }

// noMenus tells no one, for a service built without WithMenus.
type noMenus struct{}

func (noMenus) CommandsChanged(context.Context) error { return nil }

// menusChanged tells browsers to refetch their command menus after a
// change that is stored already. A failure is not the change's: the
// menus refetch on the next channel and on every resync.
func (s *Service) menusChanged(ctx context.Context) {
	_ = s.menus.CommandsChanged(context.WithoutCancel(ctx))
}

// NewService returns the service on its ports.
func NewService(store Store, accounts Accounts, models Models, keys Keys, opts ...Option) *Service {
	s := &Service{store: store, accounts: accounts, models: models, keys: keys, audit: NoAudit{}, menus: noMenus{}, now: time.Now}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// ModelOption is a model of the catalog and whether a key of its
// provider is in place that could pay for it.
type ModelOption struct {
	Model
	Keyed bool
}

// Models returns the catalog to everyone signed in, its chat models or
// with embedding its embedding models, each marked with whether a key of
// its provider is in place for the caller.
func (s *Service) Models(ctx context.Context, embedding bool) ([]ModelOption, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return nil, err
	}
	keyed, err := s.keys.KeyedProviders(ctx)
	if err != nil {
		return nil, err
	}
	models := s.models.Catalog().Models
	if embedding {
		models = s.models.Catalog().Embedders
	}
	out := make([]ModelOption, len(models))
	for i, m := range models {
		out[i] = ModelOption{Model: m, Keyed: keyed[m.Provider]}
	}
	return out, nil
}

func sees(p identity.Principal, a Assistant) bool { return a.OwnerID == nil || manages(p, a) }

func manages(p identity.Principal, a Assistant) bool {
	if a.OwnerID != nil && *a.OwnerID == p.UserID {
		return true
	}
	return p.ActsAsAdmin()
}

// LogOr is log, or one that discards everything.
func LogOr(log *slog.Logger) *slog.Logger {
	if log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return log
}
