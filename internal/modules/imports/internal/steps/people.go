// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package steps

import (
	"context"
	"errors"
	"maps"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

// user brings a person of the run's team, or of no team: Mattermost
// leaves a deactivated person out of their teams, and their messages and
// conversations stay in the export, so such a person is brought into
// whichever team a run imports, joining no channel.
func (w *worker) user(ctx context.Context, u mattermost.User) error {
	i := slices.IndexFunc(u.Teams, func(t mattermost.UserTeam) bool { return t.Name == w.r.Team })
	if i < 0 && len(u.Teams) > 0 {
		return nil // not one of this organization
	}
	if err := w.resolve(ctx, []string{u.Username}); err != nil {
		return err
	}
	id, ok := w.people[u.Username]
	var member bool
	var err error
	if ok {
		member, err = w.member(ctx, u.Username)
	} else {
		id, member, err = w.person(ctx, u)
	}
	if err != nil || !member {
		return err
	}
	if err := w.own(ctx, id, u); err != nil || i < 0 {
		return err
	}
	return w.memberships(ctx, id, u.Username, u.Teams[i].Channels)
}

// person makes or matches the account of a person new to this step, as
// the run's People step chose (choice): the mapped account, matched and
// never renamed; a new one, under an id from their key and the run, so a
// step that stopped before it recorded the account finds and counts it as
// made, while a later run makes a new one for an account erased since,
// whose id stays taken; or, skipped, with an address identity refuses or
// one an account took since, a removed account their messages stay
// under: an account by address alone is never theirs unless an admin
// chose it. The step keeps where they went (Imported). False when they
// join no channel (removed).
func (w *worker) person(ctx context.Context, u mattermost.User) (uuid.UUID, bool, error) {
	id := objectID(w.r.Namespace(), imports.KindPerson, u.Username, w.r.ID.String())
	choice, err := w.choice(ctx, u.Username)
	if err != nil {
		return uuid.UUID{}, false, err
	}
	created := false
	switch choice.Action {
	case imports.ActionAccount:
		id = choice.AccountID
	case imports.ActionNew:
		id, created, err = w.s.p.People.ImportPerson(ctx, id, u.Email, u.DisplayName(), u.DeleteAt > 0)
		// An address identity refuses, or one an account took since the
		// admin chose a new account: nobody chose that account for them.
		if errors.Is(err, identity.ErrInvalidInput) || err == nil && !created {
			w.problem(imports.SkipInvalid)
			id, choice.Action, err = objectID(w.r.Namespace(), imports.KindPerson, u.Username, w.r.ID.String()), imports.ActionSkip, nil
		}
	}
	if err != nil {
		return uuid.UUID{}, false, err
	}
	if choice.Action == imports.ActionSkip {
		if err := w.s.p.People.ImportRemoved(ctx, id); err != nil {
			return uuid.UUID{}, false, err
		}
		w.counts.Removed++
	} else if created {
		w.counts.People++
	} else {
		w.counts.Matched++
	}
	w.people[u.Username] = id
	if err := w.put(ctx, imports.KindPerson, u.Username, id); err != nil {
		return uuid.UUID{}, false, err
	}
	return id, choice.Action != imports.ActionSkip, w.s.p.Mapping.Imported(ctx, w.r.ID, u.Username)
}

// choice is where the People step sends a person, its account checked
// again now: one it has no choice for gets a new account, and one whose
// chosen account no person may go to any more is skipped. A preselected
// account that is no longer an enabled member's stops the run
// (ErrConfirm).
func (w *worker) choice(ctx context.Context, username string) (imports.Choice, error) {
	choice, err := w.s.p.Mapping.Choice(ctx, w.r.ID, username)
	switch {
	case errors.Is(err, imports.ErrNotFound):
		return imports.Choice{Action: imports.ActionNew}, nil
	case errors.Is(err, imports.ErrTargetGone):
		w.problem(imports.SkipInvalid)
		return imports.Choice{Action: imports.ActionSkip}, nil
	}
	return choice, err
}

// keepArrivals hands the people analysis read since it last saved to the
// People step, each with the account an earlier run of one of their
// teams recorded: one read of the objects per team. A person of no team
// (deactivated) is looked up in every team of the archive.
func (w *worker) keepArrivals(ctx context.Context) error {
	if len(w.arrivals) == 0 {
		return nil
	}
	byTeam := map[string][]string{}
	for _, a := range w.arrivals {
		teams := a.Teams
		if len(teams) == 0 {
			teams = w.teamNames()
		}
		for _, t := range teams {
			byTeam[t] = append(byTeam[t], a.Username)
		}
	}
	recorded := map[string]uuid.UUID{}
	for _, team := range slices.Sorted(maps.Keys(byTeam)) {
		found, err := w.s.p.Store.Objects(ctx, imports.Run{Team: team}.Namespace(), imports.KindPerson, byTeam[team])
		if err != nil {
			return err
		}
		for k, v := range found {
			if _, ok := recorded[k]; !ok {
				recorded[k] = v
			}
		}
	}
	for i := range w.arrivals {
		w.arrivals[i].Recorded = recorded[w.arrivals[i].Username]
	}
	if err := w.s.p.Mapping.Keep(ctx, w.r.ID, w.arrivals); err != nil {
		return err
	}
	w.arrivals = nil
	return nil
}

// teamNames are the names of the archive's teams analysis read so far:
// Mattermost writes them before the people.
func (w *worker) teamNames() []string {
	out := make([]string, len(w.r.Teams))
	for i, t := range w.r.Teams {
		out[i] = t.Name
	}
	return out
}

// arrivalOf is what analysis keeps of a user line.
func arrivalOf(u mattermost.User) imports.Arrival {
	teams := make([]string, len(u.Teams))
	for i, t := range u.Teams {
		teams[i] = t.Name
	}
	return imports.Arrival{Username: u.Username, Email: u.Email, DisplayName: u.DisplayName(), Teams: teams, Deactivated: u.DeleteAt > 0}
}

// member reports whether a person an earlier step or run recorded joins
// channels: one skipped is a removed account, which joins none. It marks
// them kept first, as a step that stopped between recording and keeping
// them did not; a kept person's choice is not checked again.
func (w *worker) member(ctx context.Context, username string) (bool, error) {
	if err := w.s.p.Mapping.Imported(ctx, w.r.ID, username); err != nil {
		return false, err
	}
	choice, err := w.s.p.Mapping.Choice(ctx, w.r.ID, username)
	if errors.Is(err, imports.ErrNotFound) {
		return true, nil
	}
	return choice.Action != imports.ActionSkip, err
}
