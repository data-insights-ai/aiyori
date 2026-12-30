// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export_test

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"iter"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
)

var at = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

// source is a held channel with an edited, deleted message with a file
// and a reaction, an urgent priority asking for acknowledgement with one, a reply, and a member who joined and left.
type source struct {
	channel  chat.Channel
	members  []chat.Member
	messages []records.HeldMessage
	files    map[uuid.UUID]string
	people   []export.Person
	history  []export.MemberChange
	kept     []export.KeptFile
}

func (s source) Conversations(context.Context, chat.Hold) ([]uuid.UUID, error) {
	return []uuid.UUID{s.channel.ID}, nil
}

func (s source) Conversation(context.Context, uuid.UUID) (chat.Channel, []chat.Member, error) {
	return s.channel, s.members, nil
}

func (s source) Messages(_ context.Context, _ chat.Hold, _, after uuid.UUID) iter.Seq2[records.HeldMessage, error] {
	return func(yield func(records.HeldMessage, error) bool) {
		for _, m := range s.messages {
			if m.ID.Compare(after) > 0 && !yield(m, nil) {
				return
			}
		}
	}
}

func (s source) OpenFile(_ context.Context, a chat.Attachment) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(s.files[a.ID])), nil
}

func (s source) Kept(context.Context, chat.Hold, uuid.UUID) []export.KeptFile { return s.kept }

// lines are items as a module gives them, behind the one with a cursor.
func lines(items ...module.HeldItem) func(after string) iter.Seq2[module.HeldItem, error] {
	return func(after string) iter.Seq2[module.HeldItem, error] {
		from := 0
		if after != "" {
			from = 1 + slices.IndexFunc(items, func(i module.HeldItem) bool { return i.Cursor == after })
		}
		return func(yield func(module.HeldItem, error) bool) {
			for _, item := range items[from:] {
				if !yield(item, nil) {
					return
				}
			}
		}
	}
}

func (s source) People(_ context.Context, ids []uuid.UUID) ([]export.Person, error) {
	return slices.DeleteFunc(slices.Clone(s.people), func(p export.Person) bool { return !slices.Contains(ids, p.ID) }), nil
}

func (s source) MemberHistory(context.Context, uuid.UUID) ([]export.MemberChange, error) {
	return s.history, nil
}

func newSource() (source, export.Request) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	ch := chat.Channel{ID: uuid.NewV7(), Kind: chat.KindPrivate, Name: "deal"}
	file := chat.Attachment{ID: uuid.NewV7(), ChannelID: ch.ID, UploaderID: ada, Name: "../terms.pdf", ContentType: "application/pdf", Size: 9}
	root := records.HeldMessage{
		ID: uuid.NewV7(), ChannelID: ch.ID, AuthorID: ada, CreatedAt: at,
		Versions: []chat.Version{{Number: 1, Markdown: "first", CreatedAt: at}, {Number: 2, Markdown: "second", CreatedAt: at.Add(time.Minute)}},
		Deletion: &records.Deletion{By: ada, At: at.Add(time.Hour)}, Attachments: []chat.Attachment{file},
		Reactions:        []chat.Reaction{{Emoji: "👍", UserID: bob, CreatedAt: at}},
		Acknowledgements: []chat.Acknowledgement{{UserID: bob, At: at.Add(time.Minute)}},
		Priority:         chat.Priority{Level: chat.PriorityUrgent, RequestAck: true},
	}
	reply := records.HeldMessage{
		ID: uuid.NewV7(), ChannelID: ch.ID, AuthorID: bob, CreatedAt: at.Add(2 * time.Minute), ThreadRootID: root.ID,
		Versions:  []chat.Version{{Number: 1, Markdown: "agreed", CreatedAt: at.Add(2 * time.Minute)}},
		Cards:     []rich.Card{{Title: "Build 42"}},
		Command:   &chat.Command{UserID: ada, Text: "/build 42"},
		Anonymous: &records.AnonymousPoll{Counts: map[string]int{"1": 2}, Voters: []uuid.UUID{ada, bob}, Ballots: []string{"c2VhbGVk"}},
	}
	s := source{
		channel: ch, members: []chat.Member{{ChannelID: ch.ID, UserID: ada, Role: chat.RoleOwner, JoinedAt: at}},
		messages: []records.HeldMessage{root, reply}, files: map[uuid.UUID]string{file.ID: "the terms"},
		people:  []export.Person{{ID: ada, Name: "Ada", Email: "ada@example.com"}, {ID: bob, Name: "Bob", Email: "bob@example.com"}},
		history: []export.MemberChange{{At: at, Added: true, UserID: bob, By: ada}, {At: at.Add(3 * time.Hour), UserID: bob, By: ada}},
	}
	req := export.Request{ExportID: uuid.NewV7(), CreatedAt: at.Add(24 * time.Hour), Hold: export.Hold{
		ID: uuid.NewV7(), Matter: "Acme v. Example", Custodians: []export.Person{s.people[0]}, Channels: []uuid.UUID{ch.ID}, CreatedAt: at,
	}}
	return s, req
}

func write(t *testing.T, s source, req export.Request, signer export.Signer) []byte {
	t.Helper()
	var b bytes.Buffer
	sum, err := export.Write(t.Context(), &b, s, req, signer)
	if err != nil {
		t.Fatal(err)
	}
	if sum != (export.Summary{Messages: len(s.messages), Files: 1, Conversations: 1}) {
		t.Errorf("summary %+v", sum)
	}
	return b.Bytes()
}

