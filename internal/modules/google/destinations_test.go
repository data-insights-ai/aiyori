// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// destination is the destination input names of the tool name.
func destination(t *testing.T, name, input string) module.ToolDestination {
	t.Helper()
	for _, d := range google.AssistantToolSpecs[name].Destinations {
		if d.Input == input {
			return d
		}
	}
	t.Fatalf("%s has no destination %s", name, input)
	return module.ToolDestination{}
}

// A trust rule matches a Drive file or folder, a mail and an event by its
// id, whether the model gave the id or Google's link to it; anything else
// is refused with what it must be. Every destination but an address
// declares Google's format, so none is refused for want of one.
func TestGooglesDestinationsAreMatchedByTheirIDs(t *testing.T) {
	file, folder := destination(t, google.ToolDriveUpdate, "fileId"), destination(t, google.ToolDriveCreate, "parentId")
	thread, event := destination(t, google.ToolMyMailSend, "mailId"), destination(t, google.ToolCalendarDelete, "eventId")
	for _, c := range []struct {
		d       module.ToolDestination
		in, out string
	}{
		{file, "https://docs.google.com/document/d/1AbC_x-9/edit", "1AbC_x-9"},
		{file, " https://drive.google.com/file/d/F2/view ", "F2"},
		{file, "https://docs.google.com/spreadsheets/u/1/d/S1/edit#gid=0", "S1"},
		{folder, "https://drive.google.com/open?id=XyZ", "XyZ"},
		{folder, "https://drive.google.com/open?id=a&id=b", "a"},
		{folder, "https://drive.google.com/drive/folders/x?usp=a&id=F1", "F1"},
		{folder, "0Bfolder", "0Bfolder"},
		{thread, "https://mail.google.com/mail/u/0/?authuser=ada@example.net#inbox/18c0ffee", "18c0ffee"},
		{thread, "18c0ffee", "18c0ffee"},
		{event, " ev_1 ", "ev_1"},
		{destination(t, google.ToolMyMailSend, "to"), "Ann <Ann@Evil.com>", "ann@evil.com"},
	} {
		got, err := c.d.Normal(c.in)
		if err != nil || got != c.out {
			t.Errorf("%s %q: %q %v, want %q", c.d.Kind, c.in, got, err, c.out)
		}
	}
	for _, c := range []struct {
		d     module.ToolDestination
		in    string
		names string
	}{
		{file, "../other", "a Drive file's or folder's id or link"},
		{file, "https://drive.google.com/open?id=a%2Fb", "a Drive file's or folder's id or link"},
		{file, "https://drive.google.com/open?id=&id=x", "a Drive file's or folder's id or link"},
		{file, "https://drive.google.com/open?id=a\n&id=evil", "a Drive file's or folder's id or link"},
		{file, "https://drive.google.com/open\n?id=evil", "a Drive file's or folder's id or link"},
		{thread, "https://mail.google.com/mail/u/0/#inbox/a.b", "a mail's id or link"},
		{event, "a b", "an id"},
		{destination(t, google.ToolMyMailSend, "to"), "ann\u200b@example.org", "an email address"},
	} {
		if _, err := c.d.Normal(c.in); err == nil || err.Error() != c.names {
			t.Errorf("%s %q: %v, want %q", c.d.Kind, c.in, err, c.names)
		}
	}
	for name, spec := range google.AssistantToolSpecs {
		for _, d := range spec.Destinations {
			if d.Kind != module.DestinationMail && d.Format.ID == "" {
				t.Errorf("%s: %s names no format", name, d.Input)
			}
		}
	}
}
