// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/importing"
)

// stored keeps the skills an import stores, in order; meanwhile runs
// after each, as another request would while the import runs.
type stored struct {
	connectorstest.Skills
	imported  []connectors.ImportedSkill
	meanwhile func()
}

func (s *stored) Import(_ context.Context, in connectors.ImportedSkill) error {
	s.imported = append(s.imported, in)
	if s.meanwhile != nil {
		s.meanwhile()
	}
	return nil
}

// callers know ada (a member) and an admin.
type callers map[uuid.UUID]identity.Principal

func (c callers) PrincipalOf(_ context.Context, userID, _ uuid.UUID) (identity.Principal, error) {
	p, ok := c[userID]
	if !ok {
		return p, identity.ErrNotFound
	}
	return p, nil
}

func listed(name, content string) (connectors.RemoteSkill, map[string][]byte) {
	uri := "skill://drive/" + name + "/SKILL.md"
	sum := sha256.Sum256([]byte(content))
	return connectors.RemoteSkill{
		URI: uri, Frontmatter: map[string]any{"name": name, "description": "Notes."},
		Files: []connectors.RemoteFile{{URI: uri, Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: int64(len(content))}},
	}, map[string][]byte{uri: []byte(content)}
}

func TestAnImportStoresOnlyVerifiedSkills(t *testing.T) {
	good := "---\nname: notes\ndescription: Notes.\n---\nWrite short notes."
	for name, tc := range map[string]struct {
		prepare func(*world, *connectors.RemoteSkill, map[string][]byte)
		state   connectors.ImportState
		problem connectors.Problem
		count   int
	}{
		"verified": {func(*world, *connectors.RemoteSkill, map[string][]byte) {}, connectors.ImportDone, "", 1},
		"changed on the way": {func(_ *world, rs *connectors.RemoteSkill, f map[string][]byte) {
			f[rs.URI] = []byte("---\nname: notes\ndescription: Notes.\n---\nWrite long notes.")
		}, connectors.ImportDone, connectors.ProblemVerification, 0},
		"other frontmatter": {func(_ *world, rs *connectors.RemoteSkill, _ map[string][]byte) {
			rs.Frontmatter["description"] = "Something else."
		}, connectors.ImportDone, connectors.ProblemVerification, 0},
		"dynamic": {func(_ *world, rs *connectors.RemoteSkill, _ map[string][]byte) { rs.Dynamic = true }, connectors.ImportDone, connectors.ProblemDynamic, 0},
		"misnamed": {func(_ *world, rs *connectors.RemoteSkill, _ map[string][]byte) {
			rs.Frontmatter["name"] = "other"
		}, connectors.ImportDone, connectors.ProblemInvalid, 0},
		"no extension": {func(w *world, _ *connectors.RemoteSkill, _ map[string][]byte) {
			w.remote.SkillList = nil
		}, connectors.ImportFailed, connectors.ProblemNoSkills, 0},
		"not connected": {func(w *world, _ *connectors.RemoteSkill, _ map[string][]byte) {
			w.disconnectAll()
		}, connectors.ImportFailed, connectors.ProblemNotConnected, 0},
		"refresh refused": {func(w *world, _ *connectors.RemoteSkill, _ map[string][]byte) {
			w.staleRefusing(http.StatusBadRequest)
		}, connectors.ImportFailed, connectors.ProblemNotConnected, 0},
		"refresh unauthorized": {func(w *world, _ *connectors.RemoteSkill, _ map[string][]byte) {
			w.staleRefusing(http.StatusUnauthorized)
		}, connectors.ImportFailed, connectors.ProblemNotConnected, 0},
		// A rate limit or a timeout is no refused grant: the server is
		// unavailable for now.
		"refresh limited": {func(w *world, _ *connectors.RemoteSkill, _ map[string][]byte) {
			w.staleRefusing(http.StatusTooManyRequests)
		}, connectors.ImportFailed, connectors.ProblemUnavailable, 0},
		"refresh timed out": {func(w *world, _ *connectors.RemoteSkill, _ map[string][]byte) {
			w.staleRefusing(http.StatusRequestTimeout)
		}, connectors.ImportFailed, connectors.ProblemUnavailable, 0},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			c := w.bind(w.ada, connectors.ScopeChannel, w.channel)
			w.connect(w.ada, connectors.SideChannel, w.channel, connectors.Tokens{Access: "channel"})
			rs, files := listed("notes", good)
			w.remote.SkillList, w.remote.Files = []connectors.RemoteSkill{rs}, files
			tc.prepare(w, &w.remote.SkillList[0], files)
			into := &stored{}
			p, _ := identity.PrincipalFrom(w.ada)
			im := w.importer(into, callers{w.adaID: p})
			if err := im.Import(t.Context(), c.ID, w.adaID, uuid.UUID{}); err != nil {
				t.Fatal(err)
			}
			got, _ := w.store.Connector(t.Context(), c.ID)
			if got.Import.State != tc.state || got.Import.Problem != tc.problem || got.Import.Count != tc.count || len(into.imported) != tc.count {
				t.Errorf("import %+v, stored %d", got.Import, len(into.imported))
			}
			if tc.count == 1 && (into.imported[0].Scope != connectors.ScopeChannel || into.imported[0].OwnerID != w.channel || into.imported[0].ConnectorID != c.ID) {
				t.Errorf("imported %+v", into.imported[0])
			}
		})
	}
}

