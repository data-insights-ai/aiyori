// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export_test

import (
	"bytes"
	"encoding/json/v2"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
)

// A hold keeps what the malware scanner blocked as evidence: its bytes
// under quarantine/ with a name no system runs, marked in the signed
// manifest, and every file's state, scan and threat in the messages and
// the RSMF rendering; a file still being checked is exported and marked.
func TestAnExportKeepsBlockedFilesInQuarantine(t *testing.T) {
	s, req := newSource()
	blocked := chat.Attachment{ID: uuid.NewV7(), ChannelID: s.channel.ID, UploaderID: s.people[1].ID, Name: "invoice.exe", ContentType: "application/octet-stream",
		Size: 9, State: chat.AttachmentBlocked, Scan: chat.ScanInfected, Threat: "Eicar-Test-Signature"}
	pending := chat.Attachment{ID: uuid.NewV7(), ChannelID: s.channel.ID, UploaderID: s.people[1].ID, Name: "notes.txt", ContentType: "text/plain",
		Size: 5, State: chat.AttachmentScanning, Scan: chat.ScanPending}
	s.messages[1].Attachments = []chat.Attachment{blocked, pending}
	s.files[blocked.ID], s.files[pending.ID] = "X5O!P%@AP", "notes"
	signer := export.NewSigner("k")
	var b bytes.Buffer
	if _, err := export.Write(t.Context(), &b, s, req, signer); err != nil {
		t.Fatal(err)
	}
	body := b.Bytes()
	m, err := export.Verify(bytes.NewReader(body), int64(len(body)), signer.Public())
	if err != nil {
		t.Fatal(err)
	}
	evidence := "quarantine/" + blocked.ID.String() + "/invoice.exe" + export.QuarantineSuffix
	i := slices.IndexFunc(m.Files, func(f export.File) bool { return f.Path == evidence })
	if i < 0 || !m.Files[i].Quarantined || slices.ContainsFunc(m.Files, func(f export.File) bool { return f.Quarantined && f.Path != evidence }) {
		t.Fatalf("manifest %+v", m.Files)
	}
	zr := mustZip(t, body)
	if got := readFile(t, zr, evidence); got != "X5O!P%@AP" {
		t.Errorf("evidence %q", got)
	}
	var reply export.Message
	if err := json.Unmarshal(readLines(t, zr, "conversations/"+s.channel.ID.String()+"/messages-00000.jsonl")[1], &reply); err != nil {
		t.Fatal(err)
	}
	got := reply.Attachments
	if len(got) != 2 || got[0].Path != evidence || got[0].State != "blocked" || got[0].Scan != "infected" || got[0].Threat != "Eicar-Test-Signature" ||
		got[1].State != "scanning" || got[1].Scan != "pending" || got[1].Path != "files/"+pending.ID.String()+"/notes.txt" {
		t.Errorf("attachments %+v", got)
	}
	ours := readRSMF(t, []byte(readFile(t, zr, "rsmf/"+s.channel.ID.String()+"-00000.eml")))
	validate(t, schema(t), ours.manifest)
	id := blocked.ID.String() + "-invoice.exe" + export.QuarantineSuffix
	if !slices.Contains(ours.names, id) {
		t.Errorf("rsmf.zip %v", ours.names)
	}
	var doc export.RSMFDocument
	if err := json.Unmarshal(ours.manifest, &doc); err != nil {
		t.Fatal(err)
	}
	var custom []export.RSMFCustom
	for _, e := range doc.Events {
		custom = append(custom, e.Custom...)
	}
	for _, want := range []export.RSMFCustom{{Name: id + ".state", Value: "blocked"}, {Name: id + ".threat", Value: "Eicar-Test-Signature"},
		{Name: pending.ID.String() + "-notes.txt.state", Value: "scanning"}} {
		if !slices.Contains(custom, want) {
			t.Errorf("custom %+v lacks %+v", custom, want)
		}
	}
}
