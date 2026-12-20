// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package httpapi is the agents module's endpoints: A2A's JSON-RPC and
// card, and AG-UI's runs as server-sent events. A message an agent sends
// is posted as the key's account, asking the assistant; the answer is
// followed by id and read through getMessage, and a tool call that waits
// for a confirmation is A2A's input-required or AG-UI's interrupt,
// answered through acceptProposal or rejectProposal.
package httpapi

import (
	"cmp"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Patterns are the endpoints' routes, as the module's fragment lists them
// (x-endpoints): an assistant's A2A endpoint (JSON-RPC binding), its agent
// card and its AG-UI endpoint (a run as server-sent events).
var Patterns = []string{
	http.MethodPost + " " + a2aPath,
	http.MethodGet + " " + a2aPath + "/agent-card.json",
	http.MethodPost + " " + basePath + "/ag-ui/assistants/{assistantId}",
}

const a2aPath = basePath + "/a2a/assistants/{assistantId}"

// Settings configure the endpoints.
type Settings struct {
	// PublicURL is the web app's origin, which the cards name.
	PublicURL string
	// Wait bounds how long SendMessage waits for an answer to settle
	// before it answers with the task as it is; GetTask reads it on.
	Wait time.Duration
	// FollowEvery is how soon an answer is read again after a change,
	// FollowMax how seldom at most while it does not change.
	FollowEvery, FollowMax time.Duration
	// MaxFollows bounds the answers followed at once, MaxFollowsPerKey
	// those of one API key, so one key cannot hold them all.
	MaxFollows, MaxFollowsPerKey int
	// MaxDepth is the most hops a request may declare.
	MaxDepth int
	// MaxRequest bounds the bytes of a request the endpoints read.
	MaxRequest int64
	Now        func() time.Time
	Logger     *slog.Logger
}

type server struct {
	ops      ops
	asker    asker
	follower *follower
	public   string
	wait     time.Duration
	maxDepth int
	maxBody  int64
	now      func() time.Time
	logger   *slog.Logger
}

// New is the A2A and AG-UI endpoints for assistants on api, the API's
// handler without its authentication: the caller must already be
// authenticated by the context, with an API key (internal/app).
func New(api http.Handler, s Settings) (http.Handler, error) {
	if !s.complete() {
		return nil, errors.New("agents: Settings need PublicURL, Wait, FollowEvery, FollowMax, MaxFollows, MaxFollowsPerKey, MaxDepth and MaxRequest")
	}
	o := ops{api: api}
	srv := &server{
		ops: o, asker: asker{ops: o},
		follower: newFollower(o, s.FollowEvery, s.FollowMax, s.MaxFollows, s.MaxFollowsPerKey),
		public:   strings.TrimSuffix(s.PublicURL, "/"), wait: s.Wait, maxDepth: s.MaxDepth, maxBody: s.MaxRequest,
		now: s.Now, logger: cmp.Or(s.Logger, slog.Default()),
	}
	if srv.now == nil {
		srv.now = time.Now
	}
	mux := http.NewServeMux()
	for i, serve := range []http.HandlerFunc{srv.a2a, srv.card, srv.agui} {
		mux.HandleFunc(Patterns[i], serve)
	}
	return mux, nil
}

// complete reports whether every setting New needs is there, with FollowMax
// no shorter than FollowEvery.
func (s Settings) complete() bool {
	return s.PublicURL != "" && s.Wait > 0 && s.FollowEvery > 0 && s.FollowMax >= s.FollowEvery &&
		s.MaxFollows > 0 && s.MaxFollowsPerKey > 0 && s.MaxDepth > 0 && s.MaxRequest > 0
}