// A connector removed while its import runs takes the skills the import
// stored with it: the import finds it gone once they are stored and tells
// its removal again, which the assistant module hears and removes them
// by, so none outlives its connector. It tells it, as the work role may
// store skills but not delete them.
func TestAnImportWhoseConnectorWentTellsItsRemovalAgain(t *testing.T) {
	w := newWorld(t)
	c := w.bind(w.ada, connectors.ScopeChannel, w.channel)
	w.connect(w.ada, connectors.SideChannel, w.channel, connectors.Tokens{Access: "channel"})
	rs, files := listed("notes", "---\nname: notes\ndescription: Notes.\n---\nWrite short notes.")
	w.remote.SkillList, w.remote.Files = []connectors.RemoteSkill{rs}, files
	into := &stored{}
	into.meanwhile = func() {
		if err := w.service.Delete(w.ada, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	p, _ := identity.PrincipalFrom(w.ada)
	if err := w.importer(into, callers{w.adaID: p}).Import(t.Context(), c.ID, w.adaID, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	// Once by the removal, once by the import that stored after it.
	if told := w.store.Removed(); len(into.imported) != 1 || len(told) != 2 || told[1] != c.ID {
		t.Errorf("stored %+v, removals told %v", into.imported, told)
	}
}

// An import or an abandoned one whose connector is gone tells its removal
// again each time, so the skills a run of it stored before go.
func TestAnImportOfAConnectorThatWentTellsItsRemoval(t *testing.T) {
	gone := uuid.NewV7()
	for name, run := range map[string]func(*importing.Importer) error{
		"import":  func(im *importing.Importer) error { return im.Import(t.Context(), gone, uuid.NewV7(), uuid.UUID{}) },
		"abandon": func(im *importing.Importer) error { return im.Abandon(t.Context(), gone) },
	} {
		w := newWorld(t)
		im := w.importer(&stored{}, callers{})
		for range 2 {
			if err := run(im); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if told := w.store.Removed(); len(told) != 2 || told[0] != gone || told[1] != gone {
			t.Errorf("%s told %v", name, told)
		}
	}
}

// An import runs as the person who asked, as they are now.
func TestAnImportOfSomeoneWhoLostTheirRightsFails(t *testing.T) {
	w := newWorld(t)
	c := w.bind(w.ada, connectors.ScopeChannel, w.channel)
	im := w.importer(&stored{}, callers{})
	if err := im.Import(t.Context(), c.ID, w.adaID, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.store.Connector(t.Context(), c.ID); got.Import.State != connectors.ImportFailed || got.Import.Problem != connectors.ProblemSignIn {
		t.Errorf("import %+v", got.Import)
	}
}

// awayCallers cannot ask who may act now, as while the database is away.
type awayCallers struct{}

func (awayCallers) PrincipalOf(context.Context, uuid.UUID, uuid.UUID) (identity.Principal, error) {
	return identity.Principal{}, errors.New("connection lost")
}

// An import whose person could not be looked up runs again: it says
// nothing of their rights.
func TestAnImportWaitsForALookupThatFailed(t *testing.T) {
	w := newWorld(t)
	c := w.bind(w.ada, connectors.ScopeChannel, w.channel)
	before, err := w.store.Connector(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	im := importing.New(importing.Ports{
		Runtime: w.runtime, Scopes: w.scopes(), Skills: &stored{}, Store: w.store, Remote: w.remote, Callers: awayCallers{}, Audit: w.audit,
	})
	if err := im.Import(t.Context(), c.ID, w.adaID, uuid.UUID{}); err == nil {
		t.Error("the queue does not ask again")
	}
	if got, _ := w.store.Connector(t.Context(), c.ID); got.Import.State != before.Import.State || got.Import.Problem != "" {
		t.Errorf("import %+v", got.Import)
	}
}

// staleRefusing connects the channel with a token that ends soon, whose
// refresh the server answers with status.
func (w *world) staleRefusing(status int) {
	w.connect(w.ada, connectors.SideChannel, w.channel, connectors.Tokens{Access: "old", Refresh: "r", Expiry: w.now.Add(30 * time.Second)})
	w.remote.RefuseRefresh = status
}

func (w *world) disconnectAll() {
	w.t.Helper()
	list, err := w.service.Connections(w.ada, connectors.ConnectionFilter{Side: connectors.SideChannel, OwnerID: &w.channel})
	if err != nil {
		w.t.Fatal(err)
	}
	for _, c := range list {
		if err := w.service.Disconnect(w.ada, c.ID); err != nil {
			w.t.Fatal(err)
		}
	}
}

// owners know each assistant's owner, nil for the organization's.
type owners map[uuid.UUID]*uuid.UUID

func (w *world) importer(into *stored, c callers) *importing.Importer {
	return w.importerOn(w.runtime, into, c)
}

// importerOn is the importer on runtime rt, on the world's scopes and into.
func (w *world) importerOn(rt *connectors.Runtime, into *stored, c callers) *importing.Importer {
	return importing.New(importing.Ports{
		Runtime: rt, Scopes: w.scopes(), Skills: into, Store: w.store, Remote: w.remote, Callers: c, Audit: w.audit,
		Now: func() time.Time { return w.now },
	})
}

// An assistant's import signs in with its owner's side: a person's
// assistant with its owner's own connection, never the organization's;
// the organization's assistant with the organization's.
func TestAnAssistantsImportSignsInAsItsOwner(t *testing.T) {
	w := newWorld(t)
	mine, theirs := uuid.NewV7(), uuid.NewV7()
	w.assistants[mine], w.assistants[theirs] = &w.adaID, nil
	w.connect(w.admin, connectors.SideOrganization, uuid.UUID{}, connectors.Tokens{Access: "org"})
	rs, files := listed("notes", "---\nname: notes\ndescription: Notes.\n---\nWrite short notes.")
	w.remote.SkillList, w.remote.Files = []connectors.RemoteSkill{rs}, files
	admin, _ := identity.PrincipalFrom(w.admin)
	ada, _ := identity.PrincipalFrom(w.ada)
	im := w.importer(&stored{}, callers{admin.UserID: admin, w.adaID: ada})
	importAs := func(by uuid.UUID, c connectors.Connector) connectors.Import {
		t.Helper()
		if err := im.Import(t.Context(), c.ID, by, uuid.UUID{}); err != nil {
			t.Fatal(err)
		}
		got, _ := w.store.Connector(t.Context(), c.ID)
		return got.Import
	}

	personal := w.bind(w.ada, connectors.ScopeAssistant, mine)
	if got := importAs(w.adaID, personal); got.Problem != connectors.ProblemNotConnected {
		t.Errorf("without ada's connection: %+v", got)
	}
	if got := importAs(admin.UserID, personal); got.Problem != connectors.ProblemNotConnected {
		t.Errorf("an admin's import of ada's assistant: %+v", got)
	}
	if len(w.remote.Listings) != 0 {
		t.Errorf("a person's assistant listed skills with %q", w.remote.Listings)
	}
	w.connect(w.ada, connectors.SidePerson, uuid.UUID{}, connectors.Tokens{Access: "ada"})
	if got := importAs(w.adaID, personal); got.State != connectors.ImportDone || got.Count != 1 || w.listedWith() != "ada" {
		t.Errorf("with ada's connection: %+v, token %q", got, w.listedWith())
	}

	org := w.bind(w.admin, connectors.ScopeAssistant, theirs)
	if got := importAs(admin.UserID, org); got.State != connectors.ImportDone || got.Count != 1 || w.listedWith() != "org" {
		t.Errorf("the organization's assistant: %+v, token %q", got, w.listedWith())
	}
}

// listedWith is the token the last skills/list carried.
func (w *world) listedWith() string {
	if len(w.remote.Listings) == 0 {
		return ""
	}
	return w.remote.Listings[len(w.remote.Listings)-1]
}
