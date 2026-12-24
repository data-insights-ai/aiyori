// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"context"
	"time"
	"uuid"
)

// Store is what the search reads and keeps in chat's database: the hits
// by words, the vectors of the workspace search and the queue of messages
// waiting for one; chat's postgres store implements it. Editing or
// deleting a text deletes its vector and queues it again in the same
// transaction; retention and the deletion of a message remove both (the
// triggers of the postgres store).
type Store interface {
	// Search lists the hits of a search, best first, at most p.Limit; see
	// [SearchParams] for whose and [SearchCursor] for the order.
	Search(ctx context.Context, p SearchParams) ([]SearchHit, error)
	// ChannelIDsByName returns the ids of the channels with these names;
	// unknown names are left out.
	ChannelIDsByName(ctx context.Context, names []string) ([]uuid.UUID, error)
	// AudienceChannels returns the channels the audience reads by the rules
	// of SearchWorkspace, of among unless that is empty: none that is
	// end-to-end encrypted.
	AudienceChannels(ctx context.Context, audience Audience, among []uuid.UUID) ([]uuid.UUID, error)
	// SearchWorkspace lists the hits of a workspace search, at most
	// p.Limit each: by any of the words, best first, and by the distance
	// of the vectors of p.Model and the current texts to p.Vector,
	// nearest first (Rank 1 minus the cosine distance); none of the
	// latter without a vector. Only for p.Audience (WorkspaceParams).
	SearchWorkspace(ctx context.Context, p WorkspaceParams) (byWords, byMeaning []SearchHit, err error)
	// CitableMessages returns those of ids the audience reads now.
	CitableMessages(ctx context.Context, audience Audience, ids []uuid.UUID) ([]uuid.UUID, error)
	// QueuedEmbeddings lists the newest queued messages, at most limit,
	// but those of the skipped pairs.
	QueuedEmbeddings(ctx context.Context, skip []Pair, limit int) ([]Queued, error)
	// DropQueued takes queued off the queue, each unless it was queued
	// again after its QueuedAt.
	DropQueued(ctx context.Context, queued []Queued) error
	// SaveEmbedding stores e's vector while its model is current (the
	// organization's, "provider/model") and its version the message's
	// current text, the message is not deleted and its channel not
	// encrypted, and takes it off the queue unless it was queued again
	// after e.Queued.QueuedAt; stored reports whether it kept the vector.
	SaveEmbedding(ctx context.Context, e Embedding, current string, at time.Time) (stored bool, err error)
	// ResetEmbeddings deletes every vector and queues every message that
	// could have one.
	ResetEmbeddings(ctx context.Context, at time.Time) error
}

// Names finds the people a search's from: names; the identity module
// answers it (wired in internal/app with WithNames).
type Names interface {
	// Named returns the accounts, enabled or not, with a word of their
	// display name starting with one of names, ignoring case.
	Named(ctx context.Context, names []string) ([]uuid.UUID, error)
}
