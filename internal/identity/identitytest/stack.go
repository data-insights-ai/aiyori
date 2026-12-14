// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"net/url"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// Scopes are the scopes of a contract with the identity and scim tags,
// their admin scopes among them.
var Scopes = []string{
	identity.ScopeIdentityRead, identity.ScopeIdentityWrite, identity.ScopeScimRead, identity.ScopeScimWrite,
	identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite, identity.ScopeScimAdminRead, identity.ScopeScimAdminWrite,
}

// Stack is the identity core on fakes with a clock the test moves, which
// the tests of identity's parts (internal/identity/<part>) build their
// part on: the one Store implements the parts' ports too.
type Stack struct {
	T          *testing.T
	Store      *Store
	Ceremonies *Ceremonies
	Service    *identity.Service
	// People is the people part on the core, which most parts' tests ask.
	People *people.Service
	// Invitations is the invitations part, which Admin and Member use.
	Invitations *invitations.Service
	// ServiceAccounts is the part of the accounts that are not people.
	ServiceAccounts *serviceaccounts.Service
	// Accounts lets people in: Register, Login and Admin use it.
	Accounts *accounts.Service
	// Mail keeps what the core mails people (identity.AccountMail).
	Mail *Mailbox
	Now  time.Time
	// keys numbers the passkeys Register creates.
	keys byte
}

