// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drive_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/googletest"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/drive"
)

// setup is Drive on fakes: a Drive in memory and two people of the
// domain.
type setup struct {
	t        *testing.T
	files    *googletest.Drive
	audit    *audittest.Recorder
	kept     *googletest.Connections
	conns    *connections.Service
	part     *drive.Service
	admin    context.Context
	ada, bob context.Context
	adaID    uuid.UUID
	bobID    uuid.UUID
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	s := &setup{t: t, kept: googletest.NewConnections(), files: googletest.NewDrive(), audit: &audittest.Recorder{}}
	s.adaID, s.bobID = uuid.NewV7(), uuid.NewV7()
	core := google.NewService(google.Ports{
		Audit: s.audit, Connections: s.kept, Drive: s.files, DriveWriter: s.files, Kinds: googletest.Kinds{},
		Now: func() time.Time { return now },
	})
	s.conns = connections.NewService(core)
	s.part = drive.NewService(core, s.conns, nil)
	s.ada = identity.WithPrincipal(t.Context(), identity.Principal{UserID: s.adaID, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	s.bob = identity.WithPrincipal(t.Context(), identity.Principal{UserID: s.bobID, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	s.admin = identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	return s
}

// connect is Ada having connected her Google account with Drive under
// Settings → Connectors.
func (s *setup) connect() {
	s.kept.Connect(google.Connection{
		UserID: s.adaID, Account: "ada@example.org", Access: []google.Access{google.AccessDrive},
	}, "access-1")
}

// A person reads Drive once they connected it: they search their own and
// shared files, read a file's card and its text with its link, and a file
// they cannot open is not found. The tools read the account named, the
// person's own whatever the model names, and say which.
func TestAPersonReadsTheirDriveThroughTheirConnection(t *testing.T) {
	t.Parallel()
	s := newSetup(t)
	if _, err := s.part.Search(s.ada, "", "offer"); !errors.Is(err, google.ErrNoDrive) {
		t.Fatalf("without a connection: %v", err)
	}
	s.connect()
	s.files.Opens["access-1"] = []string{"offer", "prices"}
	found, err := s.part.Search(s.ada, "", "ACME")
	if err != nil || found.Account != "ada@example.org" || len(found.Files) != 1 || found.Files[0].ID != "offer" || found.Files[0].Link == "" {
		t.Fatalf("%+v %v", found, err)
	}
	if _, err := s.part.Search(s.ada, "bob@example.org", "ACME"); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("an account Ada did not connect: %v", err)
	}
	f, err := s.part.Read(s.ada, "ADA@example.org", "prices")
	if err != nil || f.Account != "ada@example.org" || !f.Shared || f.Text != "item,price\nseat,10\n" || f.Cut {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := s.part.File(s.ada, "secret"); !errors.Is(err, google.ErrNotFound) {
		t.Errorf("a file Ada cannot open: %v", err)
	}
	if _, err := s.part.File(s.ada, "../x"); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("no file id: %v", err)
	}
	tools := drive.NewTools(s.part)
	at := module.AssistantToolContext{PersonID: s.adaID}
	// The model names Bob; the tool reads Ada's Drive, for whom the run is.
	input := jsontext.Value(`{"fileId":"https://docs.google.com/document/d/offer/edit","personId":"` + s.bobID.String() + `"}`)
	res, err := tools.Call(s.ada, at, drive.ReadTool, input)
	if err != nil || !strings.Contains(res.Text, `"account":"ada@example.org"`) || !strings.Contains(res.Text, "10 EUR") || len(res.Read) != 1 ||
		!strings.Contains(res.Read[0].Link, "docs.google.com") {
		t.Errorf("%+v %v", res, err)
	}
	// A file Ada cannot open is what the model may read; the error is explained.
	var problem *module.ToolProblem
	if _, err := tools.Call(s.ada, at, drive.ReadTool, jsontext.Value(`{"fileId":"secret"}`)); !errors.As(err, &problem) || !errors.Is(err, google.ErrNotFound) {
		t.Errorf("a file Ada cannot open: %v", err)
	}
	_, err = tools.Call(s.bob, module.AssistantToolContext{PersonID: s.bobID}, drive.SearchTool, jsontext.Value(`{}`))
	if !errors.As(err, &problem) || !errors.Is(err, google.ErrNoDrive) {
		t.Errorf("Bob without Drive: %v", err)
	}
}
