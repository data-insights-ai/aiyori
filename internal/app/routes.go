// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"uuid"

	"github.com/bds421/rho-kit/httpx/v2/middleware/cors"
	"github.com/bds421/rho-kit/httpx/v2/middleware/metrics"
	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/clienterrors"
	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/app/switches"
	"github.com/data-insights-ai/aiyori/internal/app/unrecorded"
	"github.com/data-insights-ai/aiyori/internal/audit"
	audithttp "github.com/data-insights-ai/aiyori/internal/audit/httpapi"
	"github.com/data-insights-ai/aiyori/internal/chat"
	chathttp "github.com/data-insights-ai/aiyori/internal/chat/httpapi"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	compliancehttp "github.com/data-insights-ai/aiyori/internal/compliance/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify"
	notifyhttp "github.com/data-insights-ai/aiyori/internal/notify/httpapi"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// logoutPath is where a provider posts its back-channel logout, and
// acsPath where a SAML identity provider posts its answer (docs/explanation/sign-on.md): both
// come from another site, without a session, so they are mounted outside
// the session and Origin checks.
const (
	logoutPath = "/api/v1/sign-on/providers/{providerId}/logout"
	acsPath    = "/api/v1/sign-on/providers/{providerId}/saml/acs"
)

// anySite lets every site's scripts call what takes no cookie: the OAuth
// endpoints and discovery documents. No credentials, so a browser never
// sends a session along.
var anySite = cors.New(cors.WithAllowedOrigins("*"), cors.WithAllowedMethods(http.MethodGet, http.MethodPost),
	cors.WithAllowedHeaders("Authorization", "Content-Type", "MCP-Protocol-Version"))

// server answers every operation of api/openapi.yaml: each module's
// handlers answer the operations of its tags.
type server struct {
	system
	*identityHandlers
	*chatHandlers
	*notifyHandlers
	*auditHandlers
	*complianceHandlers
	*switchHandlers
	realtime.Handler
}

// Each module names its handlers Handlers; the aliases give the embedded
// fields distinct names.
type (
	identityHandlers   = identityhttp.Handlers
	chatHandlers       = chathttp.Handlers
	notifyHandlers     = notifyhttp.Handlers
	auditHandlers      = audithttp.Handlers
	complianceHandlers = compliancehttp.Handlers
	switchHandlers     = switches.Handlers
)

// modules are the services routes answers with.
type modules struct {
	identities    *identity.Service
	identityParts module.IdentityParts
	notifications *notify.Service
	notifyParts   module.NotifyParts
	chats         *chat.Service
	chatParts     module.ChatParts
	audits        *audit.Service
	compliance    *compliance.Service
	// features are the modules of the list, built (internal/app/features).
	features []module.Built
	// limits count each request against its person, key or address (limits/ratelimits.go).
	limits limits.API
	// reports limit the failures clients report (clienterrors).
	reports clienterrors.Limits
	// kept holds the answers of requests with an Idempotency-Key; nil keeps none.
	kept *idempotency.Kept
	// switches say which modules take work; nil has every one on, and
	// switching answers listSwitches and setSwitch.
	switches  module.Switches
	switching *switches.Service
}

