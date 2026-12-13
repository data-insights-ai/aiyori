// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package redis

import (
	"context"
	"fmt"

	goredis "github.com/redis/go-redis/v9"
)

// States carries the replicas' batches of presence states: each replica
// publishes on a channel of its own, states:<replica> under the prefix,
// and listens to every replica's. A channel per replica keeps one
// replica's batches in the order it sent them. Centrifuge's bus between
// nodes is not used: it is unordered, drops when its buffer is full, and
// carries Centrifuge's own unsubscribes and disconnects.
type States struct {
	client goredis.UniversalClient
	prefix string
}

// NewStates returns the replicas' state channels on client under prefix.
func NewStates(client goredis.UniversalClient, prefix string) *States {
	return &States{client: client, prefix: prefix}
}

// Publish sends payload on replica's channel. Nobody listening is no
// error: a state that reaches no watcher has nobody to tell.
func (s *States) Publish(ctx context.Context, replica string, payload []byte) error {
	if err := s.client.Publish(ctx, s.prefix+"states:"+replica, payload).Err(); err != nil {
		return fmt.Errorf("publish states: %w", err)
	}
	return nil
}

// Listen hands each payload any replica publishes, its own included, to
// handle, one at a time, until ctx ends. Redis reconnects by itself;
// what is published meanwhile is lost, and the next batch repairs it.
func (s *States) Listen(ctx context.Context, handle func(payload []byte)) error {
	sub := s.client.PSubscribe(ctx, s.prefix+"states:*")
	defer func() { _ = sub.Close() }()
	if _, err := sub.Receive(ctx); err != nil {
		return fmt.Errorf("listen to states: %w", err)
	}
	messages := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return nil
		case m, ok := <-messages:
			if !ok {
				return nil
			}
			handle([]byte(m.Payload))
		}
	}
}
