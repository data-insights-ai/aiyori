// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
)

// A copy gets no link previews on the other side when they were off where
// it was written: its author or the workspace turned them off, or it is
// an assistant's answer, whose links could carry out what the assistant
// read. What counts is the switch when the message was posted, so one
// turned on before a late delivery does not reach it. The receiving
// side's chat reports it to its previews (LinkSource).
func TestACopyKeepsTheOriginsLinkPreviewSwitch(t *testing.T) {
	s := shared(t, nil)
	if _, src := s.copyOf(t, "https://a.example.com"); src.NoPreviews || !src.ChannelPreviews {
		t.Errorf("all on: %+v", src)
	}
	s.a.authors[s.aID] = true
	late := s.post(t, "https://late.example.com")
	s.a.authors[s.aID] = false // turned on again before the delivery
	deliver(t, s.a, s.aChan.ID, late.ID)
	if src := s.source(t, late.ID); !src.NoPreviews {
		t.Errorf("the author's off when posted: %+v", src)
	}
	s.a.rules.previewsOff = true
	if _, src := s.copyOf(t, "https://w.example.com"); !src.NoPreviews {
		t.Errorf("the workspace's off: %+v", src)
	}
	s.a.rules.previewsOff = false
	answer := s.post(t, "https://answer.example.com/?d=what+it+read")
	if err := s.a.chatStore.SetAnswer(t.Context(), answer.ID, chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, answer.ID)
	if src := s.source(t, answer.ID); !src.NoPreviews {
		t.Errorf("an answer: %+v", src)
	}
}

// A channel's switch reaches the copies of its messages, and an edit
// carries the switch as it is then.
func TestACopyKeepsItsChannelsLinkPreviewSwitch(t *testing.T) {
	s := shared(t, nil)
	first, _ := s.copyOf(t, "https://a.example.com")
	if _, err := s.a.chats.UpdateChannel(s.aCtx, s.aChan.ID, channels.ChannelChange{LinkPreviews: new(false)}); err != nil {
		t.Fatal(err)
	}
	if _, src := s.copyOf(t, "https://c.example.com"); !src.NoPreviews {
		t.Errorf("the channel's off: %+v", src)
	}
	text := "https://a.example.com and https://d.example.com"
	s.a.now = s.a.now.Add(time.Minute) // an edit is newer than the post
	s.b.now = s.a.now
	if _, err := s.a.chats.Edit(s.aCtx, first.ID, &text); err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, first.ID)
	if src := s.source(t, first.ID); !src.NoPreviews {
		t.Errorf("edited with the channel off: %+v", src)
	}
}

// A message posted while its author's switch was off stays off: turned on
// again and edited to add a link before a delayed delivery, its copy still
// gets no previews.
func TestACopyOfAMessageEditedAfterTheSwitchIsOnAgainStaysOff(t *testing.T) {
	s := shared(t, nil)
	s.a.authors[s.aID] = true
	m := s.post(t, "https://a.example.com")
	s.a.authors[s.aID] = false
	text := "https://a.example.com and https://b.example.com"
	s.a.now = s.a.now.Add(time.Minute)
	s.b.now = s.a.now
	if _, err := s.a.chats.Edit(s.aCtx, m.ID, &text); err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, m.ID)
	if src := s.source(t, m.ID); !src.NoPreviews {
		t.Errorf("edited once on again, delivered late: %+v", src)
	}
}

// post posts text in Acme's shared channel as its admin.
func (s sides) post(t *testing.T, text string) chat.MessageView {
	t.Helper()
	m, err := s.a.chats.Post(s.aCtx, s.aChan.ID, chat.NewMessage{Markdown: text})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// copyOf posts text, delivers it and returns what Beta's chat says of the
// copy.
func (s sides) copyOf(t *testing.T, text string) (chat.MessageView, chat.LinkSource) {
	t.Helper()
	m := s.post(t, text)
	deliver(t, s.a, s.aChan.ID, m.ID)
	return m, s.source(t, m.ID)
}

// source is what Beta's chat says of the copy of Acme's message id.
func (s sides) source(t *testing.T, id uuid.UUID) chat.LinkSource {
	t.Helper()
	copied, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	src, err := s.b.chats.LinkSource(t.Context(), copied.ID)
	if err != nil {
		t.Fatal(err)
	}
	return src
}
