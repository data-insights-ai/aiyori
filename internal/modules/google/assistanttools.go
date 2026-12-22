// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import (
	"maps"
	"net/url"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// The tools that read the asking person's Google accounts. Each is a tool
// of Google, the connectors module's built-in connector, which a run is
// offered once the asker connected an account that holds its access
// (ToolAccess), and the MCP task tool of the same name, which calls the
// operation behind it: one spec, so the two never describe it apart.
// Each takes the account to use (AccountInput) and names it in its
// result.
const (
	ToolCalendarFreeBusy = "calendar_free_busy"
	ToolCalendarEvents   = "calendar_events"
	ToolDriveSearch      = "drive_search"
	ToolDriveRead        = "drive_read"
	ToolMyMailSearch     = "my_mail_search"
	ToolMyMailRead       = "my_mail_read"
	ToolMyMailThread     = "my_mail_thread"
	ToolMyMailAttachment = "my_mail_attachment"
)

// AccountInput is the input every tool takes to pick which of the
// person's connected Google accounts it reads (connectors'
// BuiltinAccountInput).
const AccountInput = "account"

// accountProperty is that input's schema.
var accountProperty = map[string]any{
	"type": "string", "maxLength": 320,
	"description": "The address of the person's connected Google account to use; their first one that grants it when left out",
}

// ToolAccess is the access of the person's connection each tool needs.
var ToolAccess = map[string]Access{
	ToolCalendarFreeBusy: AccessCalendar, ToolCalendarEvents: AccessCalendarDetails, ToolDriveSearch: AccessDrive, ToolDriveRead: AccessDrive,
	ToolMyMailSearch: AccessPersonalMail, ToolMyMailRead: AccessPersonalMail, ToolMyMailThread: AccessPersonalMail, ToolMyMailAttachment: AccessPersonalMail,
	ToolCalendarCreate: AccessCalendarWrite, ToolCalendarUpdate: AccessCalendarWrite, ToolCalendarDelete: AccessCalendarWrite,
	ToolDriveCreate: AccessDriveWrite, ToolDriveUpdate: AccessDriveWrite,
	ToolDocsRead: AccessDocuments, ToolDocsEdit: AccessDocuments, ToolSheetsRead: AccessDocuments, ToolSheetsEdit: AccessDocuments,
	ToolSlidesRead: AccessDocuments, ToolSlidesEdit: AccessDocuments,
	ToolMyMailDraft: AccessPersonalMailDrafts, ToolMyMailSend: AccessPersonalMailSend, ToolMyMailModify: AccessPersonalMailModify,
}

// ToolOrder is every tool in the order a run is offered them.
var ToolOrder = []string{
	ToolCalendarFreeBusy, ToolCalendarEvents, ToolCalendarCreate, ToolCalendarUpdate, ToolCalendarDelete,
	ToolDriveSearch, ToolDriveRead, ToolDriveCreate, ToolDriveUpdate,
	ToolDocsRead, ToolDocsEdit, ToolSheetsRead, ToolSheetsEdit, ToolSlidesRead, ToolSlidesEdit,
	ToolMyMailSearch, ToolMyMailRead, ToolMyMailThread, ToolMyMailAttachment, ToolMyMailDraft, ToolMyMailSend, ToolMyMailModify,
}

// rangeSchema is both calendar tools' input: a range of at most 31 days.
var rangeSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"from":       dateTime("Start of the range (RFC 3339)"),
		"to":         dateTime("End of the range (RFC 3339), at most 31 days after from"),
		AccountInput: accountProperty,
	},
	"required":             []string{"from", "to"},
	"additionalProperties": false,
}

// stringIn is a schema of one required string input.
func stringIn(name string, maxLength int, description string) map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{name},
		"properties": map[string]any{
			name:         map[string]any{"type": "string", "maxLength": maxLength, "description": description},
			AccountInput: accountProperty,
		},
	}
}

// AssistantToolSpecs are the tools' specs, by name: those that read and
// those that write (writeSpecs).
var AssistantToolSpecs = func() map[string]module.AssistantTool {
	out := maps.Clone(readSpecs)
	maps.Copy(out, writeSpecs)
	return out
}()

