// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import (
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// The tools that change the asking person's Google accounts, offered as
// the reading ones are (ToolAccess), each asking the person to confirm a
// call unless an organization rule lifts it (module.AssistantTool.Writes)
// and the MCP task tool of the same name calling the operation behind it.
const (
	ToolCalendarCreate = "calendar_create_event"
	ToolCalendarUpdate = "calendar_update_event"
	ToolCalendarDelete = "calendar_delete_event"
	ToolDriveCreate    = "drive_create_file"
	ToolDriveUpdate    = "drive_update_file"
	ToolDocsRead       = "docs_read"
	ToolDocsEdit       = "docs_edit"
	ToolSheetsRead     = "sheets_read"
	ToolSheetsEdit     = "sheets_edit"
	ToolSlidesRead     = "slides_read"
	ToolSlidesEdit     = "slides_edit"
	ToolMyMailDraft    = "my_mail_draft"
	ToolMyMailSend     = "my_mail_send"
	ToolMyMailModify   = "my_mail_modify"
)

// MaxEdits bounds the edits of one call of docs_edit, sheets_edit and
// slides_edit.
const MaxEdits = 50

// object is a JSON Schema object of properties, the account among them.
func object(props map[string]any, required ...string) map[string]any {
	props[AccountInput] = accountProperty
	return map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props}
}

func str(maxLength int, description string) map[string]any {
	return map[string]any{"type": "string", "maxLength": maxLength, "description": description}
}

