// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings_test

import (
	"context"
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
)

func TestAdminsChangeTheWorkspaceAndEveryChangeIsAudited(t *testing.T) {
	log := &audittest.Recorder{}
	h := identitytest.NewStack(t, identity.WithAudit(log))
	workspace := settings.New(h.Service, h.Store)
	admin := h.As(h.Admin().Token)
	w, err := workspace.UpdateWorkspace(admin, settings.Change{
		Name: new("  Acme  "), DefaultLanguage: new("de"), TimeZone: new("Europe/Vienna"),
		ChannelCreation: new(identity.WhoAdmins), Invitations: new(identity.WhoEveryone),
		EditWindowMinutes: new(15), DeleteWindowMinutes: new(60), MaxUploadSize: new(int64(5 << 20)), MaxAttachments: new(3),
	})
	if err != nil {
		t.Fatal(err)
	}
	if w.Name != "Acme" || w.DefaultLanguage != "de" || w.TimeZone != "Europe/Vienna" || w.ChannelCreation != identity.WhoAdmins ||
		w.EditWindowMinutes != 15 || w.MaxUploadSize != 5<<20 || w.MaxAttachments != 3 {
		t.Errorf("settings %+v", w)
	}
	if e := log.Last(t); e.Action != audit.WorkspaceUpdated || e.Target != "workspace" || e.Details["invitations"] != "admins->everyone" ||
		e.Details["fields"] != "name,defaultLanguage,timeZone,channelCreation,invitations,"+
			"editWindowMinutes,deleteWindowMinutes,maxUploadSize,maxAttachmentsPerMessage" {
		t.Errorf("audit %+v", e)
	}
	stored, _ := h.Service.Workspace(context.Background())
	if stored.Name != "Acme" || stored.Location().String() != "Europe/Vienna" {
		t.Errorf("stored %+v", stored)
	}
}

func TestWorkspaceSettingsStayWithinTheServersBounds(t *testing.T) {
	h := identitytest.NewStack(t)
	workspace := settings.New(h.Service, h.Store)
	admin := h.As(h.Admin().Token)
	for name, change := range map[string]settings.Change{
		"upload above the bound":  {MaxUploadSize: new(identitytest.Limits.MaxUploadSize + 1)},
		"upload below a MiB":      {MaxUploadSize: new(int64(1000))},
		"files above the bound":   {MaxAttachments: new(identitytest.Limits.MaxAttachments + 1)},
		"no files":                {MaxAttachments: new(0)},
		"negative window":         {EditWindowMinutes: new(-1)},
		"window above a year":     {DeleteWindowMinutes: new(525601)},
		"unknown language":        {DefaultLanguage: new("fr")},
		"unknown zone":            {TimeZone: new("Mars/Olympus")},
		"the server's local zone": {TimeZone: new("Local")},
		"empty name":              {Name: new(" ")},
		"unknown choice":          {ChannelCreation: new(identity.Who("bots"))},
		"negative notify-all":     {NotifyAllMembers: new(-1)},
	} {
		if _, err := workspace.UpdateWorkspace(admin, change); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%s: %v, want ErrInvalidInput", name, err)
		}
	}
	w, _ := h.Service.Workspace(context.Background())
	if w.MaxUploadSize != identitytest.Limits.MaxUploadSize || w.MaxAttachments != identitytest.Limits.MaxAttachments {
		t.Errorf("an unset limit is the bound: %+v", w)
	}
	if _, err := workspace.UpdateWorkspace(admin, settings.Change{NotifyAllMembers: new(0)}); err != nil {
		t.Fatal(err)
	}
	if w, err := h.Service.Workspace(context.Background()); err != nil || w.NotifyAllMembers != 0 {
		t.Errorf("notify all members: %d, %v", w.NotifyAllMembers, err)
	}
}

func TestOnlyAdminsChangeTheWorkspaceButEveryoneReadsIt(t *testing.T) {
	h := identitytest.NewStack(t)
	workspace := settings.New(h.Service, h.Store)
	h.Admin()
	bob := h.As(h.Member().Token)
	if _, err := workspace.UpdateWorkspace(bob, settings.Change{Name: new("Mine")}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("member update: %v", err)
	}
	if _, _, err := h.Service.WorkspaceSettings(bob); err != nil {
		t.Errorf("member reads the settings: %v", err)
	}
	if _, _, err := h.Service.WorkspaceSettings(context.Background()); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("anonymous reads the settings: %v", err)
	}
	if _, err := h.Service.Workspace(context.Background()); err != nil {
		t.Errorf("the public part needs no caller: %v", err)
	}
}

// Who adds custom emoji: everyone in a new workspace, admins once an admin
// says so.
func TestAdminsDecideWhoAddsCustomEmoji(t *testing.T) {
	log := &audittest.Recorder{}
	h := identitytest.NewStack(t, identity.WithAudit(log))
	workspace := settings.New(h.Service, h.Store)
	admin := h.As(h.Admin().Token)
	if w, _ := h.Service.Workspace(context.Background()); w.EmojiCreation != identity.WhoEveryone {
		t.Errorf("a new workspace: %q", w.EmojiCreation)
	}
	w, err := workspace.UpdateWorkspace(admin, settings.Change{EmojiCreation: new(identity.WhoAdmins)})
	if err != nil || w.EmojiCreation != identity.WhoAdmins {
		t.Fatalf("restrict: %+v, %v", w, err)
	}
	if e := log.Last(t); e.Details["fields"] != "emojiCreation" {
		t.Errorf("audit %+v", e)
	}
	if _, err := workspace.UpdateWorkspace(admin, settings.Change{EmojiCreation: new(identity.Who("nobody"))}); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an unknown choice: %v, want ErrInvalidInput", err)
	}
}

