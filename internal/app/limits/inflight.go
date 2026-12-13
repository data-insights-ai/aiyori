// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	apphttp "github.com/bds421/rho-kit/app/http/v2"
	"github.com/bds421/rho-kit/httpx/v2/middleware/inflight"
	"github.com/bds421/rho-kit/httpx/v2/middleware/stack"
	"github.com/bds421/rho-kit/resilience/v2/bulkhead"
)

// DefaultInFlight is how many ordinary requests an api replica works on
// at once unless API_MAX_IN_FLIGHT says otherwise (deploy/OPERATIONS.md,
// Sizing). On the load test's 8-CPU host 1,000 people online had up to
// 330 requests in flight in the bursts of refetches after a message to
// everyone; 256 refused 4 to 6 % of the requests there, 512 at most 0.3 %
// while nothing else loaded the host. Without a limit, the same host under
// other load held 1,852 requests and 6,000 goroutines and stopped
// answering in time.
const DefaultInFlight = 512

// MaxInFlight bounds API_MAX_IN_FLIGHT: each request in flight holds a
// goroutine, its buffered answer (up to 1 MiB) and often a database
// connection.
const MaxInFlight = 10000

// inFlightWait is how long a request waits for a free slot before it is
// refused with 503: long enough for the burst of refetches that follows a
// message to everyone, short against the request timeout. As many
// requests as there are slots may wait.
const inFlightWait = 500 * time.Millisecond

// inFlightName labels the limit's metrics (bulkhead_in_flight,
// bulkhead_acquisitions_total{outcome="full"} for the refused).
const inFlightName = "api_requests"

// bodyIdle is the longest an ordinary request's body may stall
// (StackOptions); with the upload's minimum rate it bounds how long a
// client may take to send it.
const bodyIdle = 5 * time.Second

// InFlight bounds the ordinary requests an api replica works on at once
// to n, so a replica past its capacity refuses requests with 503 and
// Retry-After instead of piling them up until it runs out of memory.
// rho-kit takes the slot after the address rate limit and after the
// whole body arrived (at most MaxMessageBody), so a client posting slowly
// holds none and no request reads its body while it holds one. Uploads,
// downloads, a module's streams and the realtime WebSocket take no slot
// (StackOptions): they last minutes and would starve the short requests.
// Neither does an operation with a larger body (LargeBody), which is not
// read ahead either, nor an operation at the model's pace (Paced,
// the A2A call), which waits up to 20 seconds for an answer under the
// agents module's own bound of follows at once.
func InFlight(n int, trusted []*net.IPNet) apphttp.Option {
	slots := bulkhead.New(inFlightName, n,
		bulkhead.WithMaxQueueWait(inFlightWait), bulkhead.WithMaxQueue(n),
		bulkhead.WithMetrics(bulkheadMetrics()))
	return apphttp.WithInFlightLimit(slots, inflight.WithErrorWriter(WriteRefusal),
		inflight.WithMaxBody(MaxMessageBody), inflight.WithBodyBudgetPerAddress(addressBodies, trusted),
		inflight.WithExempt(Paced), inflight.WithExempt(LargeBody))
}

// addressBodies is the most body one client address (behind the trusted
// proxies, IPv6 by its /64) holds before its slots: hundreds of messages
// from one office, yet a single host cannot spend the 64 MiB all share.
const addressBodies = 1 << 20

// LargeBodies is how many requests with a large body (LargeBody) one api
// replica reads at once. They skip the in-flight slots and are not read
// ahead, so this bound alone keeps slow ones from piling up: at worst
// they starve each other, never the ordinary requests.
const LargeBodies = 64

// bulkheadMetrics are the metrics of the api's bulkheads, registered once
// and told apart by name.
var bulkheadMetrics = sync.OnceValue(func() *bulkhead.Metrics { return bulkhead.NewMetrics() })

// largeBodies are the LargeBodies slots; one past them is refused at
// once, as a client would rather retry than wait on another's upload.
var largeBodies = sync.OnceValue(func() *bulkhead.Bulkhead {
	return bulkhead.New("api_large_bodies", LargeBodies, bulkhead.WithMetrics(bulkheadMetrics()))
})

// boundLargeBody runs next while r holds one of the LargeBodies slots, if
// it is an ordinary request with a large body; uploads and streams carry
// their own bounds (StackOptions).
func boundLargeBody(next http.Handler, w http.ResponseWriter, r *http.Request) {
	if !stack.IsOrdinary(r) || !LargeBody(r) {
		next.ServeHTTP(w, r)
		return
	}
	release, err := largeBodies().Acquire(r.Context())
	if errors.Is(err, context.Canceled) {
		return // the client is gone
	}
	if err != nil {
		w.Header().Set("Retry-After", "1")
		WriteRefusal(w, r, http.StatusServiceUnavailable, "server busy")
		return
	}
	defer release()
	next.ServeHTTP(w, r)
}
