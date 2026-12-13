// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"net/http"
	"time"

	"github.com/bds421/rho-kit/httpx/v2/middleware/stack"
)

// RequestTimeout bounds an ordinary request, as rho-kit's stack does by
// default; TransferTimeout bounds an upload or a download, the largest
// file (maxUploadBody) at about 1 Mbit/s; a module's streaming operation
// sets its own (x-stream, contractroutes.go).
const (
	RequestTimeout  = 30 * time.Second
	TransferTimeout = 5 * time.Minute
)

// The server reads a request for at most serverReadTimeout and writes an
// answer for at most serverWriteTimeout, rho-kit's defaults: short for
// every route, the write long enough for the buffering timeout's 503.
// Transfers set their own deadlines on the connection (StackOptions).
const (
	serverReadTimeout  = 15 * time.Second
	serverWriteTimeout = RequestTimeout + 5*time.Second
)

// ServerTimeouts sets them on the api's server, so a change of the kit's
// defaults cannot lengthen them unseen.
func ServerTimeouts(s *http.Server) {
	s.ReadTimeout = serverReadTimeout
	s.WriteTimeout = serverWriteTimeout
}

// Transfer are the api's request deadlines, from the configuration.
type Transfer struct {
	// Request bounds an ordinary request (rho-kit's buffering timeout).
	Request time.Duration
	// Deadline bounds a whole upload or download (TransferTimeout).
	Deadline time.Duration
	// Idle is how long an upload may wait for the client's next bytes and
	// a download for the client to accept the next chunk.
	Idle time.Duration
	// UploadMinRate and DownloadMinRate are the slowest transfers in bytes
	// per second, measured on the bytes moved.
	UploadMinRate, DownloadMinRate int64
}

// The core's routes that stream a file: uploads and downloads (files and
// the audit export); a module's stream in its fragment (x-stream).
// StackOptions gives them transfer deadlines, and the latency objective
// leaves them out (telemetry.go), as their duration is the client's.
var (
	UploadRoutes = []string{
		http.MethodPost + " /api/v1/channels/{channelId}/attachments",
		http.MethodPut + " /api/v1/me/avatar",
		http.MethodPut + " /api/v1/workspace/logo",
	}
	DownloadRoutes = []string{
		http.MethodGet + " /api/v1/attachments/{attachmentId}/content",
		http.MethodGet + " /api/v1/users/{userId}/avatar",
		http.MethodGet + " /api/v1/audit-events/export",
	}
)

// StackOptions configure rho-kit's default stack for the api. Ordinary
// requests keep its buffering timeout. Uploads and downloads (files and
// the audit export) stream with up to l.Deadline and end sooner
// when the client stalls for l.Idle or is slower than its minimum rate,
// so a slow client frees its slot (files.WithMaxUploads,
// files.WithMaxDownloads). A module's streaming operation or endpoint
// (an MCP tool call, which may carry a file either way and answers once
// its operations ran) streams in its direction within its own deadline.
// The WebSocket at websocket is handed over. The body of every other
// request may stall for bodyIdle and must come at the upload's minimum
// rate, so a client that trickles it is cut off long before the request
// timeout (and holds no slot meanwhile, InFlight).
func StackOptions(l Transfer, websocket string) []stack.Option {
	var routes []stack.StreamingRoute
	for _, pattern := range UploadRoutes {
		routes = append(routes, stack.StreamingRoute{Pattern: pattern, Timeout: l.Deadline, Idle: l.Idle, MinRate: l.UploadMinRate})
	}
	for _, pattern := range DownloadRoutes {
		routes = append(routes, stack.StreamingRoute{Pattern: pattern, Timeout: l.Deadline, Idle: l.Idle, MinRate: l.DownloadMinRate})
	}
	for _, s := range contractStreams() {
		routes = append(routes, stack.StreamingRoute{Pattern: s.pattern, Timeout: s.timeout, Idle: l.Idle, MinRate: l.minRate(s.direction)})
	}
	return []stack.Option{
		stack.WithTimeout(l.Request),
		stack.WithWebSocketPaths(websocket),
		stack.WithStreamingRoutes(routes...),
		stack.WithBodyDeadline(bodyIdle, l.UploadMinRate),
	}
}