// Routes is the public API under /api/v1.
// The realtime WebSocket sits next to the API; its connections
// authenticate with a token, not the session cookie. A module's signed
// endpoint (x-access signed: an incoming webhook, a meeting tool's event,
// a shared channel's connection and events) and a provider's
// back-channel logout skip the session and key middleware: outside tools
// and providers send no Origin, and the webhook's token, the event's
// signature or the signed logout token is their credential.
// trusted are the proxies whose X-Forwarded-For names the client for the
// audit log. The modules' endpoints (MCP, A2A, AG-UI) take keys only and
// call the API's operations behind the key middleware (endpoints.go).
//
// A request through the API is labeled in metrics and traces with its
// operation's pattern: rho-kit's CaptureRoute around the contract's mux
// keeps it against the outer mux's "/".
func routes(
	logger *slog.Logger, version, publicOrigin string, m modules, scopes *identityhttp.Scopes, rt realtime.Routes, trusted []*net.IPNet,
) (http.Handler, []internalRoute, error) {
	features := m.features
	answers, typesErr := problemsOf(features)
	problem := problemWriter(logger, answers)
	handlers := server{
		system{version: version, reports: clienterrors.New(logger, m.reports)},
		cores.IdentityHandlers(m.identities, m.identityParts, scopes, logger), cores.ChatHandlers(m.chats, m.chatParts),
		cores.NotifyHandlers(m.notifyParts), audithttp.NewHandlers(m.audits),
		compliancehttp.NewHandlers(m.compliance), switches.NewHandlers(m.switching), realtime.Handler{Tokens: rt.Tokens},
	}
	parts, err := api.Assemble(apiParts(handlers, features)...)
	if err = errors.Join(typesErr, err); err != nil {
		return nil, nil, err
	}
	owners, err := switches.Operations(features)
	if err != nil {
		return nil, nil, err
	}
	strict := api.NewStrictHandlerWithOptions(parts,
		// The last runs first: limits.Verdict comes after the scopes, and a
		// switched-off module is refused once the caller may call it.
		[]api.StrictMiddlewareFunc{switches.Middleware(m.switches, owners), limits.Verdict(),
			scopes.WithOwnerReads(m.identities.RecordOwnerRead).Middleware(), identityhttp.Exchange()},
		api.StrictHTTPServerOptions{RequestErrorHandlerFunc: requestError, ResponseErrorHandlerFunc: problem})
	spec, err := api.GetSpec()
	if err != nil {
		return nil, nil, err
	}
	handler, err := limits.Contract(spec, api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
		BaseURL:          "/api/v1",
		BaseRouter:       http.NewServeMux(),
		ErrorHandlerFunc: requestError,
	}))
	if err != nil {
		return nil, nil, err
	}
	handler, keep, err := keptRetries(spec, m.kept, handler, scopes, logger, m.anonymousVote)
	if err != nil {
		return nil, nil, err
	}
	// identified counts each request against its person, key or address
	// (limits/ratelimits.go); the WebSocket's upgrade too, whose body is
	// not limited.
	identified := func(next http.Handler) http.Handler {
		return auditing.WithRequest(trusted)(m.limits.Identify(func(refused func(http.ResponseWriter, *http.Request, error)) func(http.Handler) http.Handler {
			return identityhttp.Authenticate(m.identities, publicOrigin, refused)
		}, problem)(next))
	}
	authenticated := func(next http.Handler) http.Handler { return limits.LimitBody(identified(next)) }
	operations := metrics.CaptureRoute(handler)
	mux := http.NewServeMux()
	mux.Handle("/", authenticated(operations))
	calls := module.Calls{Operations: limits.LimitBody(handler), Limits: m.limits.PerCall(), Timeout: limits.RequestTimeout, Version: version, Problem: problem,
		Open: switches.Open(m.switches, owners), InsufficientScope: m.identityParts.OAuth.Server().InsufficientScope}
	internal, err := mountEndpoints(mux, features, calls, m.limits, authenticated, keep, switchedEndpoints(m.switches, problem))
	if err != nil {
		return nil, nil, err
	}
	if err := mountBallots(mux, logger, spec, parts, answers); err != nil {
		return nil, nil, err
	}
	mountSignOn(mux, m, trusted, operations, problem)
	mux.Handle("GET "+realtime.Path, identified(rt.Websocket))
	return identityhttp.Challenged(m.identityParts.OAuth.Server(), mux), internal, nil
}

