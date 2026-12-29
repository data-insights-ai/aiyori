// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
	"github.com/data-insights-ai/aiyori/internal/outbox/outboxtest"
)

// Without a queue of a module the api builds no client of the modules'
// queues (rho-kit's periodic.Registry.QueueClient, which never leads).
func TestNoModuleQueueBuildsNoClient(t *testing.T) {
	t.Parallel()
	if c, err := featureClient(nil, nil, slog.New(slog.DiscardHandler)); c != nil || err != nil {
		t.Errorf("%v, %v", c, err)
	}
}

// fakePorts set each field of module.Ports to a recording fake; a new
// core port adds its line here, and the coverage test fails until it does.
var fakePorts = map[string]func(*module.Ports){
	"Previews":         func(p *module.Ports) { p.Previews = &recordedPreviews{} },
	"Attached":         func(p *module.Ports) { p.Attached = nothingAttached{} },
	"EmojiNames":       func(p *module.Ports) { p.EmojiNames = knownEmoji{} },
	"Answers":          func(p *module.Ports) { p.Answers = noQueue{} },
	"WorkspaceSearch":  func(p *module.Ports) { p.WorkspaceSearch = &askedSearch{} },
	"Groups":           func(p *module.Ports) { p.Groups = emptyGroups{} },
	"Delivery":         func(p *module.Ports) { p.Delivery = pushOn{} },
	"GroupClaims":      func(p *module.Ports) { p.GroupClaims = noClaims{} },
	"Holds":            func(p *module.Ports) { p.Holds = noHolds{} },
	"EncryptionPolicy": func(p *module.Ports) { p.EncryptionPolicy = noPolicy{} },
	"Epochs":           func(p *module.Ports) { p.Epochs = noEpochs{} },
	"SeatKeys":         func(p *module.Ports) { p.SeatKeys = noEpochs{} },
	"AccountMail":      func(p *module.Ports) { p.AccountMail = noMail{} },
	"AuditRuns":        func(p *module.Ports) { p.AuditRuns = noRuns{} },
	"Scanner":          func(p *module.Ports) { p.Scanner = noScanner{} },
	"Invocations":      func(p *module.Ports) { p.Invocations = chat.NoInvocations{} },
	"Runtimes":         func(p *module.Ports) { p.Runtimes = noRuntimes{} },
}

// nothingAttached lives by no message.
type nothingAttached struct{}

func (nothingAttached) To(context.Context, uuid.UUID) (bool, error) { return false, nil }

func (nothingAttached) Among(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil }

// noRuntimes describes none.
type noRuntimes struct{}

func (noRuntimes) DescribeServices(context.Context, []uuid.UUID) (map[uuid.UUID]identity.Described, error) {
	return nil, nil
}

// noRuns knows no run.
type noRuns struct{}

func (noRuns) RunOf(context.Context, uuid.UUID) (audit.AskedRun, error) {
	return audit.AskedRun{}, audit.ErrNoRun
}

// noMail mails nobody.
type noMail struct{}

func (noMail) Recovery(context.Context, uuid.UUID, string, time.Time) error { return nil }

func (noMail) Invitation(context.Context, uuid.UUID, string, string, time.Time) error { return nil }

// noClaims applies no group claim.
type noClaims struct{}

func (noClaims) ApplyClaims(context.Context, uuid.UUID, uuid.UUID, []string, bool) error { return nil }

// noHolds is the legal holds of a workspace with none, which also names
// nothing an erasure keeps.
type noHolds struct{ compliance.NoHold }

// noPolicy forbids no encrypted channel.
type noPolicy struct{}

func (noPolicy) ForbidsEncryptedChannels(context.Context) (bool, error) { return false, nil }

// noEpochs admits no encrypted message.
type noEpochs struct{}

func (noEpochs) Admits(context.Context, uuid.UUID, int64, func(context.Context, int32) error) error {
	return chat.ErrStaleEpoch
}

func (noEpochs) SeatKey(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) ([]byte, error) {
	return nil, chat.ErrNotFound
}

// noQueue is chat's answer queue that takes every job and keeps none.
type noQueue struct{}

func (noQueue) EnqueueTx(context.Context, pgx.Tx, chat.AnswerJob) error         { return nil }
func (noQueue) EnqueueObserveTx(context.Context, pgx.Tx, chat.ObserveJob) error { return nil }
func (noQueue) EnqueueStopTx(context.Context, pgx.Tx, answers.StopJob) error    { return nil }