// A poll offers up to 20 options and everyone creates polls in a new
// workspace; admins narrow both, never past 20 options (docs/explanation/documents-and-polls.md).
func TestAdminsSetThePollsOptionsAndWhoCreatesThem(t *testing.T) {
	log := &audittest.Recorder{}
	h := identitytest.NewStack(t, identity.WithAudit(log))
	workspace := settings.New(h.Service, h.Store)
	admin := h.As(h.Admin().Token)
	w, err := h.Service.Workspace(context.Background())
	if err != nil || w.PollOptions != identity.MaxPollOptions || w.PollCreation != identity.WhoEveryone {
		t.Errorf("a new workspace: %d options, %q create, %v", w.PollOptions, w.PollCreation, err)
	}
	for _, n := range []int{1, identity.MaxPollOptions + 1} {
		if _, err := workspace.UpdateWorkspace(admin, settings.Change{PollOptions: new(n)}); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%d options: %v, want ErrInvalidInput", n, err)
		}
	}
	w, err = workspace.UpdateWorkspace(admin, settings.Change{PollOptions: new(5), PollCreation: new(identity.WhoAdmins)})
	if err != nil || w.PollOptions != 5 || w.PollCreation != identity.WhoAdmins {
		t.Fatalf("narrow: %+v, %v", w, err)
	}
	if e := log.Last(t); e.Details["fields"] != "pollOptions,pollCreation" {
		t.Errorf("audit %+v", e)
	}
}

// End-to-end encrypted channels are off in a new workspace; an admin turns
// them on, which is audited.
func TestAdminsTurnOnEncryptedChannels(t *testing.T) {
	log := &audittest.Recorder{}
	h := identitytest.NewStack(t, identity.WithAudit(log))
	workspace := settings.New(h.Service, h.Store)
	admin := h.As(h.Admin().Token)
	if w, _ := h.Service.Workspace(context.Background()); w.EncryptedChannels {
		t.Error("a new workspace has encrypted channels on")
	}
	w, err := workspace.UpdateWorkspace(admin, settings.Change{EncryptedChannels: new(true)})
	if err != nil || !w.EncryptedChannels {
		t.Fatalf("turn on: %+v, %v", w, err)
	}
	if e := log.Last(t); e.Details["fields"] != "encryptedChannels" {
		t.Errorf("audit %+v", e)
	}
}

// Automation acts in a new workspace; an admin sets the channels' default
// to propose and holds every channel to it, which is audited.
func TestAdminsSetTheDefaultAutonomyAndHoldIt(t *testing.T) {
	log := &audittest.Recorder{}
	h := identitytest.NewStack(t, identity.WithAudit(log))
	workspace := settings.New(h.Service, h.Store)
	admin := h.As(h.Admin().Token)
	if w, _ := h.Service.Workspace(context.Background()); w.AutonomyOf("") != identity.AutonomyAct || w.AutonomyHeld {
		t.Errorf("a new workspace: %q, held %v", w.DefaultAutonomy, w.AutonomyHeld)
	}
	w, err := workspace.UpdateWorkspace(admin, settings.Change{DefaultAutonomy: new(identity.AutonomyPropose), AutonomyHeld: new(true)})
	if err != nil || w.DefaultAutonomy != identity.AutonomyPropose || !w.AutonomyHeld {
		t.Fatalf("propose: %+v, %v", w, err)
	}
	if e := log.Last(t); e.Details["fields"] != "defaultAutonomy,autonomyHeld" {
		t.Errorf("audit %+v", e)
	}
	if _, err := workspace.UpdateWorkspace(admin, settings.Change{DefaultAutonomy: new(identity.Autonomy("maybe"))}); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an unknown choice: %v, want ErrInvalidInput", err)
	}
}

func TestMCPOAuthHostsAreDNSNamesKeptInOrder(t *testing.T) {
	h := identitytest.NewStack(t)
	workspace := settings.New(h.Service, h.Store)
	admin := h.As(h.Admin().Token)
	w, err := workspace.UpdateWorkspace(admin, settings.Change{
		MCPOAuth: new(identity.MCPOAuthHosts), MCPOAuthHosts: new([]string{" Claude.AI ", "tool.example.org", "claude.ai"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if w.MCPOAuth != identity.MCPOAuthHosts || len(w.MCPOAuthHosts) != 2 || w.MCPOAuthHosts[0] != "claude.ai" {
		t.Errorf("settings %v %v", w.MCPOAuth, w.MCPOAuthHosts)
	}
	for _, host := range []string{"https://claude.ai", "-a.example", "a..example", "*.example.org", ""} {
		_, err := workspace.UpdateWorkspace(admin, settings.Change{MCPOAuthHosts: new([]string{host})})
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("host %q: %v, want ErrInvalidInput", host, err)
		}
	}
}
