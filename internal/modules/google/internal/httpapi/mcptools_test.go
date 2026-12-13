// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"reflect"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/httpapi"
)

// Every assistant tool is an MCP tool of the same spec, with its title,
// the operation it calls, whether it may delete or overwrite, and the
// type that operation answers.
func TestEveryAssistantToolIsAnMCPTool(t *testing.T) {
	type want struct {
		title, operation string
		destructive      bool
		answer           any
	}
	wants := map[string]want{
		google.ToolCalendarFreeBusy: {"Read when I am busy", "getCalendarFreeBusy", false, api.CalendarFreeBusy{}},
		google.ToolCalendarEvents:   {"Read my calendar events", "listCalendarEvents", false, api.CalendarEventList{}},
		google.ToolCalendarCreate:   {"Create an event in my calendar", "createCalendarEvent", false, api.CalendarEventWritten{}},
		google.ToolCalendarUpdate:   {"Change an event in my calendar", "updateCalendarEvent", false, api.CalendarEventWritten{}},
		google.ToolCalendarDelete:   {"Delete an event in my calendar", "deleteCalendarEvent", true, nil},
		google.ToolDriveSearch:      {"Search my Google Drive", "searchDriveFiles", false, api.DriveFileList{}},
		google.ToolDriveRead:        {"Read a file in my Google Drive", "readDriveFile", false, api.DriveFileText{}},
		google.ToolDriveCreate:      {"Create a file in my Google Drive", "createDriveFile", false, api.DriveFileWritten{}},
		google.ToolDriveUpdate:      {"Rename, move or rewrite a file in my Google Drive", "updateDriveFile", true, api.DriveFileWritten{}},
		google.ToolDocsRead:         {"Read a Google document's structure", "readDocument", false, api.DocumentStructure{}},
		google.ToolDocsEdit:         {"Edit a Google document", "editDocument", true, api.DocumentEdited{}},
		google.ToolSheetsRead:       {"Read a Google spreadsheet", "readDocument", false, api.DocumentStructure{}},
		google.ToolSheetsEdit:       {"Edit a Google spreadsheet", "editDocument", true, api.DocumentEdited{}},
		google.ToolSlidesRead:       {"Read a Google Slides presentation", "readDocument", false, api.DocumentStructure{}},
		google.ToolSlidesEdit:       {"Edit a Google Slides presentation", "editDocument", true, api.DocumentEdited{}},
		google.ToolMyMailSearch:     {"Search my mail", "searchMyMail", false, api.MyMailList{}},
		google.ToolMyMailRead:       {"Read a mail of mine", "readMyMail", false, api.MyMailText{}},
		google.ToolMyMailThread:     {"Read a mail thread of mine", "readMyMailThread", false, api.MyMailThread{}},
		google.ToolMyMailAttachment: {"Read a file of a mail of mine", "readMyMailAttachment", false, api.MyMailAttachmentText{}},
		google.ToolMyMailDraft:      {"Put a mail into my Gmail as a draft", "createMyMailDraft", false, api.MyMailComposed{}},
		google.ToolMyMailSend:       {"Send a mail from my Gmail", "sendMyMail", false, api.MyMailComposed{}},
		google.ToolMyMailModify:     {"Label, archive or mark a mail of mine", "changeMyMailLabels", false, api.MyMailLabeled{}},
	}
	tools := httpapi.MCPTools()
	if len(tools) != len(google.AssistantToolSpecs) {
		t.Errorf("%d MCP tools of %d assistant tools", len(tools), len(google.AssistantToolSpecs))
	}
	for _, tool := range tools {
		w, ok := wants[tool.Name]
		got := want{tool.Title, tool.Operation, tool.Destructive, tool.Answer}
		if !ok || !reflect.DeepEqual(got, w) || !reflect.DeepEqual(tool.AssistantTool, google.AssistantToolSpecs[tool.Name]) || tool.Arguments == nil {
			t.Errorf("%s: %+v, want %+v of its spec", tool.Name, got, w)
		}
		if tool.Answer == nil && tool.Done == "" {
			t.Errorf("%s answers nothing and says nothing done", tool.Name)
		}
	}
}

// A tool's input becomes its operation's arguments as call_api takes
// them; a file's or a mail's link becomes its id, and a Gmail link names
// the account unless the input does.
func TestAnMCPToolsInputBecomesItsOperationsArguments(t *testing.T) {
	const mail = "https://mail.google.com/mail/u/0/?authuser=ada@example.net#inbox/18c0ffee"
	type fields = map[string]any
	for name, c := range map[string]struct{ in, want fields }{
		google.ToolCalendarFreeBusy: {fields{"from": "f", "to": "t"}, fields{"from": "f", "to": "t", "account": ""}},
		google.ToolCalendarCreate:   {fields{"title": "t"}, fields{"body": fields{"title": "t"}}},
		google.ToolCalendarUpdate:   {fields{"eventId": "e1", "title": "t"}, fields{"eventId": "e1", "body": fields{"title": "t"}}},
		google.ToolCalendarDelete: {
			fields{"eventId": "e1", "calendarId": "c1", "notifyAttendees": true},
			fields{"eventId": "e1", "calendarId": "c1", "account": "", "notifyAttendees": true},
		},
		google.ToolDriveSearch: {fields{"query": "x"}, fields{"q": "x", "account": ""}},
		google.ToolDriveRead: {
			fields{"fileId": "https://docs.google.com/document/d/1AbC_x-9/edit", "account": "a@b.c"}, fields{"fileId": "1AbC_x-9", "account": "a@b.c"},
		},
		google.ToolDriveCreate: {
			fields{"name": "n", "parentId": "https://drive.google.com/drive/folders/x?id=F1"}, fields{"body": fields{"name": "n", "parentId": "F1"}},
		},
		google.ToolDriveUpdate: {
			fields{"fileId": "https://drive.google.com/file/d/F2/view", "name": "n"}, fields{"fileId": "F2", "body": fields{"name": "n"}},
		},
		google.ToolSheetsRead: {
			fields{"fileId": "S1", "ranges": []any{"A1:B2"}}, fields{"fileId": "S1", "kind": "spreadsheet", "account": "", "range": []any{"A1:B2"}},
		},
		google.ToolSlidesEdit: {
			fields{"fileId": "P1", "edits": []any{}}, fields{"fileId": "P1", "body": fields{"edits": []any{}, "kind": "presentation"}},
		},
		google.ToolMyMailSearch: {fields{"query": "from:x"}, fields{"q": "from:x", "account": ""}},
		google.ToolMyMailRead:   {fields{"mailId": mail}, fields{"mailId": "18c0ffee", "account": "ada@example.net"}},
		google.ToolMyMailThread: {fields{"threadId": "t1"}, fields{"threadId": "t1", "account": ""}},
		google.ToolMyMailAttachment: {
			fields{"mailId": mail, "attachmentId": "a1", "account": "z@b.c"}, fields{"mailId": "18c0ffee", "account": "z@b.c", "attachmentId": "a1"},
		},
		google.ToolMyMailDraft: {
			fields{"mailId": mail, "text": "b"}, fields{"body": fields{"mailId": "18c0ffee", "account": "ada@example.net", "text": "b"}},
		},
	} {
		tool := mcpTool(t, name)
		if got := tool.Arguments(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func mcpTool(t *testing.T, name string) module.MCPTool {
	t.Helper()
	for _, tool := range httpapi.MCPTools() {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("no MCP tool %s", name)
	return module.MCPTool{}
}
