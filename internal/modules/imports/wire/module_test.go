// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"slices"
	"testing"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/emojitest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/wire"
)

func TestTheImportBoundsAreRead(t *testing.T) {
	t.Setenv("IMPORT_MAX_ARCHIVE_MB", "100")
	t.Setenv("IMPORT_MAX_ENTRIES", "7")
	var env module.Env
	s := wire.Settings(&env)
	if env.Err() != nil || s.MaxArchiveSize != 100<<20 || s.MaxEntries != 7 {
		t.Errorf("settings %+v, %v", s, env.Err())
	}
	t.Setenv("IMPORT_MAX_ARCHIVE_MB", "8193")
	if wire.Settings(&env); env.Err() == nil {
		t.Error("an archive beyond 8 GiB was allowed")
	}
}

// The module needs the emoji module and refuses to build without its
// service.
func TestTheImportsNeedTheEmojiModule(t *testing.T) {
	m := wire.Module()
	if !slices.Equal(m.Needs, []string{emoji.ModuleName}) {
		t.Errorf("needs %v", m.Needs)
	}
	if _, err := m.Configure(&module.Env{})(module.Core{}); err == nil {
		t.Error("built without the emoji module's service")
	}
	needed := map[string]any{emoji.ModuleName: emoji.NewService(emoji.Ports{Store: emojitest.NewStore()})}
	p, err := m.Configure(&module.Env{})(func() module.Core { c := moduletest.Core(t); c.Needed = needed; return c }())
	if err != nil || p.API == nil {
		t.Errorf("with it: %v", err)
	}
	// It forgets what it gave a message deleted here.
	if p.Hears[module.CoreEvent(chat.MessageDeleted)] == nil {
		t.Error("it hears no message.deleted")
	}
}

// Without IMPORT_MAX_ARCHIVE_MB an upload takes 2 GiB, below the ceiling.
func TestTheImportArchiveDefaultsTo2GiB(t *testing.T) {
	var env module.Env
	if s := wire.Settings(&env); env.Err() != nil || s.MaxArchiveSize != 2<<30 {
		t.Errorf("default %d, %v", s.MaxArchiveSize, env.Err())
	}
}

// import-archive runs as the api and takes the export's path alone.
func TestImportArchiveRunsAsTheAPIOnOnePath(t *testing.T) {
	m := wire.Module()
	if len(m.Commands) != 1 || m.Commands[0].Name != "import-archive" || !m.Commands[0].API {
		t.Fatalf("commands %+v", m.Commands)
	}
	run := m.Commands[0].Run
	if err := run(t.Context(), &module.Env{}, module.CommandCore{API: &module.CommandAPI{}}, nil); err == nil {
		t.Error("ran without a path")
	}
	if err := run(t.Context(), &module.Env{}, module.CommandCore{}, []string{"/import/export.zip"}); err == nil {
		t.Error("ran without the api's core")
	}
}

// The daily walk over what imports gave is the work role's, whose River
// client leads and so runs periodic tasks; the api's queue only steps.
func TestTheDailyWalkIsTheWorkRoles(t *testing.T) {
	works, err := module.BuildWork([]module.Module{{Name: emoji.ModuleName}, wire.Module()}, &module.Env{}, moduletest.Core(t))
	i := slices.IndexFunc(works, func(w module.BuiltWork) bool { return w.Name == wire.Name })
	if err != nil || i < 0 || works[i].Register == nil || works[i].Use == nil {
		t.Fatalf("work %+v, %v", works, err)
	}
	works[i].Register(periodic.New(periodic.Options{Schema: "jobs", MaxAttempts: 3}))
	works[i].Use(nil)
}
