// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"archive/zip"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"io"
	"mime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// The Relativity Short Message Format 2.0 (RSMF): an EML file whose
// X-RSMF headers describe it and whose last attachment, rsmf.zip, holds
// rsmf_manifest.json and the events' attachments by their id.
const (
	RSMFVersion  = "2.0.0"
	RSMFManifest = "rsmf_manifest.json"
	RSMFZip      = "rsmf.zip"
	platform     = "aiyori"
	boundary     = "AIYORI-RSMF"
	// maxReaction is the longest value of a reaction RSMF takes.
	maxReaction = 30
)

// RSMFDocument is rsmf_manifest.json.
type RSMFDocument struct {
	Version           string             `json:"version"`
	Participants      []RSMFParticipant  `json:"participants"`
	Conversations     []RSMFConversation `json:"conversations"`
	Events            []RSMFEvent        `json:"events"`
	EventCollectionID string             `json:"eventcollectionid,omitempty"`
}

// RSMFParticipant is one person of the file.
type RSMFParticipant struct {
	ID        string `json:"id"`
	Display   string `json:"display,omitempty"`
	Email     string `json:"email,omitempty"`
	AccountID string `json:"account_id,omitempty"`
}

// RSMFConversation is the file's conversation.
type RSMFConversation struct {
	ID           string       `json:"id"`
	Display      string       `json:"display,omitempty"`
	Platform     string       `json:"platform"`
	Type         string       `json:"type"`
	Participants []string     `json:"participants"`
	Custom       []RSMFCustom `json:"custom,omitempty"`
}

// RSMFEvent is one message, join or leave.
type RSMFEvent struct {
	ID           string           `json:"id,omitempty"`
	Type         string           `json:"type"`
	Conversation string           `json:"conversation,omitempty"`
	Participant  string           `json:"participant,omitempty"`
	Timestamp    string           `json:"timestamp,omitempty"`
	Body         string           `json:"body,omitempty"`
	Parent       string           `json:"parent,omitempty"`
	Deleted      bool             `json:"deleted,omitzero"`
	Edits        []RSMFEdit       `json:"edits,omitempty"`
	Reactions    []RSMFReaction   `json:"reactions,omitempty"`
	Attachments  []RSMFAttachment `json:"attachments,omitempty"`
	Custom       []RSMFCustom     `json:"custom,omitempty"`
}

// RSMFEdit is one edit of a message.
type RSMFEdit struct {
	Participant string `json:"participant"`
	Timestamp   string `json:"timestamp,omitempty"`
	Previous    string `json:"previous"`
	New         string `json:"new"`
}

// RSMFReaction is one emoji on a message.
type RSMFReaction struct {
	Value        string   `json:"value"`
	Count        int      `json:"count"`
	Participants []string `json:"participants"`
}

// RSMFAttachment is one file of an event, by its name in rsmf.zip.
type RSMFAttachment struct {
	ID      string `json:"id"`
	Display string `json:"display,omitempty"`
	Size    int64  `json:"size"`
}

// RSMFCustom is a field RSMF has no name for.
type RSMFCustom struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// stamp is RSMF's time: ISO 8601 in UTC.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// rsmfDocument renders a part as RSMF.
func (x *writer) rsmfDocument(p part) RSMFDocument {
	doc := RSMFDocument{Version: RSMFVersion, Participants: []RSMFParticipant{}, Events: []RSMFEvent{}}
	if p.n > 0 || p.split {
		doc.EventCollectionID = x.head.Request.ExportID.String() + "/" + p.conv.ID.String()
	}
	seen := map[uuid.UUID]bool{}
	add := func(id uuid.UUID) string {
		if id != (uuid.UUID{}) && !seen[id] {
			seen[id] = true
			pp := x.people[id]
			doc.Participants = append(doc.Participants, RSMFParticipant{ID: id.String(), Display: orElse(pp.Name, id.String()), Email: pp.Email, AccountID: id.String()})
		}
		return id.String()
	}
	conv := RSMFConversation{ID: p.conv.ID.String(), Display: displayOf(p.conv), Platform: platform, Type: "channel", Participants: []string{}}
	if p.conv.Kind == chat.KindDirect {
		conv.Type = "direct"
	}
	if p.conv.Encrypted {
		conv.Custom = []RSMFCustom{{Name: "encrypted", Value: "true"}}
	}
	for _, m := range p.members {
		conv.Participants = append(conv.Participants, add(m.UserID))
	}
	for _, h := range p.history {
		kind := "leave"
		if h.Added {
			kind = "join"
		}
		doc.Events = append(doc.Events, RSMFEvent{Type: kind, Conversation: conv.ID, Participant: add(h.UserID), Timestamp: stamp(h.At)})
	}
	for _, m := range p.messages {
		doc.Events = append(doc.Events, eventOf(m, conv.ID, add))
	}
	doc.Conversations = []RSMFConversation{conv}
	return doc
}