func flag(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func dateTime(description string) map[string]any {
	return map[string]any{"type": "string", "format": "date-time", "description": description}
}

// addresses are up to 50 mail addresses.
func addresses(description string) map[string]any {
	return list(map[string]any{"type": "string", "format": "email"}, 50, description)
}

func list(items map[string]any, maxItems int, description string) map[string]any {
	return map[string]any{"type": "array", "items": items, "maxItems": maxItems, "description": description}
}

// eventProps are what an event takes when it is created or changed.
func eventProps() map[string]any {
	return map[string]any{
		"calendarId":  str(1024, "One of the person's own calendars, as calendar_events names it; their primary when left out"),
		"title":       str(1024, "The event's title"),
		"start":       dateTime("Start (RFC 3339 with the offset of the person's time zone)"),
		"end":         dateTime("End (RFC 3339), after start; for a whole day's event a time on the day after its last"),
		"allDay":      flag("A whole day's event, on the dates of start and end"),
		"location":    str(1024, "Where it takes place"),
		"description": str(8192, "Its description"),
		"attendees": addresses("Every attendee's address besides the person, replacing those it had: to add someone, give the addresses " +
			"calendar_events shows too; otherwise only those the person named"),
		"notifyAttendees": flag("Send Google's invitation, or its update, to the attendees; only when the person asked for it"),
	}
}

// eventIDProp names the event a change is of.
var eventIDProp = str(1000, "The event's id from calendar_events")

// fileIDProp names a Drive file or document by its id or link.
func fileIDProp(of string) map[string]any {
	return str(300, "The "+of+"'s id or its link")
}

// formulasAsked ends the description of each formulas flag: entering
// formulas is an exception the person asks for and confirms.
const formulasAsked = "; only when the person asked for formulas. The person always confirms it."

// valuesProp are a range's values, row by row.
var valuesProp = list(list(map[string]any{"type": "string"}, 200, ""), 1000,
	"Rows of cells, entered as they are: text starting with = stays text unless formulas is set")

// mailProps are what a mail of the person takes: a reply to a mail of
// theirs, or a new mail to the recipients the person named.
func mailProps() map[string]any {
	return map[string]any{
		"mailId":   str(200, "The mail it answers, by its id or Gmail link: its recipients come from that mail, in its thread"),
		"replyAll": flag("With mailId: answer everyone the mail went to, not only its sender"),
		"to":       addresses("Without mailId: the recipients the person named"),
		"cc":       addresses("Without mailId: copies the person named"),
		"subject":  str(998, "Without mailId: the subject"),
		"text":     str(20000, "The text, plain"),
	}
}

// writeSpecs are the specs of the tools that write, and of the reads of a
// document's structure they need.
var writeSpecs = map[string]module.AssistantTool{
	ToolCalendarCreate: {
		Name: ToolCalendarCreate, Needs: identity.ScopeCalendarWrite, Group: module.ToolGroupCalendar, Writes: true, Sends: true,
		Destinations: attendees,
		Description: "Create an event in one of the asking person's own calendars. Invite attendees and notify them only when the person asked. " +
			"The person confirms the call. Returns the event with its id and link.",
		Schema: object(eventProps(), "title", "start", "end"),
	},
	ToolCalendarUpdate: {
		Name: ToolCalendarUpdate, Needs: identity.ScopeCalendarWrite, Group: module.ToolGroupCalendar, Writes: true, Sends: true,
		Destinations: eventChange,
		Description: "Change an event of the asking person's own calendars by its id from calendar_events: only the fields given change. " +
			"The person confirms the call.",
		Schema: object(func() map[string]any { p := eventProps(); p["eventId"] = eventIDProp; return p }(), "eventId"),
	},
	ToolCalendarDelete: {
		Name: ToolCalendarDelete, Needs: identity.ScopeCalendarWrite, Group: module.ToolGroupCalendar, Writes: true, Sends: true,
		Destinations: []module.ToolDestination{event},
		Description:  "Delete an event of the asking person's own calendars by its id from calendar_events. The person confirms the call.",
		Schema: object(map[string]any{
			"eventId": eventIDProp, "calendarId": str(1024, "Its calendar, the primary when left out"),
			"notifyAttendees": flag("Tell the attendees it is called off"),
		}, "eventId"),
	},
	ToolDriveCreate: {
		Name: ToolDriveCreate, Needs: identity.ScopeDriveWrite, Group: module.ToolGroupDrive, Writes: true, Sends: true,
		GuardWhen: formulas, Destinations: []module.ToolDestination{folder("parentId")},
		Description: "Create a file in the asking person's Google Drive: a Google document from plain text, a spreadsheet from CSV, " +
			"an empty presentation, a folder or a text file. Format a document with docs_edit, fill a presentation with slides_edit. " +
			"The person confirms the call. Returns the file with its id and link.",
		Schema: object(map[string]any{
			"name":     str(255, "The file's name"),
			"kind":     map[string]any{"type": "string", "enum": []string{"document", "spreadsheet", "presentation", "folder", "text"}},
			"text":     str(1_000_000, "A document's or a text file's text, a spreadsheet's CSV"),
			"parentId": fileIDProp("folder to put it into; My Drive when left out"),
			"formulas": flag("Enter a spreadsheet's cells as a person types them, so formulas (starting with =) run" + formulasAsked),
		}, "name", "kind"),
	},
	ToolDriveUpdate: {
		Name: ToolDriveUpdate, Needs: identity.ScopeDriveWrite, Group: module.ToolGroupDrive, Writes: true, Sends: true,
		Destinations: []module.ToolDestination{file[0], folder("parentId")},
		Description: "Rename a file in the asking person's Google Drive, move it into another folder, or replace the whole content of a " +
			"Google document (plain text) or a text file. To change parts of a document use docs_edit; a spreadsheet's values, sheets_edit. " +
			"The person confirms the call.",
		Schema: object(map[string]any{
			"fileId": fileIDProp("file"), "name": str(255, "Its new name"), "parentId": fileIDProp("folder to move it into"),
			"text": str(1_000_000, "Its new content, replacing all of it"),
		}, "fileId"),
	},
	ToolDocsRead: {
		Name: ToolDocsRead, Needs: identity.ScopeDocumentsRead, Group: module.ToolGroupDocuments,
		Description: "Read a Google document of the asking person with its structure: each paragraph and table with its style " +
			"(TITLE, HEADING_1 …) and its start and end index, which docs_edit takes. Name and link the document in your answer.",
		Schema: object(map[string]any{"fileId": fileIDProp("document")}, "fileId"),
	},
	ToolDocsEdit: {
		Name: ToolDocsEdit, Needs: identity.ScopeDocumentsWrite, Group: module.ToolGroupDocuments, Writes: true, Sends: true,
		Destinations: file,
		Description: "Edit a Google document of the asking person, all edits or none, in order: insert text at an index from docs_read " +
			"(the end without one), replace every occurrence of a text, delete from start to end, or set the paragraphs from start to end " +
			"to a style. An edit shifts the indexes after it: give edits from the end of the document backwards. The person confirms the call.",
		Schema: object(map[string]any{
			"fileId": fileIDProp("document"),
			"edits": list(map[string]any{
				"type": "object", "additionalProperties": false, "required": []string{"op"},
				"properties": map[string]any{
					"op":        map[string]any{"type": "string", "enum": []string{"insert", "replace", "delete", "style"}},
					"index":     map[string]any{"type": "integer", "minimum": 1, "description": "insert: where"},
					"start":     map[string]any{"type": "integer", "minimum": 1, "description": "delete, style: from"},
					"end":       map[string]any{"type": "integer", "minimum": 1, "description": "delete, style: to (exclusive)"},
					"text":      str(100_000, "insert: the text; replace: what replaces find"),
					"find":      str(1000, "replace: the text to replace"),
					"matchCase": flag("replace: match case"),
					"style": map[string]any{"type": "string", "enum": []string{"NORMAL_TEXT", "TITLE", "SUBTITLE", "HEADING_1", "HEADING_2", "HEADING_3", "HEADING_4"},
						"description": "style: the paragraph style"},
				},
			}, MaxEdits, "The edits"),
		}, "fileId", "edits"),
	},
	ToolSheetsRead: {
		Name: ToolSheetsRead, Needs: identity.ScopeDocumentsRead, Group: module.ToolGroupDocuments,
		Description: "Read a Google spreadsheet of the asking person: its sheets with their size, and the values of ranges in A1 " +
			"notation ('Sheet 1'!A1:D20), the first sheet's when none is given. Name and link the spreadsheet in your answer.",
		Schema: object(map[string]any{
			"fileId": fileIDProp("spreadsheet"),
			"ranges": list(map[string]any{"type": "string", "maxLength": 200}, 10, "Ranges in A1 notation"),
		}, "fileId"),
	},
	ToolSheetsEdit: {
		Name: ToolSheetsEdit, Needs: identity.ScopeDocumentsWrite, Group: module.ToolGroupDocuments, Writes: true, Sends: true,
		GuardWhen: formulas, Destinations: file,
		Description: "Edit a Google spreadsheet of the asking person, in order: set the values of a range, append rows after the " +
			"table in a range, clear a range, or add a sheet. An edit that fails leaves those before it done. The person confirms the call.",
		Schema: object(map[string]any{
			"fileId": fileIDProp("spreadsheet"),
			"edits": list(map[string]any{
				"type": "object", "additionalProperties": false, "required": []string{"op"},
				"properties": map[string]any{
					"op":     map[string]any{"type": "string", "enum": []string{"set", "append", "clear", "addSheet"}},
					"range":  str(200, "set, append, clear: the range in A1 notation"),
					"values": valuesProp,
					"title":  str(100, "addSheet: the new sheet's title"),
				},
			}, MaxEdits, "The edits"),
			"formulas": flag("Enter the values as a person types them, so formulas (starting with =) run" + formulasAsked),
		}, "fileId", "edits"),
	},
	ToolSlidesRead: {
		Name: ToolSlidesRead, Needs: identity.ScopeDocumentsRead, Group: module.ToolGroupDocuments,
		Description: "Read a Google Slides presentation of the asking person: each slide with its shapes, tables and images, " +
			"their ids (which slides_edit takes), kinds (TITLE, BODY, TEXT_BOX …) and text. Name and link it in your answer.",
		Schema: object(map[string]any{"fileId": fileIDProp("presentation")}, "fileId"),
	},
	ToolSlidesEdit: {
		Name: ToolSlidesEdit, Needs: identity.ScopeDocumentsWrite, Group: module.ToolGroupDocuments, Writes: true, Sends: true,
		Destinations: file,
		Description: "Edit a Google Slides presentation of the asking person, all edits or none, in order: replace every occurrence " +
			"of a text, set the text of a shape by its id from slides_read, delete a slide or shape, or add a slide with a title " +
			"and body text at the end. The person confirms the call.",
		Schema: object(map[string]any{
			"fileId": fileIDProp("presentation"),
			"edits": list(map[string]any{
				"type": "object", "additionalProperties": false, "required": []string{"op"},
				"properties": map[string]any{
					"op":        map[string]any{"type": "string", "enum": []string{"replace", "setText", "delete", "addSlide"}},
					"objectId":  str(100, "setText, delete: the shape's or slide's id"),
					"find":      str(1000, "replace: the text to replace"),
					"matchCase": flag("replace: match case"),
					"text":      str(20_000, "replace: what replaces find; setText: the shape's text; addSlide: the body"),
					"title":     str(1000, "addSlide: the title"),
				},
			}, MaxEdits, "The edits"),
		}, "fileId", "edits"),
	},
	ToolMyMailDraft: {
		Name: ToolMyMailDraft, Needs: identity.ScopeMyMailWrite, Group: module.ToolGroupMail, Writes: true,
		Description: "Put a mail into the asking person's Gmail as a draft, which they check and send there: a reply to one of their " +
			"mails (mailId, its recipients from that mail) or a new mail to the recipients they named. The person confirms the call. " +
			"Returns a link that opens the draft.",
		Schema: object(mailProps(), "text"),
	},
	ToolMyMailSend: {
		Name: ToolMyMailSend, Needs: identity.ScopeMyMailWrite, Group: module.ToolGroupMail, Writes: true, Sends: true,
		Destinations: recipients,
		Description: "Send a mail from the asking person's Gmail: a reply to one of their mails (mailId, its recipients from that " +
			"mail, in its thread) or a new mail to the recipients they named. Only when the person asked to send it; the person " +
			"confirms the call. Returns the sent mail's link.",
		Schema: object(mailProps(), "text"),
	},
	ToolMyMailModify: {
		Name: ToolMyMailModify, Needs: identity.ScopeMyMailWrite, Group: module.ToolGroupMail, Writes: true,
		Description: "Change the labels of one of the asking person's mails, or of its whole thread: archive (remove INBOX), mark " +
			"read (remove UNREAD) or unread (add UNREAD), star (STARRED), mark important (IMPORTANT), or add or remove one of " +
			"their own labels by name. Never deletes. The person confirms the call.",
		Schema: object(map[string]any{
			"mailId":   str(200, "The mail, by its id or Gmail link"),
			"threadId": str(64, "Instead of mailId: every mail of this thread"),
			"add":      list(map[string]any{"type": "string", "maxLength": 225}, 10, "Labels to add, by name"),
			"remove":   list(map[string]any{"type": "string", "maxLength": 225}, 10, "Labels to remove, by name"),
		}),
	},
}

// The destinations of the writing tools (module.ToolDestination): where
// a call sends, which the person's always-allow rules match (docs/explanation/trust-rules.md).
var (
	attendees = []module.ToolDestination{{Input: "attendees", Kind: module.DestinationMail}}
	// event is the event a change or deletion may tell its attendees of.
	event       = module.ToolDestination{Input: "eventId", Kind: module.DestinationEvent, Format: EventID}
	eventChange = []module.ToolDestination{attendees[0], event}
	file        = []module.ToolDestination{{Input: "fileId", Kind: module.DestinationFile, Format: DriveFileID}}
	recipients  = []module.ToolDestination{
		{Input: "to", Kind: module.DestinationMail}, {Input: "cc", Kind: module.DestinationMail},
		{Input: "mailId", Kind: module.DestinationThread, Format: MailID},
	}
	// formulas are entered as typed, which may fetch URLs: a guarded
	// action.
	formulas = map[string]module.Guard{"formulas": module.GuardFormulas}
)

// folder is the Drive folder input names.
func folder(input string) module.ToolDestination {
	return module.ToolDestination{Input: input, Kind: module.DestinationFolder, Format: DriveFileID}
}
