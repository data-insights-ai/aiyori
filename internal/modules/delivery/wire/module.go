// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the delivery module's composition root
// (docs/adr/0018-feature-modules.md): it reads web push's and mail's
// settings, builds the service on its adapters, starts the digest's round
// and returns what the module provides to the core: notify's Delivery
// port and the events it hears. Only the module list in internal/app
// imports it.
package wire

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/url"
	"time"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/bds421/rho-kit/security/v2/netutil"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/accountmail"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/digest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/directory"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/push"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/reading"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/smtp"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/webpush"
)

// Name is the module's name: its schema, fragment and settings' prefix.
const Name = "delivery"

// testPushLimiter is the api's keyed limiter of the test pushes each person
// sends, configured in internal/app (5 a minute).
const testPushLimiter = "test-pushes"

// Outside calls of web push and mail (V2-3) leave through the egress
// guard like the integrations' (docs/adr/0013-egress.md): a push service
// is a public https host, reached by the egress package's web push client
// with its limits (module.Core.Egress), the SMTP server a public
// address. A mail has smtpTimeout, its connection SMTP_DIAL_TIMEOUT.
const (
	smtpTimeout = smtp.DefaultTimeout
	defaultSMTP = 465
	digestRound = time.Minute
)

// Settings are web push and mail as the operator configured them; each
// is off without its setting: push without VAPID_PRIVATE_KEY, mail
// without SMTP_HOST.
type Settings struct {
	VAPIDKey     string
	VAPIDSubject string
	// Mailer is nil without SMTP_HOST.
	Mailer *smtp.Mailer
	// DigestEvery is how often the api looks for digests that are due
	// (DELIVERY_DIGEST_INTERVAL).
	DigestEvery time.Duration
}

// Module is web push and the email digest.
func Module() module.Module {
	return On(func(core module.Core) delivery.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds; wiretest passes its
// fake, Module the schema.
func On(newStore func(module.Core) delivery.Store) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		// A person sends at most 5 test pushes a minute: each is an urgent push
		// to up to 10 browsers, which a push service may throttle the VAPID key for.
		Limits: []module.Limit{{Name: testPushLimiter, Count: 5, Window: time.Minute}},
		Configure: func(env *module.Env) module.Build {
			s := ReadSettings(env)
			return func(core module.Core) (module.Provides, error) { return build(core, s, newStore(core)) }
		},
		JobKinds: func(r *periodic.Registry) {
			jobs.AddWorker(r, nil)
			jobs.AddConfirmWorker(r, nil)
			jobs.AddWithdrawWorker(r, nil)
		},
	}
}

// ReadSettings reads the module's settings
// (docs/reference/configuration.md): VAPID_*, SMTP_*,
// MAIL_RECIPIENT_ALLOWLIST and DELIVERY_DIGEST_INTERVAL.
func ReadSettings(env *module.Env) Settings {
	s := Settings{
		VAPIDKey: config.MustGetSecret("VAPID_PRIVATE_KEY", ""), VAPIDSubject: config.Get("VAPID_SUBJECT", ""),
		DigestEvery: env.Duration("DELIVERY_DIGEST_INTERVAL", digestRound),
	}
	if host := config.Get("SMTP_HOST", ""); host != "" {
		dial := env.Duration("SMTP_DIAL_TIMEOUT", smtp.DefaultDialTimeout)
		mailer, err := smtp.New(smtp.Config{
			Host: host, Port: env.PositiveInt("SMTP_PORT", defaultSMTP), Mode: smtp.Mode(config.Get("SMTP_TLS", string(smtp.Implicit))),
			Username: config.Get("SMTP_USERNAME", ""), Password: config.MustGetSecret("SMTP_PASSWORD", ""),
			From: config.Get("SMTP_FROM", ""), Timeout: smtpTimeout, DialTimeout: dial, Allowlist: env.List("MAIL_RECIPIENT_ALLOWLIST"),
		}, nil, netutil.EgressDialer(netutil.WithEgressDialTimeout(dial)))
		if err != nil {
			env.Fail(err)
		} else {
			s.Mailer = mailer
		}
	}
	return s
}

// hearNotices sends a person's notices when identity wrote one; they go
// with retries, as River tries a heard job again.
func hearNotices(mail *accountmail.Service) module.Hear {
	return func(ctx context.Context, payload []byte) error {
		ids, err := module.ParseEventIDs(payload)
		if err != nil {
			return err
		}
		return mail.SendNotices(ctx, ids.UserID)
	}
}

