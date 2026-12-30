// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// Conversation is a conversation's record in channel.json.
type Conversation struct {
	ID          uuid.UUID      `json:"id"`
	Kind        string         `json:"kind"`
	Name        string         `json:"name,omitempty"`
	Topic       string         `json:"topic,omitempty"`
	Description string         `json:"description,omitempty"`
	Encrypted   bool           `json:"encrypted,omitzero"`
	Members     []Member       `json:"members"`
	History     []MemberChange `json:"memberHistory"`
}

// Member is one member as the conversation has them now.
type Member struct {
	UserID   uuid.UUID `json:"userId"`
	Role     string    `json:"role"`
	JoinedAt time.Time `json:"joinedAt"`
}

// Message is one held message in messages-NNNNN.jsonl: every version, its
// deletion, priority, acknowledgements, reactions and files, the name and
// emoji a webhook posted it under, its cards and the command it comes
// from; a system message its
// record (docs/explanation/system-messages.md) and no version. An encrypted
// conversation's versions are its ciphertext
// (docs/adr/0006-end-to-end-encryption.md).
type Message struct {
	ID           uuid.UUID         `json:"id"`
	ChannelID    uuid.UUID         `json:"channelId"`
	ThreadRootID uuid.UUID         `json:"threadRootId,omitzero"`
	AuthorID     uuid.UUID         `json:"authorId"`
	CreatedAt    time.Time         `json:"createdAt"`
	Imported     bool              `json:"imported,omitzero"`
	Encrypted    bool              `json:"encrypted,omitzero"`
	Versions     []Version         `json:"versions"`
	System       *chat.System      `json:"system,omitempty"`
	Persona      *chat.Persona     `json:"persona,omitempty"`
	Cards        []rich.Card       `json:"cards,omitempty"`
	Command      *chat.Command     `json:"command,omitempty"`
	Deleted      *Deletion         `json:"deleted,omitempty"`
	Priority     *Priority         `json:"priority,omitempty"`
	Acknowledged []Acknowledgement `json:"acknowledgements,omitempty"`
	Reactions    []Reaction        `json:"reactions,omitempty"`
	Answers      []Answer          `json:"answers,omitempty"`
	// AnonymousPoll is set on an anonymous poll, which has no answers.
	AnonymousPoll *AnonymousPoll `json:"anonymousPoll,omitempty"`
	// Ballots are a sealed poll's ballots.
	Ballots     []Ballot     `json:"ballots,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

// AnonymousPoll is what a hold keeps of an anonymous poll (docs/explanation/documents-and-polls.md): the
// counts its readers see, by option value (absent until three voted),
// and who voted, without times; never who chose what.
type AnonymousPoll struct {
	Counts map[string]int `json:"counts,omitempty"`
	Voters []uuid.UUID    `json:"voters"`
	// Ballots are the ciphertexts of one in an encrypted channel, which
	// name no voter; there Voters took a ballot token.
	Ballots []string `json:"ballots,omitempty"`
}

// Version is one version of a message's text, the first as written.
type Version struct {
	Number    int       `json:"number"`
	Markdown  string    `json:"markdown"`
	CreatedAt time.Time `json:"createdAt"`
}

// Deletion is who deleted a message for everyone, and when.
type Deletion struct {
	By uuid.UUID `json:"by"`
	At time.Time `json:"at"`
}

// Priority is a thread's first message's level (important or urgent;
// empty for standard) and whether it asked its readers to acknowledge it.
type Priority struct {
	Level      string `json:"level,omitempty"`
	RequestAck bool   `json:"requestAck,omitzero"`
}

// Acknowledgement is who acknowledged a message, and when.
type Acknowledgement struct {
	UserID uuid.UUID `json:"userId"`
	At     time.Time `json:"at"`
	// WithdrawnAt is when it was taken back while a hold kept the message.
	WithdrawnAt time.Time `json:"withdrawnAt,omitzero"`
}

// Reaction is one person's reaction.
type Reaction struct {
	Emoji     string    `json:"emoji"`
	UserID    uuid.UUID `json:"userId"`
	CreatedAt time.Time `json:"createdAt"`
	// WithdrawnAt is when it was taken back while a hold kept the message.
	WithdrawnAt time.Time `json:"withdrawnAt,omitzero"`
}

// Answer is one person's answer to a message's buttons or form.
type Answer struct {
	UserID     uuid.UUID                  `json:"userId"`
	Action     string                     `json:"action"`
	Values     map[string]rich.FieldValue `json:"values,omitempty"`
	AnsweredAt time.Time                  `json:"answeredAt"`
	// ReplacedAt is when a later vote on the poll replaced it; the hold
	// keeps every vote of the sequence, the chat only the current one.
	ReplacedAt time.Time `json:"replacedAt,omitzero"`
	// Kept marks an answer that left the chat, with its deleted message or
	// its erased author, and only the hold keeps.
	Kept bool `json:"kept,omitzero"`
}

// Ballot is a ballot on a sealed poll of an encrypted conversation
// (docs/explanation/documents-and-polls.md, "Polls, sealed") as its voter's
// device sealed it: who voted and
// when, the choice only in the ciphertext.
type Ballot struct {
	UserID     uuid.UUID `json:"userId"`
	Ciphertext string    `json:"ciphertext"`
	CastAt     time.Time `json:"castAt"`
	// ReplacedAt is when a later ballot replaced it; Kept marks a ballot
	// that left the chat and only the hold keeps, as an Answer's.
	ReplacedAt time.Time `json:"replacedAt,omitzero"`
	Kept       bool      `json:"kept,omitzero"`
}

// Attachment is one file of a message; Path is where the export holds it.
// State and Scan are what the malware scanner made of it (api
// AttachmentState and AttachmentScan); a blocked file's bytes are kept as
// evidence under quarantine/ (quarantinePath), with Threat the scanner's
// name for what it found.
type Attachment struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	ContentType string    `json:"contentType"`
	Size        int64     `json:"size"`
	UploaderID  uuid.UUID `json:"uploaderId"`
	Path        string    `json:"path"`
	State       string    `json:"state"`
	Scan        string    `json:"scan,omitempty"`
	Threat      string    `json:"threat,omitempty"`
}

// part is up to EventsPerFile events of one conversation.
type part struct {
	conv     chat.Channel
	members  []chat.Member
	history  []MemberChange
	n        int
	messages []records.HeldMessage
	// split says that the part was full, so another may follow.
	split bool
}

// conversation writes the part of a conversation at names and moves at on:
// before the first its channel.json and what modules keep of it, a part at
// a time, with each its messages, their files and its RSMF file.
func (x *writer) conversation(id uuid.UUID, at *position) error {
	c, members, err := x.src.Conversation(x.ctx, id)
	if err != nil {
		return err
	}
	p := part{conv: c, members: members, n: at.Part}
	if p.n == 0 {
		if p.history, err = x.src.MemberHistory(x.ctx, id); err != nil {
			return err
		}
		if more, err := x.beside(p, at); err != nil || more {
			return err
		}
	}
	if err := x.fill(&p, at.After); err != nil {
		return err
	}
	if len(p.messages) > 0 || p.n == 0 {
		if err := x.part(p); err != nil {
			return err
		}
	}
	if p.split {
		at.Part, at.After = p.n+1, p.messages[len(p.messages)-1].ID
	} else {
		*at = position{Listed: true, Conversation: at.Conversation + 1}
	}
	return nil
}

// fill reads the part's messages, from after on until the part is full.
func (x *writer) fill(p *part, after uuid.UUID) error {
	var size int64
	for m, err := range x.src.Messages(x.ctx, x.head.Request.Hold.Rule(), p.conv.ID, after) {
		if err != nil {
			return err
		}
		p.messages = append(p.messages, m)
		for _, a := range m.Attachments {
			size += a.Size
		}
		if len(p.messages)+len(p.history) >= EventsPerFile || size >= partBytes {
			p.split = true
			return nil
		}
	}
	return nil
}

// part writes one part's messages, their files and its RSMF file.
func (x *writer) part(p part) error {
	if err := x.known(p.people()); err != nil {
		return err
	}
	if err := x.entry(fmt.Sprintf("conversations/%s/messages-%05d.jsonl", p.conv.ID, p.n), p.writeMessages); err != nil {
		return err
	}
	for _, m := range p.messages {
		x.head.Summary.Messages++
		for _, a := range m.Attachments {
			if err := x.file(a); err != nil {
				return err
			}
		}
	}
	return x.entry(fmt.Sprintf("rsmf/%s-%05d.eml", p.conv.ID, p.n), func(w io.Writer) error { return x.rsmf(w, p) })
}

// people are the accounts the part names: members, authors, reactors,
// acknowledgers, who answered, deleters and who joined or left.
func (p part) people() []uuid.UUID {
	ids := memberIDs(p.members)
	for _, m := range p.messages {
		ids = append(ids, m.AuthorID)
		for _, r := range m.Reactions {
			ids = append(ids, r.UserID)
		}
		for _, a := range m.Acknowledgements {
			ids = append(ids, a.UserID)
		}
		for _, a := range m.Answers {
			ids = append(ids, a.UserID)
		}
		if m.Anonymous != nil {
			ids = append(ids, m.Anonymous.Voters...)
		}
		for _, b := range m.Ballots {
			ids = append(ids, b.UserID)
		}
		if m.Deletion != nil {
			ids = append(ids, m.Deletion.By)
		}
	}
	for _, h := range p.history {
		ids = append(ids, h.UserID)
	}
	return ids
}

// writeMessages writes the part's messages as JSON Lines.
func (p part) writeMessages(w io.Writer) error {
	for _, m := range p.messages {
		if err := writeLine(w, messageOf(m)); err != nil {
			return err
		}
	}
	return nil
}

// file copies one attachment's bytes as stored: ciphertext for an
// encrypted conversation.
func (x *writer) file(a chat.Attachment) error {
	x.head.Summary.Files++
	if quarantined(a) {
		defer x.quarantine(filePath(a))
	}
	return x.entry(filePath(a), func(w io.Writer) error {
		r, err := x.src.OpenFile(x.ctx, a)
		if err != nil {
			return err
		}
		defer func() { _ = r.Close() }()
		_, err = io.Copy(w, r)
		return err
	})
}

func conversationOf(c chat.Channel, members []chat.Member, history []MemberChange) Conversation {
	out := Conversation{ID: c.ID, Kind: string(c.Kind), Name: c.Name, Topic: c.Topic, Description: c.Description, Encrypted: c.Encrypted,
		Members: make([]Member, len(members)), History: history}
	if out.History == nil {
		out.History = []MemberChange{}
	}
	for i, m := range members {
		out.Members[i] = Member{UserID: m.UserID, Role: string(m.Role), JoinedAt: m.JoinedAt}
	}
	return out
}

func messageOf(m records.HeldMessage) Message {
	out := Message{ID: m.ID, ChannelID: m.ChannelID, ThreadRootID: m.ThreadRootID, AuthorID: m.AuthorID, CreatedAt: m.CreatedAt,
		Imported: m.Imported, Encrypted: m.Encrypted, Versions: make([]Version, len(m.Versions)), System: m.System, Persona: m.Persona,
		Cards: m.Cards, Command: m.Command}
	for i, v := range m.Versions {
		out.Versions[i] = Version{Number: v.Number, Markdown: v.Markdown, CreatedAt: v.CreatedAt}
	}
	if m.Deletion != nil {
		out.Deleted = &Deletion{By: m.Deletion.By, At: m.Deletion.At}
	}
	if m.Priority != (chat.Priority{}) {
		out.Priority = &Priority{Level: string(m.Priority.Level), RequestAck: m.Priority.RequestAck}
	}
	for _, a := range m.Acknowledgements {
		out.Acknowledged = append(out.Acknowledged, Acknowledgement{UserID: a.UserID, At: a.At, WithdrawnAt: a.WithdrawnAt})
	}
	for _, r := range m.Reactions {
		out.Reactions = append(out.Reactions, Reaction{Emoji: r.Emoji, UserID: r.UserID, CreatedAt: r.CreatedAt, WithdrawnAt: r.WithdrawnAt})
	}
	for _, a := range m.Answers {
		out.Answers = append(out.Answers, Answer{
			UserID: a.UserID, Action: a.Action, Values: a.Values, AnsweredAt: a.AnsweredAt, ReplacedAt: a.ReplacedAt, Kept: a.Kept,
		})
	}
	if p := m.Anonymous; p != nil {
		out.AnonymousPoll = &AnonymousPoll{Counts: p.Counts, Voters: p.Voters, Ballots: p.Ballots}
	}
	for _, b := range m.Ballots {
		out.Ballots = append(out.Ballots, Ballot{UserID: b.UserID, Ciphertext: b.Ciphertext, CastAt: b.CastAt, ReplacedAt: b.ReplacedAt, Kept: b.Kept})
	}
	for _, a := range m.Attachments {
		out.Attachments = append(out.Attachments, Attachment{
			ID: a.ID, Name: a.Name, ContentType: a.ContentType, Size: a.Size, UploaderID: a.UploaderID, Path: filePath(a),
			State: string(a.State), Scan: string(a.Scan), Threat: a.Threat,
		})
	}
	return out
}

// filePath is where the export holds a file: under its id, with its name
// made safe for every file system; a blocked one under quarantine/.
func filePath(a chat.Attachment) string {
	if quarantined(a) {
		return path.Join("quarantine", a.ID.String(), quarantineName(a))
	}
	return path.Join("files", a.ID.String(), SafeName(a.Name))
}

// SafeName is a file's name without separators or control characters, at
// most 120 runes; "file" when nothing is left.
func SafeName(name string) string {
	clean := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, path.Base(strings.ReplaceAll(name, "\\", "/")))
	if clean == "." || clean == ".." || strings.Trim(clean, "_. ") == "" {
		return "file"
	}
	if r := []rune(clean); len(r) > 120 {
		clean = string(r[:120])
	}
	return clean
}

func memberIDs(ms []chat.Member) []uuid.UUID {
	ids := make([]uuid.UUID, len(ms))
	for i, m := range ms {
		ids[i] = m.UserID
	}
	return ids
}

func sortedIDs[V any](m map[uuid.UUID]V) []uuid.UUID {
	return slices.SortedFunc(maps.Keys(m), uuid.UUID.Compare)
}
