// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

func TestATeamImportsCompletelyAndASecondRunChangesNothing(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	bob := uuid.NewV7()
	h.people.byEmail["bob@example.org"], h.people.accounts[bob] = bob, true
	archive := exportZip(t)

	read := h.upload(archive)
	if read.State != imports.StateReady || read.LinesTotal != len(exportLines) || len(read.Teams) != 2 || len(read.Bots) != 1 || read.Bots[0].Username != "ci" {
		t.Fatalf("the archive as read: %+v", read)
	}
	if err := h.service.Delete(h.admin, read.ID); err != nil {
		t.Fatal(err)
	}
	first := h.run(archive, "acme", "ci")
	want := imports.Counts{
		People: 1, Matched: 1, Bots: 1, Channels: 2, Conversations: 1,
		Messages: 5, Reactions: 3, Pins: 1, Saved: 1, Files: 1, Emoji: 1, Skipped: 8,
	}
	if first.State != imports.StateDone || first.Counts != want {
		t.Fatalf("the first run: %s %+v, want %+v", first.State, first.Counts, want)
	}
	wantProblems := []imports.Problem{
		{Line: 8, Reason: imports.SkipUnknownChannel}, {Line: 11, Reason: imports.SkipMissingFile}, {Line: 13, Reason: imports.SkipMalformed},
		{Line: 14, Reason: imports.SkipUnknownPerson}, {Line: 20, Reason: imports.SkipUnknownPerson},
		{Line: 22, Reason: imports.SkipInvalid}, {Line: 23, Reason: imports.SkipInvalid}, {Line: 24, Reason: imports.SkipInvalid},
	}
	if !slices.Equal(first.Problems, wantProblems) {
		t.Errorf("problems %v, want %v", first.Problems, wantProblems)
	}
	if first.Archived || h.blobs.Len() != 2 { // the archive is gone, the file and the emoji stay
		t.Errorf("blobs after the run: %d, archived %v", h.blobs.Len(), first.Archived)
	}
	checkTownSquare(t, h, bob)

	second := h.run(archive, "acme", "ci")
	if second.State != imports.StateDone || second.Counts != (imports.Counts{Skipped: 8}) {
		t.Errorf("the second run changed something: %+v", second.Counts)
	}
	if h.people.bots != 1 {
		t.Errorf("bots made: %d", h.people.bots)
	}
	checkRunAudit(t, h)
}

// checkRunAudit checks the entries of the runs: each stored archive the
// admin's, with its size, and each run that ended with its counts.
func checkRunAudit(t *testing.T, h *harness) {
	t.Helper()
	var finished []audit.Entry
	for _, e := range h.audit.Entries() {
		switch e.Action {
		case audit.ImportCreated:
			if e.Actor != h.people.admin || e.Details["bytes"] == "" || e.Details["by"] != "" {
				t.Errorf("a stored archive: %+v", e)
			}
		case audit.ImportFinished:
			finished = append(finished, e)
		default:
			t.Errorf("audit entry %+v", e)
		}
	}
	if len(finished) != 2 || finished[0].Details["messages"] != "5" || finished[0].Details["state"] != "done" {
		t.Errorf("the runs' entries: %+v", finished)
	}
}

