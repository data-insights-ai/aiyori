// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package statistics is the workspace's activity for admins, week by
// week: messages, authors, members and stored bytes, aggregates of public
// channels only, never content. It builds on chat's kernel (chat.Kernel).
package statistics

import (
	"context"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Store is what the statistics read of chat's database: chat's store,
// with the sums of activity; chat's postgres store implements it.
type Store interface {
	chat.Store
	// WeeklyActivity sums up each period [starts[i], ends[i]) in public
	// channels: messages posted, their distinct authors, and the bytes of
	// the files uploaded then that are still stored; in the order of starts.
	WeeklyActivity(ctx context.Context, starts, ends []time.Time) ([]WeekActivity, error)
	// StoredBytes is the size of every file not deleted, in every channel.
	StoredBytes(ctx context.Context) (int64, error)
}

// Members counts the workspace's people; identity answers it.
type Members interface {
	// MembersAt counts, for each instant, the people with an enabled
	// account then.
	MembersAt(ctx context.Context, at []time.Time) ([]int, error)
}

// Service is the statistics.
type Service struct {
	k       chat.Kernel
	store   Store
	members Members
}

// New builds the statistics on chat's core and store, counting members.
func New(core *chat.Service, store Store, members Members) *Service {
	return &Service{k: core.Kernel(), store: store, members: members}
}
