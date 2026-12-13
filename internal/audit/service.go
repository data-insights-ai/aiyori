// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package audit

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"maps"
	"net/netip"
	"time"
	"uuid"

	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"
)

// ErrInvalidInput: a filter or cursor the log cannot use.
var ErrInvalidInput = errors.New("audit: invalid input")

// unknownActor stands for an actor nobody could name, such as the person
// behind a passkey that did not verify.
const unknownActor = "unknown"

// DefaultRetention is how long entries are kept unless configured
// otherwise; MinRetention is the shortest allowed, so a mistake in the
// configuration cannot erase the recent past.
const (
	DefaultRetention = 365 * 24 * time.Hour
	MinRetention     = 90 * 24 * time.Hour
)

// exportPage is how many entries an export reads at once.
const exportPage = 500

// Settings are the log's retention and clock; zero values take the
// defaults.
type Settings struct {
	// Retention is how long entries are kept; the operator's audit-cut and
	// audit-prune remove older ones (ADR 0016).
	Retention time.Duration
	Now       func() time.Time
	// Discard records nothing: a demo instance (DEMO_MODE) keeps no audit
	// log, so no visitor's address or doings outlive the visit.
	Discard bool
}

// EventRecorded is the realtime event of a new entry: the admins, who read
// the log, refetch it. It is written in the entry's own transaction
// (auditing.TellAdmins). It carries no identifier: an entry's fields are
// read through the API.
const EventRecorded = "audit.recorded"

// Service records entries and lets admins read them. In a role that holds
// no chain key (the work role, NewRecorder) it only records: it hands each
// entry to the api, which checks and chains it (Accept).
type Service struct {
	log *kitauditlog.Logger
	// hand hands an entry over instead of chaining it; nil in the api.
	hand     func(ctx context.Context, h Handed) error
	settings Settings
	// requireAdmin returns nil when the caller in ctx may read the log.
	requireAdmin func(ctx context.Context) error
	logger       *slog.Logger
	// runs names who asked a run; nil until the assistant module sets it.
	runs Runs
}

// Handed is an entry a role without the chain key hands to the api, with
// the time it says it was recorded. It names no client address or
// request: the work role serves none.
type Handed struct {
	At    time.Time `json:"at"`
	Entry Entry     `json:"entry"`
}

// HandedBy is the detail Accept sets on every entry it chains for the
// work role, so an admin tells its statements from the api's own; the
// work role cannot set or remove it, as the api's chain key seals it.
const HandedBy = "handedBy"

// HandedAt is the detail with the time the work role states it recorded a
// handed-over entry at: its claim, apart from the time the api seals.
const HandedAt = "handedAt"

// RequestedBy is the detail that names the person an assistant acted for.
// On an entry the work role hands over the api sets it from the run
// (Runs), never from what the work role states (auditing.Receiver).
const RequestedBy = "requestedBy"

// ErrNoLog: the role holds no audit log to read or chain into.
var ErrNoLog = errors.New("audit: this role holds no audit log")

// Run is the detail that names the assistant's run an entry is part of
// (the assistant module's runs, whose id is its reply's).
const Run = "run"

// RunUnverified is the detail that keeps the run an entry the work role
// handed over named, when the api holds no grant of it to check it by:
// the entry then names nobody who asked, and its actor is only known to
// be an assistant.
const RunUnverified = "runUnverified"

// Woken is the detail of an entry of a woken run (AskedRun.Woken): the run
// that set its task, or "unknown", for an admin to follow by hand.
const Woken = "woken"

// Runs names who asked an assistant's run, from a record only the api
// writes (the assistant module's grant of the run): the api checks an
// entry the work role hands over by it (auditing.Receiver). It is the
// audit core's port, as the module cannot import internal/app;
// module.Ports.AuditRuns.
type Runs interface {
	// RunOf returns ErrNoRun for a run the api recorded nobody asking.
	RunOf(ctx context.Context, id uuid.UUID) (AskedRun, error)
}

// AskedRun is who asked a run, of which assistant, in which conversation
// (zero for none), and until when it may act for them. A woken run (a
// follow-up's or a task's, whose task the work role wrote) names no
// asker the api can vouch for: Woken, with the run that set its task
// (WokenFrom, zero when unknown).
type AskedRun struct {
	Asker, Assistant, Channel uuid.UUID
	Until                     time.Time
	Woken                     bool
	WokenFrom                 uuid.UUID
}

// ErrNoRun is a run the api recorded nobody asking.
var ErrNoRun = errors.New("audit: no such run")

// SetRuns sets the port that names a run's asker (module.Ports.AuditRuns).
func (s *Service) SetRuns(r Runs) { s.runs = r }