func orElse(s, or string) string {
	if s == "" {
		return or
	}
	return s
}

func displayOf(c chat.Channel) string {
	if c.Name == "" {
		return "Direct conversation"
	}
	return "#" + c.Name
}

// eventOf renders a message as an RSMF event: its last text as body and
// each later version as an edit.
func eventOf(m records.HeldMessage, conv string, add func(uuid.UUID) string) RSMFEvent {
	e := RSMFEvent{ID: m.ID.String(), Type: "message", Conversation: conv, Participant: add(m.AuthorID), Timestamp: stamp(m.CreatedAt), Deleted: m.Deletion != nil}
	if n := len(m.Versions); n > 0 {
		e.Body = m.Versions[n-1].Markdown
	}
	if cards := rich.CardsText(m.Cards); cards != "" {
		// The cards a webhook posted, as text under the message's own.
		e.Body = strings.TrimPrefix(e.Body+"\n\n"+cards, "\n\n")
	}
	for i := 1; i < len(m.Versions); i++ {
		e.Edits = append(e.Edits, RSMFEdit{
			Participant: e.Participant, Timestamp: stamp(m.Versions[i].CreatedAt), Previous: m.Versions[i-1].Markdown, New: m.Versions[i].Markdown,
		})
	}
	if m.ThreadRootID != (uuid.UUID{}) {
		e.Parent = m.ThreadRootID.String()
	}
	e.Reactions = reactionsOf(m.Reactions, add)
	for _, a := range m.Attachments {
		e.Attachments = append(e.Attachments, RSMFAttachment{ID: rsmfFile(a), Display: a.Name, Size: a.Size})
		if a.State == chat.AttachmentBlocked || a.State == chat.AttachmentScanning || a.Scan != chat.ScanNone {
			e.Custom = append(e.Custom, scanOf(a)...)
		}
	}
	if m.Encrypted {
		e.Custom = append(e.Custom, RSMFCustom{Name: "encrypted", Value: "true"})
	}
	e.Custom = append(e.Custom, systemOf(m.System, add)...)
	if p := m.Persona; p != nil {
		e.Custom = append(e.Custom, RSMFCustom{Name: "postedAs", Value: p.Name})
	}
	if m.Deletion != nil {
		e.Custom = append(e.Custom, RSMFCustom{Name: "deletedBy", Value: add(m.Deletion.By)}, RSMFCustom{Name: "deletedAt", Value: stamp(m.Deletion.At)})
	}
	return e
}

// systemOf describes a system message in custom fields: its kind, whom it
// names and the texts of a change. Joins and leaves show as events of
// their own too, from the members' history.
func systemOf(s *chat.System, add func(uuid.UUID) string) []RSMFCustom {
	if s == nil {
		return nil
	}
	out := []RSMFCustom{{Name: "system", Value: string(s.Kind)}}
	if s.UserID != (uuid.UUID{}) {
		out = append(out, RSMFCustom{Name: "systemUser", Value: add(s.UserID)})
	}
	if s.From != "" || s.To != "" {
		out = append(out, RSMFCustom{Name: "from", Value: s.From}, RSMFCustom{Name: "to", Value: s.To})
	}
	return out
}

func reactionsOf(rs []chat.Reaction, add func(uuid.UUID) string) []RSMFReaction {
	var out []RSMFReaction
	for _, r := range rs {
		// RSMF counts what stands; the conversation JSON has what was
		// taken back while held.
		if !r.WithdrawnAt.IsZero() {
			continue
		}
		value := r.Emoji
		for utf8.RuneCountInString(value) > maxReaction || len(value) > 4*maxReaction {
			_, size := utf8.DecodeLastRuneInString(value)
			value = value[:len(value)-size]
		}
		i := slices.IndexFunc(out, func(x RSMFReaction) bool { return x.Value == value })
		if i < 0 {
			out = append(out, RSMFReaction{Value: value})
			i = len(out) - 1
		}
		out[i].Count++
		out[i].Participants = append(out[i].Participants, add(r.UserID))
	}
	return out
}

// rsmf writes a part as an RSMF EML file: the headers, a readable
// transcript and rsmf.zip, base64 in lines of 76.
func (x *writer) rsmf(w io.Writer, p part) error {
	doc := x.rsmfDocument(p)
	if err := x.rsmfHeaders(w, p, doc); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n", boundary); err != nil {
		return err
	}
	if err := base64Lines(w, func(b io.Writer) error { return transcript(b, doc) }); err != nil {
		return err
	}
	const zipPart = "\r\n--%s\r\nContent-Type: application/zip; name=%s\r\n" +
		"Content-Disposition: attachment; filename=%s\r\nContent-Transfer-Encoding: base64\r\n\r\n"
	if _, err := fmt.Fprintf(w, zipPart, boundary, RSMFZip, RSMFZip); err != nil {
		return err
	}
	if err := base64Lines(w, func(b io.Writer) error { return x.rsmfZip(b, p, doc) }); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "\r\n--%s--\r\n", boundary)
	return err
}

