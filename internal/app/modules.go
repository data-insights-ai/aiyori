// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"uuid"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/app/switches"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// buildFeatures builds every module of the list on the api's core, starts
// the River client that works their queues and hands the core services
// what the modules implement of their ports (wireCorePorts)
// (docs/adr/0018-feature-modules.md). heard gets the modules that hear the
// core's events, each with a queue of its own. A bad setting, a module that leaves
// out what the core relies on or a core port that fails its check is its
// error, which stops the api before it serves.
func buildFeatures(core module.Core, heard *hearings, ports coreServices) ([]module.Built, error) {
	list := features.List()
	core.MCPTools = module.MCPToolsOf(list)
	built, err := module.BuildAll(list, &module.Env{}, core)
	if err == nil {
		jobs, work := heard.listen(built), switches.NewWork()
		var claims []error
		for _, b := range built {
			jobs = append(jobs, b.Jobs...)
			for _, j := range b.Jobs {
				claims = append(claims, work.Queue(j.Queue, b.Name))
			}
		}
		for _, j := range jobs {
			if name, ok := heardModule(j.Queue); ok {
				claims = append(claims, work.Queue(j.Queue, name))
			}
		}
		err = errors.Join(append(claims, startFeatureJobs(core, jobs, work))...)
	}
	if err = errors.Join(err, wireCorePorts(ports, built)); err != nil {
		return nil, fmt.Errorf("modules: %w", err)
	}
	return built, nil
}

// startFeatureJobs builds the api's River client of the modules' queues
// and hands it to each module. It works only those queues and never
// leads: the work role's client leads and runs the periodic jobs, which a
// leading api would not know. A switched-off module's queues are paused
// (switches.Queues); work says whose each is.
func startFeatureJobs(core module.Core, jobs []module.Jobs, work *switches.Work) error {
	client, err := featureClient(core.Pool, jobs, core.Logger)
	if err != nil || client == nil {
		return err
	}
	core.Background("module-jobs", periodic.Run(client))
	if set, ok := core.Switches.(switches.Stored); ok {
		core.Background("switches-queues", switches.Queues(client, set, switches.QueuePauses(core.Pool), work, core.Logger))
	}
	return nil
}

// featureClient builds the client of the jobs' queues (rho-kit's
// periodic.Registry.QueueClient), not started, and hands it to each; nil
// without a queue. A job is tried as often as River tries by default.
func featureClient(pool *pgxbackend.Pool, jobs []module.Jobs, logger *slog.Logger) (*river.Client[pgx.Tx], error) {
	registry := periodic.New(periodic.Options{Schema: migrations.JobsSchema, MaxAttempts: river.MaxAttemptsDefault})
	for _, j := range jobs {
		registry.Queue(j.Queue, j.MaxWorkers)
		j.Register(registry)
	}
	client, err := registry.QueueClient(pool.Pool(), logger)
	if errors.Is(err, periodic.ErrNoQueue) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("module jobs: %w", err)
	}
	for _, j := range jobs {
		j.Use(client)
	}
	return client, nil
}

// apiParts are the parts that answer the contract: the core's handlers
// and every module's.
func apiParts(core api.CoreOperations, built []module.Built) []api.Part {
	parts := []api.Part{api.CorePart{CoreOperations: core}}
	for _, b := range built {
		if b.API != nil {
			parts = append(parts, b.API)
		}
	}
	return parts
}

// personalParts are the modules' parts of a person's data: every module
// but one that declares it keeps none (module.Built.Check refuses any
// other gap).
func personalParts(built []module.Built) []module.PersonalPart {
	var out []module.PersonalPart
	for _, b := range built {
		if b.Personal.Keeps() {
			out = append(out, module.PersonalPart{Module: b.Name, Personal: b.Personal})
		}
	}
	return out
}

// corePort is one port a core service defines and a module may implement:
// its field of module.Ports, whether a module set it, and the setter that
// hands it to the service.
type corePort struct {
	field string
	set   func(module.Ports) bool
	use   func(services coreServices, p module.Ports)
}