// RunOf names who asked run id; ErrNoRun without the port.
func (s *Service) RunOf(ctx context.Context, id uuid.UUID) (AskedRun, error) {
	if s.runs == nil {
		return AskedRun{}, ErrNoRun
	}
	return s.runs.RunOf(ctx, id)
}

// NewRecorder is the service of a role that holds no chain key: Record
// hands each entry to hand, and it reads nothing.
func NewRecorder(hand func(ctx context.Context, h Handed) error, settings Settings, logger *slog.Logger) *Service {
	if settings.Now == nil {
		settings.Now = time.Now
	}
	return &Service{hand: hand, settings: settings, logger: logger,
		requireAdmin: func(context.Context) error { return ErrNoLog }}
}

// NewService builds the service on rho-kit's logger, whose store is the
// audit schema in production and memory in tests. requireAdmin is the
// caller check of the reading operations (identity answers it).
func NewService(log *kitauditlog.Logger, settings Settings, requireAdmin func(ctx context.Context) error, logger *slog.Logger) (*Service, error) {
	settings.Retention = cmp.Or(settings.Retention, DefaultRetention)
	if err := CheckRetention(settings.Retention); err != nil {
		return nil, err
	}
	if settings.Now == nil {
		settings.Now = time.Now
	}
	return &Service{log: log, settings: settings, requireAdmin: requireAdmin, logger: logger}, nil
}

// CheckRetention refuses a retention below MinRetention.
func CheckRetention(d time.Duration) error {
	if d < MinRetention {
		return fmt.Errorf("audit: retention %s is below the minimum of %d days", d, int(MinRetention.Hours()/24))
	}
	return nil
}

// Retention is how long entries are kept.
func (s *Service) Retention() time.Duration { return s.settings.Retention }

// metadata is what an event carries beside rho-kit's fields.
type metadata struct {
	KeyID     string            `json:"keyId,omitempty"`
	RequestID string            `json:"requestId,omitempty"`
	Details   map[string]string `json:"details,omitempty"`
}

// Record appends an entry for a change. Inside a caller's transaction
// rho-kit's log appends a success as that transaction's last statement,
// so it commits with the change, and a failure of that append rolls the
// change back. A refusal or failure, and a success the log could not
// append there, are appended once the transaction ended; one of those
// that fails is dropped: logged, counted (auditing.DroppedEntries) and
// never the caller's failure. Outside a transaction Record does not fail
// its caller either: the change has happened, so a lost entry is logged
// at error with everything but its details and counted, and the server
// log keeps it for monitoring (A.8.16). A canceled request still records.
// A recorder hands the entry over under the same rules (NewRecorder).
func (s *Service) Record(ctx context.Context, e Entry) {
	if s.settings.Discard {
		return
	}
	r := RequestFrom(ctx)
	var err error
	if s.hand != nil {
		err = s.hand(context.WithoutCancel(ctx), Handed{At: s.settings.Now(), Entry: e})
	} else {
		var event kitauditlog.Event
		if event, err = toLogged(s.settings.Now(), e, r); err == nil {
			err = s.log.LogE(context.WithoutCancel(ctx), event)
		}
	}
	if err != nil {
		s.logger.LogAttrs(ctx, slog.LevelError, "audit entry lost",
			slog.String("action", string(e.Action)), slog.String("target", e.Target),
			slog.String("actor", actorName(e.Actor)), slog.String("request", r.ID), slog.Any("error", err))
	}
}

// Accept chains an entry the work role handed over, after the caller
// checked its actor (auditing.Receiver), marked HandedBy "work". It is
// sealed at the api's time, so a taken-over work role cannot place an act
// before a hold, a deletion or a cut; the time the work role states stays
// only as the detail HandedAt. It names no API key and no request: the
// work role serves none, so either would be its claim on someone else's
// key or request. It takes id, its outbox entry's, so a second try of
// one that was chained fails instead of chaining it twice. Unlike Record
// it returns a failure, so the outbox relay tries again.
func (s *Service) Accept(ctx context.Context, id string, h Handed) error {
	if s.settings.Discard {
		return nil
	}
	if s.log == nil {
		return ErrNoLog
	}
	details := maps.Clone(h.Entry.Details)
	if details == nil {
		details = map[string]string{}
	}
	details[HandedBy] = "work"
	if !h.At.IsZero() {
		details[HandedAt] = h.At.UTC().Format(time.RFC3339Nano)
	}
	h.Entry.Details, h.Entry.KeyID = details, uuid.UUID{}
	event, err := toLogged(s.settings.Now(), h.Entry, Request{})
	if err != nil {
		return err
	}
	event.ID = id
	return s.log.LogE(ctx, event)
}

