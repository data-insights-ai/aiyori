// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package wire_test

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"testing"
	"uuid"

	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"

	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/wire"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The module's personal part on a real database, as the app login: a
// person's export holds their run, and their erasure leaves the run with
// its sums but without who asked.
func TestThePersonalPartKeepsARunsSumsWithoutWhoAsked(t *testing.T) {
	s := newStack(t)
	general := s.channel(chat.KindPublic, "general", s.helper)
	reply := s.answered(general, "Hi <@"+s.helper.String()+">", uuid.UUID{})
	part, ada := s.personal(t), s.adaID()
	if got := moduletest.Export(t, "assistant", part, ada); len(got.AssistantRuns) != 1 {
		t.Errorf("export: %d runs, want Ada's", len(got.AssistantRuns))
	}
	kept, err := part.Prepare(t.Context(), ada)
	if err != nil {
		t.Fatal(err)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: ada, Kept: kept}); err != nil {
		t.Fatal(err)
	}
	run, err := s.runs.Run(context.Background(), reply.ID)
	if err != nil || run.RequestedBy != (uuid.UUID{}) || run.Usage.Model == "" {
		t.Errorf("the run after the erasure: %+v, %v; want its sums without who asked", run, err)
	}
}

// personal is the module's personal part, built as serve builds it on the
// stack's database.
func (s *answerStack) personal(t *testing.T) module.Personal {
	t.Helper()
	log := kitauditlog.New(kitauditlog.NewMemoryStore(),
		kitauditlog.WithChainKey(bytes.Repeat([]byte{1}, 32)), kitauditlog.WithCursorKey(bytes.Repeat([]byte{2}, 32)))
	audits, err := audit.NewService(log, audit.Settings{}, func(context.Context) error { return nil }, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	core := moduletest.Core(t)
	core.Pool, core.Events, core.Identity, core.Chat, core.Audit = s.pool, outbox.NewWriter(outbox.Table(s.pool), nil), s.ids.Core(), s.chats, audits
	core.IdentityParts = module.IdentityParts{ServiceAccounts: serviceaccounts.New(s.ids.Core(), testdb.IdentityStore(s.pool, false))}
	core.ChatParts = module.ChatParts{Records: records.New(s.chats, testdb.ChatStore(s.pool))}
	built, err := module.BuildAll(module.WithNeeds(features.List(), wire.Name), &module.Env{}, core)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(built, func(b module.Built) bool { return b.Name == wire.Name })
	return built[i].Personal
}
