// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Roster is the directory as one conversation names it to the model:
// each account by a short ref, which tells two people of the same name
// apart. A ref is derived from the conversation and the account alone,
// never from who else is in the directory, so no account that joins,
// is disabled or erased ever changes another's ref, and the cached
// prefix and the stored summary keep meaning the same person.
type Roster struct {
	People map[uuid.UUID]identity.Person
	refs   map[uuid.UUID]string
	// byRef are the accounts by ref: one, but two should their refs ever
	// be equal, and then the ref names nobody for sure (account).
	byRef map[string][]uuid.UUID
	// named are the accounts by the first word of their display name,
	// lower case: who a plain name in a text may mean.
	named map[string][]uuid.UUID
	// members are the conversation's members, listed before other
	// namesakes (WithMembers).
	members map[uuid.UUID]bool
	// guests says a guest is among them (docs/explanation/guests.md).
	guests bool
}

// UnknownAuthor names an account the directory does not hold (a disabled
// or deleted one).
const UnknownAuthor = "unknown"

// refHex is how many hex digits of the account's digest a ref takes:
// 40 bits, so two equal refs among ten thousand accounts are a chance of
// about 1 in 20,000, and fail safe when they happen (byRef).
const refHex = 10

// RosterOf is the directory as the conversation of channelID names it.
func RosterOf(directory []identity.Person, channelID uuid.UUID) Roster {
	r := Roster{
		People: make(map[uuid.UUID]identity.Person, len(directory)), refs: make(map[uuid.UUID]string, len(directory)),
		byRef: make(map[string][]uuid.UUID, len(directory)), named: map[string][]uuid.UUID{},
	}
	for _, p := range directory {
		r.People[p.ID] = p
		r.refs[p.ID] = RefOf(channelID, p.ID)
		if first := firstName(p.DisplayName); first != "" {
			r.named[first] = append(r.named[first], p.ID)
		}
	}
	r.byRef = refIndex(r.refs)
	return r
}

// RefOf is the ref of account id in the conversation of channelID.
func RefOf(channelID, id uuid.UUID) string {
	sum := sha256.Sum256(append(channelID[:], id[:]...))
	return "p-" + hex.EncodeToString(sum[:])[:refHex]
}

// refIndex is refs by ref.
func refIndex(refs map[uuid.UUID]string) map[string][]uuid.UUID {
	out := make(map[string][]uuid.UUID, len(refs))
	for id, ref := range refs {
		out[ref] = append(out[ref], id)
	}
	return out
}

// WithMembers is r with the conversation's members. With a guest among
// them (docs/explanation/guests.md) it holds the members alone: an answer there names
// nobody the guest does not share the conversation with.
func (r Roster) WithMembers(members []chat.Member) Roster {
	r.members = make(map[uuid.UUID]bool, len(members))
	guest := false
	for _, m := range members {
		r.members[m.UserID] = true
		guest = guest || r.People[m.UserID].Role == identity.RoleGuest
	}
	r.guests = guest
	if !guest {
		return r
	}
	for id := range r.People {
		if !r.members[id] {
			delete(r.People, id)
			delete(r.refs, id)
		}
	}
	for first, ids := range r.named {
		r.named[first] = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return !r.members[id] })
	}
	r.byRef = refIndex(r.refs)
	return r
}

// Guests reports whether a guest is among the conversation's members
// (docs/explanation/guests.md): the run then reaches nothing of the organization the guest
// could not read, such as the organization's connections.
func (r Roster) Guests() bool { return r.guests }

// firstName is the first word of a display name, lower case.
func firstName(name string) string {
	if f := strings.FieldsFunc(name, notNamePart); len(f) > 0 {
		return strings.ToLower(f[0])
	}
	return ""
}

func notNamePart(r rune) bool { return !unicode.IsLetter(r) && r != '\'' && r != '-' }

// Ref is the account's ref, or UnknownAuthor.
func (r Roster) Ref(id uuid.UUID) string {
	return cmp.Or(r.refs[id], UnknownAuthor)
}

// Account is the id a ref, or an id itself, names, whether or not the
// directory holds it; a ref two accounts share names none.
func (r Roster) Account(raw string) (uuid.UUID, bool) {
	raw = strings.TrimSpace(raw)
	if ids, ok := r.byRef[strings.ToLower(raw)]; ok {
		return ids[0], len(ids) == 1
	}
	id, err := uuid.Parse(raw)
	return id, err == nil
}

// IsPerson reports whether id is an account of the directory of kind
// person, never an assistant or a service account.
func (r Roster) IsPerson(id uuid.UUID) bool {
	return r.People[id].Kind == identity.KindPerson
}