// toLogged is e as rho-kit's log keeps it, at at, from request r.
func toLogged(at time.Time, e Entry, r Request) (kitauditlog.Event, error) {
	meta := metadata{RequestID: r.ID, Details: e.Details}
	if e.KeyID != (uuid.UUID{}) {
		meta.KeyID = e.KeyID.String()
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return kitauditlog.Event{}, err
	}
	event := kitauditlog.Event{
		Timestamp: at, Actor: actorName(e.Actor), Action: string(e.Action), Resource: e.Target,
		Status: string(cmp.Or(e.Outcome, OutcomeSuccess)), Metadata: raw,
	}
	if ip, perr := netip.ParseAddr(r.IP); perr == nil {
		event.IPAddress = ip.String()
	}
	return event, nil
}

func actorName(id uuid.UUID) string {
	if id == (uuid.UUID{}) {
		return unknownActor
	}
	return id.String()
}

// List returns one page of entries, newest first; only admins may.
func (s *Service) List(ctx context.Context, f Filter, cursor string, limit int) (Page, error) {
	if err := s.requireAdmin(ctx); err != nil {
		return Page{}, err
	}
	return s.page(ctx, f, cursor, limit)
}

// Export checks the caller (only admins may) and the filter, and returns
// every entry the filter matches, newest first, read a page at a time
// while the sequence is consumed. A read that fails ends it with the error.
func (s *Service) Export(ctx context.Context, f Filter) (iter.Seq2[Event, error], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	return s.all(ctx, f)
}

// About returns every entry that names the account, newest first, for
// its own data export (GDPR Art. 15). It checks no caller; the asking
// module does.
func (s *Service) About(ctx context.Context, accountID uuid.UUID) (iter.Seq2[Event, error], error) {
	return s.all(ctx, Filter{About: accountID})
}

// all reads every entry f matches a page at a time while the sequence is
// consumed.
func (s *Service) all(ctx context.Context, f Filter) (iter.Seq2[Event, error], error) {
	first, err := s.page(ctx, f, "", exportPage)
	if err != nil {
		return nil, err
	}
	return func(yield func(Event, error) bool) {
		for page := first; ; {
			for _, e := range page.Items {
				if !yield(e, nil) {
					return
				}
			}
			if page.Next == "" {
				return
			}
			if page, err = s.page(ctx, f, page.Next, exportPage); err != nil {
				yield(Event{}, err)
				return
			}
		}
	}, nil
}

func (s *Service) page(ctx context.Context, f Filter, cursor string, limit int) (Page, error) {
	if s.log == nil {
		return Page{}, ErrNoLog
	}
	if !f.Since.IsZero() && !f.Until.IsZero() && f.Since.After(f.Until) {
		return Page{}, fmt.Errorf("%w: since must not be after until", ErrInvalidInput)
	}
	filter := kitauditlog.Filter{Action: string(f.Action), Since: f.Since, Until: f.Until}
	if f.Actor != (uuid.UUID{}) {
		filter.Actor = f.Actor.String()
	}
	if f.About != (uuid.UUID{}) {
		filter.Search = f.About.String()
	}
	events, next, err := s.log.List(ctx, filter, cursor, max(limit, 1))
	if errors.Is(err, kitauditlog.ErrInvalidCursor) {
		return Page{}, fmt.Errorf("%w: cursor", ErrInvalidInput)
	}
	if err != nil {
		return Page{}, fmt.Errorf("read the audit log: %w", err)
	}
	page := Page{Items: make([]Event, len(events)), Next: next}
	for i, e := range events {
		page.Items[i] = toEvent(e)
	}
	if len(events) < max(limit, 1) {
		page.Next = ""
	}
	return page, nil
}

// toEvent reads a stored event back; metadata it cannot read leaves the
// fields it would fill empty rather than hide the event.
func toEvent(e kitauditlog.Event) Event {
	out := Event{
		ID: e.ID, At: e.Timestamp, Action: Action(e.Action), Target: e.Resource, Outcome: Outcome(e.Status), IP: e.IPAddress,
		Details: map[string]string{},
	}
	if id, err := uuid.Parse(e.Actor); err == nil {
		out.Actor = id
	}
	var meta metadata
	if len(e.Metadata) > 0 && json.Unmarshal(e.Metadata, &meta) == nil {
		out.RequestID = meta.RequestID
		if id, err := uuid.Parse(meta.KeyID); err == nil {
			out.KeyID = id
		}
		if meta.Details != nil {
			out.Details = meta.Details
		}
	}
	return out
}
