// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi answers the chat operations of api/openapi.yaml (tag
// "chat") by calling the chat service.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/acknowledging"
	"github.com/data-insights-ai/aiyori/internal/chat/answers"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/forms"
	"github.com/data-insights-ai/aiyori/internal/chat/grouplinks"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/labels"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/chat/sidebar"
	"github.com/data-insights-ai/aiyori/internal/chat/statistics"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Handlers implements the chat part of api.StrictServerInterface.
type Handlers struct {
	service *chat.Service
	parts   Parts
}

// Parts are the services of chat's parts (internal/chat/<part>) whose
// operations these handlers serve, and only those: never a part that checks
// no caller (parts_test.go).
type Parts struct {
	Presence   *presence.Service
	Search     *search.Service
	Reactions  *reactions.Service
	Acks       *acknowledging.Service
	Files      *files.Service
	Statistics *statistics.Service
	Organizing *organizing.Service
	Sidebar    *sidebar.Service
	Reading    *reading.Service
	Forms      *forms.Service
	Channels   *channels.Service
	GroupLinks *grouplinks.Service
	Labels     *labels.Service
	History    *history.Service
	Changes    *changes.Service
	Messages   *messages.Service
	Answers    *answers.Service
	// Polls serves sealed polls' ballots and closing; the rest of it (the
	// poll round, Outcome) checks no caller and is never called here.
	Polls *polls.Service
}

// NewHandlers returns the handlers on service and its parts.
func NewHandlers(service *chat.Service, parts Parts) *Handlers {
	return &Handlers{service: service, parts: parts}
}

// Status maps a chat error to its HTTP status; false for any other error.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, chat.ErrForbidden), errors.Is(err, chat.ErrExpired):
		return http.StatusForbidden, true
	case errors.Is(err, chat.ErrInvalidInput):
		return http.StatusUnprocessableEntity, true
	case errors.Is(err, chat.ErrConflict), errors.Is(err, chat.ErrEncrypted):
		return http.StatusConflict, true
	case errors.Is(err, chat.ErrTooLarge):
		return http.StatusRequestEntityTooLarge, true
	case errors.Is(err, chat.ErrTooSoon):
		return http.StatusTooManyRequests, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: it names a field
// or the state that clashed, never a stored value.
func Detail(err error) bool {
	return errors.Is(err, chat.ErrInvalidInput) || errors.Is(err, chat.ErrNotifyAllRefused) ||
		errors.Is(err, chat.ErrNotPoster) || errors.Is(err, chat.ErrConflict) ||
		errors.Is(err, chat.ErrEncrypted) || errors.Is(err, chat.ErrTooLarge) ||
		errors.Is(err, chat.ErrExpired) || errors.Is(err, chat.ErrTooSoon)
}

func nextCursor(id uuid.UUID) *string {
	if id == (uuid.UUID{}) {
		return nil
	}
	s := id.String()
	return &s
}

// keyCursor is a keyset cursor as the API gives it: absent after the last page.
func keyCursor(next string) *string {
	if next == "" {
		return nil
	}
	return &next
}

func limit(l *int) int {
	if l == nil {
		return 0
	}
	return *l
}

func ids(in []types.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(in))
	for i, id := range in {
		out[i] = uuid.UUID(id)
	}
	return out
}

func mappedIDs(in []uuid.UUID) []types.UUID {
	out := make([]types.UUID, len(in))
	for i, id := range in {
		out[i] = types.UUID(id)
	}
	return out
}

func toChannel(c chat.ChannelView) api.Channel {
	out := api.Channel{
		Id: types.UUID(c.ID), Kind: api.ChannelKind(c.Kind), Topic: c.Topic, Encrypted: c.Encrypted,
		Description: c.Description, IsDefault: c.Default, AgentMode: api.AgentMode(c.AssistantMode),
		CreatedBy: types.UUID(c.CreatedBy), CreatedAt: c.CreatedAt, Archived: c.Archived(),
		PostingMode: api.ChannelPostingMode(c.Posting.Mode), ReaderReactions: c.Posting.ReaderReactions, ReaderReplies: c.Posting.ReaderReplies,
		LinkPreviews: c.LinkPreviews,
	}
	if c.ObserverID != (uuid.UUID{}) {
		out.ObserverId = new(types.UUID(c.ObserverID))
	}
	if c.Autonomy != "" {
		out.Autonomy = new(api.Autonomy(c.Autonomy))
	}
	if c.ObservePause.Paused(time.Now()) {
		out.ObservePausedUntil = new(c.ObservePause.Until)
		out.ObservePauseReason = new(api.ChannelObservePauseReason(c.ObservePause.Reason))
	}
	if c.Name != "" {
		out.Name = &c.Name
	}
	if members := c.DirectMembers(); members != nil {
		direct := make([]types.UUID, len(members))
		for i, id := range members {
			direct[i] = types.UUID(id)
		}
		out.DirectMembers = &direct
	}
	if c.Role != "" {
		role := api.ChannelRole(c.Role)
		out.Role = &role
	}
	if c.LastReadID != (uuid.UUID{}) {
		out.LastReadId = new(types.UUID(c.LastReadID))
	}
	if c.FirstLook {
		out.FirstLook = new(true)
	}
	if c.Hidden() {
		out.Hidden = new(true)
	}
	if c.Deactivated {
		out.Deactivated = new(true)
	}
	return out
}

func toCommand(c *chat.Command) *api.MessageCommand {
	if c == nil {
		return nil
	}
	return &api.MessageCommand{UserId: types.UUID(c.UserID), Text: c.Text, WorkflowName: c.Workflow}
}

