// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

func TestBulkInvitationsAnswerPerRow(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	rec := c.do(http.MethodPost, "/invites", map[string]any{"items": []map[string]string{
		{"email": "bob@example.org", "role": "member"},
		{"email": "not an address", "role": "member"},
		{"email": "BOB@example.org", "role": "member"},
		{"email": "carol@example.org", "role": "admin"},
	}})
	results := decode[api.InviteResults](t, rec)
	if rec.Code != http.StatusOK || len(results.Items) != 4 {
		t.Fatalf("%d %+v", rec.Code, results)
	}
	ok := []bool{true, false, false, true}
	for i, res := range results.Items {
		if (res.Invite != nil) != ok[i] || (res.Problem != nil) == ok[i] {
			t.Errorf("row %d: %+v", i, res)
		}
	}
	if p := results.Items[1].Problem; p.Status != http.StatusUnprocessableEntity || p.Detail == nil || !strings.Contains(*p.Detail, "email") {
		t.Errorf("malformed row's problem %+v", p)
	}
	if i := results.Items[0].Invite; i.Mailed || i.Link == nil || !strings.Contains(*i.Link, "/join#") {
		t.Errorf("invitation %+v, want its link", i)
	}
}

// brokenChannels cannot say what a guest may be invited to.
type brokenChannels struct{ identity.Channels }

func (brokenChannels) Invitable(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return false, errors.New("the store broke")
}

// A row that fails for no reason of its own keeps the links of the others,
// which are in this answer alone.
func TestAFailingInvitationLosesNoLink(t *testing.T) {
	c, service := newClient(t, identity.WithChannels(brokenChannels{}))
	signUp(t, c, service)
	rec := c.do(http.MethodPost, "/invites", map[string]any{"items": []map[string]any{
		{"email": "bob@example.org", "role": "member"},
		{"email": "eve@partner.example", "role": "guest", "channelIds": []string{uuid.NewV7().String()}},
		{"email": "carol@example.org", "role": "member"},
	}})
	results := decode[api.InviteResults](t, rec)
	if rec.Code != http.StatusOK || len(results.Items) != 3 {
		t.Fatalf("%d %+v", rec.Code, results)
	}
	for _, i := range []int{0, 2} {
		if invite := results.Items[i].Invite; invite == nil || invite.Link == nil {
			t.Errorf("row %d has no link: %+v", i, results.Items[i])
		}
	}
	if p := results.Items[1].Problem; p == nil || p.Status != http.StatusInternalServerError || p.Detail != nil {
		t.Errorf("the failed row's problem %+v", p)
	}
}

// An admin's invitation of an existing account recovers it by mail to the
// account's address: the answer carries no link, so the admin cannot sign
// in as the person.
func TestAnAdminCannotObtainARecoveryLink(t *testing.T) {
	admin, service := newClient(t)
	mail := identitytest.NewMailbox()
	service.SetAccountMail(mail)
	mail.SendWith(func(ctx context.Context) error {
		return admin.invitations.SendMails(ctx)
	})
	signUp(t, admin, service)
	bob := &client{t: t, handler: admin.handler, invitations: admin.invitations}
	mailed := admin.do(http.MethodPost, "/invites", map[string]any{"items": []map[string]any{{"email": "bob@example.org", "role": "member", "mail": true}}})
	if mailed.Code != http.StatusOK || strings.Contains(mailed.Body.String(), "/join") {
		t.Fatalf("%d %s, want the invitation mailed", mailed.Code, mailed.Body)
	}
	registerWith(t, bob, mail.InvitationLink("bob@example.org"), 2)
	rec := admin.do(http.MethodPost, "/invites", map[string]any{"items": []map[string]string{{"email": "bob@example.org", "role": "member"}}})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "/join") {
		t.Fatalf("%d %s, want no link", rec.Code, rec.Body)
	}
	results := decode[api.InviteResults](t, rec)
	if i := results.Items[0].Invite; i == nil || !i.Mailed || i.Link != nil {
		t.Errorf("recovery %+v, want it mailed", results.Items[0])
	}
	me := decode[api.User](t, bob.do(http.MethodGet, "/me", nil))
	if !strings.Contains(mail.RecoveryLink(uuid.UUID(me.Id)), "/join#") {
		t.Error("the recovery link went nowhere")
	}
}