// coreServices are the core services whose ports modules implement:
// chat, its store, which enqueues an answer in the transaction of the
// message that asks for it, and notify, which the work role does not
// build (nil there).
type coreServices struct {
	chat      *chat.Service
	chatParts module.ChatParts
	chatStore *chatpostgres.Store
	notify    *notify.Service
	// signOn is identity's single sign-on, which applies the group
	// claims; nil in the work role, which signs nobody in.
	signOn *signon.Service
	// identity is identity's core, which mails people through a module;
	// nil in the work role, which neither recovers accounts nor issues
	// credentials.
	identity *identity.Service
	// audits is the api's audit log, which checks the work role's entries
	// by the assistant's runs; nil in the work role, which chains none.
	audits *audit.Service
}

// corePorts is every core port, one line each (docs/explanation/modules.md, "The
// slots"); TestCorePortsCoverEveryPort holds it to
// module.Ports.
var corePorts = []corePort{
	{"Previews", func(p module.Ports) bool { return p.Previews != nil }, func(s coreServices, p module.Ports) { s.chat.SetPreviews(p.Previews) }},
	{"Attached", func(p module.Ports) bool { return p.Attached != nil }, func(s coreServices, p module.Ports) { s.chat.SetAttached(p.Attached) }},
	{"Answers", func(p module.Ports) bool { return p.Answers != nil }, func(s coreServices, p module.Ports) { s.chatStore.SetAnswerQueue(p.Answers) }},
	{"WorkspaceSearch", func(p module.Ports) bool { return p.WorkspaceSearch != nil }, func(s coreServices, p module.Ports) {
		s.chatParts.Search.SetWorkspaceSearch(p.WorkspaceSearch)
	}},
	{"Groups", func(p module.Ports) bool { return p.Groups != nil }, func(s coreServices, p module.Ports) { s.chat.SetGroups(p.Groups) }},
	{"Delivery", func(p module.Ports) bool { return p.Delivery != nil }, func(s coreServices, p module.Ports) { s.notify.SetDelivery(p.Delivery) }},
	{"EmojiNames", func(p module.Ports) bool { return p.EmojiNames != nil }, func(s coreServices, p module.Ports) {
		s.chatParts.Reactions.SetEmojiNames(p.EmojiNames)
	}},
	{"GroupClaims", func(p module.Ports) bool { return p.GroupClaims != nil }, func(s coreServices, p module.Ports) {
		if s.signOn != nil {
			s.signOn.SetGroupClaims(p.GroupClaims)
		}
	}},
	{"Holds", func(p module.Ports) bool { return p.Holds != nil }, func(s coreServices, p module.Ports) { s.chat.SetHolds(p.Holds) }},
	{"EncryptionPolicy", func(p module.Ports) bool { return p.EncryptionPolicy != nil }, func(s coreServices, p module.Ports) {
		s.chat.SetEncryptionPolicy(p.EncryptionPolicy)
	}},
	{"Epochs", func(p module.Ports) bool { return p.Epochs != nil }, func(s coreServices, p module.Ports) { s.chat.SetEpochs(p.Epochs) }},
	{"AccountMail", func(p module.Ports) bool { return p.AccountMail != nil }, func(s coreServices, p module.Ports) {
		if s.identity != nil {
			s.identity.SetAccountMail(p.AccountMail)
		}
	}},
	{"AuditRuns", func(p module.Ports) bool { return p.AuditRuns != nil }, func(s coreServices, p module.Ports) {
		if s.audits != nil {
			s.audits.SetRuns(p.AuditRuns)
		}
	}},
	{"Scanner", func(p module.Ports) bool { return p.Scanner != nil }, func(s coreServices, p module.Ports) { s.chatParts.Files.SetScanner(p.Scanner) }},
	{"Invocations", func(p module.Ports) bool { return p.Invocations != nil }, func(s coreServices, p module.Ports) {
		s.chat.SetInvocations(p.Invocations)
	}},
	{"Runtimes", func(p module.Ports) bool { return p.Runtimes != nil }, func(s coreServices, p module.Ports) {
		if s.identity != nil {
			s.identity.SetRuntimes(p.Runtimes)
		}
	}},
}

