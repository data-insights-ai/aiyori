// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package wire_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	chatanswers "github.com/data-insights-ai/aiyori/internal/chat/answers"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	answerjobs "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering/jobs"
	"github.com/data-insights-ai/aiyori/internal/outbox"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/clients/llm"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands"
	assistantpostgres "github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/wire"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// answerStack is serve's enqueuing and the work role's answering on a
// real database: chat, identity, the assistant store, River, and the fake
// provider.
type answerStack struct {
	t    *testing.T
	pool *pgxbackend.Pool
	// workPool is the work role's login, for what only its sweep does.
	workPool *pgxbackend.Pool
	chats    *chat.Service
	rooms    *channels.Service
	lists    *history.Service
	posts    *messages.Service
	asker    chatanswers.Asker
	ids      module.Accounts
	runs     *assistantpostgres.Store
	done     <-chan *river.Event
	answers  wire.Answering
	ada, bob context.Context
	helper   uuid.UUID
	// queue is serve's insert-only client; commandAnswers the answers
	// of slash commands, which both roles reach.
	queue          *wire.JobQueue
	commandAnswers *assistanttest.Answers
}

func newStack(t *testing.T) *answerStack { return newStackWorking(t, true) }

// newStackWorking builds the stack; with work false no job runs, so jobs
// stay queued.
func newStackWorking(t *testing.T, work bool) *answerStack {
	t.Helper()
	pool, name := testdb.New(t)
	ids := testIdentity(t, pool, false)
	provider, err := llm.New(llm.Fake)
	if err != nil {
		t.Fatal(err)
	}
	limits := runs.DefaultLimits
	limits.FlushEvery = time.Nanosecond
	limits.StaleAnswerAfter = time.Nanosecond
	fallback := &billing.Fallback{Provider: llm.Fake}
	logger := slog.New(slog.DiscardHandler)
	// serve enqueues on an insert-only client, the work role works the jobs.
	insert, err := jobRegistry().InsertOnly(pool.Pool(), logger)
	if err != nil {
		t.Fatal(err)
	}
	queue := wire.NewJobQueue()
	queue.Use(insert)
	s := &answerStack{
		t: t, pool: pool, ids: ids, runs: assistantpostgres.NewStore(pool), queue: queue,
		commandAnswers: assistanttest.NewAnswers(time.Minute, time.Now), workPool: testdb.Pool(t, name, "aiyori_work"),
	}
	s.chats, s.rooms, s.lists, s.posts, s.asker = chatOn(testdb.ChatStore(pool, queue), ids)
	// The work role's side runs as its own login, aiyori_work.
	workPool := s.workPool
	workIDs := testIdentity(t, workPool, true)
	// As in work.go: the work role enqueues an observer's answer on its own client.
	workQueue := wire.NewJobQueue()
	workChats, workParts := cores.Chat(testdb.ChatStore(workPool, workQueue), workIDs, membackend.New(), cores.ChatOptions{})
	bills := billing.NewService(billing.Ports{
		Store: assistantpostgres.NewBilling(workPool), Spend: assistanttest.NewSpend(), Sealer: assistanttest.Sealer{}, Channels: workChats,
		Models: provider, Fallback: fallback,
	})
	store := assistantpostgres.NewStore(workPool)
	commands := commands.NewCommandWorker(commands.CommandWorkerPorts{
		Store: store, Runs: store, Accounts: workIDs, Callers: workIDs, People: workIDs, Models: provider, Billing: bills, Writer: provider,
		Chat:    withHistory{workChats, workParts.History},
		Answers: s.commandAnswers, Live: wire.NewCommandLive(workPool, outbox.NewWriter(outbox.Table(workPool), nil)),
	}, limits)
	registry := jobRegistry()
	s.answers = wire.RegisterAnswering(registry, wire.WorkPorts{
		Pool: workPool, Events: outbox.NewWriter(outbox.Table(workPool), nil), Provider: provider, Limits: limits, Fallback: fallback,
		Queue: workQueue, Chats: workChats, Parts: workParts, People: workIDs, Billing: bills, Commands: commands,
	})
	client, err := registry.Client(workPool.Pool(), logger)
	if err != nil {
		t.Fatal(err)
	}
	workQueue.Use(client)
	done, cancelSubscription := client.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed)
	t.Cleanup(cancelSubscription)
	if work {
		workJobs(t, periodic.Run(client))
	}
	s.done = done
	s.ada, s.bob = s.person("Ada"), s.person("Bob")
	s.helper = s.assistant("Helper")
	return s
}