func (x *writer) rsmfHeaders(w io.Writer, p part, doc RSMFDocument) error {
	begin, end, files, deleted, edited := x.head.Request.CreatedAt, x.head.Request.CreatedAt, 0, false, false
	for i, e := range doc.Events {
		t, _ := time.Parse(time.RFC3339, e.Timestamp)
		if i == 0 || t.Before(begin) {
			begin = t
		}
		if i == 0 || t.After(end) {
			end = t
		}
		files, deleted, edited = files+len(e.Attachments), deleted || e.Deleted, edited || len(e.Edits) > 0
	}
	headers := [][2]string{
		{"X-RSMF-Version", RSMFVersion},
		{"X-RSMF-Generator", "Aiyori legal hold export"},
		{"X-RSMF-Application", "Aiyori"},
		{"X-RSMF-EventCount", strconv.Itoa(len(doc.Events))},
		{"X-RSMF-BeginDate", stamp(begin)},
		{"X-RSMF-EndDate", stamp(end)},
		{"X-RSMF-HasAttachments", strconv.FormatBool(files > 0)},
		{"X-RSMF-AttachmentCount", strconv.Itoa(files)},
		{"X-RSMF-ContainsDeletedEvents", strconv.FormatBool(deleted)},
		{"X-RSMF-ContainsEditedEvents", strconv.FormatBool(edited)},
	}
	if doc.EventCollectionID != "" {
		headers = append(headers, [2]string{"X-RSMF-EventCollectionID", doc.EventCollectionID})
	}
	headers = append(headers,
		[2]string{"From", "Aiyori <>"},
		[2]string{"To", mime.QEncoding.Encode("utf-8", displayOf(p.conv)) + " <>"},
		[2]string{"Subject", mime.QEncoding.Encode("utf-8", displayOf(p.conv))},
		[2]string{"Date", end.UTC().Format(time.RFC1123Z)},
		[2]string{"MIME-Version", "1.0"},
		[2]string{"Content-Type", fmt.Sprintf("multipart/mixed; boundary=%q", boundary)})
	for _, h := range headers {
		if _, err := fmt.Fprintf(w, "%s: %s\r\n", h[0], h[1]); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "\r\n")
	return err
}

// rsmfZip writes rsmf.zip: the manifest, then each attachment's bytes.
func (x *writer) rsmfZip(w io.Writer, p part, doc RSMFDocument) error {
	zw := zip.NewWriter(w)
	m, err := zw.CreateHeader(&zip.FileHeader{Name: RSMFManifest, Method: zip.Deflate, Modified: x.head.Request.CreatedAt})
	if err != nil {
		return err
	}
	if err := json.MarshalWrite(m, doc); err != nil {
		return err
	}
	for _, msg := range p.messages {
		for _, a := range msg.Attachments {
			if err := x.rsmfAttachment(zw, a); err != nil {
				return err
			}
		}
	}
	return zw.Close()
}

func (x *writer) rsmfAttachment(zw *zip.Writer, a chat.Attachment) error {
	w, err := zw.CreateHeader(&zip.FileHeader{Name: rsmfFile(a), Method: zip.Deflate, Modified: x.head.Request.CreatedAt})
	if err != nil {
		return err
	}
	r, err := x.src.OpenFile(x.ctx, a)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	_, err = io.Copy(w, r)
	return err
}

// transcript is the EML's readable body: one line per event.
func transcript(w io.Writer, doc RSMFDocument) error {
	names := map[string]string{}
	for _, p := range doc.Participants {
		names[p.ID] = p.Display
	}
	for _, e := range doc.Events {
		body := e.Body
		switch {
		case e.Type != "message":
			body = "(" + e.Type + ")"
		case e.Deleted:
			body += " (deleted)"
		}
		if _, err := fmt.Fprintf(w, "%s %s: %s\r\n", e.Timestamp, names[e.Participant], strings.ReplaceAll(body, "\n", "\r\n  ")); err != nil {
			return err
		}
	}
	return nil
}

// base64Lines writes what fill writes as base64 in lines of 76.
func base64Lines(w io.Writer, fill func(io.Writer) error) error {
	lw := &lineWriter{w: w}
	enc := base64.NewEncoder(base64.StdEncoding, lw)
	if err := fill(enc); err != nil {
		return err
	}
	return enc.Close()
}

// lineWriter breaks a base64 stream into lines of 76 characters.
type lineWriter struct {
	w   io.Writer
	col int
}

func (l *lineWriter) Write(p []byte) (int, error) {
	n := 0
	for len(p) > 0 {
		if l.col == 76 {
			if _, err := io.WriteString(l.w, "\r\n"); err != nil {
				return n, err
			}
			l.col = 0
		}
		k := min(76-l.col, len(p))
		if _, err := l.w.Write(p[:k]); err != nil {
			return n, err
		}
		l.col, n, p = l.col+k, n+k, p[k:]
	}
	return n, nil
}
