// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtime

import (
	"context"
	"time"
)

// Reconnecting (ADR 0032): after a deploy or an outage every browser comes
// back at once. A replica admits new connections at a bounded rate, each
// account its share first, and refuses the rest with a temporary error,
// on which the client retries after its backoff (rho-kit
// WithConnectRatePerUser, WithConnectRate); and a replica that stops
// ends its connections spread over DrainPeriod (drain), so they come back
// to the other replicas as a stream.
const (
	// ConnectRate and ConnectBurst admit new connections on a replica: each
	// costs a few database reads (connectPolicy), so the database takes a
	// deploy as a stream.
	ConnectRate  = 200
	ConnectBurst = 200
	// ConnectRatePerUser and ConnectBurstPerUser are one account's share of
	// them, asked first, so one account (all its sessions and keys) or a
	// token used again and again cannot take the admissions everyone else
	// needs. The burst is MaxConnections, what one credential holds on a
	// replica: a person whose tabs and devices all come back after a deploy
	// is let in at once. Five a second is more than anyone opens by hand.
	ConnectRatePerUser  = 5
	ConnectBurstPerUser = MaxConnections
	// DrainPeriod is half of the ten seconds Docker waits before it kills a
	// container, the rest for the relay and the node to stop.
	DrainPeriod = 5 * time.Second
)

// drain admits no new connection and ends this replica's connections
// spread over DrainPeriod (rho-kit Node.Drain), once the app stops (ctx
// ended); AwaitDrain waits for it.
func (rt *Server) drain(ctx context.Context) error {
	defer close(rt.drained)
	drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), DrainPeriod+time.Second)
	defer cancel()
	return rt.Node.Drain(drain, DrainPeriod)
}

// AwaitDrain waits until the connections have ended (drain), or ctx ends.
// serve runs it as a shutdown hook, which the app runs before any
// component stops: the stop of the component that drains gets a share
// of the runner's stop timeout, as little as a second, after which the
// process would end the rest at once.
func (rt *Server) AwaitDrain(ctx context.Context) {
	select {
	case <-rt.drained:
	case <-ctx.Done():
	}
}
