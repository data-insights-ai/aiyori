// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package redis

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
)

// AnswerPrefix is where the api keeps the answers of slash commands;
// tests pass their own.
const AnswerPrefix = "assistant:command-answer:"

// Answers implements assistant.CommandAnswers: each answer is one value,
// with the request it answers, that expires keep after its last write, so
// a text nobody dismissed is gone by then (docs/explanation/security.md).
// serve creates it, the work role writes it as it streams.
type Answers struct {
	client goredis.Cmdable
	prefix string
	keep   time.Duration
}

// NewAnswers returns answers on client under prefix, kept for keep after
// each write.
func NewAnswers(client goredis.Cmdable, prefix string, keep time.Duration) *Answers {
	return &Answers{client: client, prefix: prefix, keep: keep}
}

// stored is an answer as Redis holds it, with the request it answers.
type stored struct {
	AssistantID  uuid.UUID `json:"assistantId"`
	OwnerID      uuid.UUID `json:"ownerId"`
	State        string    `json:"state"`
	Problem      string    `json:"problem,omitempty"`
	Markdown     string    `json:"markdown"`
	Name         string    `json:"name"`
	Arguments    string    `json:"arguments,omitempty"`
	ThreadRootID uuid.UUID `json:"threadRootId,omitzero"`
	MessageID    uuid.UUID `json:"messageId,omitzero"`
	KeyID        uuid.UUID `json:"keyId,omitzero"`
	At           time.Time `json:"at"`
	Draft        *draft    `json:"draft,omitempty"`
}

// draft is a revision's ask (assistant.DraftAsk); its text is gone once
// the work role read it.
type draft struct {
	Text        string   `json:"text,omitempty"`
	Preset      string   `json:"preset,omitempty"`
	Language    string   `json:"language,omitempty"`
	Instruction string   `json:"instruction,omitempty"`
	Context     []string `json:"context,omitempty"`
	Read        bool     `json:"read,omitempty"`
}

func draftOf(a assistant.DraftAsk) *draft {
	if a.Text == "" && a.Preset == "" && a.Instruction == "" {
		return nil
	}
	d := &draft{Text: a.Text, Preset: string(a.Preset), Language: a.Language, Instruction: a.Instruction, Read: a.Read}
	for _, c := range a.Context {
		d.Context = append(d.Context, string(c))
	}
	return d
}

func (d *draft) ask() assistant.DraftAsk {
	if d == nil {
		return assistant.DraftAsk{}
	}
	a := assistant.DraftAsk{Text: d.Text, Preset: assistant.DraftPreset(d.Preset), Language: d.Language, Instruction: d.Instruction, Read: d.Read}
	for _, c := range d.Context {
		a.Context = append(a.Context, assistant.DraftContext(c))
	}
	return a
}

func encode(in assistant.CommandAnswer) ([]byte, error) {
	value, err := json.Marshal(stored{
		AssistantID: in.AssistantID, OwnerID: in.OwnerID, State: string(in.State), Problem: string(in.Problem), Markdown: in.Markdown,
		Name: in.Request.Name, Arguments: in.Request.Arguments, ThreadRootID: in.Request.ThreadRootID,
		MessageID: in.Request.MessageID, KeyID: in.Request.KeyID, At: in.Request.At,
		Draft: draftOf(in.Request.Draft),
	})
	if err != nil {
		return nil, fmt.Errorf("encode the answer: %w", err)
	}
	return value, nil
}

// PutAnswer implements assistant.CommandAnswers.
func (a *Answers) PutAnswer(ctx context.Context, in assistant.CommandAnswer) error {
	value, err := encode(in)
	if err != nil {
		return err
	}
	return a.client.Set(ctx, a.prefix+in.ID.String(), value, a.keep).Err()
}

// UpdateAnswer implements assistant.CommandAnswers: SET XX, so an answer
// its caller dismissed is not written again.
func (a *Answers) UpdateAnswer(ctx context.Context, in assistant.CommandAnswer) (bool, error) {
	value, err := encode(in)
	if err != nil {
		return false, err
	}
	err = a.client.SetArgs(ctx, a.prefix+in.ID.String(), value, goredis.SetArgs{Mode: "XX", TTL: a.keep}).Err()
	if errors.Is(err, goredis.Nil) {
		return false, nil
	}
	return err == nil, err
}

// Answer implements assistant.CommandAnswers.
func (a *Answers) Answer(ctx context.Context, id uuid.UUID) (assistant.CommandAnswer, error) {
	raw, err := a.client.Get(ctx, a.prefix+id.String()).Bytes()
	if errors.Is(err, goredis.Nil) {
		return assistant.CommandAnswer{}, assistant.ErrNotFound
	}
	if err != nil {
		return assistant.CommandAnswer{}, fmt.Errorf("read the answer: %w", err)
	}
	var s stored
	if err := json.Unmarshal(raw, &s); err != nil {
		return assistant.CommandAnswer{}, fmt.Errorf("decode the answer: %w", err)
	}
	return assistant.CommandAnswer{
		ID: id, AssistantID: s.AssistantID, OwnerID: s.OwnerID, State: chat.AnswerState(s.State),
		Problem: chat.AnswerProblem(s.Problem), Markdown: s.Markdown,
		Request: assistant.CommandRequest{
			Name: s.Name, Arguments: s.Arguments, ThreadRootID: s.ThreadRootID, MessageID: s.MessageID, KeyID: s.KeyID, At: s.At, Draft: s.Draft.ask(),
		},
	}, nil
}

// DeleteAnswer implements assistant.CommandAnswers.
func (a *Answers) DeleteAnswer(ctx context.Context, id uuid.UUID) error {
	return a.client.Del(ctx, a.prefix+id.String()).Err()
}
