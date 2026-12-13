// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// ownLines hold the settings a person keeps: language, clock, send key,
// density, theme, notification defaults and overrides, and avatars.
var ownLines = []string{
	`{"type":"version","version":1}`,
	`{"type":"team","team":{"name":"acme","display_name":"Acme","type":"O"}}`,
	`{"type":"channel","channel":{"team":"acme","name":"town-square","display_name":"Town Square","type":"O"}}`,
	`{"type":"user","user":{"username":"alice","email":"alice@example.org","locale":"de-AT","military_time":"true",` +
		`"send_on_ctrl_enter":"true","message_display":"compact","theme":"{\"type\":\"Onyx\",\"sidebarBg\":\"#000\"}",` +
		`"link_previews":"false","notify_props":{"desktop":"all","mobile":"none","email":"true","mention_keys":"alice,@alice,deploy, Release "},` +
		`"profile_image":"users/alice/image.png","custom_status":{"emoji":"calendar","text":"In a meeting","duration":"date_and_time",` +
		`"expires_at":"2999-01-02T10:00:00Z"},"teams":[{"name":"acme","channels":[{"name":"town-square","roles":"channel_user",` +
		`"notify_props":{"desktop":"none","mark_unread":"mention"}}]}]}}`,
	`{"type":"user","user":{"username":"bob","email":"bob@example.org","locale":"pt-BR","military_time":"false","message_display":"clean",` +
		`"theme":"{\"type\":\"Denim\"}","notify_props":{"desktop":"mention","mention_keys":"bob,@bob"},"profile_image":"users/bob/image.png",` +
		`"custom_status":{"emoji":"house","text":"","expires_at":"0001-01-01T00:00:00Z"},"teams":[{"name":"acme","channels":[{"name":"town-square",` +
		`"roles":"channel_user","notify_props":{"desktop":"default","mark_unread":"all"}}]}]}}`,
	`{"type":"user","user":{"username":"boss","email":"boss@example.org","locale":"es","theme":"{\"type\":\"Onyx\"}",` +
		`"notify_props":{"desktop":"none","mention_keys":"x"},"custom_status":{"text":"Away"},"profile_image":"users/alice/image.png",` +
		`"teams":[{"name":"acme","channels":[{"name":"town-square","notify_props":{"mark_unread":"mention"}}]}]}}`,
	`{"type":"bot","bot":{"username":"ci","display_name":"CI","owner":"alice","profile_image":"bots/ci/image.png"}}`,
	`{"type":"direct_channel","direct_channel":{"participants":[{"username":"alice","notify_props":{"desktop":"default",` +
		`"mark_unread":"mention"}},{"username":"bob","notify_props":{"desktop":"all","mark_unread":"all"}}]}}`,
}

func TestAPersonsOwnSettingsComeAlong(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	boss := uuid.NewV7()
	h.people.byEmail["boss@example.org"], h.people.accounts[boss] = boss, true
	archive := zipOf(t, [2]string{"export.jsonl", strings.Join(ownLines, "\n") + "\n"},
		[2]string{"data/users/alice/image.png", pngHead + "rest"}, [2]string{"data/users/bob/image.png", "no image"},
		[2]string{"data/bots/ci/image.png", pngHead + "bot"})
	r := h.run(archive, "acme", "ci")
	if r.State != imports.StateDone || !slices.Equal(r.Problems, []imports.Problem{{Line: 5, Reason: imports.SkipInvalid}}) {
		t.Fatalf("the run: %s %v", r.State, r.Problems)
	}
	alice, bob := h.people.byEmail["alice@example.org"], h.people.byEmail["bob@example.org"]
	if r.Counts.Matched != 1 {
		t.Errorf("boss is not matched to his account: %+v", r.Counts)
	}
	checkUntouched(t, h, boss)
	want := map[uuid.UUID]identity.Preferences{
		alice: {Theme: "dark", Density: "compact", Language: "de", TimeFormat: "h24", SendKey: "modEnter"},
		bob:   {Theme: "light", Density: "comfortable", TimeFormat: "h12"},
	}
	for id, p := range want {
		if got := h.own.preferences[id]; got != p {
			t.Errorf("preferences %+v, want %+v", got, p)
		}
	}
	aliceKeeps := h.own.levels[alice] == "all" && slices.Equal(h.own.keywords[alice], []string{"deploy", "Release"})
	if !aliceKeeps || h.own.levels[bob] != "mentions" || len(h.own.keywords[bob]) != 0 {
		t.Errorf("notification defaults: %v %v", h.own.levels, h.own.keywords)
	}
	if _, ok := h.own.avatars[alice]; !ok || len(h.own.avatars) != 2 {
		t.Errorf("avatars %v: alice's and the bot's", h.own.avatars)
	}
	var muted []string
	for key, level := range h.own.channels {
		if key[0] == alice {
			muted = append(muted, level)
		}
		if key[0] == bob && level != "" && level != "all" {
			t.Errorf("bob's override %q", level)
		}
	}
	slices.Sort(muted)
	if !slices.Equal(muted, []string{"+muted", "nothing+muted"}) {
		t.Errorf("alice's overrides %v: the channel muted at nothing, the conversation muted", muted)
	}
}