// build signs pushes with the VAPID key, whose subject defaults to the
// workspace's address, posts them through the api's egress client and
// mails through the operator's server; it hears new notifications and
// messages (with push) and identity's notices (with mail), and sends the
// digests that are due every DigestEvery.
func build(core module.Core, s Settings, store delivery.Store) (module.Provides, error) {
	public := ""
	if core.PublicURL != nil {
		public = core.PublicURL.String()
	}
	ports := delivery.Ports{
		Store: store, Notify: core.Notifications(), Presence: core.ChatParts.Presence,
		Messages: reading.Messages{Service: core.ChatParts.Messages, History: core.ChatParts.History},
		Directory: directory.Directory{
			People: core.IdentityParts.People, Chats: chatsOf(core), Workspace: core.Identity, Logos: core.IdentityParts.Pictures,
		}, PublicURL: public,
		Logger: core.Logger,
	}
	limiter, err := core.LimiterOf(testPushLimiter)
	if err != nil {
		return module.Provides{}, err
	}
	if limiter != nil { // a nil module.Limiter would be a limiter that is set
		ports.TestPushes = limiter
	}
	queue := &jobs.Queue{}
	if s.VAPIDKey != "" {
		if core.Egress == nil {
			return module.Provides{}, errors.New("web push needs the role's egress client")
		}
		pusher, err := webpush.New([]byte(s.VAPIDKey), cmp.Or(s.VAPIDSubject, public))
		if err != nil {
			return module.Provides{}, err
		}
		ports.Push, ports.Later, ports.Withdrawals = pusher.Through(core.Egress.WebPush()), queue, queue
	}
	if s.Mailer != nil { // a nil *smtp.Mailer would be a mailer that is set
		ports.Mail, ports.Confirmations = s.Mailer, queue
	}
	service := delivery.NewService(ports)
	pushes, digests := push.NewService(service), digest.NewService(service)
	p := module.Provides{
		API:      api.DeliveryPart{DeliveryOperations: httpapi.NewHandlers(pushes, digests, core.NotificationSettings)},
		Status:   httpapi.Status,
		Detail:   httpapi.Detail,
		Personal: httpapi.Personal(service),
		Ports:    module.Ports{Delivery: service},
		Hears:    map[module.CoreEvent]module.Hear{},
	}
	if ports.Push != nil { // without a VAPID key nothing is pushed, so nothing needs a job
		for event, hear := range pushes.Hears() {
			p.Hears[module.CoreEvent(event)] = hear
		}
	}
	p.Jobs = jobsOf(queue, ports, pushes, digests)
	if ports.Mail != nil {
		hearMail(core, service, &p)
	}
	if ports.Mail != nil && core.Background != nil {
		core.Background("digest-sender", func(ctx context.Context) error { return digests.RunDigests(ctx, core.Logger, s.DigestEvery) })
	}
	inviteMails(core, ports.Mail != nil)
	return p, nil
}

// errNoMail refuses a mailed invitation on a server without mail.
var errNoMail = redact.Safe("delivery: mailing the invitation needs SMTP_HOST")

// MailFirstAdmin mails the first admin's invitation link to to through the
// operator's mail server (SMTP_*), from the operator's command `aiyori
// invite -once -mail`, for an instance whose link no one else may read
// (ADR 0034).
func MailFirstAdmin(ctx context.Context, public *url.URL, to, link string, until time.Time) error {
	env := &module.Env{}
	s := ReadSettings(env)
	if err := env.Err(); err != nil {
		return err
	}
	if s.Mailer == nil {
		return errNoMail
	}
	return accountmail.FirstAdmin(ctx, s.Mailer, public.Host, to, link, until)
}

// hearMail makes the module identity's AccountMail and has it hear the
// notices and the invitations' links, so no request waits for the SMTP
// server. The notices' failures are the job's, retried by River; an
// invitation's failed send is scheduled by identity itself, so that job
// fails only when the store does.
func hearMail(core module.Core, service *delivery.Service, p *module.Provides) {
	mail := accountmail.NewService(service, core.IdentityParts.Notices)
	p.Ports.AccountMail = mail
	p.Hears[module.CoreEvent(identity.NoticeCreated)] = hearNotices(mail)
	if invites := core.IdentityParts.Invitations; invites != nil {
		p.Hears[module.CoreEvent(identity.InviteMailQueued)] = func(ctx context.Context, _ []byte) error {
			return invites.SendMails(ctx)
		}
	}
}

// jobsOf are the module's River jobs: delayed pushes and the closing of
// read alerts with push, digest
// confirmations with mail; none without either.
func jobsOf(queue *jobs.Queue, ports delivery.Ports, pushes *push.Service, digests *digest.Service) []module.Jobs {
	if ports.Push == nil && ports.Mail == nil {
		return nil
	}
	return []module.Jobs{{
		Queue: jobs.QueueName, MaxWorkers: 2, Use: queue.Use,
		Register: func(r *periodic.Registry) {
			if ports.Push != nil {
				jobs.AddWorker(r, pushes.Delayed)
				jobs.AddWithdrawWorker(r, pushes.Withdraw)
			}
			if ports.Mail != nil {
				jobs.AddConfirmWorker(r, digests.SendConfirmation)
			}
		},
	}}
}

// inviteMails sends, every minute in the api, the invitations' mails due
// again after a failed attempt; a new one goes at once when the module
// hears it. Each replica may: an invitation is leased. Without mail it
// fails, once at start, the mails a server with mail left to go, so no
// invitation shows a mail that never goes; a read never writes them.
func inviteMails(core module.Core, mailed bool) {
	invites := core.IdentityParts.Invitations
	if invites == nil || core.Background == nil {
		return
	}
	if !mailed {
		//always-on: it settles identity's invitations once at start, no round of the module's work
		core.Background("invite-mails-failed", func(ctx context.Context) error {
			if err := invites.FailQueuedMails(ctx); err != nil { // an error here would stop the api
				core.Logger.WarnContext(ctx, "fail the queued invitation mails", slog.Any("error", err))
			}
			// A task that ends lets the service run on without it (the kit's
			// rule, serve_integration_test.go): this one waits for the end.
			<-ctx.Done()
			return nil
		})
		return
	}
	core.Background("invite-mails", func(ctx context.Context) error {
		return module.Every(ctx, time.Minute, func(ctx context.Context) {
			if err := invites.SendMails(ctx); err != nil {
				core.Logger.WarnContext(ctx, "invitation mails", slog.Any("error", err))
			}
		})
	})
}