// A refused recovery says why, so the admin knows whether to try again, to
// enable the account first or to ask the operator.
func TestARefusedRecoverySaysWhy(t *testing.T) {
	now := time.Now()
	admin, service := newClient(t, identity.WithClock(func() time.Time { return now }))
	mail := identitytest.NewMailbox()
	service.SetAccountMail(mail)
	mail.SendWith(func(ctx context.Context) error {
		return admin.invitations.SendMails(ctx)
	})
	signUp(t, admin, service)
	bob := &client{t: t, handler: admin.handler, invitations: admin.invitations}
	admin.do(http.MethodPost, "/invites", map[string]any{"items": []map[string]any{{"email": "bob@example.org", "role": "member", "mail": true}}})
	registerWith(t, bob, mail.InvitationLink("bob@example.org"), 2)
	carol := &client{t: t, handler: admin.handler, invitations: admin.invitations}
	signUpAs(t, carol, service, "carol@example.org", identity.RoleMember, 3) // a handed link: unconfirmed
	dan := &client{t: t, handler: admin.handler, invitations: admin.invitations}
	admin.do(http.MethodPost, "/invites", map[string]any{"items": []map[string]any{{"email": "dan@example.org", "role": "member", "mail": true}}})
	registerWith(t, dan, mail.InvitationLink("dan@example.org"), 4)
	danID := decode[api.User](t, dan.do(http.MethodGet, "/me", nil)).Id.String()
	if rec := admin.do(http.MethodPost, "/users/"+danID+"/disable", nil); rec.Code != http.StatusOK {
		t.Fatalf("disable: %d", rec.Code)
	}
	mail.Fails = true
	rec := admin.do(http.MethodPost, "/invites", map[string]any{"items": []map[string]string{
		{"email": "bob@example.org", "role": "member"},
		{"email": "carol@example.org", "role": "member"},
		{"email": "dan@example.org", "role": "member"},
	}})
	results := decode[api.InviteResults](t, rec)
	if bob := results.Items[0]; bob.Invite == nil || !bob.Invite.Mailed || bob.Invite.MailState == nil || *bob.Invite.MailState != api.InviteMailStateSending {
		t.Errorf("bob's recovery %+v, want it queued; the mail server answers later", bob)
	}
	want := []api.InviteProblemReason{api.InviteProblemReasonOperatorRecovers, api.InviteProblemReasonAccountDisabled}
	for i, r := range results.Items[1:] {
		if r.Problem == nil || r.Problem.Reason == nil || *r.Problem.Reason != want[i] {
			t.Errorf("%s: %+v, want %s", r.Email, r.Problem, want[i])
		}
	}
	for range identitytest.InviteMailAttempts {
		_ = mail.Deliver()
		now = now.Add(invitations.MailPolicy.MaxDelay) // past the backoff
	}
	list := decode[api.InviteList](t, admin.do(http.MethodGet, "/invites", nil))
	if len(list.Items) != 1 || list.Items[0].MailState == nil || *list.Items[0].MailState != api.InviteMailStateFailed || list.Items[0].Link != nil {
		t.Fatalf("pending %+v, want bob's recovery failed and no link", list)
	}
	mail.Fails = false
	again := admin.do(http.MethodPost, "/invites/"+list.Items[0].Id.String()+"/mail", nil)
	if resent := decode[api.Invite](t, again); again.Code != http.StatusOK || resent.MailState == nil || *resent.MailState != api.InviteMailStateSending {
		t.Errorf("resend: %d %+v", again.Code, resent)
	}
	if err := mail.Deliver(); err != nil {
		t.Fatal(err)
	}
	if list := decode[api.InviteList](t, admin.do(http.MethodGet, "/invites", nil)); *list.Items[0].MailState != api.InviteMailStateSent {
		t.Errorf("pending %+v, want the mail sent", list)
	}
}

func TestAMemberLearnsNothingAboutExistingAccounts(t *testing.T) {
	admin, service := newClient(t)
	signUp(t, admin, service)
	member := &client{t: t, handler: admin.handler, invitations: admin.invitations}
	signUpAs(t, member, service, "bob@example.org", identity.RoleMember, 2)
	carol := &client{t: t, handler: admin.handler, invitations: admin.invitations}
	signUpAs(t, carol, service, "carol@example.org", identity.RoleMember, 3)
	users := decode[api.UserList](t, admin.do(http.MethodGet, "/users", nil))
	var carolID string
	for _, u := range users.Items {
		if u.Email != nil && *u.Email == "carol@example.org" {
			carolID = u.Id.String()
		}
	}
	if rec := admin.do(http.MethodPost, "/users/"+carolID+"/disable", nil); rec.Code != http.StatusOK {
		t.Fatalf("disable: %d", rec.Code)
	}
	if rec := admin.do(http.MethodPatch, "/workspace/settings", map[string]any{"invitations": "everyone"}); rec.Code != http.StatusOK {
		t.Fatalf("let members invite: %d", rec.Code)
	}
	// Ada is an admin (a role mismatch), Bob exists, Carol is disabled.
	rec := member.do(http.MethodPost, "/invites", map[string]any{"items": []map[string]string{
		{"email": "ada@example.org", "role": "member"},
		{"email": "bob@example.org", "role": "member"},
		{"email": "carol@example.org", "role": "member"},
	}})
	results := decode[api.InviteResults](t, rec)
	first := encode(t, results.Items[0].Problem)
	for _, r := range results.Items {
		if r.Invite != nil || string(encode(t, r.Problem)) != string(first) {
			t.Errorf("%s: %+v, want the same problem as %s", r.Email, r.Problem, first)
		}
	}
	if strings.Contains(string(first), "role") || strings.Contains(string(first), "disabled") {
		t.Errorf("the problem names the account's state: %s", first)
	}
}