// mountBallots answers a ballot of an anonymous sealed poll outside the
// session, the limits and the log every other route has
// (internal/app/unrecorded).
func mountBallots(mux *http.ServeMux, logger *slog.Logger, spec *openapi3.T, parts api.StrictServerInterface, p problems) error {
	problem := unrecorded.Problem(logger, p.statusOf, func(w http.ResponseWriter, err error, status int) {
		api.WriteProblem(w, p.problemType(err, status), p.detail(err))
	})
	strict := api.NewStrictHandlerWithOptions(parts, []api.StrictMiddlewareFunc{limits.Verdict()},
		api.StrictHTTPServerOptions{RequestErrorHandlerFunc: requestError, ResponseErrorHandlerFunc: problem})
	h, err := limits.Contract(spec, api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
		BaseURL: api.BasePath, BaseRouter: http.NewServeMux(), ErrorHandlerFunc: requestError,
	}))
	if err != nil {
		return err
	}
	mux.Handle("POST "+unrecorded.Path, unrecorded.Handler(logger, h, unrecorded.Default))
	return nil
}

// requestError answers a request the generated code could not decode.
func requestError(w http.ResponseWriter, _ *http.Request, err error) {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		api.WriteProblem(w, api.ProblemTooLarge, "")
		return
	}
	api.WriteProblem(w, api.ProblemInvalidRequest, err.Error())
}

// problemWriter answers an error as RFC 9457 problem details. A module
// error gets its status and a fixed title and is logged with its cause at
// warn (a failed passkey or a foreign origin is worth seeing; 401 is the
// normal answer to anonymous requests and stays at debug). Anything else is
// logged as an error and answered 500 without detail, so no internal state
// reaches the client. Error texts name fields, never values.
func problemWriter(logger *slog.Logger, p problems) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		attrs := []slog.Attr{slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err)}
		status, ok := p.statusOf(err)
		if !ok {
			logger.LogAttrs(r.Context(), slog.LevelError, "request failed", attrs...)
			api.WriteProblem(w, api.ProblemInternal, "")
			return
		}
		level := slog.LevelWarn
		if status == http.StatusUnauthorized {
			level = slog.LevelDebug
		}
		logger.LogAttrs(r.Context(), level, "request refused", append(attrs, slog.Int("status", status))...)
		if errors.Is(err, switches.ErrOff) {
			// A sender that retries (a webhook, SCIM, Google's push) waits as
			// long as a switched-off module's own jobs do.
			w.Header().Set("Retry-After", strconv.Itoa(int(switches.OffWait.Seconds())))
		}
		api.WriteProblem(w, p.problemType(err, status), p.detail(err))
	}
}

// detail is an error's text when the part that owns it lets it be shown,
// and empty otherwise.
func (p problems) detail(err error) string {
	if p.shown(err) {
		return err.Error()
	}
	return ""
}

// problems are what each part of the api says of its errors: their status,
// the types of their own and whether their text may be shown; the core's
// and every module's.
type problems struct {
	parts   []errorPart
	details []func(error) bool
}

// errorPart is a part's mapping of its errors: their status and, for a
// module, the types it declared and the one of an error.
type errorPart struct {
	status func(error) (int, bool)
	types  []api.ProblemType
	typeOf func(error) (api.ProblemType, bool)
}

// problemsOf are the core's problems and the features'. A feature that
// declares a core type, or one another feature declares that is not shared
// (api.SharedProblemTypes), is refused: a type means one thing to a client.
func problemsOf(features []module.Built) (problems, error) {
	p := problems{
		details: []func(error) bool{
			limits.Detail, clienterrors.Detail, switches.Detail, identityhttp.Detail, chathttp.Detail, notifyhttp.Detail, audithttp.Detail, compliancehttp.Detail,
		},
	}
	for _, status := range []func(error) (int, bool){
		limits.Status, clienterrors.Status, switches.Status, identityhttp.Status, audithttp.Status, chathttp.Status, notifyhttp.Status, compliancehttp.Status,
	} {
		p.parts = append(p.parts, errorPart{status: status})
	}
	declared := map[string]string{}
	for _, t := range api.CoreProblemTypes() {
		declared[t.Name] = "the core"
	}
	for _, f := range features {
		for _, t := range f.Types {
			if by, ok := declared[t.Name]; ok && !slices.Contains(api.SharedProblemTypes(), t) {
				return problems{}, fmt.Errorf("module %s declares the problem type %s of %s", f.Name, t.Name, by)
			}
			declared[t.Name] = "module " + f.Name
		}
		if f.Status != nil {
			p.parts = append(p.parts, errorPart{status: f.Status, types: f.Types, typeOf: f.Type})
		}
		if f.Detail != nil {
			p.details = append(p.details, f.Detail)
		}
	}
	return p, nil
}