// Render is text with each mention of an account by its ref, as the
// message's author is named. Mentions are read as chat reads them
// (mentions.Replace): a token in code stays as written, and so do
// whole-channel and group mentions.
func (r Roster) Render(text string) string {
	return mentions.Replace(text, func(token string) string {
		if id, err := uuid.Parse(token); err == nil {
			return "<@" + r.Ref(id) + ">"
		}
		return "<@" + token + ">"
	})
}

// written is a token as a model may write it: a ref, an account or group
// id, "channel" or "here".
var written = regexp.MustCompile(`<@([^<>\s]{1,64})>`)

// Mentions is text as the model wrote it, as chat stores it: a mention
// of a ref (or an id) of a person who is a member of the conversation is
// their mention, <@id>, for at most mentions.MaxAnswerMentions people; any other
// person's is their name, a whole channel's plain text (@channel, @here)
// and a group's escaped, so an answer notifies no one the model may not
// name and no crowd. notify false (the asker's key may not write in
// chat) mentions nobody. Code stays as written (mentions.ReplaceMatches).
// Text that, as chat keeps it, still names more after that, such as
// tokens a name completes or a code block trimming ends, is made literal:
// it mentions nobody (mentions.Settled).
func (r Roster) Mentions(text string, notify bool) string {
	var named []uuid.UUID
	out := mentions.ReplaceMatches(text, written, func(token string) string {
		switch token {
		case string(chat.BroadcastChannel), string(chat.BroadcastHere):
			return "@" + token
		}
		if strings.HasPrefix(token, "group:") {
			return mentions.Escape("<@" + token + ">")
		}
		id, ok := r.Account(token)
		switch {
		case !ok || r.People[id].DisplayName == "":
			return mentions.Escape("<@" + token + ">")
		case notify && r.members[id] && r.IsPerson(id) && (slices.Contains(named, id) || len(named) < mentions.MaxAnswerMentions):
			if !slices.Contains(named, id) {
				named = append(named, id)
			}
			return "<@" + id.String() + ">"
		}
		return mentions.Escape(r.People[id].DisplayName)
	})
	return mentions.Settled(out, func(said mentions.Set) bool {
		return said.Broadcast == "" && len(said.Groups) == 0 && !slices.ContainsFunc(said.People, func(id uuid.UUID) bool { return !slices.Contains(named, id) })
	})
}

// Named is text the model wrote with each ref, as a mention or alone, as
// that account's name: for a text its reader sends as their own (a
// revision), where a ref means nothing and mentions nobody.
func (r Roster) Named(text string) string {
	name := func(ref, unknown string) string {
		if ids := r.byRef[ref]; len(ids) == 1 && r.People[ids[0]].DisplayName != "" {
			return mentions.Escape(r.People[ids[0]].DisplayName)
		}
		return unknown
	}
	out := mentions.ReplaceMatches(text, written, func(token string) string { return name(token, "<@"+token+">") })
	return refToken.ReplaceAllStringFunc(out, func(ref string) string { return name(ref, ref) })
}

// refToken is a ref in a text of the call.
var refToken = regexp.MustCompile(`\bp-[0-9a-f]{10}\b`)

// The people part lists at most maxListed accounts, and of one plain name
// at most maxNamesakes: a name that common is no lead to anybody, and the
// prompt calls a plain name of no listed person ambiguous too.
const (
	maxListed    = 50
	maxNamesakes = 10
)

// Listed is an account as the people part lists it. LastWrote is when it
// last wrote in the messages sent, zero when it did not.
type Listed struct {
	Ref       string    `json:"ref"`
	Name      string    `json:"name"`
	Title     string    `json:"title,omitzero"`
	Kind      string    `json:"kind"`
	LastWrote time.Time `json:"lastWrote,omitzero"`
}

// PeopleOf is the part that lists the people the call's parts name, at
// most within tokens (listing). It changes with every new author, so it
// goes after the newest message, outside the cached prefix; none when
// nobody is named.
func (r Roster) PeopleOf(turns []Line, parts []Message, within int) []Message {
	list, _ := r.Listing(turns, parts, within)
	if len(list) == 0 {
		return nil
	}
	return []Message{Part(map[string][]Listed{"people": list})}
}

// PeopleTokens is what the people part of turns and parts costs, at most
// within: what a call reserves for it before it bounds its turns, and
// then gives PeopleOf as its bound.
func (r Roster) PeopleTokens(turns []Line, parts []Message, within int) int {
	_, used := r.Listing(turns, parts, within)
	return used
}

