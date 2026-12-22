// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package assistant owns the AI assistants: users of kind assistant
// (identity holds their accounts) with a model and instructions, owned by
// the organization or by one person (docs/explanation/assistants.md).
package assistant

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ModuleName is the module's name: its schema, fragment and kill switch.
const ModuleName = "assistant"

// maxInstructions bounds the system prompt, in characters.
const maxInstructions = 20000

// Assistant is an assistant as the API shows it: its account and its
// settings.
type Assistant struct {
	ID          uuid.UUID
	DisplayName string
	Initials    string
	// OwnerID is the person it belongs to; nil for the organization's.
	OwnerID   *uuid.UUID
	Disabled  bool
	CreatedAt time.Time
	Settings
}

// Settings are what this module stores of an assistant.
type Settings struct {
	AssistantID uuid.UUID
	// Provider and Model name a model of the catalog ([Models]); the
	// provider decides which key pays (docs/explanation/assistants.md#who-pays).
	Provider string
	Model    string
	// Instructions are the system prompt; empty for none.
	Instructions string
	UpdatedAt    time.Time
	// Version counts changes; an update names the one it was made on.
	Version int
	// Default marks the assistant that answers its owner's slash
	// commands, or for the organization's, those of people without one of
	// their own (docs/explanation/assistants.md#who-pays). It is not counted in Version.
	Default bool
	// Browser lets it use a browser (use_browser, docs/explanation/agent-tools.md).
	Browser bool
	// Workspace offers the file tools and run over the conversation's
	// workspace; Web offers web_fetch, web_search and run's internet
	// (docs/explanation/agent-tools.md#the-workspace).
	Workspace bool
	Web       bool
	// Connectors are the catalog's connectors it may use; not counted in
	// Version, as evaluations run without connectors.
	Connectors ConnectorLimit
}

// maxLimitedConnectors bounds a ConnectorLimit's list, as the column does.
const maxLimitedConnectors = 100

// ConnectorLimit is which connectors of the catalog an assistant may use
// (docs/explanation/connectors.md): unless Limited, every one its asker connected; Limited,
// only those of Connectors among them. It only narrows what the asker
// connected and the rules allow, never widens it; an id that is not in
// the catalog allows nothing.
type ConnectorLimit struct {
	Limited    bool
	Connectors []uuid.UUID
}

// Allows reports whether the assistant may use the catalog entry id.
func (l ConnectorLimit) Allows(id uuid.UUID) bool {
	return !l.Limited || slices.Contains(l.Connectors, id)
}

// normalized is l with each connector once, in order, or an error when it
// lists more than the column holds.
func (l ConnectorLimit) normalized() (ConnectorLimit, error) {
	if !l.Limited {
		return ConnectorLimit{}, nil
	}
	out := ConnectorLimit{Limited: true, Connectors: []uuid.UUID{}}
	for _, id := range l.Connectors {
		if !slices.Contains(out.Connectors, id) {
			out.Connectors = append(out.Connectors, id)
		}
	}
	if len(out.Connectors) > maxLimitedConnectors {
		return ConnectorLimit{}, fmt.Errorf("%w: connectors: at most %d", ErrInvalidInput, maxLimitedConnectors)
	}
	return out, nil
}

// Owner says whom a new assistant belongs to.
type Owner string

// The owners: the organization (admins manage it) or the caller.
const (
	OwnerOrganization Owner = "organization"
	OwnerMe           Owner = "me"
)

// NewAssistant is what an assistant is created with. Empty initials are
// taken from the display name.
type NewAssistant struct {
	DisplayName  string
	Initials     string
	Owner        Owner
	Provider     string
	Model        string
	Instructions string
	Browser      bool
	Workspace    bool
	Web          bool
	Connectors   ConnectorLimit
}

// Change is what an update sets; nil fields stay as they are. A Version
// other than 0 is the one the caller read; a change made on an older one
// is refused with ErrConflict instead of overwriting the newer.
type Change struct {
	Version      int
	DisplayName  *string
	Initials     *string
	Provider     *string
	Model        *string
	Instructions *string
	// Default marks the assistant as its owner's default, or clears it.
	Default   *bool
	Browser   *bool
	Workspace *bool
	Web       *bool
	// Connectors sets which connectors it may use; nil keeps them.
	Connectors *ConnectorLimit
}

// Model is one chat model of a provider.
type Model struct {
	Provider string
	ID       string
	Label    string
	// Priced says rho-llm knows its price; only a priced model runs while
	// a limit applies (docs/explanation/assistants.md#who-pays).
	Priced bool
	// PricePer1M is what a million input and a million output tokens cost
	// together, in US dollars, by rho-llm's price list; 0 when unpriced.
	PricePer1M float64
	// ContextWindow is how many tokens the model reads at most, by rho-llm's
	// registry; 0 when unknown. A call's context budget is a share of it
	// (budget).
	ContextWindow int
}

// Catalog is the chat models of every provider rho-llm has, by provider
// and id, and the embedding models the workspace search may use.
type Catalog struct {
	Models []Model
	// Embedders are the embedding models; their PricePer1M is the input
	// price alone.
	Embedders []Model
}

// Embedder returns the catalog's embedding model of provider and id.
func (c Catalog) Embedder(provider, id string) (Model, bool) {
	return Catalog{Models: c.Embedders}.Model(provider, id)
}

// Model returns the catalog's model of provider and id.
func (c Catalog) Model(provider, id string) (Model, bool) {
	for _, m := range c.Models {
		if m.Provider == provider && m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}

// Cheapest is the priced model of provider that costs least: the small
// model that decides in observe mode whether the assistant acts at all.
// ok is false when the provider has no priced model.
func (c Catalog) Cheapest(provider string) (m Model, ok bool) {
	for _, candidate := range c.Models {
		if candidate.Provider == provider && candidate.Priced && (!ok || candidate.PricePer1M < m.PricePer1M) {
			m, ok = candidate, true
		}
	}
	return m, ok
}

// Providers reports which providers the catalog has.
func (c Catalog) Providers() map[string]bool {
	out := map[string]bool{}
	for _, m := range c.Models {
		out[m.Provider] = true
	}
	return out
}

// CheckInstructions refuses instructions an assistant may not have, as
// creating one would: a template's assistant part is checked before
// anyone applies it (docs/explanation/templates.md).
func CheckInstructions(text string) error {
	_, err := normalizeInstructions(text)
	return err
}

// CheckSkill refuses files that are no skill in the Agent Skills format,
// as an upload would be: a template's skill part is checked before anyone
// applies it (docs/explanation/templates.md). A service built without the format refuses all.
func (s *Service) CheckSkill(files map[string][]byte) error {
	if s.skills == nil {
		return errors.New("assistant: no skill format (WithSkillFormat)")
	}
	return s.skills(files)
}

func normalizeInstructions(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if utf8.RuneCountInString(text) > maxInstructions || !utf8.ValidString(text) {
		return "", fmt.Errorf("%w: instructions: at most %d characters of text", ErrInvalidInput, maxInstructions)
	}
	return text, nil
}

// AsAssistant is ctx acting as the assistant id: a member, so its own
// permissions bound what it reads and writes.
func AsAssistant(ctx context.Context, id uuid.UUID) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{UserID: id, Role: identity.RoleMember})
}

// FailedAnswer is an answer closed as failed with problem p.
func FailedAnswer(p chat.AnswerProblem) chat.Answer {
	return chat.Answer{State: chat.AnswerFailed, Problem: p}
}