// checkTownSquare checks the imported channel as bob reads it.
func checkTownSquare(t *testing.T, h *harness, bob uuid.UUID) {
	t.Helper()
	channels, err := h.parts.MyChannels(h.as(bob), uuid.UUID{}, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	var town chat.ChannelView
	for _, c := range channels.Items {
		if c.Name == "town-square" {
			town = c
		}
	}
	if town.Topic != "Welcome" || town.Unread {
		t.Fatalf("town-square as bob sees it: %+v (of %d)", town.Channel, len(channels.Items))
	}
	page, err := h.parts.Messages(h.as(bob), town.ID, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("messages %+v, %v", page.Items, err)
	}
	plan := page.Items[1]
	if !plan.Imported || plan.Markdown != "The plan" || plan.CreatedAt.UnixMilli() != 1700000000000 || plan.Thread.Replies != 1 {
		t.Errorf("the plan: %+v", plan)
	}
	if len(plan.Attachments) != 1 || plan.Attachments[0].ContentType != "image/png" || plan.Attachments[0].Name != "plan.png" {
		t.Errorf("its files: %+v", plan.Attachments)
	}
	if len(plan.Reactions) != 2 || !slices.ContainsFunc(plan.Reactions, func(r chat.ReactionSummary) bool { return r.Emoji == ":partyparrot:" }) {
		t.Errorf("its reactions: %+v", plan.Reactions)
	}
	if !plan.Saved {
		t.Error("bob's flag did not become a save")
	}
	if plan.Priority != (chat.Priority{Level: chat.PriorityUrgent, RequestAck: true}) || len(plan.Acknowledgements) != 1 ||
		plan.Acknowledgements[0].UserID != bob || plan.Acknowledgements[0].At.UnixMilli() != 1700000003000 {
		t.Errorf("its priority %+v and acknowledgements %+v", plan.Priority, plan.Acknowledgements)
	}
}

func TestOnlyAdminsImport(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	member := h.as(uuid.NewV7())
	if _, err := h.service.Upload(member, bytes.NewReader(exportZip(t)), 0); !errors.Is(err, imports.ErrForbidden) {
		t.Errorf("a member uploaded: %v", err)
	}
	if _, _, err := h.service.Runs(member, uuid.UUID{}, 10); !errors.Is(err, imports.ErrForbidden) {
		t.Errorf("a member listed: %v", err)
	}
	readOnly := identity.Principal{UserID: h.people.admin, Role: identity.RoleAdmin, KeyID: uuid.NewV7(), Scopes: []string{identity.ScopeWorkspaceRead}}
	key := identity.WithPrincipal(t.Context(), readOnly)
	if _, _, err := h.service.Runs(key, uuid.UUID{}, 10); !errors.Is(err, imports.ErrForbidden) {
		t.Errorf("an admin's key without the admin scope listed: %v", err)
	}
}

func TestAnUnsafeArchiveFailsWithItsReason(t *testing.T) {
	version := [2]string{"export.jsonl", `{"type":"version","version":1}` + "\n" + `{"type":"team","team":{"name":"acme"}}`}
	zeros := string(make([]byte, 8<<20))
	for want, archive := range map[imports.Failure][]byte{
		imports.FailureNotZip:        []byte("no zip at all"),
		imports.FailureUnsafePath:    zipOf(t, version, [2]string{"../escape.txt", "x"}),
		imports.FailureExpandsTooFar: zipOf(t, version, [2]string{"data/zeros", zeros}),
		imports.FailureNoJSONL:       zipOf(t, [2]string{"data/a.jsonl", "x"}),
		imports.FailureVersion:       zipOf(t, [2]string{"export.jsonl", `{"type":"team","team":{"name":"acme"}}`}),
		imports.FailureNoTeam:        zipOf(t, [2]string{"export.jsonl", `{"type":"version","version":1}`}),
	} {
		h := newHarness(t, imports.DefaultSettings)
		r := h.upload(archive)
		if r.State != imports.StateFailed || r.Failure != want {
			t.Errorf("%s: %s %s", want, r.State, r.Failure)
		}
		if h.blobs.Len() != 0 {
			t.Errorf("%s: the archive was kept", want)
		}
	}
}

func TestAnArchiveBeyondTheBoundsIsRefused(t *testing.T) {
	s := imports.DefaultSettings
	s.MaxArchiveSize, s.MaxEntries, s.MaxLines = 1<<10, 1, 2
	h := newHarness(t, s)
	if _, err := h.service.Upload(h.admin, bytes.NewReader(make([]byte, 2<<10)), 0); !errors.Is(err, imports.ErrTooLarge) || h.blobs.Len() != 0 {
		t.Errorf("a large archive: %v, %d blobs", err, h.blobs.Len())
	}
	if r := h.upload(zipOf(t, [2]string{"a.jsonl", "{}"}, [2]string{"b", "x"})); r.Failure != imports.FailureTooManyEntries {
		t.Errorf("too many entries: %+v", r)
	}
	lines := `{"type":"version","version":1}` + "\n" + `{"type":"team","team":{"name":"acme"}}` + "\n" + `{"type":"role"}`
	if r := h.upload(zipOf(t, [2]string{"a.jsonl", lines})); r.Failure != imports.FailureTooManyLines {
		t.Errorf("too many lines: %+v", r)
	}
}

func TestARunGoesOnStepByStepAndAfterAnInterruption(t *testing.T) {
	s := imports.DefaultSettings
	s.StepBudget = -1 // every line ends its step
	h := newHarness(t, s)
	r := h.upload(exportZip(t))
	if _, err := h.service.Start(h.admin, r.ID, "acme", nil); err != nil {
		t.Fatal(err)
	}
	// The step's job is lost: nothing works it, and it goes quiet.
	h.store.TakeQueued()
	if _, err := h.service.Start(h.admin, r.ID, "acme", nil); !errors.Is(err, imports.ErrConflict) {
		t.Errorf("a running import was started again: %v", err)
	}
	h.now = h.now.Add(s.StalledAfter + 1)
	stalled, err := h.service.Run(h.admin, r.ID)
	if err != nil || stalled.State != imports.StateFailed || stalled.Failure != imports.FailureInterrupted {
		t.Fatalf("the quiet import: %+v, %v", stalled, err)
	}
	if _, err := h.service.Start(h.admin, r.ID, "ignored", []string{"ignored"}); err != nil {
		t.Fatalf("go on: %v", err)
	}
	h.work()
	done, err := h.service.Run(h.admin, r.ID)
	if err != nil || done.State != imports.StateDone || done.Team != "acme" || done.Counts.Messages != 4 || done.Counts.Bots != 0 {
		t.Errorf("the run that went on: %+v, %v", done, err)
	}
	if slices.ContainsFunc(done.Problems, func(p imports.Problem) bool { return p.Reason == imports.SkipBotNotConfirmed }) == false {
		t.Errorf("the bot's post was not reported: %v", done.Problems)
	}
}

func TestAStartNamesATeamAndBotsOfTheArchive(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	r := h.upload(exportZip(t))
	if _, err := h.service.Start(h.admin, r.ID, "nope", nil); !errors.Is(err, imports.ErrInvalidInput) {
		t.Errorf("an unknown team: %v", err)
	}
	if _, err := h.service.Start(h.admin, r.ID, "acme", []string{"alice"}); !errors.Is(err, imports.ErrInvalidInput) {
		t.Errorf("a person as a bot: %v", err)
	}
	if err := h.service.Delete(h.admin, r.ID); err != nil || h.blobs.Len() != 0 {
		t.Errorf("delete: %v, %d blobs", err, h.blobs.Len())
	}
	if _, err := h.service.Run(h.admin, r.ID); !errors.Is(err, imports.ErrNotFound) {
		t.Errorf("a deleted import: %v", err)
	}
}

func TestPersonalDataOfAnImportedAccount(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	r := h.run(exportZip(t), "acme")
	alice := h.people.byEmail["alice@example.org"]
	as, err := h.service.ImportedAs(t.Context(), alice)
	if err != nil || len(as) != 1 || as[0].Key != "alice" || as[0].RunID != r.ID {
		t.Fatalf("imported as: %+v, %v", as, err)
	}
	if err := h.service.EraseMember(t.Context(), alice); err != nil {
		t.Fatal(err)
	}
	if err := h.service.EraseMember(t.Context(), h.people.admin); err != nil {
		t.Fatal(err)
	}
	as, _ = h.service.ImportedAs(t.Context(), alice)
	run, _ := h.service.Run(h.admin, r.ID)
	if len(as) != 0 || run.CreatedBy != nil {
		t.Errorf("after the erasure: %+v, created by %v", as, run.CreatedBy)
	}
	if i := slices.IndexFunc(h.store.SourceKeys(), func(k string) bool { return strings.Contains(k, "alice") }); i >= 0 {
		t.Errorf("her username outlived the erasure: %q", h.store.SourceKeys()[i])
	}
}

func TestAnArchiveNotFinishedIsDeletedByTheSweep(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	r := h.upload(exportZip(t))
	if n, err := h.service.ExpireArchives(t.Context(), h.now); err != nil || n != 0 {
		t.Fatalf("a fresh archive went: %d %v", n, err)
	}
	h.now = h.now.AddDate(0, 0, imports.DefaultSettings.ArchiveDays+1)
	if n, err := h.service.ExpireArchives(t.Context(), h.now); err != nil || n != 1 || h.blobs.Len() != 0 {
		t.Fatalf("expire: %d %v, %d blobs", n, err, h.blobs.Len())
	}
	if got, _ := h.service.Run(h.admin, r.ID); got.State != imports.StateFailed || got.Failure != imports.FailureExpired {
		t.Errorf("the expired import: %+v", got)
	}
}

// An existing account matched by its address joins a channel the run
// created as a member, not as the owner the archive says, and a run again
// adds such an account to no channel an earlier run created.
func TestAnAccountMatchedByAddressOwnsNothingAndJoinsNoEarlierChannel(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	bob, dan := uuid.NewV7(), uuid.NewV7()
	h.people.byEmail["bob@example.org"], h.people.accounts[bob] = bob, true
	lines := slices.Clone(exportLines)
	for i, l := range lines {
		lines[i] = strings.Replace(l, `"username":"bob","email":"Bob@Example.org","nickname":"Bob","teams":[{"name":"acme","channels":[{"name":"town-square",`+
			`"roles":"channel_user"}`, `"username":"bob","email":"Bob@Example.org","nickname":"Bob","teams":[{"name":"acme","channels":[{"name":"town-square",`+
			`"roles":"channel_user channel_admin"}`, 1)
	}
	if first := h.run(exportWithPlan(t, lines), "acme"); first.State != imports.StateDone {
		t.Fatalf("the first run: %+v", first)
	}
	channels, err := h.parts.MyChannels(h.as(bob), uuid.UUID{}, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(channels.Items, func(c chat.ChannelView) bool { return c.Name == "town-square" })
	if i < 0 {
		t.Fatal("bob is not in town-square")
	}
	town := channels.Items[i].ID
	members, err := h.chats.Members(h.as(bob), town)
	if i := slices.IndexFunc(members, func(m chat.Member) bool { return m.UserID == bob }); err != nil || i < 0 || members[i].Role != chat.RoleMember {
		t.Fatalf("bob in town-square: %+v, %v", members, err)
	}
	h.people.byEmail["dan@example.org"], h.people.accounts[dan] = dan, true
	lines = append(lines, `{"type":"user","user":{"username":"dan","email":"dan@example.org",`+
		`"teams":[{"name":"acme","channels":[{"name":"town-square","roles":"channel_user channel_admin"}]}]}}`)
	if second := h.run(exportWithPlan(t, lines), "acme"); second.State != imports.StateDone {
		t.Fatalf("the second run: %+v", second)
	}
	if members, _ := h.chats.Members(h.as(bob), town); slices.ContainsFunc(members, func(m chat.Member) bool { return m.UserID == dan }) {
		t.Error("dan joined a channel the first run created")
	}
}
