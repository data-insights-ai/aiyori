// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"regexp"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func personNamed(name string) identity.Person {
	return identity.Person{ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: name}
}

// A ref depends on the conversation and the account only: the same in
// every call whoever else is in the directory, so the cached prefix and
// the summary keep naming the same person; another conversation names
// the account otherwise.
func TestARefStaysTheSameInItsConversation(t *testing.T) {
	channel, other := uuid.NewV7(), uuid.NewV7()
	susan, sam := personNamed("Susan"), personNamed("Sam")
	one := RosterOf([]identity.Person{susan}, channel)
	two := RosterOf([]identity.Person{sam, personNamed("Susan"), susan}, channel)
	if one.Ref(susan.ID) != two.Ref(susan.ID) || !regexp.MustCompile(`^p-[0-9a-f]{10}$`).MatchString(one.Ref(susan.ID)) {
		t.Errorf("refs %q and %q", one.Ref(susan.ID), two.Ref(susan.ID))
	}
	if RosterOf([]identity.Person{susan}, other).Ref(susan.ID) == one.Ref(susan.ID) {
		t.Error("two conversations name the account alike")
	}
	if id, ok := two.Account(two.Ref(sam.ID)); !ok || id != sam.ID {
		t.Errorf("ref %s names %v", two.Ref(sam.ID), id)
	}
	if got := two.Render("ask <@" + sam.ID.String() + "> and <@channel>"); got != "ask <@"+two.Ref(sam.ID)+"> and <@channel>" {
		t.Errorf("rendered %q", got)
	}
	// A token in code mentions nobody and stays as written.
	if code := "`<@" + sam.ID.String() + ">`"; two.Render(code) != code {
		t.Errorf("a mention in code rendered %q", two.Render(code))
	}
	if got := two.Ref(uuid.NewV7()); got != UnknownAuthor {
		t.Errorf("an account outside the directory is %q", got)
	}
}

// No account that leaves the directory, disabled or erased, changes a
// ref the conversation uses, nor one that joins: each ref is the
// account's own.
func TestARefStaysWhenOthersComeAndGo(t *testing.T) {
	channel := uuid.NewV7()
	people := make([]identity.Person, 0, 1000)
	for range 1000 {
		people = append(people, personNamed("Susan"))
	}
	all := RosterOf(people, channel)
	half := RosterOf(people[500:], channel) // the older half disabled
	for _, p := range people[500:] {
		if all.Ref(p.ID) != half.Ref(p.ID) {
			t.Fatalf("%s was %s, %s once older accounts left", p.ID, all.Ref(p.ID), half.Ref(p.ID))
		}
	}
}

// Should two accounts ever have the same ref, it fails safe: it names
// neither as an owner, and the people part lists both.
func TestASharedRefNamesNobodyForSure(t *testing.T) {
	susan, bob := personNamed("Susan"), personNamed("Bob")
	r := RosterOf([]identity.Person{susan, bob}, uuid.NewV7())
	r.refs[bob.ID] = r.refs[susan.ID]
	r.byRef = refIndex(r.refs)
	if _, ok := r.Account(r.refs[susan.ID]); ok {
		t.Error("a shared ref names an account")
	}
	if list, _ := r.Listing(nil, []Message{{Text: `{"author":"` + r.refs[susan.ID] + `"}`}}, 1000); len(list) != 2 {
		t.Errorf("listed %+v", list)
	}
}

// A plain name counts only written with a capital, a possessive left off,
// and only as someone's whole first name: "will" and "Bericht" name nobody.
func TestOnlyCapitalizedFirstNamesAreNamesakes(t *testing.T) {
	will, bert := personNamed("Will Smith"), personNamed("Bert")
	r := RosterOf([]identity.Person{will, bert}, uuid.NewV7())
	got := r.namesakes(`{"text":"we will read Will's plan, Will’s too, and the Bericht"}`)
	if len(got) != 2 || got[0] != will.ID || got[1] != will.ID {
		t.Errorf("namesakes %v", got)
	}
}

// A name counts at the start of a line too: the text is JSON, whose line
// break is the letters of an escape.
func TestANameAtTheStartOfALineIsANamesake(t *testing.T) {
	ann, bo := personNamed("Ann Lee"), personNamed("Bo Ray")
	r := RosterOf([]identity.Person{ann, bo}, uuid.NewV7())
	got := r.namesakes(Part("Rules:\nAnn: invoices\r\n\tBo: faults").Text)
	if len(got) != 2 || got[0] != ann.ID || got[1] != bo.ID {
		t.Errorf("namesakes %v", got)
	}
}

