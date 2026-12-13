// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package seed seeds a demo instance (DEMO_MODE) through the public API
// with API keys, as any outside agent would: as the fixed personas, with
// the short-lived keys the demo reset minted for them in the database, it
// creates the people's titles, a group, channels with threads and a file,
// an assistant with a skill and a rule hook. It is idempotent: what
// exists is left as it is. It knows the API only, so it doubles as an
// example of it (deploy/OPERATIONS.md, Demo mode).
package seed

import (
	"context"
	"errors"
	"net/http"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// minPeople is how many personas the seed's posts name.
const minPeople = 4

// Person is a persona the seed acts as, with the key minted for this run.
// The first is the admin who sets the workspace up.
type Person struct {
	ID    uuid.UUID
	Admin bool
	Token string
}

// person is a persona as the seed's calls use it.
type person struct {
	id  types.UUID
	key credential
}

// seeder holds what one run of the seed made.
type seeder struct {
	client
	text     content
	language string
	people   []*person
	// assistant is the seed's assistant, once it exists.
	assistant string
}

// Seed seeds the instance at origin (PUBLIC_URL) in language (en, de or
// es) as people, calling it through httpClient.
func Seed(ctx context.Context, httpClient *http.Client, origin, language string, people []Person) error {
	text, err := seedIn(language)
	if err != nil {
		return err
	}
	if len(people) < minPeople || !people[0].Admin {
		return errors.New("demo: the seed needs four personas, the admin first")
	}
	s := &seeder{client: client{httpClient, origin}, text: text, language: language}
	for _, p := range people {
		s.people = append(s.people, &person{id: types.UUID(p.ID), key: credential{token: p.Token}})
	}
	for _, step := range []func(context.Context) error{s.workspace, s.profiles, s.assistantWithSkill, s.channels} {
		if err := step(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (s *seeder) admin() *person { return s.people[0] }

// workspace names the workspace and sets its language.
func (s *seeder) workspace(ctx context.Context) error {
	language := api.WorkspaceLanguage(s.language)
	change := api.WorkspaceSettingsChange{Name: &s.text.Workspace, DefaultLanguage: &language}
	err := s.do(ctx, call{method: http.MethodPatch, path: "/workspace/settings", body: change, as: s.admin().key})
	return err
}

// profiles gives each person their title.
func (s *seeder) profiles(ctx context.Context) error {
	for i, p := range s.people {
		if i >= len(s.text.Titles) {
			break
		}
		change := api.ProfileChange{Title: &s.text.Titles[i]}
		if err := s.do(ctx, call{method: http.MethodPatch, path: "/me/profile", body: change, as: p.key}); err != nil {
			return err
		}
	}
	return nil
}
