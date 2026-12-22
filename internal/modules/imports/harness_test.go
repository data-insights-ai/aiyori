// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports_test

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"errors"
	"image"
	"image/color/palette"
	"image/gif"
	"image/png"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/importing"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/emojitest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/importstest"
	peoplestep "github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/steps"
)

// people is identity's part: accounts by address, the admins.
type people struct {
	byEmail map[string]uuid.UUID
	// erased ids stay taken, as identity keeps a deleted account's row.
	erased map[uuid.UUID]bool
	// removed are the removed accounts skipped people became; names the
	// display names of accounts made here.
	removed map[uuid.UUID]bool
	names   map[uuid.UUID]string
	// roles and disabled are what a test made of an account since.
	roles    map[uuid.UUID]identity.Role
	disabled map[uuid.UUID]bool
	// claimed are accounts made here whose person has a way in since.
	claimed  map[uuid.UUID]bool
	accounts chattest.Accounts
	admin    uuid.UUID
	bots     int
}

func (p *people) ImportPerson(_ context.Context, id uuid.UUID, email, name string, disabled bool) (uuid.UUID, bool, error) {
	email = strings.ToLower(email)
	if known, ok := p.byEmail[email]; ok {
		return known, known == id, nil
	}
	if p.erased[id] {
		return uuid.UUID{}, false, errors.New("the id of an erased account")
	}
	p.byEmail[email], p.accounts[id] = id, true
	p.names[id], p.disabled[id] = name, disabled
	return id, true, nil
}

// ImportUnclaimed: an account made here whose person has no way in yet.
func (p *people) ImportUnclaimed(_ context.Context, id uuid.UUID) (bool, error) {
	_, made := p.names[id]
	return made && !p.claimed[id], nil
}

func (p *people) ImportBot(_ context.Context, id uuid.UUID, _ string, _ uuid.UUID) error {
	if !p.accounts[id] {
		p.accounts[id] = true
		p.bots++
	}
	return nil
}

// erase deletes an account as identity does: its address is free, its id
// taken.
func (p *people) erase(id uuid.UUID) {
	for email, known := range p.byEmail {
		if known == id {
			delete(p.byEmail, email)
		}
	}
	delete(p.accounts, id)
	p.erased[id] = true
}

func (p *people) ImportRemoved(_ context.Context, id uuid.UUID) error {
	p.removed[id] = true
	return nil
}

// ImportTargets are the accounts by address, the admin among them, in the
// role and with the disabling a test gave them; a guest is none.
func (p *people) ImportTargets(context.Context) ([]identity.User, error) {
	out := []identity.User{{ID: p.admin, Kind: identity.KindPerson, Role: identity.RoleAdmin, Email: "admin@example.org", DisplayName: "Admin"}}
	for email, id := range p.byEmail {
		role := cmp.Or(p.roles[id], identity.RoleMember)
		if role == identity.RoleMember || role == identity.RoleAdmin {
			out = append(out, identity.User{ID: id, Kind: identity.KindPerson, Role: role, Email: email, DisplayName: p.names[id], Disabled: p.disabled[id]})
		}
	}
	return out, nil
}

func (p *people) ImportTargetsOf(ctx context.Context, ids []uuid.UUID) ([]identity.User, error) {
	all, err := p.ImportTargets(ctx)
	return slices.DeleteFunc(all, func(u identity.User) bool { return !slices.Contains(ids, u.ID) }), err
}

type harness struct {
	t      *testing.T
	store  *importstest.Store
	blobs  *keeping
	logged bytes.Buffer
	people *people
	chats  *chat.Service
	parts  chattest.Chats
	// chatStore is chat's store, for what no API of chat lists.
	chatStore *chattest.Store
	audit     *audittest.Recorder
	service   *imports.Service
	steps     *steps.Steps
	mapping   *peoplestep.Service
	own       *own
	// dies, when set, is what keeping an imported person fails with.
	dies  error
	admin context.Context
	now   time.Time
	// tick is how far the clock moves on each reading; zero stops it.
	tick time.Duration
	// bubble makes the clock the one of the test's synctest bubble.
	bubble bool
}