// Beside a guest the roster is the conversation's members: a name in it
// lists no namesake from elsewhere in the directory (docs/explanation/guests.md).
func TestARosterBesideAGuestNamesOnlyMembers(t *testing.T) {
	channel := uuid.NewV7()
	ada, bob, gus := personNamed("Ada Admin"), personNamed("Bob Finance"), personNamed("Gus Guest")
	gus.Role = identity.RoleGuest
	members := []chat.Member{{UserID: ada.ID}, {UserID: gus.ID}}
	ask := []Message{{Text: "is Bob or Ada here?"}}
	listed := func(r Roster) []string {
		list, _ := r.Listing(nil, ask, 1000)
		var out []string
		for _, l := range list {
			out = append(out, l.Name)
		}
		return out
	}
	everyone := []identity.Person{ada, bob, gus}
	if got := listed(RosterOf(everyone, channel).WithMembers(members)); len(got) != 1 || got[0] != "Ada Admin" {
		t.Errorf("beside a guest: %v", got)
	}
	if !RosterOf(everyone, channel).WithMembers(members).Guests() || RosterOf(everyone, channel).WithMembers(members[:1]).Guests() {
		t.Error("the roster does not tell whether a guest is a member")
	}
	if r := RosterOf(everyone, channel).WithMembers(members); r.Ref(bob.ID) != UnknownAuthor {
		t.Errorf("bob has the ref %s beside a guest", r.Ref(bob.ID))
	}
	if got := listed(RosterOf(everyone, channel).WithMembers(members[:1])); len(got) != 2 {
		t.Errorf("without a guest: %v", got)
	}
}

// An answer mentions members of the conversation by the ref the model
// wrote, and nobody else: anyone outside it and anyone past the cap by
// name, a ref of nobody as written, groups and the whole channel as text;
// code stays as written, and so does every mention when the asker may not
// notify.
func TestAnAnswerMentionsMembersByRefOnly(t *testing.T) {
	channel := uuid.NewV7()
	bob, out, bot := personNamed("Bob"), personNamed("Olga"), identity.Person{ID: uuid.NewV7(), Kind: identity.KindAssistant, DisplayName: "Helper"}
	r := RosterOf([]identity.Person{bob, out, bot}, channel).WithMembers([]chat.Member{{UserID: bob.ID}, {UserID: bot.ID}})
	ref := func(p identity.Person) string { return "<@" + r.Ref(p.ID) + ">" }
	group := "<@group:" + uuid.NewV7().String() + ">"
	text := ref(bob) + " and " + ref(out) + ", " + ref(bot) + ", <@p-0000000000>, <@channel>, <@here>, " + group + " and `" + ref(bob) + "`; again " + ref(bob)
	want := "<@" + bob.ID.String() + "> and Olga, Helper, <@p-0000000000>, @channel, @here, \\" + group +
		" and `" + ref(bob) + "`; again <@" + bob.ID.String() + ">"
	if got := r.Mentions(text, true); got != want {
		t.Errorf("mentions\n%q, want\n%q", got, want)
	}
	if got := r.Mentions(ref(bob)+" <@"+bob.ID.String()+">", false); got != "Bob Bob" {
		t.Errorf("an asker who may not notify: %q", got)
	}
	// An id the model copied counts as its ref; one of nobody mentions nobody.
	nobody := "<@" + uuid.NewV7().String() + ">"
	if got := r.Mentions("<@"+bob.ID.String()+"> "+nobody, true); got != "<@"+bob.ID.String()+"> \\"+nobody {
		t.Errorf("ids: %q", got)
	}
}

// One answer mentions at most mentions.MaxAnswerMentions people; the
// others are named.
func TestAnAnswerMentionsAFewPeopleAtMost(t *testing.T) {
	channel := uuid.NewV7()
	var people []identity.Person
	var members []chat.Member
	for range mentions.MaxAnswerMentions + 1 {
		p := personNamed("Sam")
		people, members = append(people, p), append(members, chat.Member{UserID: p.ID})
	}
	r := RosterOf(people, channel).WithMembers(members)
	text := ""
	for _, p := range people {
		text += "<@" + r.Ref(p.ID) + "> "
	}
	said := mentions.Parse(r.Mentions(text, true))
	if len(said.People) != mentions.MaxAnswerMentions || !strings.HasSuffix(r.Mentions(text, true), "Sam ") {
		t.Errorf("mentions %d people of %d: %q", len(said.People), len(people), r.Mentions(text, true))
	}
}

// A name that completes a token the model began mentions nobody: the
// whole text then mentions nobody.
func TestANameCompletesNoToken(t *testing.T) {
	channel := uuid.NewV7()
	odd, bob := personNamed("here>"), personNamed("Bob")
	r := RosterOf([]identity.Person{odd, bob}, channel).WithMembers([]chat.Member{{UserID: bob.ID}})
	got := r.Mentions("<@<@"+r.Ref(odd.ID)+"> <@"+r.Ref(bob.ID)+">", true)
	if said := mentions.Parse(got); said.Broadcast != "" || len(said.People) != 0 {
		t.Errorf("%q mentions %+v", got, said)
	}
}

// A token in code that the text chat keeps no longer holds as code, here
// an indented block that trimming ends, mentions nobody.
func TestTrimmingTurnsNoCodeIntoAMention(t *testing.T) {
	olga := personNamed("Olga")
	r := RosterOf([]identity.Person{olga}, uuid.NewV7()).WithMembers(nil)
	if got := chat.AnswerText(r.Mentions("    <@"+olga.ID.String()+">", true)); len(mentions.Parse(got).People) != 0 {
		t.Errorf("%q mentions olga", got)
	}
}