// readSpecs are the specs of the tools that read.
var readSpecs = map[string]module.AssistantTool{
	ToolCalendarFreeBusy: {
		Name: ToolCalendarFreeBusy, Needs: identity.ScopeCalendarRead, Group: module.ToolGroupCalendar, Schema: rangeSchema,
		Description: "Read the asking person's busy times in their calendars between from and to, which times are taken and never what takes them, " +
			"with their time zone. Free is every time not busy.",
	},
	ToolCalendarEvents: {
		Name: ToolCalendarEvents, Needs: identity.ScopeCalendarRead, Group: module.ToolGroupCalendar, Schema: rangeSchema,
		Description: "Read the asking person's calendar events between from and to: id, calendar, title, time, place, " +
			"attendees (name and address) and their own answer. Only while the person lets their events be read; name only what they asked for.",
	},
	ToolDriveSearch: {
		Name: ToolDriveSearch, Needs: identity.ScopeDriveRead, Group: module.ToolGroupDrive,
		Description: "Search the asking person's Google Drive (their files, files shared with them and shared drives) by words in a file's name or text. " +
			"Returns each file's id, name, type, owner, last change and link. Read a file with drive_read.",
		Schema: stringIn("query", 200, "Words the file's name or text holds"),
	},
	ToolDriveRead: {
		Name: ToolDriveRead, Needs: identity.ScopeDriveRead, Group: module.ToolGroupDrive,
		Description: "Read the text of a file in the asking person's Google Drive by its id: Docs, Sheets (as CSV), Slides, PDFs, Office and text files. " +
			"Name and link every file you read in your answer.",
		Schema: stringIn("fileId", 200, "The file's id from drive_search or its link"),
	},
	ToolMyMailSearch: {
		Name: ToolMyMailSearch, Needs: identity.ScopeMyMailRead, Group: module.ToolGroupMail,
		Description: "Search the asking person's own mail (Gmail) with Gmail's search query language, such as `from:ada offer`, " +
			"`subject:invoice newer_than:7d` or `is:unread in:inbox older_than:2d`; " +
			"`list:team@example.org` finds the mails of a Google Group they receive. Returns each mail's id, thread, sender, recipients, " +
			"subject, date, a snippet and a link that opens it in Gmail. Read a mail's text with my_mail_read.",
		Schema: stringIn("query", 500, "A Gmail search query"),
	},
	ToolMyMailRead: {
		Name: ToolMyMailRead, Needs: identity.ScopeMyMailRead, Group: module.ToolGroupMail,
		Description: "Read one mail of the asking person's own mail (Gmail) by its id: its parties, subject, date, text and attachments. " +
			"Name and link every mail you read in your answer. To answer one, use my_mail_draft or my_mail_send where you have them.",
		Schema: stringIn("mailId", 200, "The mail's id from my_mail_search or its Gmail link"),
	},
	ToolMyMailThread: {
		Name: ToolMyMailThread, Needs: identity.ScopeMyMailRead, Group: module.ToolGroupMail,
		Description: "Read a whole mail thread of the asking person's own mail (Gmail) by its threadId from my_mail_search or my_mail_read: " +
			"each mail's parties, date and text, oldest first, at most the newest 50. Name and link the mails you use.",
		Schema: stringIn("threadId", 64, "The thread's id"),
	},
	ToolMyMailAttachment: {
		Name: ToolMyMailAttachment, Needs: identity.ScopeMyMailRead, Group: module.ToolGroupMail,
		Description: "Read the text of a file attached to one of the asking person's mails: a text, PDF or Office file of at most 20 MiB, " +
			"by the mail's id and the attachment's id from my_mail_read's attachments. Name the file and link its mail in your answer.",
		Schema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"mailId", "attachmentId"},
			"properties": map[string]any{
				"mailId":       map[string]any{"type": "string", "maxLength": 200, "description": "The mail's id or its link"},
				"attachmentId": map[string]any{"type": "string", "maxLength": 1024, "description": "The attachment's id"},
				AccountInput:   accountProperty,
			},
		},
	},
}

// MailAccountOf is the mailbox a Gmail link of Aiyori's opens
// (…?authuser=<address>#…), or empty.
func MailAccountOf(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Host != "mail.google.com" {
		return ""
	}
	if a := u.Query().Get("authuser"); strings.Contains(a, "@") {
		return strings.ToLower(a)
	}
	return ""
}

// The formats of Google's ids (module.IDFormat), which the tools' inputs
// take as the id or its link and trust rules match by the id
// (module.ToolDestination.Format). An id is as Drive, Gmail and Calendar
// give them.
var (
	// DriveFileID is a Drive file's or folder's id, or a link Google
	// gives: docs.google.com/<kind>/d/<id>/…, drive.google.com/file/d/<id>/…
	// and drive.google.com/open?id=<id>.
	DriveFileID = module.IDFormat{
		ID:    googleID,
		Links: []string{`^https://(?:docs|drive)\.google\.com/(?:[a-z]+/)?(?:u/\d+/)?(?:d|file/d)/([A-Za-z0-9_-]+)`},
		// open?id=<id> reads as Google reads it: the first id, by the URL
		// parser (module.LinkParam).
		Params: []module.LinkParam{{Host: "drive.google.com", Name: "id"}},
		Names:  "a Drive file's or folder's id or link",
	}
	// MailID is a mail's id, or the Gmail link that opens it (…#all/<id>,
	// …#inbox/<id>).
	MailID = module.IDFormat{ID: googleID, Links: []string{`(?s)^.*mail\.google\.com.*/([^/]*)$`}, Names: "a mail's id or link"}
	// EventID is a calendar event's id.
	EventID = module.IDFormat{ID: googleID, Names: "an id"}
)

const googleID = `[A-Za-z0-9_-]+`

// DriveFileIDOf is the file id in a Drive link, or s itself.
func DriveFileIDOf(s string) string { return DriveFileID.IDOf(s) }

// MailIDOf is the mail a Gmail link opens, or s itself.
func MailIDOf(s string) string { return MailID.IDOf(s) }

// ToolGroups word the groups of the tools for an assistant's model
// (module.ToolGroup): what they do, and why one is missing and where that
// is fixed.
var ToolGroups = []module.ToolGroup{
	toolGroup(module.ToolGroupCalendar, "Reading and changing the person's calendar (calendar_*)", "its calendar"),
	toolGroup(module.ToolGroupDrive, "Searching, reading and changing the person's Google Drive (drive_*)", "Drive"),
	toolGroup(module.ToolGroupDocuments, "Reading and editing the person's Google Docs, Sheets and Slides (docs_*, sheets_*, slides_*)",
		"editing documents"),
	toolGroup(module.ToolGroupMail, "Searching, reading, drafting, sending and labeling the person's own mail (my_mail_*)", "its mail"),
}

func toolGroup(name, does, with string) module.ToolGroup {
	return module.ToolGroup{
		Name: name, Does: does,
		NotConnected: "they have not connected a Google account with " + with + "; they connect one under Settings → Connectors",
		Disabled:     "their organization has not set Google up or turned it off; an admin turns it on under Administration → AI → Connectors",
	}
}
