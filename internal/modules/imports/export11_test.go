// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package imports_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
)

// planPath is an attachment's path as Mattermost 11 writes it, relative
// to the archive's data directory.
const planPath = "20240614/teams/acme/channels/town-square/users/alice/f1/plan.png"

// export11Lines are the shapes of a Mattermost 11 bulk export the import
// once skipped: a deactivated person without teams, conversations by
// participants (one with oneself), a bot's post that is only message
// attachments, a post that brings nothing with a reply, mentions, a
// reaction with a name no emoji may have, and a file under data/.
var export11Lines = []string{
	`{"type":"version","version":1}`,
	`{"type":"team","team":{"name":"acme","display_name":"Acme","type":"O"}}`,
	`{"type":"channel","channel":{"team":"acme","name":"town-square","display_name":"Town Square","type":"O"}}`,
	`{"type":"user","user":{"username":"alice","email":"alice@example.org","delete_at":0,"teams":[{"name":"acme","channels":[{"name":"town-square",` +
		`"roles":"channel_user","favorite":true}]}]}}`,
	`{"type":"user","user":{"username":"bob","email":"bob@example.org","teams":[{"name":"acme","channels":[{"name":"town-square","roles":"channel_user"}]}]}}`,
	`{"type":"user","user":{"username":"gone","email":"gone@example.org","delete_at":1690000000000,"teams":null}}`,
	`{"type":"bot","bot":{"username":"ci","display_name":"CI","owner":"alice"}}`,
	"{\"type\":\"post\",\"post\":{\"team\":\"acme\",\"channel\":\"town-square\",\"user\":\"alice\"," +
		"\"message\":\"Hi @Bob, @gone. @ci; @nobody @devs @channel a@b.org `@bob`\"," +
		"\"create_at\":1700000000000,\"props\":{}}}",
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"gone","message":"Old news","create_at":1700000100000,` +
		`"attachments":[{"path":"` + planPath + `"}]}}`,
	`{"type":"direct_channel","direct_channel":{"participants":[{"username":"alice","scheme_user":true},{"username":"gone"}],` +
		`"shown_by":["alice"],"favorited_by":["alice"]}}`,
	`{"type":"direct_post","direct_post":{"channel_members":["alice","gone"],"user":"gone","message":"Bye","create_at":1700000200000}}`,
	`{"type":"direct_channel","direct_channel":{"participants":[{"username":"alice"},{"username":"alice"}]}}`,
	`{"type":"direct_post","direct_post":{"channel_members":["alice","alice"],"user":"alice","message":"Note to self","create_at":1700000300000}}`,
	`{"type":"direct_post","direct_post":{"channel_members":["ci","alice"],"user":"ci","type":"slack_attachment","message":"",` +
		`"create_at":1700000400000,"props":{"from_bot":"true","attachments":[{"id":0,"pretext":"Build","title":"main #7",` +
		`"title_link":"https://ci.example.org/7","text":"passed","fields":[{"title":"Took","value":42,"short":true}],"ts":null}]}}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"alice","message":"","create_at":1700000500000,` +
		`"props":{"failed":true},"replies":[{"user":"bob","message":"Still here","create_at":1700000600000}]}}`,
	`{"type":"post","post":{"team":"acme","channel":"town-square","user":"bob","message":"Odd","create_at":1700000700000,` +
		`"reactions":[{"user":"alice","emoji_name":"Not An Emoji","create_at":1700000700001},{"user":"alice","emoji_name":"gone_emoji",` +
		`"create_at":1700000700002}],"replies":[{"user":"alice","message":"Indeed","create_at":1700000800000}],"thread_followers":[{"user":"alice",` +
		`"last_viewed":0,"unread_mentions":1},{"user":"nobody"}]}}`,
}

func export11Zip(t *testing.T, withFile bool) []byte {
	files := [][2]string{{"export.jsonl", strings.Join(export11Lines, "\n") + "\n"}}
	if withFile {
		files = append(files, [2]string{"data/" + planPath, pngHead + "rest of the image"})
	}
	return zipOf(t, files...)
}

// texts are the texts of the messages alice reads, each with whether it
// replies in a thread and how many files it has.
func (h *harness) texts(alice uuid.UUID) map[string][2]int {
	h.t.Helper()
	channels, err := h.parts.MyChannels(h.as(alice), uuid.UUID{}, 50, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	out := map[string][2]int{}
	for _, c := range channels.Items {
		page, err := h.parts.Messages(h.as(alice), c.ID, uuid.UUID{}, 50)
		if err != nil {
			h.t.Fatal(err)
		}
		for _, m := range page.Items {
			reply := 0
			if m.Reply() {
				reply = 1
			}
			out[m.Markdown] = [2]int{reply, len(m.Attachments)}
		}
	}
	return out
}

func TestAMattermost11ExportImportsWhole(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	read := h.upload(export11Zip(t, true))
	if p, ok := h.peopleOf(read.ID)["gone"]; !ok || !p.Deactivated || p.Action != imports.ActionNew {
		t.Errorf("the deactivated person as the team lists them: %+v %v", p, ok)
	}
	if err := h.service.Delete(h.admin, read.ID); err != nil {
		t.Fatal(err)
	}
	r := h.run(export11Zip(t, true), "acme", "ci")
	want := imports.Counts{People: 3, Bots: 1, Channels: 1, Conversations: 3, Messages: 8, Reactions: 1, Files: 1, Skipped: 2, UnresolvedMentions: 2}
	if r.State != imports.StateDone || r.Counts != want {
		t.Fatalf("the run: %s %+v, want %+v", r.State, r.Counts, want)
	}
	wantProblems := []imports.Problem{
		{Line: 8, Reason: imports.SkipUnresolvedMention, Name: "devs"}, {Line: 8, Reason: imports.SkipUnresolvedMention, Name: "nobody"},
		{Line: 15, Reason: imports.SkipInvalid}, {Line: 16, Reason: imports.SkipUnknownEmoji},
	}
	if !slices.Equal(r.Problems, wantProblems) {
		t.Errorf("problems %v, want %v", r.Problems, wantProblems)
	}
	alice, bob, gone := h.people.byEmail["alice@example.org"], h.people.byEmail["bob@example.org"], h.people.byEmail["gone@example.org"]
	if gone == (uuid.UUID{}) || !h.people.disabled[gone] || h.people.disabled[alice] {
		t.Errorf("the deactivated person: %v, disabled %v", gone, h.people.disabled)
	}
	texts := h.texts(alice)
	mention := "Hi <@" + bob.String() + ">, <@" + gone.String() + ">. <@"
	var mentions string
	for text := range texts {
		if strings.HasPrefix(text, mention) {
			mentions = text
		}
	}
	if !strings.HasSuffix(mentions, ">; @nobody @devs <@channel> a@b.org `@bob`") {
		t.Errorf("the mentions became %q", mentions)
	}
	for text, shape := range map[string][2]int{
		"Old news": {0, 1}, "Bye": {0, 0}, "Note to self": {0, 0}, "Still here": {0, 0}, "Odd": {0, 0},
		"Build\n**[main #7](<https://ci.example.org/7>)**\npassed\n**Took**: 42": {0, 0},
	} {
		if got, ok := texts[text]; !ok || got != shape {
			t.Errorf("%q: %v %v, want %v", text, got, ok, shape)
		}
	}
	checkArranged(t, h, alice)
	again := h.run(export11Zip(t, true), "acme", "ci")
	if again.Counts != (imports.Counts{Skipped: 2, UnresolvedMentions: 2}) {
		t.Errorf("a second run made %+v", again.Counts)
	}
}

// A run again brings what an earlier one missed, such as the files of an
// archive that lacked them, and adds each once.
func TestARunAgainAddsTheMissingFilesOnce(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	first := h.run(export11Zip(t, false), "acme", "ci")
	if first.Counts.Messages != 8 || first.Counts.Files != 0 || !slices.Contains(first.Problems, imports.Problem{Line: 9, Reason: imports.SkipMissingFile}) {
		t.Fatalf("the first run: %+v %v", first.Counts, first.Problems)
	}
	second := h.run(export11Zip(t, true), "acme", "ci")
	if second.Counts != (imports.Counts{Files: 1, Skipped: 2, UnresolvedMentions: 2}) {
		t.Errorf("the second run: %+v", second.Counts)
	}
	third := h.run(export11Zip(t, true), "acme", "ci")
	if third.Counts.Files != 0 || third.Counts.Messages != 0 {
		t.Errorf("the third run: %+v", third.Counts)
	}
	if got := h.texts(h.people.byEmail["alice@example.org"])["Old news"]; got != [2]int{0, 1} {
		t.Errorf("old news: %v", got)
	}
}

// checkArranged checks what alice had arranged: town-square and her
// conversation with the deactivated person among her favorites, and the
// thread she followed read to its end.
func checkArranged(t *testing.T, h *harness, alice uuid.UUID) {
	t.Helper()
	sb, err := h.chatStore.Sidebar(t.Context(), alice)
	if err != nil {
		t.Fatal(err)
	}
	if favorites := sb.Sections[0].ChannelIDs; len(favorites) != 2 {
		t.Errorf("her favorites: %+v", sb.Sections)
	}
	channels, err := h.parts.MyChannels(h.as(alice), uuid.UUID{}, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range channels.Items {
		page, err := h.parts.Messages(h.as(alice), c.ID, uuid.UUID{}, 50)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range page.Items {
			if m.Markdown != "Odd" {
				continue
			}
			read, ok := h.chatStore.ThreadReadPosition(m.ID, alice)
			if !ok || read == m.ID || read == (uuid.UUID{}) {
				t.Errorf("her thread read to %v (%v)", read, ok)
			}
		}
	}
}

// A message retention deleted since an import made it stays gone when the
// import runs again; the run says so.
func TestARunAgainBringsNoDeletedMessageBack(t *testing.T) {
	h := newHarness(t, imports.DefaultSettings)
	h.run(export11Zip(t, true), "acme", "ci")
	alice := h.people.byEmail["alice@example.org"]
	var odd uuid.UUID
	channels, err := h.parts.MyChannels(h.as(alice), uuid.UUID{}, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range channels.Items {
		page, _ := h.parts.Messages(h.as(alice), c.ID, uuid.UUID{}, 50)
		for _, m := range page.Items {
			if m.Markdown == "Odd" {
				odd = m.ID
			}
		}
	}
	if _, err := h.chatStore.DeleteThreads(t.Context(), []uuid.UUID{odd}, h.now); err != nil || odd == (uuid.UUID{}) {
		t.Fatalf("delete %v: %v", odd, err)
	}
	again := h.run(export11Zip(t, true), "acme", "ci")
	if again.Counts.Messages != 0 || !slices.Contains(again.Problems, imports.Problem{Line: 16, Reason: imports.SkipDeletedSince}) {
		t.Errorf("the run again: %+v %v", again.Counts, again.Problems)
	}
	if _, ok := h.texts(alice)["Odd"]; ok {
		t.Error("the deleted message came back")
	}
}