// A person's settings are brought over once: a run again sets none, so
// what they changed since stays.
func TestARunAgainBringsNoSettingOverAgain(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	archive := zipOf(t, [2]string{"export.jsonl", strings.Join(ownLines, "\n") + "\n"},
		[2]string{"data/users/alice/image.png", pngHead + "rest"}, [2]string{"data/bots/ci/image.png", pngHead + "bot"})
	h.run(archive, "acme", "ci")
	alice := h.people.byEmail["alice@example.org"]
	if h.own.statuses[alice] != "📆 In a meeting until 2999-01-02T10:00:00Z" {
		t.Errorf("alice's status %q", h.own.statuses[alice])
	}
	if len(h.own.announced) != 1 || len(h.own.announced[0]) != len(h.own.statuses) || !slices.Contains(h.own.announced[0], alice) {
		t.Errorf("statuses announced %v, want once for the step, naming those it set: %v", h.own.announced, h.own.statuses)
	}
	*h.own = *newOwn()
	again := h.run(archive, "acme", "ci")
	o := h.own
	if len(o.preferences)+len(o.levels)+len(o.channels)+len(o.statuses)+len(o.avatars) != 0 {
		t.Errorf("a run again set %+v", *o)
	}
	// Bob's image was missing: the run again tries it again.
	if !slices.Contains(again.Problems, imports.Problem{Line: 5, Reason: imports.SkipMissingFile}) {
		t.Errorf("problems %v", again.Problems)
	}
}

// An account an import made keeps its settings once its person has a way
// in: a run again brings it nothing, not even the avatar it lacked.
func TestAClaimedImportedAccountKeepsItsSettings(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	lines := zipOf(t, [2]string{"export.jsonl", strings.Join(ownLines, "\n") + "\n"}, [2]string{"data/bots/ci/image.png", pngHead + "bot"})
	h.run(lines, "acme", "ci")
	alice := h.people.byEmail["alice@example.org"]
	if _, ok := h.own.avatars[alice]; ok {
		t.Fatal("an avatar without its image")
	}
	h.people.claimed[alice] = true
	*h.own = *newOwn()
	h.run(zipOf(t, [2]string{"export.jsonl", strings.Join(ownLines, "\n") + "\n"},
		[2]string{"data/users/alice/image.png", pngHead + "rest"}, [2]string{"data/bots/ci/image.png", pngHead + "bot"}), "acme", "ci")
	checkUntouched(t, h, alice)
}

// checkUntouched checks that the import brought an account no setting.
func checkUntouched(t *testing.T, h *harness, id uuid.UUID) {
	t.Helper()
	if _, ok := h.own.preferences[id]; ok || h.own.levels[id] != "" || h.own.statuses[id] != "" || h.own.avatars[id] != "" {
		t.Errorf("the account got settings: %+v", *h.own)
	}
	for key := range h.own.channels {
		if key[0] == id {
			t.Error("the account got an override")
		}
	}
}