func TestRolesChangeOnlyFromASession(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	if _, err := c.invitations.Bootstrap(t.Context(), "bob@example.org", "member"); err != nil {
		t.Fatal(err)
	}
	users := decode[api.UserList](t, c.do(http.MethodGet, "/users", nil))
	self := users.Items[0].Id
	if rec := c.do(http.MethodPut, "/users/"+self.String()+"/role", map[string]string{"role": "member"}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("own role: %d", rec.Code)
	}
	key := c.withKey(identity.ScopeIdentityAdminWrite)
	if rec := key.do(http.MethodPut, "/users/"+self.String()+"/role", map[string]string{"role": "member"}); rec.Code != http.StatusForbidden {
		t.Errorf("role with a key: %d", rec.Code)
	}
}

func TestTheWorkspaceIsPublicAndChangedByAdmins(t *testing.T) {
	c, service := newClient(t)
	anonymous := decode[api.Workspace](t, c.do(http.MethodGet, "/workspace", nil))
	if anonymous.Name != "Aiyori" || anonymous.DefaultLanguage != api.WorkspaceLanguageEn {
		t.Errorf("public workspace %+v", anonymous)
	}
	if rec := c.do(http.MethodGet, "/workspace/settings", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous settings: %d", rec.Code)
	}
	signUp(t, c, service)
	key := c.withKey(identity.ScopeWorkspaceAdminWrite)
	rec := key.do(http.MethodPatch, "/workspace/settings", map[string]any{"name": "Acme", "editWindowMinutes": 10})
	settings := decode[api.WorkspaceSettings](t, rec)
	if rec.Code != http.StatusOK || settings.Name != "Acme" || settings.EditWindowMinutes != 10 || settings.Limits.MaxUploadSize != 25<<20 {
		t.Errorf("patch with an admin key: %d %+v", rec.Code, settings)
	}
	for _, other := range []string{identity.ScopeWorkspaceRead, identity.ScopeWorkspaceAdminRead, identity.ScopeIdentityAdminWrite} {
		if rec := c.withKey(other).do(http.MethodPatch, "/workspace/settings", map[string]any{"name": "X"}); rec.Code != http.StatusForbidden {
			t.Errorf("patch with %s alone: %d", other, rec.Code)
		}
	}
}

func TestTheLogoIsServedAsAPNGThatRunsNothing(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	if rec := c.do(http.MethodGet, "/workspace/logo", nil); rec.Code != http.StatusNotFound {
		t.Errorf("no logo: %d", rec.Code)
	}
	var upload bytes.Buffer
	if err := png.Encode(&upload, image.NewGray(image.Rect(0, 0, 600, 450))); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/v1/workspace/logo", &upload)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Origin", origin)
	req.AddCookie(c.cookie)
	set := httptest.NewRecorder()
	c.handler.ServeHTTP(set, req)
	if w := decode[api.Workspace](t, set); set.Code != http.StatusOK || w.LogoUpdatedAt == nil {
		t.Fatalf("set logo: %d %+v", set.Code, w)
	}
	rec := c.do(http.MethodGet, "/workspace/logo", nil)
	h := rec.Header()
	if rec.Code != http.StatusOK || h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("logo: %d %v", rec.Code, h)
	}
	if cfg, err := png.DecodeConfig(rec.Body); err != nil || cfg.Width != 512 || cfg.Height != 384 {
		t.Errorf("served logo %+v, %v", cfg, err)
	}
}

// The accounts come a page at a time, searched by address; a raw account
// id is no cursor.
func TestAccountsAreSearchedAndPaged(t *testing.T) {
	admin, service := newClient(t)
	signUp(t, admin, service)
	signUpAs(t, &client{t: t, handler: admin.handler, invitations: admin.invitations}, service, "bob@example.org", identity.RoleMember, 2)
	first := decode[api.UserList](t, admin.do(http.MethodGet, "/users?kind=person&limit=1", nil))
	if len(first.Items) != 1 || first.NextCursor == nil {
		t.Fatalf("first page: %+v", first)
	}
	second := decode[api.UserList](t, admin.do(http.MethodGet, "/users?kind=person&limit=1&cursor="+*first.NextCursor, nil))
	if len(second.Items) != 1 || second.NextCursor != nil || second.Items[0].Id == first.Items[0].Id {
		t.Errorf("second page: %+v", second)
	}
	found := decode[api.UserList](t, admin.do(http.MethodGet, "/users?q=BOB%40", nil))
	if len(found.Items) != 1 || *found.Items[0].Email != "bob@example.org" {
		t.Errorf("search by address: %+v", found.Items)
	}
	if rec := admin.do(http.MethodGet, "/users?cursor="+first.Items[0].Id.String(), nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an account id as the cursor: %d, want 422", rec.Code)
	}
}