// workJobs works the queue's jobs with run until the test ends.
func workJobs(t *testing.T, run func(context.Context) error) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan error)
	go func() { stopped <- run(ctx) }()
	t.Cleanup(func() {
		stop()
		if err := <-stopped; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("job queue: %v", err)
		}
	})
}

// testIdentity is the identity service on pool, reading accounts alone
// when accountsOnly, as the work role does.
func testIdentity(t *testing.T, pool *pgxbackend.Pool, accountsOnly bool) module.Accounts {
	t.Helper()
	store := testdb.IdentityStore(pool, accountsOnly)
	ids, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		identity.Settings{
			PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Scopes: []string{identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite},
			Limits: identity.Limits{MaxUploadSize: chat.MaxAttachmentSize, MaxAttachments: chat.MaxAttachments},
		})
	if err != nil {
		t.Fatal(err)
	}
	return module.NewAccounts(ids, module.IdentityParts{ServiceAccounts: serviceaccounts.New(ids, store), People: people.New(ids, store)})
}

func (s *answerStack) person(name string) context.Context {
	s.t.Helper()
	u := identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: name, Email: strings.ToLower(name) + "@example.org", Role: identity.RoleMember,
		Handle: slices.Repeat([]byte(uuid.NewV7().String()[:16]), 2), CreatedAt: time.Now(),
	}
	if err := testdb.IdentityStore(s.pool, false).InsertUser(s.t.Context(), u); err != nil {
		s.t.Fatal(err)
	}
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: u.ID, Role: identity.RoleMember})
}

func (s *answerStack) assistant(name string) uuid.UUID {
	s.t.Helper()
	id := uuid.NewV7()
	err := s.runs.InsertSettings(s.t.Context(), assistant.Settings{AssistantID: id, Provider: llm.Fake, Model: "fake-small", UpdatedAt: time.Now(), Version: 1})
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.ids.CreateAssistantAccount(s.t.Context(), serviceaccounts.NewAssistantAccount{ID: id, DisplayName: name, CreatedBy: s.adaID()}); err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s *answerStack) channel(kind chat.Kind, name string, members ...uuid.UUID) uuid.UUID {
	s.t.Helper()
	c, err := s.rooms.CreateChannel(s.ada, channels.NewChannel{Name: name, Kind: kind})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, m := range members {
		if _, err := s.rooms.AddMember(s.ada, c.ID, m); err != nil {
			s.t.Fatal(err)
		}
	}
	return c.ID
}

// awaitAnswer waits for the end of the answer job of messageID.
func (s *answerStack) awaitAnswer(messageID uuid.UUID) {
	s.t.Helper()
	s.awaitJob(answerjobs.AnswerKind, messageID)
}

// awaitJob waits for the end of the job of kind about messageID. The
// subscription also hears the periodic sweep, which River runs on start,
// so the events of every other job are skipped. The deadline is go
// test's -timeout, less a second to fail here rather than panic.
func (s *answerStack) awaitJob(kind string, messageID uuid.UUID) {
	s.t.Helper()
	ctx := s.t.Context()
	if deadline, ok := s.t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline.Add(-time.Second))
		defer cancel()
	}
	for {
		select {
		case ev := <-s.done:
			if !isJob(ev, kind, messageID) {
				continue
			}
			if ev.Kind != river.EventKindJobCompleted {
				s.t.Fatalf("the %s job ended with %s: %v", kind, ev.Kind, ev.Job.Errors)
			}
			return
		case <-ctx.Done():
			s.t.Fatalf("the %s job did not end", kind)
		}
	}
}

// isJob says whether ev is of the job of kind about messageID.
func isJob(ev *river.Event, kind string, messageID uuid.UUID) bool {
	if ev.Job == nil || ev.Job.Kind != kind {
		return false
	}
	var args struct {
		MessageID uuid.UUID `json:"messageId"`
	}
	return json.Unmarshal(ev.Job.EncodedArgs, &args) == nil && args.MessageID == messageID
}

// answered posts text and waits for the job it starts; it returns the
// assistant's reply.
func (s *answerStack) answered(channelID uuid.UUID, text string, root uuid.UUID) chat.MessageView {
	s.t.Helper()
	m, err := s.posts.Post(s.ada, channelID, chat.NewMessage{Markdown: text, ThreadRootID: root})
	if err != nil {
		s.t.Fatal(err)
	}
	s.awaitAnswer(m.ID)
	thread := root
	if thread == (uuid.UUID{}) {
		thread = m.ID
	}
	replies, err := s.lists.Replies(s.ada, thread, uuid.UUID{}, 0)
	if err != nil || len(replies.Items) == 0 {
		s.t.Fatalf("replies %+v, %v", replies.Items, err)
	}
	return replies.Items[0]
}