// NewStack builds the core with opts after the stack's own.
func NewStack(t *testing.T, opts ...identity.Option) *Stack {
	t.Helper()
	s := &Stack{T: t, Store: NewStore(), Ceremonies: NewCeremonies(), Mail: NewMailbox(), Now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	service := s.Restart(opts...)
	s.Service = service
	s.People = people.New(service, s.Store)
	s.Invitations = invitations.New(service, s.Store)
	s.Mail.SendWith(func(ctx context.Context) error { return s.Invitations.SendMails(ctx, InviteMailAttempts) })
	s.ServiceAccounts = serviceaccounts.New(service, s.Store)
	s.Accounts = accounts.New(service, s.Store)
	return s
}

// Advance moves the clock by d.
func (s *Stack) Advance(d time.Duration) { s.Now = s.Now.Add(d) }

// Register accepts the invitation link with a new passkey and returns the
// signed-in person and the passkey's credential id.
func (s *Stack) Register(link, name string) (identity.SignedIn, []byte) {
	s.T.Helper()
	start, err := s.Accounts.BeginRegistration(context.Background(), s.Token(link), name, "Laptop")
	if err != nil {
		s.T.Fatalf("begin registration: %v", err)
	}
	signedIn, credentialID, err := s.Finish(start)
	if err != nil {
		s.T.Fatalf("finish registration: %v", err)
	}
	return signedIn, credentialID
}

// As returns a context of the caller a session token belongs to.
func (s *Stack) As(token string) context.Context {
	s.T.Helper()
	p, err := s.Service.Authenticate(context.Background(), token)
	if err != nil {
		s.T.Fatalf("authenticate: %v", err)
	}
	return identity.WithPrincipal(context.Background(), p)
}

// Admin bootstraps and registers the first admin.
func (s *Stack) Admin() identity.SignedIn {
	s.T.Helper()
	invite, err := s.Invitations.Bootstrap(context.Background(), "Admin@Example.org", identity.RoleAdmin)
	if err != nil {
		s.T.Fatal(err)
	}
	signedIn, _ := s.Register(invite.Link, "Ada Admin")
	return signedIn
}

// Login signs in with the passkey credentialID of the account handle.
func (s *Stack) Login(credentialID, handle []byte) (identity.SignedIn, error) {
	s.T.Helper()
	return s.LoginIn(context.Background(), credentialID, handle)
}

// LoginIn is Login from the browser of ctx, which may hold a session.
func (s *Stack) LoginIn(ctx context.Context, credentialID, handle []byte) (identity.SignedIn, error) {
	s.T.Helper()
	start, err := s.Accounts.BeginLogin(context.Background(), false)
	if err != nil {
		s.T.Fatal(err)
	}
	return s.answer(ctx, start, credentialID, handle)
}

// ConfirmIn is the person of ctx's session confirming who they are with
// the passkey credentialID of the account handle (BeginLogin's confirm).
func (s *Stack) ConfirmIn(ctx context.Context, credentialID, handle []byte) (identity.SignedIn, error) {
	s.T.Helper()
	start, err := s.Accounts.BeginLogin(ctx, true)
	if err != nil {
		return identity.SignedIn{}, err
	}
	return s.answer(ctx, start, credentialID, handle)
}

func (s *Stack) answer(ctx context.Context, start accounts.LoginStart, credentialID, handle []byte) (identity.SignedIn, error) {
	answer := Answer{Challenge: Challenge(start.Options), CredentialID: credentialID, Handle: handle}
	return s.Accounts.FinishLogin(ctx, start.CeremonyID, answer.Encode(), "Safari on iPhone")
}

// Token takes the token out of an invitation link.
func (s *Stack) Token(link string) string {
	s.T.Helper()
	u, err := url.Parse(link)
	if err != nil || u.Fragment == "" {
		s.T.Fatalf("invitation link %q has no token after #", link)
	}
	return u.Fragment
}

// Member bootstraps and registers Bob, a member (bob@example.org).
func (s *Stack) Member() identity.SignedIn {
	s.T.Helper()
	invite, err := s.Invitations.Bootstrap(context.Background(), "bob@example.org", identity.RoleMember)
	if err != nil {
		s.T.Fatal(err)
	}
	signedIn, _ := s.Register(invite.Link, "Bob")
	return signedIn
}

// MailedMember has the admin of as invite a member at email with the link
// by mail and registers them from the mailbox, so their address is
// confirmed and an admin may recover the account.
func (s *Stack) MailedMember(as context.Context, email, name string) identity.SignedIn {
	s.T.Helper()
	rows, err := s.Invitations.Invites(as, []invitations.InviteRequest{{Email: email, Role: identity.RoleMember, Mail: true}})
	if err != nil || rows[0].Err != nil || !rows[0].Issued.Mailed {
		s.T.Fatalf("a mailed invitation: %+v, %v", rows, err)
	}
	signedIn, _ := s.Register(s.Mail.InvitationLink(email), name)
	return signedIn
}

// AsKey returns a context of the caller an API key belongs to, in no
// operation: it has no admin rights (identity.Principal.ForOperation).
func (s *Stack) AsKey(token string) (context.Context, error) { return s.AsKeyIn(token, "") }

// AsKeyIn is AsKey in an operation of scope ("<tag>:read" or
// "<tag>:write"), as the API's scopes middleware puts it.
func (s *Stack) AsKeyIn(token, scope string) (context.Context, error) {
	p, err := s.Service.AuthenticateKey(context.Background(), token)
	if err != nil {
		return nil, err
	}
	return identity.WithPrincipal(context.Background(), p.ForOperation(scope)), nil
}

// Restart builds another core on the stack's store and mailbox with opts
// after the stack's own: the api restarted with another configuration.
func (s *Stack) Restart(opts ...identity.Option) *identity.Service {
	s.T.Helper()
	service, err := identity.NewService(s.Store, s.Ceremonies, &Authenticator{}, Settings(),
		append([]identity.Option{identity.WithClock(func() time.Time { return s.Now })}, opts...)...)
	if err != nil {
		s.T.Fatal(err)
	}
	service.SetAccountMail(s.Mail)
	return service
}

// Settings are the core's settings in a test: a public URL, the scopes of
// a contract with one tag and the upload limits.
func Settings() identity.Settings {
	return identity.Settings{
		PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Scopes: Scopes, Limits: Limits,
		ProvisioningScopes: []string{identity.ScopeScimRead, identity.ScopeScimWrite},
	}
}

// Finish completes a registration that BeginRegistration started, with a
// new passkey, and returns its credential id too.
func (s *Stack) Finish(start accounts.RegistrationStart) (identity.SignedIn, []byte, error) {
	return s.FinishIn(context.Background(), start)
}

// FinishIn is Finish from the browser of ctx, which may hold a session.
func (s *Stack) FinishIn(ctx context.Context, start accounts.RegistrationStart) (identity.SignedIn, []byte, error) {
	s.keys++
	credentialID := []byte{s.keys}
	answer := Answer{Challenge: Challenge(start.Options), CredentialID: credentialID, Handle: Handle(start.Options)}
	signedIn, err := s.Accounts.FinishRegistration(ctx, start.CeremonyID, answer.Encode(), "Firefox")
	return signedIn, credentialID, err
}

// Guest has the admin of adminToken invite guest@partner.example to the
// channels for days and registers the guest; the admin must read them.
func (s *Stack) Guest(adminToken string, days int, channels ...uuid.UUID) identity.SignedIn {
	s.T.Helper()
	until := s.Now.AddDate(0, 0, days)
	res, err := s.Invitations.Invites(s.As(adminToken), []invitations.InviteRequest{{
		Email: "guest@partner.example", Role: identity.RoleGuest,
		Guest: invitations.GuestTerms{ChannelIDs: channels, Until: &until},
	}})
	if err != nil || res[0].Err != nil {
		s.T.Fatalf("invite a guest: %v, %+v", err, res)
	}
	signedIn, _ := s.Register(res[0].Issued.Link, "Gus Guest")
	return signedIn
}
