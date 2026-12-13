// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"cmp"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// MCPTools are the assistant tools (google.AssistantToolSpecs) as the MCP
// server offers them (module.MCPTool): each calls the operation of this
// package behind it with the key's rights. A tool takes a file's or a
// mail's link for its id, as the assistant's tool does.
func MCPTools() []module.MCPTool {
	return []module.MCPTool{
		reading(google.ToolCalendarFreeBusy, "Read when I am busy", "getCalendarFreeBusy", api.CalendarFreeBusy{}, timeRange),
		reading(google.ToolCalendarEvents, "Read my calendar events", "listCalendarEvents", api.CalendarEventList{}, timeRange),
		reading(google.ToolDriveSearch, "Search my Google Drive", "searchDriveFiles", api.DriveFileList{}, search),
		reading(google.ToolDriveRead, "Read a file in my Google Drive", "readDriveFile", api.DriveFileText{}, func(in fields) fields {
			return fields{"fileId": google.DriveFileIDOf(text(in, "fileId")), "account": text(in, "account")}
		}),
		reading(google.ToolMyMailSearch, "Search my mail", "searchMyMail", api.MyMailList{}, search),
		reading(google.ToolMyMailRead, "Read a mail of mine", "readMyMail", api.MyMailText{}, func(in fields) fields {
			return mailParams(text(in, "mailId"), text(in, "account"))
		}),
		reading(google.ToolMyMailThread, "Read a mail thread of mine", "readMyMailThread", api.MyMailThread{}, func(in fields) fields {
			return fields{"threadId": text(in, "threadId"), "account": text(in, "account")}
		}),
		reading(google.ToolMyMailAttachment, "Read a file of a mail of mine", "readMyMailAttachment", api.MyMailAttachmentText{}, func(in fields) fields {
			params := mailParams(text(in, "mailId"), text(in, "account"))
			params["attachmentId"] = text(in, "attachmentId")
			return params
		}),
		writing(google.ToolCalendarCreate, "Create an event in my calendar", false, "createCalendarEvent", api.CalendarEventWritten{}, body),
		writing(google.ToolCalendarUpdate, "Change an event in my calendar", false, "updateCalendarEvent", api.CalendarEventWritten{}, func(in fields) fields {
			id := take(in, "eventId")
			return fields{"eventId": id, "body": in}
		}),
		{
			AssistantTool: google.AssistantToolSpecs[google.ToolCalendarDelete], Title: "Delete an event in my calendar", Destructive: true,
			Operation: "deleteCalendarEvent", Done: "deleted",
			Arguments: func(in fields) fields {
				return fields{
					"eventId": take(in, "eventId"), "calendarId": take(in, "calendarId"), "account": take(in, "account"),
					"notifyAttendees": in["notifyAttendees"],
				}
			},
		},
		writing(google.ToolDriveCreate, "Create a file in my Google Drive", false, "createDriveFile", api.DriveFileWritten{}, func(in fields) fields {
			driveIDs(in)
			return fields{"body": in}
		}),
		writing(google.ToolDriveUpdate, "Rename, move or rewrite a file in my Google Drive", true, "updateDriveFile", api.DriveFileWritten{},
			func(in fields) fields {
				driveIDs(in)
				id := take(in, "fileId")
				return fields{"fileId": id, "body": in}
			}),
		reading(google.ToolDocsRead, "Read a Google document's structure", "readDocument", api.DocumentStructure{}, documentRead("document")),
		writing(google.ToolDocsEdit, "Edit a Google document", true, "editDocument", api.DocumentEdited{}, documentEdit("document")),
		reading(google.ToolSheetsRead, "Read a Google spreadsheet", "readDocument", api.DocumentStructure{}, documentRead("spreadsheet")),
		writing(google.ToolSheetsEdit, "Edit a Google spreadsheet", true, "editDocument", api.DocumentEdited{}, documentEdit("spreadsheet")),
		reading(google.ToolSlidesRead, "Read a Google Slides presentation", "readDocument", api.DocumentStructure{}, documentRead("presentation")),
		writing(google.ToolSlidesEdit, "Edit a Google Slides presentation", true, "editDocument", api.DocumentEdited{}, documentEdit("presentation")),
		writing(google.ToolMyMailDraft, "Put a mail into my Gmail as a draft", false, "createMyMailDraft", api.MyMailComposed{}, mailBody),
		writing(google.ToolMyMailSend, "Send a mail from my Gmail", false, "sendMyMail", api.MyMailComposed{}, mailBody),
		writing(google.ToolMyMailModify, "Label, archive or mark a mail of mine", false, "changeMyMailLabels", api.MyMailLabeled{}, mailBody),
	}
}

// fields is a tool's input, as its spec describes it, or an operation's
// arguments.
type fields = map[string]any

func reading(name, title, operation string, answer any, arguments func(fields) fields) module.MCPTool {
	return module.MCPTool{
		AssistantTool: google.AssistantToolSpecs[name], Title: title, Operation: operation, Answer: answer, Arguments: arguments,
	}
}

func writing(name, title string, destructive bool, operation string, answer any, arguments func(fields) fields) module.MCPTool {
	t := reading(name, title, operation, answer, arguments)
	t.Destructive = destructive
	return t
}

// text is the string input name, "" when it is none.
func text(in fields, name string) string {
	s, _ := in[name].(string)
	return s
}

// take removes name from in and answers it as a string.
func take(in fields, name string) string {
	s := text(in, name)
	delete(in, name)
	return s
}

func timeRange(in fields) fields {
	return fields{"from": text(in, "from"), "to": text(in, "to"), "account": text(in, "account")}
}

func search(in fields) fields {
	return fields{"q": text(in, "query"), "account": text(in, "account")}
}

func body(in fields) fields { return fields{"body": in} }

// mailParams address the mail of a link or an id: the account given wins
// over the one a link names.
func mailParams(mailID, account string) fields {
	return fields{"mailId": google.MailIDOf(mailID), "account": cmp.Or(account, google.MailAccountOf(mailID))}
}

// mailBody takes a mail's Gmail link as the mail and its mailbox.
func mailBody(in fields) fields {
	if link, ok := in["mailId"].(string); ok {
		in["mailId"] = google.MailIDOf(link)
		if account := cmp.Or(take(in, "account"), google.MailAccountOf(link)); account != "" {
			in["account"] = account
		}
	}
	return fields{"body": in}
}

// driveIDs turns the file and folder links in in into their ids.
func driveIDs(in fields) {
	for _, name := range []string{"fileId", "parentId"} {
		if v, ok := in[name].(string); ok {
			in[name] = google.DriveFileIDOf(v)
		}
	}
}

// documentRead reads a file of kind, a spreadsheet's ranges too.
func documentRead(kind string) func(fields) fields {
	return func(in fields) fields {
		return fields{"fileId": google.DriveFileIDOf(take(in, "fileId")), "kind": kind, "account": take(in, "account"), "range": in["ranges"]}
	}
}

// documentEdit edits a file of kind.
func documentEdit(kind string) func(fields) fields {
	return func(in fields) fields {
		id := google.DriveFileIDOf(take(in, "fileId"))
		in["kind"] = kind
		return fields{"fileId": id, "body": in}
	}
}