func TestAMentionIsAnsweredThroughTheQueue(t *testing.T) {
	s := newStack(t)
	general := s.channel(chat.KindPublic, "general", s.helper)

	reply := s.answered(general, "Hi <@"+s.helper.String()+">, how are you?", uuid.UUID{})
	if reply.AuthorID != s.helper || reply.Markdown != llm.FakeAnswer || reply.Answer.State != chat.AnswerDone || reply.Answer.For != s.adaID() {
		t.Errorf("answer in the channel's thread %+v", reply)
	}
	run, err := s.runs.Run(t.Context(), reply.ID)
	if err != nil || run.State != chat.AnswerDone || run.FinishedAt == nil ||
		run.Usage.Model != "fake-small" || run.Usage.InputTokens == 0 || run.Usage.OutputTokens == 0 {
		t.Errorf("run %+v, %v", run, err)
	}

	// Closing it asked notify, in its transaction, to tell Ada.
	var told int
	if err := s.pool.Pool().QueryRow(t.Context(), "SELECT count(*) FROM outbox.outbox_entries WHERE topic = $1 AND payload->>'id' = $2",
		outbox.Notify, notify.DerivedID(reply.ID, "answered", s.adaID()).String()).Scan(&told); err != nil || told != 1 {
		t.Errorf("notify requests for the answer: %d, %v", told, err)
	}

	inThread := s.answered(general, "And <@"+s.helper.String()+"> once more", reply.ThreadRootID)
	if inThread.ThreadRootID != reply.ThreadRootID || inThread.Answer.State != chat.AnswerDone {
		t.Errorf("answer in the thread %+v", inThread)
	}

	failed := s.answered(general, "<@"+s.helper.String()+"> "+llm.FakeFailure, uuid.UUID{})
	if bare(failed.Answer) != (answerStatus{State: chat.AnswerFailed, Problem: chat.ProblemUnavailable, For: s.adaID(), To: failed.ThreadRootID}) {
		t.Errorf("a failed call shows %+v", failed.Answer)
	}
}

// An answer that mentions a member records the mention and notifies them
// on the work login that writes it, as a person's message would.
func TestAnAnswerMentionsAMemberOnTheWorkLogin(t *testing.T) {
	s := newStack(t)
	bob, _ := identity.PrincipalFrom(s.bob)
	general := s.channel(chat.KindPublic, "general", s.helper, bob.UserID)
	reply := s.answered(general, "<@"+s.helper.String()+"> "+llm.FakeMention+" who reviews, <@"+bob.UserID.String()+">?", uuid.UUID{})
	if reply.Answer.State != chat.AnswerDone || reply.Markdown != llm.FakeAnswer+" <@"+bob.UserID.String()+">" {
		t.Fatalf("answer %q, %+v", reply.Markdown, reply.Answer)
	}
	var mentioned int
	err := s.pool.Pool().QueryRow(t.Context(), "SELECT count(*) FROM chat.mentions WHERE message_id = $1 AND user_id = $2", reply.ID, bob.UserID).Scan(&mentioned)
	if err != nil || mentioned != 1 {
		t.Errorf("mentions of bob: %d, %v", mentioned, err)
	}
	var told int
	if err := s.pool.Pool().QueryRow(t.Context(), "SELECT count(*) FROM outbox.outbox_entries WHERE topic = $1 AND payload->>'id' = $2",
		outbox.Notify, notify.DerivedID(reply.ID, "mention", bob.UserID).String()).Scan(&told); err != nil || told != 1 {
		t.Errorf("notify requests of the mention: %d, %v", told, err)
	}
	var following bool
	err = s.pool.Pool().QueryRow(t.Context(), "SELECT following FROM chat.thread_reads WHERE root_id = $1 AND user_id = $2",
		reply.ThreadRootID, bob.UserID).Scan(&following)
	if err != nil || !following {
		t.Errorf("bob follows the answer's thread: %v, %v", following, err)
	}
}

func TestAPrivateMessageNeverReachesAnAssistantOutside(t *testing.T) {
	s := newStack(t)
	design := s.channel(chat.KindPrivate, "design")
	m, err := s.posts.Post(s.ada, design, chat.NewMessage{Markdown: "secret <@" + s.helper.String() + ">"})
	if err != nil {
		t.Fatal(err)
	}
	// Any job that would carry the message to an assistant names it or
	// the assistant (an answer, an observation); the River client's own
	// periodic jobs name neither.
	var queued int
	if err := s.pool.Pool().QueryRow(t.Context(),
		"SELECT count(*) FROM jobs.river_job WHERE args->>'messageId' = $1 OR args->>'assistantId' = $2",
		m.ID.String(), s.helper.String()).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	replies, err := s.lists.Replies(s.ada, m.ID, uuid.UUID{}, 0)
	if queued != 0 || err != nil || len(replies.Items) != 0 {
		t.Errorf("%d jobs, replies %+v, %v", queued, replies.Items, err)
	}
}