// askedSearch is search.WorkspaceSearch that counts the questions.
type askedSearch struct{ asked int }

func (a *askedSearch) SearchWorkspace(context.Context, string, int) (search.WorkspacePage, error) {
	a.asked++
	return search.WorkspacePage{}, nil
}

// services are the core services of a test, chat on its fakes.
func services(chats *chat.Service, parts module.ChatParts) coreServices {
	return coreServices{chat: chats, chatParts: parts, chatStore: chatpostgres.NewStore(nil, outboxtest.Discard())}
}

// recordedPreviews is chat.Previews that counts the messages it is asked
// about.
type recordedPreviews struct{ asked int }

func (r *recordedPreviews) Of(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.LinkPreview, error) {
	r.asked += len(ids)
	return nil, nil
}

// emptyGroups is chat.Groups knowing no group.
type emptyGroups struct{}

func (emptyGroups) GroupMembers(context.Context, []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	return map[uuid.UUID][]uuid.UUID{}, nil
}

func (emptyGroups) GroupNames(context.Context, []uuid.UUID) (map[uuid.UUID]string, error) {
	return map[uuid.UUID]string{}, nil
}

func (emptyGroups) LockGroups(ctx context.Context, _ []uuid.UUID, fn func(context.Context, map[uuid.UUID]chat.LockedGroup) error) error {
	return fn(ctx, map[uuid.UUID]chat.LockedGroup{})
}

func (emptyGroups) FollowLater(context.Context, uuid.UUID, []uuid.UUID) error { return nil }

// The table of core ports names every field of module.Ports once, and
// each line sees only its own field set (ADR 0018, rule "one table").
func TestCorePortsCoverEveryPort(t *testing.T) {
	t.Parallel()
	var fields []string
	for f := range reflect.TypeFor[module.Ports]().Fields() {
		fields = append(fields, f.Name)
	}
	var table []string
	for _, port := range corePorts {
		table = append(table, port.field)
	}
	if !slices.Equal(slices.Sorted(slices.Values(table)), slices.Sorted(slices.Values(fields))) ||
		!slices.Equal(slices.Sorted(maps.Keys(fakePorts)), slices.Sorted(slices.Values(fields))) {
		t.Fatalf("module.Ports has %v; corePorts wires %v, fakePorts sets %v", fields, table, slices.Sorted(maps.Keys(fakePorts)))
	}
	for _, port := range corePorts {
		var p module.Ports
		if port.set(p) {
			t.Errorf("%s counts as set on empty Ports", port.field)
		}
		fakePorts[port.field](&p)
		if !port.set(p) {
			t.Errorf("%s does not see its own field", port.field)
		}
	}
}