// newHarness is a workspace with an admin; emojiCaps set the emoji module's caps.
func newHarness(t *testing.T, settings imports.Settings, emojiCaps ...func(*emoji.Ports)) *harness {
	h := &harness{
		t: t, store: importstest.NewStore(), blobs: &keeping{Backend: membackend.New()}, audit: &audittest.Recorder{},
		now: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC),
	}
	adminID := uuid.NewV7()
	h.people = &people{
		byEmail: map[string]uuid.UUID{}, erased: map[uuid.UUID]bool{}, removed: map[uuid.UUID]bool{}, names: map[uuid.UUID]string{},
		roles: map[uuid.UUID]identity.Role{}, disabled: map[uuid.UUID]bool{}, claimed: map[uuid.UUID]bool{},
		accounts: chattest.Accounts{adminID: true}, admin: adminID,
	}
	clock := func() time.Time {
		if h.bubble {
			return time.Now()
		}
		h.now = h.now.Add(h.tick)
		return h.now
	}
	chatStore := chattest.NewStore()
	h.chats = chat.NewService(chatStore, h.people.accounts, h.blobs, chat.WithClock(clock))
	h.parts, h.chatStore = chattest.WithParts(h.chats, chatStore), chatStore
	h.mapping = peoplestep.New(h.store.People(), h.people, h.audit)
	h.own = newOwn()
	ports := imports.Ports{
		Store: h.store, Blobs: h.blobs, People: h.people, Mapping: dying{h.mapping, h},
		Chats: importing.New(h.chats, chatStore), Audit: h.audit, Own: h.own,
		Detect: http.DetectContentType, Now: clock, Log: slog.New(slog.NewTextHandler(&h.logged, nil)),
	}
	emojiPorts := emoji.Ports{Store: emojitest.NewStore(), Blobs: h.blobs, Chat: files.New(h.chats, chatStore), Now: clock}
	for _, set := range emojiCaps {
		set(&emojiPorts)
	}
	ports.Emoji = emoji.NewService(emojiPorts)
	h.service = imports.NewService(ports, settings)
	h.steps = steps.New(h.service, ports, settings)
	h.admin = identity.WithPrincipal(t.Context(), identity.Principal{UserID: adminID, Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	return h
}

// as is the context of an account.
func (h *harness) as(id uuid.UUID) context.Context {
	return identity.WithPrincipal(h.t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember, SessionID: uuid.NewV7()})
}

// work runs the queued steps until none is left, as the job would.
func (h *harness) work() {
	h.t.Helper()
	for range 10000 {
		queued := h.store.TakeQueued()
		if len(queued) == 0 {
			return
		}
		for _, id := range queued {
			if err := h.steps.Step(h.t.Context(), id); err != nil {
				h.t.Fatalf("step: %v", err)
			}
		}
	}
	h.t.Fatal("the steps never ended")
}

