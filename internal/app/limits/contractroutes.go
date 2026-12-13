// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
)

// A module's operation states in its contract fragment what its route
// needs beyond an ordinary request (docs/adr/0018-feature-modules.md):
// x-body-limit, its body limit in bytes, x-stream, a body streamed up,
// down or both ways and its deadline, and x-latency-excluded, an answer at
// the model's pace. Its routes outside the contract (MCP, A2A, AG-UI, a
// signed event, the work role's internal routes) are listed under
// x-endpoints with the same extensions and their access (x-access). The api reads
// them from the embedded contract; make generate writes the same into the
// Caddyfile and the Prometheus rules.

// The directions x-stream names.
const (
	streamUpload   = "upload"
	streamDownload = "download"
	streamBoth     = "both"
)

// contractStream is a streaming route: its pattern (method and path), the
// way its body goes and its deadline.
type contractStream struct {
	pattern, direction string
	timeout            time.Duration
}

// Routing are the routes' body limits by pattern, the mux that
// finds a request's pattern, the streaming routes, those at the model's
// pace, and each module's endpoints by the module's name.
type Routing struct {
	mux       *http.ServeMux
	limits    map[string]int64
	streams   []contractStream
	paced     []string
	Endpoints map[string][]api.Endpoint
}

// Routes reads them once; the contract is embedded and its
// tests read it too, so a malformed extension is a build that never ships.
var Routes = sync.OnceValue(func() Routing {
	r, err := readContractRoutes()
	if err != nil {
		panic(err) // only a wrong extension in api/modules/*.yaml
	}
	return r
})

func readContractRoutes() (Routing, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return Routing{}, err
	}
	out := Routing{mux: http.NewServeMux(), limits: map[string]int64{}, Endpoints: map[string][]api.Endpoint{}}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if err := out.add(method+" /api/v1"+path, op.Extensions); err != nil {
				return Routing{}, err
			}
		}
	}
	for _, e := range api.Endpoints(spec) {
		out.Endpoints[e.Module] = append(out.Endpoints[e.Module], e)
		if e.Access == api.AccessInternal {
			continue // the internal port: no public limit, stream or objective
		}
		if err := out.add(e.Pattern(), e.Extensions); err != nil {
			return Routing{}, err
		}
	}
	return out, nil
}

// add takes a route's extensions.
func (c *Routing) add(pattern string, ext map[string]any) error {
	limit, limited := ext["x-body-limit"].(float64)
	if limited {
		c.limits[pattern] = int64(limit)
	}
	excluded, _ := ext["x-latency-excluded"].(bool)
	if excluded {
		c.paced = append(c.paced, pattern)
	}
	if limited || excluded {
		c.mux.Handle(pattern, http.NotFoundHandler())
	}
	stream, ok := ext["x-stream"].(map[string]any)
	if !ok {
		return nil
	}
	s, err := parseStream(pattern, stream)
	if err != nil {
		return err
	}
	c.streams = append(c.streams, s)
	return nil
}

func parseStream(pattern string, stream map[string]any) (contractStream, error) {
	direction, _ := stream["direction"].(string)
	raw, _ := stream["timeout"].(string)
	timeout, err := time.ParseDuration(raw)
	if !slices.Contains([]string{streamUpload, streamDownload, streamBoth}, direction) || err != nil || timeout <= 0 {
		return contractStream{}, fmt.Errorf("%s: x-stream needs a direction (upload, download or both) and a timeout", pattern)
	}
	return contractStream{pattern: pattern, direction: direction, timeout: timeout}, nil
}

// BodyLimit is the body limit an operation's fragment sets for r.
func BodyLimit(r *http.Request) (int64, bool) {
	routes := Routes()
	_, pattern := routes.mux.Handler(r)
	limit, ok := routes.limits[pattern]
	return limit, ok
}

// contractStreams are the streaming routes of the contract.
func contractStreams() []contractStream { return Routes().streams }

// UnpacedPatterns are the patterns of the routes whose duration is not
// the api's: the streaming ones, the client's, and those at the model's
// pace, ordered by path as make generate writes them into the rules.
func UnpacedPatterns() []string {
	out := slices.Clone(Routes().paced)
	for _, s := range contractStreams() {
		out = append(out, s.pattern)
	}
	slices.SortFunc(out, func(a, b string) int {
		_, pa, _ := strings.Cut(a, " ")
		_, pb, _ := strings.Cut(b, " ")
		return strings.Compare(pa, pb)
	})
	return out
}

// minRate is the slowest a stream in direction may move.
func (l Transfer) minRate(direction string) int64 {
	switch direction {
	case streamUpload:
		return l.UploadMinRate
	case streamDownload:
		return l.DownloadMinRate
	}
	return min(l.UploadMinRate, l.DownloadMinRate)
}

// Paced reports whether r is an operation at the model's pace
// (x-latency-excluded), which may wait for an answer far longer than an
// ordinary request.
func Paced(r *http.Request) bool {
	routes := Routes()
	_, pattern := routes.mux.Handler(r)
	return pattern != "" && slices.Contains(routes.paced, pattern)
}