// A port a module implements reaches chat: chat asks it of the messages
// it lists; without a module chat keeps its no-op, and two modules
// implementing one port fail the start.
func TestModulesPortsReachTheCore(t *testing.T) {
	t.Parallel()
	chats, parts := cores.Chat(chattest.NewStore(), chattest.Accounts{}, membackend.New(), cores.ChatOptions{})
	if err := wireCorePorts(services(chats, parts), nil); err != nil {
		t.Fatalf("without modules: %v", err)
	}
	previews := &recordedPreviews{}
	search := &askedSearch{}
	with := module.Built{Name: "a", Ports: module.Ports{Previews: previews, WorkspaceSearch: search}}
	if err := wireCorePorts(services(chats, parts), []module.Built{with}); err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
	c, err := parts.Channels.CreateChannel(ctx, channels.NewChannel{Name: "links", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parts.Messages.Post(ctx, c.ID, chat.NewMessage{Markdown: "https://a.example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := parts.History.Messages(ctx, c.ID, uuid.UUID{}, 10); err != nil || previews.asked != 1 {
		t.Errorf("asked of %d messages, %v", previews.asked, err)
	}
	if _, err := parts.Search.SearchByMeaning(ctx, "deploy", 5); err != nil || search.asked != 1 {
		t.Errorf("the search asked %d times, %v", search.asked, err)
	}
	twice := with
	twice.Name = "b"
	if err := wireCorePorts(services(chats, parts), []module.Built{with, twice}); err == nil {
		t.Error("two modules implemented one port")
	}
}

// The runtimes a module derives reach identity, which shows them on its
// users (ADR 0040).
func TestTheRuntimesReachIdentity(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	agent := uuid.NewV7()
	chats, parts := cores.Chat(chattest.NewStore(), chattest.Accounts{}, membackend.New(), cores.ChatOptions{})
	s := services(chats, parts)
	s.identity = w.app.identities
	with := module.Built{Name: "a", Ports: module.Ports{Runtimes: external{agent}}}
	if err := wireCorePorts(s, []module.Built{with}); err != nil {
		t.Fatal(err)
	}
	got, err := w.app.identities.Describe(t.Context(), []identity.User{{ID: agent, Kind: identity.KindService}})
	if err != nil || !got[agent].Askable {
		t.Errorf("identity shows %v, %v", got, err)
	}
}

// external describes one account an askable external agent.
type external struct{ id uuid.UUID }

func (e external) DescribeServices(context.Context, []uuid.UUID) (map[uuid.UUID]identity.Described, error) {
	return map[uuid.UUID]identity.Described{e.id: {Party: identity.PartyAgent, Runtime: identity.RuntimeExternal, Askable: true}}, nil
}

// Every role that builds chat wires its core ports and checks them before
// it serves (ADR 0018, rule "every role"): internal/app calls
// wireCorePorts as often as it builds chat (the api through buildFeatures,
// the work role directly).
func TestEveryRoleWiresTheCorePorts(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	builds, wires, features := 0, 0, 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		text := string(src)
		builds += strings.Count(text, "cores.Chat(")
		wires += strings.Count(text, "wireCorePorts(") - strings.Count(text, "func wireCorePorts(") - strings.Count(text, "wireCorePorts(ports, built)")
		features += strings.Count(text, "buildFeatures(") - strings.Count(text, "func buildFeatures(")
	}
	if builds == 0 || builds != wires+features {
		t.Errorf("chat is built %d times; its ports are wired %d times directly and %d through buildFeatures", builds, wires, features)
	}
}

// pushOn is notify.Delivery with push on for everyone.
type pushOn struct{}

func (pushOn) Of(context.Context, uuid.UUID) (notify.DeliveryView, error) {
	return notify.DeliveryView{Push: true, DigestHour: -1}, nil
}

func (pushOn) Read(context.Context, notify.Seen) error { return nil }

// notify's port reaches notify, which shows the module's choice in a
// person's settings; without a module push is off.
func TestTheDeliveryPortReachesNotify(t *testing.T) {
	t.Parallel()
	notifyStore := notifytest.NewStore()
	notifications := notify.NewService(notifyStore, notifytest.NewConversations())
	prefs := preferences.New(notifications, notifyStore)
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleMember})
	if p, err := prefs.Preferences(ctx); err != nil || p.Delivery.Push || p.Delivery.DigestHour != -1 {
		t.Fatalf("without the module: %+v, %v", p.Delivery, err)
	}
	s := services(cores.Chat(chattest.NewStore(), chattest.Accounts{}, membackend.New(), cores.ChatOptions{}))
	s.notify = notifications
	if err := wireCorePorts(s, []module.Built{{Name: "delivery", Ports: module.Ports{Delivery: pushOn{}}}}); err != nil {
		t.Fatal(err)
	}
	if p, err := prefs.Preferences(ctx); err != nil || !p.Delivery.Push {
		t.Errorf("with the module: %+v, %v", p.Delivery, err)
	}
}

// knownEmoji is reactions.EmojiNames that knows every name.
type knownEmoji struct{}

func (knownEmoji) Has(context.Context, string) (bool, error) { return true, nil }

// The holds module's port reaches compliance when it names what an
// erasure keeps, and nothing does without it.
func TestALegalHoldReachesCompliance(t *testing.T) {
	t.Parallel()
	if legalHold(nil) != nil {
		t.Error("a hold without the module")
	}
	if legalHold([]module.Built{{Name: "holds", Ports: module.Ports{Holds: noHolds{}}}}) == nil {
		t.Error("the module's hold did not reach compliance")
	}
}

// noScanner scans nothing.
type noScanner struct{}

func (noScanner) ScanPolicy(context.Context) (files.ScanPolicy, error) {
	return files.ScanPolicy{}, nil
}

func (noScanner) Scan(context.Context, files.ScanFile) (files.Verdict, error) {
	return files.Verdict{}, nil
}

func (noScanner) Admins(context.Context) ([]uuid.UUID, error) { return nil, nil }

func (noScanner) Pace(context.Context) (bool, error) { return false, nil }