// upload stores an archive and reads it.
func (h *harness) upload(archive []byte) imports.Run {
	h.t.Helper()
	r, err := h.service.Upload(h.admin, bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		h.t.Fatalf("upload: %v", err)
	}
	h.work()
	r, err = h.service.Run(h.admin, r.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	return r
}

// run uploads, starts the team and imports it.
func (h *harness) run(archive []byte, team string, bots ...string) imports.Run {
	h.t.Helper()
	r := h.upload(archive)
	if r.State != imports.StateReady {
		h.t.Fatalf("the archive was not read: %+v", r)
	}
	if _, err := h.service.Start(h.admin, r.ID, team, bots); err != nil {
		h.t.Fatalf("start: %v", err)
	}
	h.work()
	r, err := h.service.Run(h.admin, r.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	return r
}

// zipOf is a zip of the files, in order.
func zipOf(t *testing.T, files ...[2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(f[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// pngHead is the start of a PNG file, enough to detect it.
const pngHead = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"

// exportLines is a synthetic export of a test team with every object
// the import reads; line 13 is broken, line 14 names nobody known, line 22
// is an emoji that is not square and lines 23 and 24 are dated after the
// upload and before 2000.
var exportLines = []string{
	`{"type":"version","version":1}`,
	`{"type":"team","team":{"name":"acme","display_name":"Acme","type":"O"}}`,
	`{"type":"team","team":{"name":"other","display_name":"Other","type":"O"}}`,
	`{"type":"channel","channel":{"team":"acme","name":"town-square","display_name":"Town Square","type":"O","header":"Welcome"}}`,
	`{"type":"channel","channel":{"team":"acme","name":"secret","display_name":"Secret","type":"P","purpose":"Plans"}}`,
	`{"type":"channel","channel":{"team":"other","name":"elsewhere","display_name":"Elsewhere","type":"O"}}`,
	`{"type":"user","user":{"username":"alice","email":"alice@example.org","first_name":"Alice","last_name":"Liddell",` +
		`"teams":[{"name":"acme","channels":[{"name":"town-square","roles":"channel_user channel_admin"},{"name":"secret",` +
		`"roles":"channel_user"}]}]}}`,
	`{"type":"user","user":{"username":"bob","email":"Bob@Example.org","nickname":"Bob","teams":[{"name":"acme","channels":[{"name":"town-square",` +
		`"roles":"channel_user"},{"name":"gone","roles":"channel_user"}]}]}}`,
	`{"type":"user","user":{"username":"carol","email":"carol@example.org","teams":[{"name":"other","channels":[]}]}}`,
	`{"type":"bot","bot":{"username":"ci","display_name":"CI","owner":"alice"}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"alice","message":"The plan","create_at":1700000000000,` +
		`"is_pinned":true,"flagged_by":["bob"],"reactions":[{"user":"bob","emoji_name":"+1","create_at":1700000001000},{"user":"bob",` +
		`"emoji_name":"partyparrot","create_at":1700000002000}],"attachments":[{"path":"20231114/teams/acme/channels/town-square/users/alice/f1/plan.png"},` +
		`{"path":"20231114/teams/acme/channels/town-square/users/alice/f2/missing.txt"}],` +
		`"metadata":{"priority":{"priority":"urgent","requested_ack":true}},"acknowledgements":[{"user":"bob","acknowledged_at":1700000003000}],` +
		`"replies":[{"user":"bob","message":"Agreed","create_at":1700000060000,"edit_at":1700000120000,"metadata":{"priority":{"priority":"important"}}}]}}`,
	`{"type":"post","post":{"team":"acme","channel":"secret","user":"bob","message":"Only for us","create_at":1700000100000}}`,
	`{"type":"post","post":{"team":"acme",`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"dave","message":"Who am I","create_at":1700000200000}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"ci","message":"Build passed","create_at":1700000300000}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"alice","type":"system_join_channel","message":"alice joined",` +
		`"create_at":1700000400000}}`,
	`{"type":"post","post":{"team":"other","channel":"elsewhere","user":"carol","message":"Not ours","create_at":1700000500000}}`,
	`{"type":"direct_channel","direct_channel":{"members":["alice","bob"]}}`,
	`{"type":"direct_post","direct_post":{"channel_members":["alice","bob"],"user":"bob","message":"Lunch?","create_at":1700000600000,` +
		`"reactions":[{"user":"alice","emoji_name":"nosuch","create_at":1700000600001}]}}`,
	`{"type":"direct_post","direct_post":{"channel_members":["alice","carol"],"user":"carol","message":"Hi","create_at":1700000700000}}`,
	`{"type":"emoji","emoji":{"name":"partyparrot","image":"emoji/e1/image"}}`,
	`{"type":"emoji","emoji":{"name":"wide","image":"emoji/e2/image"}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"alice","message":"From the future","create_at":4102444800000}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"alice","message":"From 1970","create_at":1}}`,
}

func exportZip(t *testing.T) []byte {
	return exportWithPlan(t, exportLines,
		[2]string{"data/emoji/e1/image", imageOf(t, 32, 32, "gif")}, [2]string{"data/emoji/e2/image", imageOf(t, 64, 32, "png")})
}

// exportWithPlan zips lines as export.jsonl with the plan's image they
// attach, and more files.
func exportWithPlan(t *testing.T, lines []string, more ...[2]string) []byte {
	export := [2]string{"export.jsonl", strings.Join(lines, "\n") + "\n"}
	plan := [2]string{"data/20231114/teams/acme/channels/town-square/users/alice/f1/plan.png", pngHead + "rest of the image"}
	return zipOf(t, append([][2]string{export, plan}, more...)...)
}

// imageOf is an image of w by h pixels as a GIF or a PNG.
func imageOf(t *testing.T, w, h int, format string) string {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, w, h), palette.Plan9)
	var buf bytes.Buffer
	encode := func() error { return png.Encode(&buf, img) }
	if format == "gif" {
		encode = func() error { return gif.Encode(&buf, img, nil) }
	}
	if err := encode(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// dying is the People step, whose keeping of an imported person fails as
// a step that dies there would, while the harness says so.
type dying struct {
	*peoplestep.Service
	h *harness
}

func (d dying) Imported(ctx context.Context, runID uuid.UUID, username string) error {
	if d.h.dies != nil {
		return d.h.dies
	}
	return d.Service.Imported(ctx, runID, username)
}

// own is identity's and notify's part of a person's own settings: what
// the import set, per account.
type own struct {
	preferences map[uuid.UUID]identity.Preferences
	avatars     map[uuid.UUID]string
	levels      map[uuid.UUID]string
	keywords    map[uuid.UUID][]string
	channels    map[[2]uuid.UUID]string
	statuses    map[uuid.UUID]string
	announced   [][]uuid.UUID
}

func newOwn() *own {
	return &own{preferences: map[uuid.UUID]identity.Preferences{}, avatars: map[uuid.UUID]string{}, levels: map[uuid.UUID]string{},
		keywords: map[uuid.UUID][]string{}, channels: map[[2]uuid.UUID]string{}, statuses: map[uuid.UUID]string{}}
}

func (o *own) ImportPreferences(_ context.Context, userID uuid.UUID, p identity.Preferences) error {
	o.preferences[userID] = p
	return nil
}

func (o *own) ImportAvatar(_ context.Context, userID uuid.UUID, contentType string, _ []byte) error {
	if contentType != "image/png" {
		return identity.ErrInvalidInput
	}
	o.avatars[userID] = contentType
	return nil
}

func (o *own) ImportNotifications(_ context.Context, userID uuid.UUID, level string, keywords []string) error {
	o.levels[userID], o.keywords[userID] = level, keywords
	return nil
}

func (o *own) ImportConversationNotifications(_ context.Context, userID, channelID uuid.UUID, level string, muted bool) error {
	if muted {
		level += "+muted"
	}
	o.channels[[2]uuid.UUID{userID, channelID}] = level
	return nil
}

func (o *own) ImportStatus(_ context.Context, userID uuid.UUID, emoji, text string, until *time.Time) (bool, error) {
	o.statuses[userID] = emoji + " " + text
	if until != nil {
		o.statuses[userID] += " until " + until.UTC().Format(time.RFC3339)
	}
	return true, nil
}

func (o *own) StatusesImported(_ context.Context, ids []uuid.UUID) error {
	o.announced = append(o.announced, ids)
	return nil
}