// wireCorePorts hands the core services what the modules implement of
// their ports and checks them. Every role that builds chat calls it
// before it serves, with its modules (in the work role, their work); a
// port two modules implement fails.
func wireCorePorts(s coreServices, built []module.Built) error {
	var errs []error
	for _, port := range corePorts {
		by := ""
		for _, b := range built {
			if !port.set(b.Ports) {
				continue
			}
			if by != "" {
				errs = append(errs, fmt.Errorf("core port %s is implemented by modules %s and %s", port.field, by, b.Name))
				continue
			}
			by = b.Name
			port.use(s, b.Ports)
		}
	}
	errs = append(errs, s.chat.Check(), s.chatParts.Search.Check(), s.chatParts.Reactions.Check(), s.chatStore.Check())
	if s.notify != nil {
		errs = append(errs, s.notify.Check())
	}
	return errors.Join(errs...)
}

// hearings hand the modules the events they hear, the core's and the
// modules' own (module.Provides.Hears), as River jobs: after the core's own reactions,
// the relay inserts one job per module that hears the event, on that
// module's own queue, unique by the entry and the module, so a resent
// entry inserts nothing new. Each job is worked apart, with River's own
// number of tries, not the relay's client's, and stays until it is done.
type hearings struct {
	kinds  map[module.CoreEvent]string
	hears  map[string]map[module.CoreEvent]module.Hear
	client *river.Client[pgx.Tx]
	// kept replaces the kept answers about a message that was edited,
	// deleted or expired (idempotency.Kept), so text the message no
	// longer has does not outlive it there; nil when nothing is kept.
	kept keptAbout
}

// heardArgs is one module's job for one core event: ids only, as the
// event's payload is.
type heardArgs struct {
	Module  string    `json:"module" river:"unique"`
	EventID uuid.UUID `json:"eventId" river:"unique"`
	Event   string    `json:"event"`
	Payload []byte    `json:"payload"`
}

// Kind implements river.JobArgs.
func (heardArgs) Kind() string { return "module.heard" }

// heardQueue is the queue of a module's core events.
func heardQueue(name string) string { return "heard_" + name }

// heardModule is the module whose events queue waits in; false for a
// queue of no module's events.
func heardModule(queue string) (string, bool) { return strings.CutPrefix(queue, "heard_") }

// listen takes the modules that hear core events and returns their
// queues; one worker serves all of them. The kept answers' checks have a
// queue of their own.
func (h *hearings) listen(built []module.Built) []module.Jobs {
	h.kinds, h.hears = module.Heard(built), map[string]map[module.CoreEvent]module.Hear{}
	var jobs []module.Jobs
	for _, b := range built {
		if len(b.Hears) == 0 {
			continue
		}
		h.hears[b.Name] = b.Hears
		register := func(*periodic.Registry) {} // the first queue registers the worker
		if len(jobs) == 0 {
			register = func(r *periodic.Registry) { periodic.AddWorker(r, &heardWorker{hears: h.hears}) }
		}
		jobs = append(jobs, module.Jobs{Queue: heardQueue(b.Name), MaxWorkers: 2, Register: register, Use: h.use})
	}
	if h.kept != nil {
		jobs = append(jobs, idempotency.ExpiredJobs(h.kept.Expired, h.use))
	}
	return jobs
}

// hand inserts a job for every module that hears e, from its canonical
// copy only; should the insert fail, the relay sends e again.
func (h *hearings) hand(ctx context.Context, e rhooutbox.Entry) error {
	if err := h.forgotten(ctx, e); err != nil {
		return err
	}
	params := append(h.params(e), h.expired(e)...)
	if len(params) == 0 {
		return nil
	}
	if h.client == nil {
		return fmt.Errorf("modules hear %s, but their jobs have no client", e.MessageType)
	}
	_, err := h.client.InsertMany(ctx, params)
	return err
}