// Listing is who parts name, by name, each with when they last wrote in
// turns: every account a ref in them names, then of each capitalized word
// that is someone's first name the namesakes who wrote or are members,
// then the other namesakes, at most maxListed of them and within tokens.
func (r Roster) Listing(turns []Line, parts []Message, within int) ([]Listed, int) {
	last := map[string]time.Time{}
	for _, t := range turns {
		if t.At.After(last[t.Author]) {
			last[t.Author] = t.At
		}
	}
	var named, near, far []uuid.UUID
	seen := map[uuid.UUID]bool{}
	add := func(to *[]uuid.UUID, id uuid.UUID) {
		if !seen[id] {
			seen[id] = true
			*to = append(*to, id)
		}
	}
	for _, p := range parts {
		for _, ref := range refToken.FindAllString(p.Text, -1) {
			for _, id := range r.byRef[ref] {
				add(&named, id)
			}
		}
	}
	for _, p := range parts {
		for _, id := range r.namesakes(p.Text) {
			if r.members[id] || !last[r.refs[id]].IsZero() {
				add(&near, id)
			} else {
				add(&far, id)
			}
		}
	}
	return r.listed(slices.Concat(named, near, far), last, within)
}

// escaped parts the words of a text sent as JSON (Part) where it writes a
// line break or a tab as an escape, whose letter is no part of the word.
var escaped = strings.NewReplacer(`\\`, " ", `\n`, " ", `\r`, " ", `\t`, " ")

// namesakes are the accounts whose first name is a word of text, as Part
// writes it, with a capital, a possessive 's left off.
func (r Roster) namesakes(text string) []uuid.UUID {
	var out []uuid.UUID
	for _, word := range strings.FieldsFunc(escaped.Replace(text), notNamePart) {
		if first, _ := utf8.DecodeRuneInString(word); !unicode.IsUpper(first) {
			continue
		}
		word = strings.TrimSuffix(word, "'s")
		if same := r.named[strings.ToLower(word)]; len(same) <= maxNamesakes {
			out = append(out, same...)
		}
	}
	return out
}

// listed is ids as the part lists them, in their order up to maxListed
// and within tokens, then by name, with the tokens it costs; nothing
// costs nothing.
func (r Roster) listed(ids []uuid.UUID, last map[string]time.Time, within int) ([]Listed, int) {
	out := make([]Listed, 0, min(len(ids), maxListed))
	used := FrameTokens
	for _, id := range ids[:min(len(ids), maxListed)] {
		p := r.People[id]
		l := Listed{Ref: r.refs[id], Name: p.DisplayName, Title: p.Title, Kind: string(p.Kind), LastWrote: last[r.refs[id]]}
		cost := Estimated(Part(l).Text) + 1
		if used+cost > within {
			break
		}
		used += cost
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b Listed) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Ref, b.Ref)) })
	if len(out) == 0 {
		return nil, 0
	}
	return out, used
}

// PeopleRules say in every system prompt how the data names people.
const PeopleRules = `People are named by ref, such as "p-3fa29c1b4e": ` +
	`"author" is the ref of who wrote a message, "<@p-3fa29c1b4e>" in a text mentions that person, ` +
	`and an owner in "record" is a ref. ` +
	`"people" lists each person the data names, by "ref", with "name", "title", "kind" and, ` +
	`when they wrote in these messages, "lastWrote". ` +
	`Two people may have the same name; a ref always means one of them.`

// NamesakeRules say what a model that writes for people does with a
// plain name, which no ref backs.
const NamesakeRules = `A plain name in a text (not a ref or a mention) ` +
	`that more than one person in "people" has, or nobody there, is ambiguous: never guess who it means. ` +
	`Take it as one person only when the conversation makes it clear, such as a mention of them just before, ` +
	`or "Susan, can you …" answered by exactly one of them. ` +
	`Otherwise ask which one is meant, telling them apart by their titles (or refs when the titles do not), ` +
	`and propose an action item for that name without an owner, so a person sets it. ` +
	`In what you write, name people by their names, never by a bare ref: ` +
	`a ref means nothing to the people who read it.`

// MentionRules say how a model that writes into the conversation mentions
// someone; Roster.Mentions turns its <@ref> into the person's mention.
const MentionRules = `To mention a member of this conversation, which notifies them, ` +
	`write "<@ref>" with their ref, such as "<@p-3fa29c1b4e>"; the chat shows their name. ` +
	`Mention someone only when they should read or act on your answer, ` +
	`and only with a ref you are sure of (never for an ambiguous name). ` +
	`Anyone else, a group or the whole channel you cannot mention: such a mention shows as plain text.`

// Member reports whether id is a member of the conversation (WithMembers).
func (r Roster) Member(id uuid.UUID) bool { return r.members[id] }