// The export holds every message with its versions, deletion, priority,
// acknowledgements, reaction and file, and verifies against its signed manifest.
func TestAnExportVerifiesAgainstItsSignedManifest(t *testing.T) {
	s, req := newSource()
	signer := export.NewSigner("integration secret")
	body := write(t, s, req, signer)
	m, err := export.Verify(bytes.NewReader(body), int64(len(body)), signer.Public())
	if err != nil {
		t.Fatal(err)
	}
	if m.KeyID != signer.KeyID() || m.HoldID != req.Hold.ID || len(m.Files) != 6 {
		t.Fatalf("manifest %+v", m)
	}
	zr := mustZip(t, body)
	lines := readLines(t, zr, "conversations/"+s.channel.ID.String()+"/messages-00000.jsonl")
	var first export.Message
	if err := json.Unmarshal(lines[0], &first); err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || first.Deleted == nil || len(first.Versions) != 2 || len(first.Reactions) != 1 ||
		first.Attachments[0].Path != "files/"+first.Attachments[0].ID.String()+"/terms.pdf" {
		t.Fatalf("messages %s", lines)
	}
	if first.Priority == nil || first.Priority.Level != "urgent" || !first.Priority.RequestAck ||
		len(first.Acknowledged) != 1 || !first.Acknowledged[0].At.Equal(at.Add(time.Minute)) {
		t.Errorf("priority %+v, acknowledgements %+v", first.Priority, first.Acknowledged)
	}
	var reply export.Message
	if err := json.Unmarshal(lines[1], &reply); err != nil || reply.Priority != nil {
		t.Errorf("a reply has no priority: %s", lines[1])
	}
	// An anonymous poll: its counts and who voted, no answer, no time.
	if p := reply.AnonymousPoll; p == nil || p.Counts["1"] != 2 || len(p.Voters) != 2 || len(p.Ballots) != 1 || len(reply.Answers) != 0 {
		t.Errorf("the anonymous poll: %s", lines[1])
	}
	if got := readFile(t, zr, first.Attachments[0].Path); got != "the terms" {
		t.Errorf("file %q", got)
	}
	if other := export.NewSigner("another secret"); verify(body, other) == nil {
		t.Error("another key verifies the export")
	}
}

// What the modules keep of a conversation outside its messages is one file
// beside them, and the people it names are among the export's; a hold of
// a conversation no message is held in, or that is gone, has it too. A
// module that keeps nothing of it adds no file.
func TestAnExportHoldsWhatTheModulesKeep(t *testing.T) {
	s, req := newSource()
	carol := export.Person{ID: uuid.NewV7(), Name: "Carol"}
	s.people = append(s.people, carol)
	s.kept = []export.KeptFile{{Name: "record.jsonl", Items: lines(
		module.HeldItem{Value: map[string]string{"text": "Ship on Friday"}, People: []uuid.UUID{carol.ID, {}}},
		module.HeldItem{Value: map[string]string{"text": "Ship on Monday"}},
	)}, {Name: "documents.jsonl", Items: lines()}}
	signer := export.NewSigner("integration secret")
	body := write(t, s, req, signer)
	if err := verify(body, signer); err != nil {
		t.Fatal(err)
	}
	zr := mustZip(t, body)
	lines := readLines(t, zr, "conversations/"+s.channel.ID.String()+"/record.jsonl")
	if len(lines) != 2 || string(lines[0]) != `{"text":"Ship on Friday"}` {
		t.Errorf("record %s", lines)
	}
	if slices.ContainsFunc(zr.File, func(f *zip.File) bool { return strings.Contains(f.Name, "documents") }) {
		t.Error("a file without a line")
	}
	if people := readFile(t, zr, "people.jsonl"); !strings.Contains(people, "Carol") {
		t.Errorf("people %s", people)
	}
}

// A changed byte or an added file breaks the verification.
func TestATamperedExportDoesNotVerify(t *testing.T) {
	s, req := newSource()
	signer := export.NewSigner("integration secret")
	body := write(t, s, req, signer)
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, f := range mustZip(t, body).File {
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		content := readFile(t, mustZip(t, body), f.Name)
		if strings.HasPrefix(f.Name, "files/") {
			content = "other terms"
		}
		_, _ = io.WriteString(w, content)
	}
	_ = zw.Close()
	if err := verify(b.Bytes(), signer); !errors.Is(err, export.ErrNotVerified) {
		t.Errorf("a changed file: %v", err)
	}
}

// The signing key is the same for the same secret and its PEM is a public
// key.
func TestTheSignerDerivesOneKeyPerSecret(t *testing.T) {
	a, b := export.NewSigner("s"), export.NewSigner("s")
	if a.KeyID() != b.KeyID() || len(a.KeyID()) != 16 || !strings.HasPrefix(a.PEM(), "-----BEGIN PUBLIC KEY-----") {
		t.Errorf("key %s / %s, %s", a.KeyID(), b.KeyID(), a.PEM())
	}
	if export.NewSigner("t").KeyID() == a.KeyID() {
		t.Error("two secrets, one key")
	}
}

// A file's name in the export is safe on every file system.
func TestSafeNames(t *testing.T) {
	for in, want := range map[string]string{"../../etc/passwd": "passwd", `a\b.txt`: "b.txt", "..": "file", "x\x00y": "x_y", "": "file"} {
		if got := export.SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func verify(body []byte, s export.Signer) error {
	_, err := export.Verify(bytes.NewReader(body), int64(len(body)), s.Public())
	return err
}

func mustZip(t *testing.T, body []byte) *zip.Reader {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

func readFile(t *testing.T, zr *zip.Reader, name string) string {
	t.Helper()
	f, err := zr.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func readLines(t *testing.T, zr *zip.Reader, name string) [][]byte {
	t.Helper()
	var out [][]byte
	sc := bufio.NewScanner(strings.NewReader(readFile(t, zr, name)))
	for sc.Scan() {
		out = append(out, slices.Clone(sc.Bytes()))
	}
	return out
}