// use is the client of the modules' queues, which inserts their jobs
// unless the role gave hearings its own (serve: the relay's, on its pool).
func (h *hearings) use(c *river.Client[pgx.Tx]) {
	if h.client == nil {
		h.client = c
	}
}

// params are the jobs e makes: none for a copy that is not canonical.
func (h *hearings) params(e rhooutbox.Entry) []river.InsertManyParams {
	name := module.CoreEvent(e.MessageType)
	if kind, known := h.kinds[name]; !known || realtime.ClassifyChannel(e.RoutingKey) != kind {
		return nil
	}
	var out []river.InsertManyParams
	for module, hears := range h.hears {
		if hears[name] != nil {
			out = append(out, river.InsertManyParams{
				Args:       heardArgs{Module: module, EventID: uuid.UUID(e.ID), Event: e.MessageType, Payload: e.Payload},
				InsertOpts: &river.InsertOpts{Queue: heardQueue(module), MaxAttempts: river.MaxAttemptsDefault, UniqueOpts: river.UniqueOpts{ByArgs: true}},
			})
		}
	}
	return out
}

// heardWorker runs a module's handler for its job; its error has River
// try the job again later, that module's alone.
type heardWorker struct {
	river.WorkerDefaults[heardArgs]
	hears map[string]map[module.CoreEvent]module.Hear
}

// Work implements river.Worker.
func (w *heardWorker) Work(ctx context.Context, job *river.Job[heardArgs]) error {
	hear := w.hears[job.Args.Module][module.CoreEvent(job.Args.Event)]
	if hear == nil {
		return river.JobCancel(fmt.Errorf("module %s no longer hears %s", job.Args.Module, job.Args.Event))
	}
	return hear(ctx, job.Args.Payload)
}

// legalHold is the holds module's port as compliance asks it: what an
// erasure keeps; nil without that module.
func legalHold(built []module.Built) compliance.Hold {
	for _, b := range built {
		if h, ok := b.Ports.Holds.(compliance.Hold); ok {
			return h
		}
	}
	return nil
}

// keptAbout is what the kept answers hear of the messages they are about.
type keptAbout interface {
	Edited(ctx context.Context, message uuid.UUID) error
	Forget(ctx context.Context, message uuid.UUID) error
	Expired(ctx context.Context, channel uuid.UUID) error
}

// forgotten replaces the kept answers about the message a canonical
// message.edited or message.deleted names, an update of a few rows;
// should it fail, the relay sends e again.
func (h *hearings) forgotten(ctx context.Context, e rhooutbox.Entry) error {
	change := chat.EventType(e.MessageType)
	if h.kept == nil || realtime.ClassifyChannel(e.RoutingKey) != "channel" ||
		change != chat.MessageEdited && change != chat.MessageDeleted {
		return nil
	}
	ids, err := module.ParseEventIDs(e.Payload)
	if err != nil {
		return fmt.Errorf("a changed message's kept answers: %w", err)
	}
	if change == chat.MessageEdited {
		return h.kept.Edited(ctx, ids.MessageID)
	}
	return h.kept.Forget(ctx, ids.MessageID)
}

// expired is the check of the kept answers a canonical messages.expired
// makes, as a job (idempotency.ExpiredJob); none without them.
func (h *hearings) expired(e rhooutbox.Entry) []river.InsertManyParams {
	if h.kept == nil || e.MessageType != string(chat.MessagesExpired) || realtime.ClassifyChannel(e.RoutingKey) != "channel" {
		return nil
	}
	ids, err := module.ParseEventIDs(e.Payload)
	if err != nil || ids.ChannelID == (uuid.UUID{}) {
		return nil
	}
	return []river.InsertManyParams{idempotency.ExpiredJob(uuid.UUID(e.ID), ids.ChannelID)}
}
