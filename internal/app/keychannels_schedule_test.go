// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"encoding/json/v2"
	"maps"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// seedSchedule gives the owner a draft, a scheduled message and a
// reminder in each of the two channels, and a text reminder, through the
// schedule's operations, and returns the ids of those outside the key's
// channel for the walk.
func (w *keyWorld) seedSchedule(t *testing.T) map[string]string {
	t.Helper()
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	token := w.fullKey(t)
	later := `"` + time.Now().Add(time.Hour).Format(time.RFC3339) + `"`
	created := func(method, path, body string, want int) uuid.UUID {
		t.Helper()
		rec := w.callWith(t, token, method, path, body)
		var item struct {
			ID uuid.UUID `json:"id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &item); rec.Code != want || err != nil {
			t.Fatalf("%s %s: %d %s, %v", method, path, rec.Code, rec.Body, err)
		}
		return item.ID
	}
	ids := map[string]string{}
	for _, channelID := range []uuid.UUID{w.allowed, w.other} {
		channel := `"channelId":"` + channelID.String() + `"`
		d := created(http.MethodPut, "/drafts", `{`+channel+`,"markdown":"draft"}`, http.StatusOK)
		m := created(http.MethodPost, "/scheduled-messages", `{`+channel+`,"markdown":"later","sendAt":`+later+`}`, http.StatusCreated)
		posted, err := w.app.chatParts.Messages.Post(session, channelID, chat.NewMessage{Markdown: "remember me"})
		if err != nil {
			t.Fatal(err)
		}
		r := created(http.MethodPost, "/reminders", `{"messageId":"`+posted.ID.String()+`","remindAt":`+later+`}`, http.StatusCreated)
		ids["{draftId}"], ids["{scheduledMessageId}"], ids["{reminderId}"] = d.String(), m.String(), r.String()
	}
	created(http.MethodPost, "/reminders", `{"text":"call Bob","remindAt":`+later+`}`, http.StatusCreated)
	return ids
}

// scheduleBodies name the other channel or its message, so the
// operations that take one in their body answer 404.
func (w keyWorld) scheduleBodies() map[string]string {
	later := `"` + time.Now().Add(time.Hour).Format(time.RFC3339) + `"`
	other := `"` + w.other.String() + `"`
	return map[string]string{
		"SaveDraft":              `{"channelId":` + other + `,"markdown":"x"}`,
		"ScheduleMessage":        `{"channelId":` + other + `,"markdown":"x","sendAt":` + later + `}`,
		"ProposeMessage":         `{"channelId":` + other + `,"markdown":"x"}`,
		"CreateReminder":         `{"messageId":"` + w.message.String() + `","remindAt":` + later + `}`,
		"UpdateScheduledMessage": `{"markdown":"x"}`, "UpdateReminder": `{"text":"x"}`,
	}
}

// The schedule's listings show only what is in the key's channel (a text
// reminder is in none), and a text reminder is refused to such a key.
func (w keyWorld) scheduleListsShowOnlyTheKeysChannel(t *testing.T) {
	t.Helper()
	var drafts api.DraftList
	var scheduled api.ScheduledMessageList
	var reminders api.ReminderList
	for path, list := range map[string]any{"/drafts": &drafts, "/scheduled-messages": &scheduled, "/reminders": &reminders} {
		rec := w.call(t, http.MethodGet, path, "")
		if err := json.Unmarshal(rec.Body.Bytes(), list); err != nil {
			t.Fatalf("%s: %v %s", path, err, rec.Body)
		}
	}
	if len(drafts.Items) != 1 || uuid.UUID(drafts.Items[0].ChannelId) != w.allowed {
		t.Errorf("drafts %+v, want only the key's channel", drafts.Items)
	}
	if len(scheduled.Items) != 1 || uuid.UUID(scheduled.Items[0].ChannelId) != w.allowed {
		t.Errorf("scheduled %+v, want only the key's channel", scheduled.Items)
	}
	if len(reminders.Items) != 1 || reminders.Items[0].ChannelId == nil || uuid.UUID(*reminders.Items[0].ChannelId) != w.allowed {
		t.Errorf("reminders %+v, want only the key's channel", reminders.Items)
	}
	var summary api.ScheduleSummary
	if err := json.Unmarshal(w.call(t, http.MethodGet, "/schedule-summary", "").Body.Bytes(), &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Drafts != 1 || summary.Scheduled != 1 || len(summary.DraftChannelIds) != 1 || uuid.UUID(summary.DraftChannelIds[0]) != w.allowed {
		t.Errorf("summary %+v, want only the key's channel", summary)
	}
	later := `"` + time.Now().Add(time.Hour).Format(time.RFC3339) + `"`
	if rec := w.call(t, http.MethodPost, "/reminders", `{"text":"x","remindAt":`+later+`}`); rec.Code != http.StatusForbidden {
		t.Errorf("a text reminder: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(t, http.MethodPut, "/drafts", `{"channelId":"`+w.allowed.String()+`","markdown":"x"}`); rec.Code != http.StatusOK {
		t.Errorf("a draft in the key's channel: %d %s", rec.Code, rec.Body)
	}
}

// moreUnscoped are further operations that name no channel in their path.
// The schedule's listings keep the key's channels
// (scheduleListsShowOnlyTheKeysChannel), and every module lists what waits
// for the owner (listProposals) within the key's channels alone, none in no
// channel (a skill's); what takes a channel or message
// in its body names the other one; only a person's service account
// proposes a message, so the walk's person is refused before its channel. Custom emoji are the workspace's, like
// the directory: the key lists and reacts with them but adds and deletes
// none. GIF search names no channel and is off here. Only a connected
// MCP tool asks for its owner's reading, so the walk's key is refused.
var moreUnscoped = map[string]int{
	"ListDrafts": http.StatusOK, "ListScheduledMessages": http.StatusOK, "ListReminders": http.StatusOK, "GetScheduleSummary": http.StatusOK,
	"SaveDraft": http.StatusNotFound, "ScheduleMessage": http.StatusNotFound, "CreateReminder": http.StatusNotFound,
	"ListProposals": http.StatusOK, "ProposeMessage": http.StatusForbidden,
	"ListCustomEmoji": http.StatusOK, "SearchGifs": http.StatusNotFound,
	"RequestOwnerAccess": http.StatusForbidden,
	// The kinds of live block and their parameters are the same for everyone.
	"ListLiveBlocks": http.StatusOK,
}

// withSchedule seeds the schedule's items in the other channel and adds
// their ids and the bodies of its operations to the walk's.
func (w *keyWorld) withSchedule(t *testing.T, ids, bodies map[string]string) {
	t.Helper()
	maps.Copy(ids, w.seedSchedule(t))
	maps.Copy(bodies, w.scheduleBodies())
}