// owner is the part whose error err is: the first that gives it a status.
func (p problems) owner(err error) (errorPart, int, bool) {
	for _, part := range p.parts {
		if code, ok := part.status(err); ok {
			return part, code, true
		}
	}
	return errorPart{}, 0, false
}

// statusOf asks each part for the status of its errors.
func (p problems) statusOf(err error) (int, bool) {
	_, code, ok := p.owner(err)
	return code, ok
}

// shown asks each part whether an error's text may be shown.
func (p problems) shown(err error) bool {
	return slices.ContainsFunc(p.details, func(detail func(error) bool) bool { return detail(err) })
}

// problemType is the type of a module error's problem: the general type
// of its status, but for the errors a client acts on in a way of their
// own: the core's first (sign in again), then a type the module that owns
// the error declared, of the error's status (a taken name).
func (p problems) problemType(err error, status int) api.ProblemType {
	if errors.Is(err, identity.ErrSignInAgain) {
		return api.ProblemSignInAgain
	}
	if errors.Is(err, switches.ErrOff) {
		return api.ProblemSwitchedOff
	}
	if errors.Is(err, identity.ErrWrongRuntime) {
		return api.ProblemWrongRuntime
	}
	if part, _, ok := p.owner(err); ok && part.typeOf != nil {
		if t, ok := part.typeOf(err); ok && t.Status == status && slices.Contains(part.types, t) {
			return t
		}
	}
	return api.StatusProblem(status)
}

// keptRetries keeps the answers of the operations of spec that take an
// Idempotency-Key (x-idempotent), per principal, around handler, and returns the signed
// routes' retries, per route. Without a store nothing is kept.
func keptRetries(
	spec *openapi3.T, kept *idempotency.Kept, handler http.Handler, scopes *identityhttp.Scopes, logger *slog.Logger,
	unkeyed func(*http.Request) bool,
) (http.Handler, retries, error) {
	if kept == nil {
		return handler, retries{}, nil
	}
	signed, err := api.SignedSpec()
	if err != nil {
		return nil, retries{}, err
	}
	keyed := retries{routes: idempotency.Keyed(signed, api.BasePath), keep: idempotency.Middleware(kept, idempotency.Route, logger)}
	// A replay of a create kept by its id reads it through the contract's
	// handler, as the caller, with today's checks; a caller whose scopes
	// do not take in the read gets the id the first answer gave.
	kept.Reads(handler, scopes.Permits)
	operations := idempotency.Routed(idempotency.Keyed(spec, api.BasePath), idempotency.Middleware(kept, idempotency.Principal, logger), handler, unkeyed)
	return operations, keyed, nil
}

// answerRoute is the pattern of answerInteraction, a vote on a poll.
const answerRoute = http.MethodPost + " " + api.BasePath + "/messages/{messageId}/interaction/answers"

// anonymousVote reports whether r is a vote on an anonymous poll, which
// takes no Idempotency-Key: its key's row would record who asked, beside
// the vote's transaction (docs/explanation/documents-and-polls.md). It reads the poll as the forms
// service does, without a caller's check, and tells nothing else.
func (m modules) anonymousVote(r *http.Request) bool {
	if r.Pattern != answerRoute {
		return false
	}
	id, err := uuid.Parse(r.PathValue("messageId"))
	return err == nil && m.chatParts.Forms.Anonymous(r.Context(), id)
}

// switchedEndpoints refuses a module's keyed and signed endpoints while
// it is switched off, as problem answers; its internal routes stay open so
// work's calls under way finish (mountEndpoints).
func switchedEndpoints(set module.Switches, problem func(http.ResponseWriter, *http.Request, error)) endpointGate {
	if set == nil {
		return nil
	}
	return func(owner string) func(http.Handler) http.Handler { return switches.Endpoint(set, owner, problem) }
}
