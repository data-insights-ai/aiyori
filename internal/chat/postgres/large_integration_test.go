// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
)

// A conversation is large from chat.LargeFrom members and small again
// below chat.SmallBelow, decided with the member that crosses the number
// (ADR 0032); the change's outbox message says so, and a person's head
// topics are their large conversations.
func TestAConversationIsLargeFromAHundredMembers(t *testing.T) {
	p := newPositions(t) // ada and bob are in
	resize, large, told, heads := p.resize, p.large, p.toldMembers, p.headTopics

	resize(chat.LargeFrom - 2)
	must2(p.rooms.AddMember(p.asAda, p.channel, p.carol))(t) // one short of large
	if large() || told().Large || len(heads(nil)) != 0 {
		t.Errorf("large with %d members", chat.LargeFrom-1)
	}
	// A key limited to the conversation follows its head whatever its size.
	if got := heads([]uuid.UUID{p.channel, uuid.NewV7()}); !slices.Equal(got, []uuid.UUID{p.channel}) {
		t.Errorf("a limited key's head topics: %v", got)
	}
	must2(p.rooms.AddMember(p.asAda, p.channel, p.dave))(t) // the one that makes it large
	if head := told(); !large() || !head.Large || head.LargeSince.IsZero() {
		t.Errorf("not large with %d members: %+v", chat.LargeFrom, head)
	}
	if got := heads(nil); !slices.Equal(got, []uuid.UUID{p.channel}) {
		t.Errorf("ada's head topics: %v, want the large conversation", got)
	}
	since := told().LargeSince

	// Between the two numbers it stays what it was.
	resize(chat.SmallBelow + 11)
	if err := p.rooms.RemoveMember(p.asAda, p.channel, p.dave); err != nil {
		t.Fatal(err)
	}
	if head := told(); !head.Large || !head.LargeSince.Equal(since) {
		t.Errorf("small again with %d members: %+v", chat.SmallBelow+10, head)
	}
	resize(chat.SmallBelow)
	if err := p.rooms.RemoveMember(p.asAda, p.channel, p.carol); err != nil {
		t.Fatal(err)
	}
	if large() || told().Large || len(heads(nil)) != 0 {
		t.Errorf("still large with %d members", chat.SmallBelow-1)
	}
	// A message says how the conversation is, without counting anyone.
	p.post(p.asAda, "small again")
	if told().Large {
		t.Error("a message of a small conversation says it is large")
	}
}

// resize makes the conversation have to members, with members nobody is
// told of: the next one the service adds or removes is the one counted.
func (p *positions) resize(to int) {
	p.t.Helper()
	ctx := context.Background()
	owner := testdb.Pool(p.t, p.name, "postgres")
	_, err := owner.Pool().Exec(ctx, `DELETE FROM chat.members WHERE channel_id = $1 AND role = 'member' AND user_id NOT IN ($2, $3, $4)`,
		p.channel, p.bob, p.carol, p.dave)
	if err != nil {
		p.t.Fatal(err)
	}
	n := p.number(`SELECT count(*) FROM chat.members WHERE channel_id = $1`)
	_, err = owner.Pool().Exec(ctx, `INSERT INTO chat.members (channel_id, user_id, role, joined_at)
		SELECT $1, gen_random_uuid(), 'member', now() FROM generate_series(1, $2)`, p.channel, to-int(n))
	if err != nil {
		p.t.Fatal(err)
	}
}

// large reads the conversation's flag.
func (p *positions) large() (is bool) {
	p.t.Helper()
	if err := p.pool.Pool().QueryRow(context.Background(), `SELECT large FROM chat.channel_heads WHERE channel_id = $1`, p.channel).Scan(&is); err != nil {
		p.t.Fatal(err)
	}
	return is
}

// toldMembers is how the newest change says the conversation stands.
func (p *positions) toldMembers() chat.Advance {
	p.t.Helper()
	_, headers := p.lastEntry()
	got, err := changes.ParseHeaders(headersOf(p.t, headers))
	if err != nil || !got.Members {
		p.t.Fatalf("the change told %+v, %v", got, err)
	}
	return got.Advance
}

// headTopics are the conversations whose head a connection of ada follows.
func (p *positions) headTopics(reach []uuid.UUID) []uuid.UUID {
	p.t.Helper()
	ids, err := p.lists.HeadTopics(context.Background(), p.ada, reach)
	if err != nil {
		p.t.Fatal(err)
	}
	return ids
}