func (s *answerStack) adaID() uuid.UUID {
	p, _ := identity.PrincipalFrom(s.ada)
	return p.UserID
}

// The sweep leaves an answer whose job still waits, and closes one whose
// job is gone.
func TestTheSweepClosesAnAnswerWithoutAJob(t *testing.T) {
	s := newStackWorking(t, false)
	general := s.channel(chat.KindPublic, "general", s.helper)
	m, err := s.posts.Post(s.ada, general, chat.NewMessage{Markdown: "<@" + s.helper.String() + "> hi"})
	if err != nil {
		t.Fatal(err)
	}
	sweep := s.answers.Sweep
	if n, err := sweep.Sweep(t.Context()); n != 0 || err != nil {
		t.Errorf("closed %d with a job waiting, %v", n, err)
	}
	if _, err := s.pool.Pool().Exec(t.Context(), "DELETE FROM jobs.river_job"); err != nil {
		t.Fatal(err)
	}
	if n, err := sweep.Sweep(t.Context()); n != 1 || err != nil {
		t.Errorf("closed %d, %v", n, err)
	}
	replies, err := s.lists.Replies(s.ada, m.ID, uuid.UUID{}, 0)
	want := answerStatus{State: chat.AnswerFailed, Problem: chat.ProblemFailed, For: s.adaID(), To: m.ID}
	if err != nil || len(replies.Items) != 1 || bare(replies.Items[0].Answer) != want {
		t.Errorf("replies %+v, %v", replies.Items, err)
	}
}

// A message asks each assistant once, on the real index: askAssistant for
// one the post asked already is a conflict.
func TestAMessageAsksEachAssistantOnce(t *testing.T) {
	s := newStackWorking(t, false)
	general := s.channel(chat.KindPublic, "general", s.helper)
	m, err := s.posts.Post(s.ada, general, chat.NewMessage{Markdown: "<@" + s.helper.String() + "> once"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.asker.Ask(s.ada, m.ID, s.helper); !errors.Is(err, chat.ErrAnsweredOnce) {
		t.Errorf("asked again: %v", err)
	}
}

// A direct conversation with an assistant is answered without a mention,
// in the conversation itself, and its run is stored as the person's own
// use (the widened checks of assistant.runs).
func TestADirectConversationIsAnsweredThroughTheQueue(t *testing.T) {
	s := newStack(t)
	direct, err := s.rooms.OpenDirect(s.ada, []uuid.UUID{s.helper})
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.posts.Post(s.ada, direct.ID, chat.NewMessage{Markdown: "how are you?"})
	if err != nil {
		t.Fatal(err)
	}
	s.awaitAnswer(m.ID)
	page, err := s.lists.Messages(s.ada, direct.ID, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 2 || page.Items[0].AuthorID != s.helper || page.Items[0].Answer.State != chat.AnswerDone {
		t.Errorf("the conversation %+v, %v", page.Items, err)
	}
}

// answerStatus is what a test compares of an answer: its state, problem,
// and whom and which message it answers.
type answerStatus struct {
	State   chat.AnswerState
	Problem chat.AnswerProblem
	For, To uuid.UUID
}

func bare(a chat.Answer) answerStatus {
	return answerStatus{State: a.State, Problem: a.Problem, For: a.For, To: a.To}
}

// jobRegistry is the job queue's registry as the work role's, in its
// schema.
func jobRegistry() *periodic.Registry {
	return periodic.New(periodic.Options{Schema: migrations.JobsSchema, MaxAttempts: 3})
}

// chatOn is chat's core on store with the channels and history parts the
// tests set up and read with.
func chatOn(store cores.ChatStore, accounts chat.Accounts) (*chat.Service, *channels.Service, *history.Service, *messages.Service, chatanswers.Asker) {
	core := chat.NewService(store, accounts, membackend.New())
	return core, channels.New(core, store), history.New(core, store), messages.New(core, store), chatanswers.NewAsker(core, store)
}

// chat's core and history under names of their own, so withHistory can
// embed them side by side.
type (
	chatCore    = chat.Service
	historyPart = history.Service
)

// withHistory is chat's core with its history: the commands' Reader.
type withHistory struct {
	*chatCore
	*historyPart
}
