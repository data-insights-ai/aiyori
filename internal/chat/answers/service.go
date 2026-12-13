// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package answers is how an assistant writes its answer once chat opened
// it: the text and state as they come, the steps of its run, its place in
// the sandbox queue, the files it attaches, a person stopping it, and the
// sweep's list of answers left open; and which assistants a message asks
// (Asker), whose answers posting (internal/chat/messages) opens in its
// own transaction. It builds on chat's kernel (chat.Kernel), on mentions
// and notices, and on the files part for uploads.
package answers

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
)

// Store is what writing answers keeps in chat's database: chat's store
// with the answers' state, steps, places and stop jobs; chat's postgres
// store implements it.
type Store interface {
	chat.Store
	// SetAnswer stores the state and problem of an assistant's answer;
	// who it is for stays.
	SetAnswer(ctx context.Context, id uuid.UUID, a chat.Answer) error
	// HoldAnswer holds an answer for the person forID (Answer.HeldFor),
	// or ends its hold with the zero id.
	HoldAnswer(ctx context.Context, id, forID uuid.UUID) error
	// StopAnswer closes an answer as failed with problem, stopped by by at
	// at; SetAnswerSteps stores its steps.
	StopAnswer(ctx context.Context, id uuid.UUID, problem chat.AnswerProblem, by uuid.UUID, at time.Time) error
	SetAnswerSteps(ctx context.Context, id uuid.UUID, steps []chat.AnswerStep) error
	// EnqueueStop enqueues the work role's job that ends a stopped
	// answer's run; only inside InTx.
	EnqueueStop(ctx context.Context, j StopJob) error
	// PlaceAnswer sets the place of an answer that waits for its sandbox
	// (zero for none); false when the answer no longer waits for one.
	PlaceAnswer(ctx context.Context, id uuid.UUID, place int) (bool, error)
	// PutFirstVersion writes v as version 1, over the one there: an answer
	// while it streams.
	PutFirstVersion(ctx context.Context, v chat.Version) error
	// OpenAnswersBefore returns up to limit answers, oldest first, that
	// are still queued or writing and were opened before t.
	OpenAnswersBefore(ctx context.Context, t time.Time, limit int) ([]OpenAnswer, error)
}

// OpenAnswer is an answer still queued or writing: its reply and the
// assistant that writes it.
type OpenAnswer struct {
	ReplyID     uuid.UUID
	AssistantID uuid.UUID
}

// Service is the writing of answers.
type Service struct {
	Asker
	k        chat.Kernel
	store    Store
	files    *files.Service
	mentions *mentions.Service
}

// New builds the writing of answers on chat's core and store, uploading
// an answer's files through files.
func New(core *chat.Service, store Store, files *files.Service) *Service {
	return &Service{Asker: NewAsker(core, store), k: core.Kernel(), store: store, files: files, mentions: mentions.New(core, store)}
}