// ToMessage is a message as the API shows it; app hands it to the modules
// whose operations answer with a message.
func ToMessage(ctx context.Context, m chat.MessageView) api.Message {
	files := make([]api.Attachment, len(m.Attachments))
	for i, a := range m.Attachments {
		files[i] = toAttachment(a)
	}
	out := api.Message{
		Id: types.UUID(m.ID), ChannelId: types.UUID(m.ChannelID), AuthorId: types.UUID(m.AuthorID), AuthorKind: api.Kind(m.AuthorPartyOrKind()),
		CreatedAt: m.CreatedAt, EditedAt: m.EditedAt, Deleted: m.Deleted(), Markdown: m.Markdown,
		ReplyCount: m.Thread.Replies, Attachments: files, Reactions: toReactions(m.Reactions), Saved: m.Saved,
	}
	if m.Ciphertext != "" {
		out.Ciphertext = new(m.Ciphertext)
	}
	if m.Reply() {
		out.ThreadRootId = new(types.UUID(m.ThreadRootID))
		out.AlsoInChannel = new(m.AlsoInChannel)
	} else {
		out.Following = new(m.Following)
	}
	if m.Thread.Replies > 0 {
		out.LastReplyAt = new(m.Thread.LastReplyAt)
	}
	out.Answer = toAnswer(m.Answer, readerOf(ctx))
	if g := m.ReadGrant; g.Reach != "" {
		out.ReadGrant = &api.ReplyGrant{Grant: api.InvocationGrant(g.Reach), Documents: g.Documents}
	}
	out.Quote = toQuote(m.Quote)
	if m.Imported {
		out.Imported = new(true)
	}
	out.System = toSystem(m.System)
	if !m.Deleted() { // a deleted message shows nothing of its words
		out.Cards = api.CardsOf(m.Cards)
		out.Command = toCommand(m.Command)
	}
	if a := m.Automation; a != nil {
		out.Automation = &api.MessageAutomation{WorkflowName: a.Name}
	}
	if p := m.Persona; p != nil {
		out.Persona = &api.MessagePersona{Name: p.Name}
		if p.Emoji != "" {
			out.Persona.Emoji = new(p.Emoji)
		}
	}
	out.Interaction, out.SealedPoll = toInteraction(m.Interaction), toSealedPoll(m.SealedPoll)
	out.Priority, out.Acknowledgements = toPriority(m)
	if m.Relayed() {
		out.Origin = &api.MessageOrigin{AuthorName: m.Origin.AuthorName}
	}
	if len(m.Previews) > 0 {
		out.Previews = new(toPreviews(m.Previews))
	}
	if len(m.NotAsked) > 0 {
		out.NotAsked = new(toNotAsked(m.NotAsked))
	}
	if len(m.Answers) > 0 {
		out.Answers = new(mappedIDs(m.Answers))
	}
	return out
}

func toMember(m chat.Member) api.Member {
	return api.Member{UserId: types.UUID(m.UserID), Role: api.ChannelRole(m.Role), JoinedAt: m.JoinedAt}
}

// readerOf is the caller, zero for none.
func readerOf(ctx context.Context) uuid.UUID {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return uuid.UUID{}
	}
	return p.UserID
}

// toAnswer is an answer's state for the API as reader sees it; nil for an
// ordinary message. A call an always-allow rule let run shows its rule and
// where it went to the person it is for alone (docs/explanation/trust-rules.md): to the others in
// the channel the step says only that a rule allowed it.
func toAnswer(a chat.Answer, reader uuid.UUID) *api.Answer {
	if a.State == "" {
		return nil
	}
	out := &api.Answer{State: api.AnswerState(a.State), Steps: make([]api.AnswerStep, len(a.Steps))}
	for i, s := range a.Steps {
		out.Steps[i] = toStep(s, reader != (uuid.UUID{}) && reader == a.For)
	}
	if a.For != (uuid.UUID{}) {
		out.ForId = new(types.UUID(a.For))
	}
	if !a.ClosedAt.IsZero() {
		out.ClosedAt = new(a.ClosedAt)
	}
	if a.StoppedBy != (uuid.UUID{}) {
		out.StoppedBy = new(types.UUID(a.StoppedBy))
	}
	if a.Problem != "" {
		out.Problem = new(api.AnswerProblem(a.Problem))
	}
	if a.WaitingFor != "" {
		out.WaitingFor = new(api.AnswerWaitingFor(a.WaitingFor))
	}
	if a.Place > 0 {
		out.Place = new(a.Place)
	}
	if a.EventRule != (uuid.UUID{}) {
		out.EventRuleId = new(types.UUID(a.EventRule))
	}
	return out
}

func toPreviews(in []chat.LinkPreview) []api.LinkPreview {
	out := make([]api.LinkPreview, len(in))
	for i, p := range in {
		out[i] = api.LinkPreview{Position: p.Position, Url: p.URL, Title: p.Title, Description: p.Description, SiteName: p.SiteName}
	}
	return out
}

// toStep is one step of an answer's run; a receipt's rule and where the
// call went only for the person the answer is for (own).
func toStep(s chat.AnswerStep, own bool) api.AnswerStep {
	out := api.AnswerStep{At: s.At}
	if s.Text != "" {
		out.Text = new(s.Text)
	}
	if s.Tool != "" {
		out.Tool = new(s.Tool)
	}
	switch {
	case s.Rule == (uuid.UUID{}):
	case own:
		out.Rule, out.To = new(types.UUID(s.Rule)), new(s.To)
	default:
		out.Ruled = new(true)
	}
	return out
}
