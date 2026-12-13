// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
)

// testdata/rsmf holds Relativity's RSMF 2.0 schema and its Sample3, an
// EML as their generator writes it (BSD license, testdata/rsmf/LICENSE).

// rsmfFile is what an RSMF EML holds: its headers, rsmf.zip's manifest,
// as raw JSON, and the names in rsmf.zip.
type rsmfFile struct {
	header   mail.Header
	manifest []byte
	names    []string
}

// readRSMF reads an RSMF EML as a review tool does: a MIME message whose
// last part is rsmf.zip with rsmf_manifest.json at its root.
func readRSMF(t *testing.T, eml []byte) rsmfFile {
	t.Helper()
	msg, err := mail.ReadMessage(bytes.NewReader(eml))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	var last *multipart.Part
	var body []byte
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		last = p
		var r io.Reader = p
		if strings.EqualFold(p.Header.Get("Content-Transfer-Encoding"), "base64") {
			r = base64.NewDecoder(base64.StdEncoding, p)
		}
		if body, err = io.ReadAll(r); err != nil {
			t.Fatal(err)
		}
	}
	if last == nil || last.FileName() != export.RSMFZip {
		t.Fatal("the last part is not rsmf.zip")
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	out := rsmfFile{header: msg.Header}
	for _, f := range zr.File {
		out.names = append(out.names, f.Name)
		if f.Name == export.RSMFManifest {
			out.manifest = []byte(readFile(t, zr, f.Name))
		}
	}
	if out.manifest == nil {
		t.Fatal("rsmf.zip holds no rsmf_manifest.json")
	}
	return out
}

func schema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	f, err := os.Open("testdata/rsmf/rsmf_schema_2_0_0.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource("rsmf_schema_2_0_0.json", doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("rsmf_schema_2_0_0.json")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func validate(t *testing.T, s *jsonschema.Schema, raw []byte) {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(doc); err != nil {
		t.Errorf("not RSMF 2.0: %v\n%s", err, raw)
	}
}

// Each conversation's RSMF file is an EML as Relativity's sample is: the
// X-RSMF headers with version 2.0.0, and rsmf.zip last, with a manifest
// the RSMF 2.0 schema accepts and every attachment the events name.
func TestTheRSMFRenderingFollowsRSMF2(t *testing.T) {
	sample, err := os.ReadFile("testdata/rsmf/sample.eml")
	if err != nil {
		t.Fatal(err)
	}
	theirs := readRSMF(t, sample)
	s, req := newSource()
	body := write(t, s, req, export.NewSigner("k"))
	ours := readRSMF(t, []byte(readFile(t, mustZip(t, body), "rsmf/"+s.channel.ID.String()+"-00000.eml")))
	for _, h := range []string{"X-RSMF-Version", "X-RSMF-Generator", "X-RSMF-EventCount"} {
		if theirs.header.Get(h) == "" || ours.header.Get(h) == "" {
			t.Errorf("header %s: theirs %q, ours %q", h, theirs.header.Get(h), ours.header.Get(h))
		}
	}
	if ours.header.Get("X-RSMF-Version") != export.RSMFVersion {
		t.Errorf("version %q", ours.header.Get("X-RSMF-Version"))
	}
	validate(t, schema(t), ours.manifest)
	var doc export.RSMFDocument
	if err := json.Unmarshal(ours.manifest, &doc); err != nil {
		t.Fatal(err)
	}
	if n, _ := strconv.Atoi(ours.header.Get("X-RSMF-EventCount")); n != len(doc.Events) || n != 4 {
		t.Fatalf("%d events, header %d: %+v", len(doc.Events), n, doc.Events)
	}
	checkEvents(t, doc, ours.names)
}

// checkEvents: the join and leave, the deleted and edited message with
// its reaction and file in rsmf.zip, and the reply under its parent.
func checkEvents(t *testing.T, doc export.RSMFDocument, names []string) {
	t.Helper()
	join, leave, root, reply := doc.Events[0], doc.Events[1], doc.Events[2], doc.Events[3]
	if join.Type != "join" || leave.Type != "leave" {
		t.Errorf("membership events %+v %+v", join, leave)
	}
	if !root.Deleted || root.Body != "second" || len(root.Edits) != 1 || root.Edits[0].Previous != "first" || root.Reactions[0].Count != 1 {
		t.Errorf("root %+v", root)
	}
	if len(root.Attachments) != 1 || !strings.Contains(strings.Join(names, " "), root.Attachments[0].ID) {
		t.Errorf("attachment %+v not in %v", root.Attachments, names)
	}
	if reply.Body != "agreed\n\nBuild 42" {
		t.Errorf("reply body %q: its text, then its cards", reply.Body)
	}
	if reply.Parent != root.ID {
		t.Errorf("reply parent %q, want %q", reply.Parent, root.ID)
	}
	if doc.Conversations[0].Type != "channel" || doc.EventCollectionID != "" {
		t.Errorf("conversation %+v, collection %q", doc.Conversations[0], doc.EventCollectionID)
	}
}

// A conversation of more than EventsPerFile events is split into RSMF
// files of one event collection.
func TestALongConversationIsSplitIntoOneEventCollection(t *testing.T) {
	s, req := newSource()
	s.history, s.messages = nil, nil
	for range export.EventsPerFile + 1 {
		s.messages = append(s.messages, records.HeldMessage{
			ID: uuid.NewV7(), ChannelID: s.channel.ID, AuthorID: s.people[0].ID, CreatedAt: at,
			Versions: []chat.Version{{Number: 1, Markdown: "x", CreatedAt: at}},
		})
	}
	var b bytes.Buffer
	if _, err := export.Write(t.Context(), &b, s, req, export.NewSigner("k")); err != nil {
		t.Fatal(err)
	}
	zr := mustZip(t, b.Bytes())
	var ids []string
	for i, want := range []int{export.EventsPerFile, 1} {
		f := readRSMF(t, []byte(readFile(t, zr, "rsmf/"+s.channel.ID.String()+"-0000"+strconv.Itoa(i)+".eml")))
		var doc export.RSMFDocument
		if err := json.Unmarshal(f.manifest, &doc); err != nil || len(doc.Events) != want {
			t.Fatalf("part %d: %d events, %v", i, len(doc.Events), err)
		}
		ids = append(ids, doc.EventCollectionID)
	}
	if ids[0] == "" || ids[0] != ids[1] {
		t.Errorf("collections %v", ids)
	}
}

// The schema check refuses what RSMF 2.0 does not take, so the test above
// means something.
func TestTheSchemaRefusesAnEventOfNoKnownType(t *testing.T) {
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(`{"version":"2.0.0","participants":[],"conversations":[],"events":[{"type":"wave"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if schema(t).Validate(doc) == nil {
		t.Error("an event of type wave passed")
	}
}
