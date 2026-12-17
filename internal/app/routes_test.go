// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/features/featurestest"
	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	chathttp "github.com/data-insights-ai/aiyori/internal/chat/httpapi"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/compliance"
	"github.com/data-insights-ai/aiyori/internal/compliance/compliancetest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/notify"
	notifyhttp "github.com/data-insights-ai/aiyori/internal/notify/httpapi"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/realtime"
	"github.com/data-insights-ai/aiyori/internal/realtime/realtimetest"
)

func testRoutes(t *testing.T, version string) http.Handler {
	t.Helper()
	return newTestApp(t, identitytest.NewStore(), version).handler
}

// testApp is the api's routes on in-memory stores, and the services behind them.
type testApp struct {
	handler    http.Handler
	identities *identity.Service
	parts      module.IdentityParts
	chats      *chat.Service
	chatParts  module.ChatParts
	chatStore  *chattest.Store
	audits     *audit.Service
	// features are the modules of the test list, built.
	features []module.Built
	// switches are the kill switches of the routes, all on until a test
	// switches one off.
	switches *testSwitches
	// routed is the handler with the rate limits given, and the internal
	// port's routes.
	routed func(*testing.T, limits.API) (http.Handler, []internalRoute)
}

// testLimits are the production deadlines with a shorter idle time.
// limited is the handler with the rate limits given.
func (a testApp) limited(t *testing.T, l limits.API) http.Handler {
	t.Helper()
	return publicOf(a.routed(t, l))
}

// publicOf is the public handler of routes' answer.
func publicOf(handler http.Handler, _ []internalRoute) http.Handler { return handler }

// testLimits are the transfer limits with idle as idle time. A transfer's
// deadline is an hour, far beyond go test's timeout: a stalled or
// trickling client that its idle time or minimum rate failed to cut off
// hangs its test until that timeout, instead of being ended by the
// deadline as if the protection worked.
func testLimits(idle time.Duration) limits.Transfer {
	return limits.Transfer{Request: limits.RequestTimeout, Deadline: time.Hour, Idle: idle, UploadMinRate: 64 << 10, DownloadMinRate: 64 << 10}
}

// testScopes reads the scopes once for all tests: they are only read.
var testScopes = sync.OnceValues(identityhttp.LoadScopes)

// newTestApp is the api's routes on test services.
func newTestApp(t *testing.T, accounts *identitytest.Store, version string, opts ...files.Option) testApp {
	t.Helper()
	return newTestAppWith(t, accounts, version, nil, opts...)
}

// newTestAppWith is newTestApp with identity built with identityOpts too.
func newTestAppWith(t *testing.T, accounts *identitytest.Store, version string, identityOpts []identity.Option, opts ...files.Option) testApp {
	t.Helper()
	scopes, err := testScopes()
	if err != nil {
		t.Fatal(err)
	}
	var chats *chat.Service
	audits := testAudit(t)
	service, err := identity.NewService(accounts, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		identity.Settings{PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Scopes: scopes.Names(), Limits: cores.UploadLimits},
		append(identityOpts, identity.WithChannels(cores.ReadableChannels{Chats: func() *chat.Service { return chats }}), identity.WithAudit(audits))...)
	if err != nil {
		t.Fatal(err)
	}
	chatStore := chattest.NewStore()
	var chatParts module.ChatParts
	chats, chatParts = cores.Chat(chatStore, service, membackend.New(), cores.ChatOptions{
		Core:   []chat.Option{chat.WithWorkspace(service), chat.WithAudit(audits)},
		Search: []search.Option{search.WithNames(people.New(service, accounts))}, Files: opts,
	})
	rt, notifyStore := testRealtime(t), notifytest.NewStore()
	notifications := notify.NewService(notifyStore, cores.Conversations{Chats: chats, Channels: chatParts.Channels, Reading: chatParts.Reading, Accounts: service})
	notifyParts := module.NewNotifyParts(notifications, notifyStore)
	parts := cores.IdentityParts(service, accounts, cores.IdentityOptions{})
	var policies *compliance.Service // built with the modules' personal parts
	core := testCore(t, service, parts, chats, chatParts, audits)
	core.EraseVisitor = func(ctx context.Context, id uuid.UUID) error { return policies.EraseVisitor(ctx, id) }
	core.Notify, core.NotifyParts, core.NotificationSettings = notifications, notifyParts, notifyhttp.Settings(notifyParts.Preferences)
	built, err := module.BuildAll(featurestest.List(), &module.Env{}, core)
	policies = compliance.NewService(compliance.Deps{Store: compliancetest.NewStore(), Accounts: module.NewAccounts(service, parts),
		Chats: cores.ChatRecords(chats, chatParts), Audit: audits, Notifications: module.NewNotifications(notifications, notifyParts), Parts: personalParts(built),
	}, compliance.Fixed{AuditRetention: audit.DefaultRetention})
	if err == nil {
		s := services(chats, chatParts)
		s.notify = notifications
		err = wireCorePorts(s, built)
	}
	if err != nil {
		t.Fatal(err)
	}
	board := newTestSwitches()
	m := modules{
		identities: service, identityParts: parts, notifications: notifications, notifyParts: notifyParts,
		chats: chats, chatParts: chatParts, audits: audits, compliance: policies, features: built, kept: idempotency.InMemory(),
		switches: board,
	}
	// The search by words alone: chat holds it to a key's channels; the
	// assistant module adds the meaning in serve.
	chatParts.Search.SetWorkspaceSearch(wordsOnly{chatParts.Search})
	routed := func(t *testing.T, l limits.API) (http.Handler, []internalRoute) {
		t.Helper()
		m.limits = l
		handler, internal, err := routes(testLogger(t), version, "https://chat.example", m, scopes, rt.Routes(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return apitest.Validated(t, handler, api.BasePath), internal
	}
	return testApp{
		handler: publicOf(routed(t, limits.API{})), routed: routed, identities: service, parts: parts,
		chats: chats, chatParts: chatParts, chatStore: chatStore, audits: audits, features: built, switches: board,
	}
}

func TestErrorsAreProblemDetails(t *testing.T) {
	t.Parallel()
	handler := testRoutes(t, "dev")
	oversized := `{"ceremonyId":"` + strings.Repeat("a", 70<<10) + `"}`
	invitation := `{"token":"x","displayName":"Eve","passkeyName":"Laptop"}`
	cases := map[string]struct {
		method, path, origin, body string
		want                       int
	}{
		"not signed in":                       {http.MethodGet, "/api/v1/me", "", "", http.StatusUnauthorized},
		"foreign origin":                      {http.MethodPost, "/api/v1/login/options", "https://evil.example", "", http.StatusForbidden},
		"no origin":                           {http.MethodPost, "/api/v1/login/options", "", "", http.StatusForbidden},
		"malformed body":                      {http.MethodPost, "/api/v1/invites", "https://chat.example", "{", http.StatusBadRequest},
		"oversized body":                      {http.MethodPost, "/api/v1/login", "https://chat.example", oversized, http.StatusRequestEntityTooLarge},
		"malformed path id":                   {http.MethodDelete, "/api/v1/me/sessions/not-a-uuid", "https://chat.example", "", http.StatusBadRequest},
		"chat needs a caller":                 {http.MethodGet, "/api/v1/channels", "", "", http.StatusUnauthorized},
		"invalid invitation":                  {http.MethodPost, "/api/v1/registration/options", "https://chat.example", invitation, http.StatusBadRequest},
		"a provider's logout needs no origin": {http.MethodPost, "/api/v1/sign-on/providers/" + uuid.New().String() + "/logout", "", "", http.StatusNotFound},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), c.method, c.path, strings.NewReader(c.body))
			req.Header.Set("Content-Type", "application/json")
			if c.origin != "" {
				req.Header.Set("Origin", c.origin)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			body, _ := io.ReadAll(rec.Body)
			if rec.Code != c.want || rec.Header().Get("Content-Type") != "application/problem+json" {
				t.Errorf("%d %s %s, want %d problem+json", rec.Code, rec.Header().Get("Content-Type"), body, c.want)
			}
		})
	}
}

// typing is a module that owns errs at status and names every error it
// is asked about as claim, a type it declares.
func typing(status int, claim api.ProblemType, errs ...error) module.Built {
	return module.Built{Provides: module.Provides{
		Status: func(err error) (int, bool) {
			return status, slices.ContainsFunc(errs, func(e error) bool { return errors.Is(err, e) })
		},
		Types: []api.ProblemType{claim},
		Type:  func(error) (api.ProblemType, bool) { return claim, true },
	}}
}

// answered is the status and type the problem writer of p answers err with.
func answered(t *testing.T, p problems, err error) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	problemWriter(slog.New(slog.DiscardHandler), p)(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPatch, "/api/v1/things/x", nil), err)
	var body struct {
		Type string `json:"type"`
	}
	err = json.Unmarshal(rec.Body.Bytes(), &body)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Code, strings.TrimPrefix(body.Type, api.ProblemTypeBase)
}

// A module's error with a type of its own is answered as that type; the
// type takes neither the core's errors (sign in again), another module's
// error nor another status than the error's.
func TestAModuleNamesTheTypeOfItsOwnProblemsOnly(t *testing.T) {
	t.Parallel()
	mine, theirs, invalid := io.ErrUnexpectedEOF, io.ErrClosedPipe, io.ErrShortWrite
	p, err := problemsOf([]module.Built{
		typing(http.StatusConflict, api.ProblemNameTaken, mine),
		typing(http.StatusUnprocessableEntity, api.ProblemVersionStale, invalid),
		{Provides: module.Provides{Status: func(err error) (int, bool) { return http.StatusConflict, errors.Is(err, theirs) }}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		err    error
		status int
		want   string
	}{
		{"its own", mine, http.StatusConflict, "name-taken"},
		{"sign in again", fmt.Errorf("%w: %w", mine, identity.ErrSignInAgain), http.StatusForbidden, "sign-in-again"},
		{"another status", invalid, http.StatusUnprocessableEntity, "unprocessable"},
		{"another module's", theirs, http.StatusConflict, "conflict"},
	} {
		status, got := answered(t, p, c.err)
		if status != c.status || got != c.want {
			t.Errorf("%s: %d %s, want %d %s", c.name, status, got, c.status, c.want)
		}
	}
}

// A module declares its types; a core type or one another module declares
// is refused when the API is built.
func TestAModuleDeclaresTypesNoOtherPartHas(t *testing.T) {
	t.Parallel()
	for name, built := range map[string][]module.Built{
		"a core type":    {typing(http.StatusForbidden, api.ProblemSignInAgain)},
		"a general type": {typing(http.StatusConflict, api.ProblemConflict)},
		"twice":          {typing(http.StatusConflict, api.ProblemNameTaken), typing(http.StatusConflict, api.ProblemNameTaken)},
	} {
		_, err := problemsOf(built)
		if err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

func TestPublicURLIsAnHTTPSOrigin(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"https://chat.example.org":      "https://chat.example.org",
		"https://chat.example.org:443/": "https://chat.example.org",
		"https://localhost:8443":        "https://localhost:8443",
	} {
		u, err := parsePublicURL(raw)
		if err != nil || origin(u) != want {
			t.Errorf("parsePublicURL(%q) = %v, %v; want %s", raw, u, err, want)
		}
	}
	for _, raw := range []string{"", "http://chat.example.org", "https://chat.example.org/app", "https://u@chat.example.org", "https://chat.example.org/#x"} {
		if _, err := parsePublicURL(raw); err == nil {
			t.Errorf("parsePublicURL(%q) accepted", raw)
		}
	}
}

func TestMessagesAndUploadsGetLargerBodyLimits(t *testing.T) {
	t.Parallel()
	cases := map[string]int64{
		http.MethodPost + " /api/v1/channels/0193a5d0-0000-7000-8000-000000000001/messages":    limits.MaxMessageBody,
		http.MethodPatch + " /api/v1/messages/0193a5d0-0000-7000-8000-000000000001":            limits.MaxMessageBody,
		http.MethodPost + " /api/v1/login":                                                     limits.MaxBody,
		http.MethodPost + " /api/v1/channels":                                                  limits.MaxBody,
		http.MethodPost + " /api/v1/channels/0193a5d0-0000-7000-8000-000000000001/attachments": limits.MaxUploadBody,
		http.MethodPut + " /api/v1/me/avatar":                                                  limits.MaxAvatarBody,
		http.MethodPatch + " /api/v1/me/profile":                                               limits.MaxBody,
	}
	for request, want := range cases {
		method, path, _ := strings.Cut(request, " ")
		r := httptest.NewRequestWithContext(t.Context(), method, path, nil)
		if got := limits.BodyLimitOf(r); got != want {
			t.Errorf("%s: %d, want %d", request, got, want)
		}
	}
	if limits.MaxUploadBody <= chat.MaxAttachmentSize {
		t.Error("an upload of the largest file does not fit its body limit")
	}
	if limits.MaxAvatarBody <= pictures.MaxAvatarSize {
		t.Error("the largest avatar does not fit its body limit")
	}
	// 40000 characters of three bytes each fit, as JSON.
	if body := len(`{"markdown":"`) + 40000*3 + 2; body > limits.MaxMessageBody {
		t.Errorf("a full message of %d bytes does not fit", body)
	}
}

// caddyBlock is the block of the Caddyfile that opens with the line head,
// without its closing brace; indent is the block's own indentation.
func caddyBlock(t *testing.T, caddyfile, indent, head string) string {
	t.Helper()
	_, rest, found := strings.Cut(caddyfile, "\n"+indent+head+" {\n")
	block, _, closed := strings.Cut(rest, "\n"+indent+"}\n")
	if !found || !closed {
		t.Fatalf("deploy/web/Caddyfile has no block %q", head)
	}
	return block
}

func readCaddyfile(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../deploy/web/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The site-wide headers keep a policy that a route or the api set first.
// Their block deletes a header (-Server), which defers the whole block to
// when the response is written, after every handler: a plain
// Content-Security-Policy there would overwrite the docs' policy and the
// api's on attachments (sandbox), avatars and the logo
// (docs/explanation/security.md, A.8.7). Error routes run no handler of
// the site, so the docs' 404 imports the headers itself.
func TestTheSiteHeadersKeepAPolicySetBefore(t *testing.T) {
	t.Parallel()
	caddyfile := readCaddyfile(t)
	headers := caddyBlock(t, caddyfile, "", "(security_headers)")
	if !strings.Contains(headers, "\t\t-Server\n") {
		t.Error("the site-wide headers no longer delete Server; check whether the block is still deferred")
	}
	for line := range strings.Lines(headers) {
		if strings.Contains(line, "Content-Security-Policy") && !strings.HasPrefix(strings.TrimSpace(line), "?Content-Security-Policy ") {
			t.Errorf("the site-wide policy overwrites one set before: %q; write ?Content-Security-Policy", strings.TrimSpace(line))
		}
	}
	const app = "?Content-Security-Policy \"default-src 'self'; script-src 'self'; worker-src 'self'; connect-src 'self'; img-src 'self' data:; " +
		"object-src 'none'; frame-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; " +
		"require-trusted-types-for 'script'; trusted-types default ProseMirrorClipboard\""
	if !strings.Contains(headers, app) {
		t.Error("the app's Content-Security-Policy changed")
	}
	if !strings.Contains(caddyfile, "\n\timport security_headers\n") {
		t.Error("the site does not import security_headers")
	}
	notFound := caddyBlock(t, caddyfile, "\t", "handle_errors 404")
	for _, want := range []string{"@docs path /docs/*", "import security_headers", "import docs_policy", "rewrite * /docs/404.html", "file_server"} {
		if !strings.Contains(notFound, want) {
			t.Errorf("the docs' 404 route lacks %q", want)
		}
	}
}

// No other site holds a window of Aiyori's or loads its responses, and no
// cache keeps an api response unless its operation says how
// (docs/explanation/security.md, A.8.7): ?Cache-Control leaves the value
// an operation sets, as on an avatar.
func TestTheSiteIsIsolatedAndTheAPIIsNotCached(t *testing.T) {
	t.Parallel()
	caddyfile := readCaddyfile(t)
	headers := caddyBlock(t, caddyfile, "", "(security_headers)")
	for _, want := range []string{"\t\tCross-Origin-Opener-Policy same-origin\n", "\t\tCross-Origin-Resource-Policy same-origin\n"} {
		if !strings.Contains(headers, want) {
			t.Errorf("the site-wide headers lack %q", strings.TrimSpace(want))
		}
	}
	api := caddyBlock(t, caddyfile, "\t", "handle /api/*")
	if !strings.Contains(api, "\t\theader ?Cache-Control no-store\n") {
		t.Error("the api's route does not default to Cache-Control: no-store")
	}
}

// /.well-known/security.txt names the contact the operator sets (RFC 9116);
// without one it is a 404, never the app's page.
func TestSecurityTxtNamesTheOperatorsContact(t *testing.T) {
	t.Parallel()
	caddyfile := readCaddyfile(t)
	matcher := caddyBlock(t, caddyfile, "\t", "@securityTxt")
	if !strings.Contains(matcher, "path /.well-known/security.txt") || !strings.Contains(matcher, "{env.SECURITY_CONTACT} != \"\"") {
		t.Errorf("security.txt is served without a contact: %q", matcher)
	}
	file := caddyBlock(t, caddyfile, "\t", "handle @securityTxt")
	for _, want := range []string{"Contact: {env.SECURITY_CONTACT}\n", "Expires: {time.now.year}-12-31T23:59:59Z\n", "text/plain"} {
		if !strings.Contains(file, want) {
			t.Errorf("security.txt lacks %q", strings.TrimSpace(want))
		}
	}
	if !strings.Contains(caddyBlock(t, caddyfile, "\t", "handle /.well-known/security.txt"), "respond 404") {
		t.Error("without a contact, security.txt is not a 404")
	}
}

// The documentation the web image serves at /docs/ is static files only:
// the route reaches no api, runs no inline script but the theme's hashed
// ones (docs/.vitepress/csp.ts checks the hashes against the build), and
// caches like the app's files.
func TestTheDocsRouteServesFilesOnly(t *testing.T) {
	t.Parallel()
	caddyfile := readCaddyfile(t)
	docs := caddyBlock(t, caddyfile, "\t", "handle /docs/*")
	for _, want := range []string{
		"root * /srv\n",
		"import docs_policy\n",
		"@docsAssets path /docs/assets/*\n\t\theader @docsAssets Cache-Control \"public, max-age=31536000, immutable\"",
		"@docsPages not path /docs/assets/*\n\t\theader @docsPages Cache-Control \"no-cache\"",
		"try_files {path} {path}.html\n\t\tfile_server",
	} {
		if !strings.Contains(docs, want) {
			t.Errorf("the /docs/* route lacks %q", want)
		}
	}
	for _, banned := range []string{"reverse_proxy", "api:"} {
		if strings.Contains(docs, banned) {
			t.Errorf("the /docs/* route has %q", banned)
		}
	}
	policy := caddyBlock(t, caddyfile, "", "(docs_policy)")
	for _, want := range []string{
		"header Content-Security-Policy \"default-src 'self'; script-src 'self' 'sha256-",
		"frame-ancestors 'none'; base-uri 'none'; form-action 'none'\"",
	} {
		if !strings.Contains(policy, want) {
			t.Errorf("the docs' policy lacks %q", want)
		}
	}
	for _, banned := range []string{"'unsafe-eval'", "script-src 'self' 'unsafe-inline'"} {
		if strings.Contains(policy, banned) {
			t.Errorf("the docs' policy has %q", banned)
		}
	}
}

// The app worker (/sw.js, scope /) is revalidated on every load, so a
// release reaches an installed app.
func TestTheAppRouteServesTheWorkerFresh(t *testing.T) {
	t.Parallel()
	app := caddyBlock(t, readCaddyfile(t), "\t", "handle")
	for _, want := range []string{"header Cache-Control \"no-cache\"", "try_files {path} /index.html"} {
		if !strings.Contains(app, want) {
			t.Errorf("the app's route lacks %q", want)
		}
	}
	if strings.Contains(app, "Service-Worker-Allowed") {
		t.Error("the worker's scope is its own directory; Service-Worker-Allowed would widen it")
	}
}

// The manifest and iOS's home-screen icon stay at the paths the head of
// index.html names, and come from the api with the workspace's name and
// logo (getAppManifest, getAppIcon); while it cannot answer, or there is no
// logo, the build's file (Aiyori's) stands in, with its media type, which
// Caddy does not know for .webmanifest. Only reads reach the api.
func TestTheAppsManifestAndIOSIconComeFromTheAPI(t *testing.T) {
	t.Parallel()
	caddyfile := readCaddyfile(t)
	for matcher, route := range map[string]string{
		"@appManifest":    "import from_api_or_build /api/v1/workspace/app-manifest application/manifest+json",
		"@appleTouchIcon": "import from_api_or_build /api/v1/workspace/app-icons/apple-touch-icon image/png",
	} {
		if m := caddyBlock(t, caddyfile, "\t", matcher); !strings.Contains(m, "method GET HEAD") {
			t.Errorf("%s lets other methods through: %q", matcher, m)
		}
		if got := caddyBlock(t, caddyfile, "\t", "handle "+matcher); strings.TrimSpace(got) != route {
			t.Errorf("handle %s is %q, want %q", matcher, strings.TrimSpace(got), route)
		}
	}
	snippet := caddyBlock(t, caddyfile, "", "(from_api_or_build)")
	for _, want := range []string{
		"rewrite * {args[0]}\n",
		"reverse_proxy https://api:8443 {",
		"header_up -X-Real-IP\n",
		"tls_client_auth /run/certs/tls.crt /run/certs/tls.key\n",
		"@unanswered status 404 429 5xx\n",
		"root * /srv\n",
		"rewrite * {http.request.orig_uri.path}\n",
		"header Content-Type {args[1]}\n",
		"header Cache-Control \"no-cache\"\n",
		"file_server\n",
	} {
		if !strings.Contains(snippet, want) {
			t.Errorf("from_api_or_build lacks %q", strings.TrimSpace(want))
		}
	}
	if strings.Contains(snippet, "Cache-Control no-store") || strings.Contains(snippet, "?Cache-Control") {
		t.Error("from_api_or_build overrides the api's caching of the manifest and icons")
	}
}

// A build asset is cached for good only when it exists. One that does not
// is an empty 404 that is not cached, never the app's page: either kept
// for a year under the asset's name would break the release that brings it.
func TestAMissingAssetIsANotFoundThatIsNotCached(t *testing.T) {
	t.Parallel()
	caddyfile := readCaddyfile(t)
	assets := caddyBlock(t, caddyfile, "\t", "handle /assets/*")
	for _, want := range []string{"@exists file\n\t\theader @exists Cache-Control \"public, max-age=31536000, immutable\"", "file_server"} {
		if !strings.Contains(assets, want) {
			t.Errorf("the assets' route lacks %q", want)
		}
	}
	if strings.Contains(assets, "try_files") {
		t.Error("a missing asset falls back to the app's page")
	}
	missing := caddyBlock(t, caddyfile, "\t\t", "handle @assets")
	for _, want := range []string{"import security_headers", "header Cache-Control \"no-cache\"", "respond 404"} {
		if !strings.Contains(missing, want) {
			t.Errorf("a missing asset's 404 lacks %q", want)
		}
	}
}

// testAudit is the audit log in memory.
func testAudit(t *testing.T) *audit.Service {
	t.Helper()
	log := kitauditlog.New(kitauditlog.NewMemoryStore(),
		kitauditlog.WithChainKey(bytes.Repeat([]byte{1}, 32)), kitauditlog.WithCursorKey(bytes.Repeat([]byte{2}, 32)))
	service, err := audit.NewService(log, audit.Settings{}, auditing.RequireAuditor, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return service
}

// contractWorld is ada, an admin, with a channel and a key of scopes.
type contractWorld struct {
	app     testApp
	session context.Context
	channel uuid.UUID
}

func newContractWorld(t *testing.T) contractWorld {
	t.Helper()
	accounts := identitytest.NewStore()
	w := contractWorld{app: newTestApp(t, accounts, "dev")}
	ada := uuid.NewV7()
	if err := accounts.InsertUser(t.Context(), identity.User{ID: ada, Kind: identity.KindPerson, Email: "ada@example.org",
		DisplayName: "Ada", Role: identity.RoleAdmin, Handle: []byte{1}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	w.session = identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	c, err := w.app.chatParts.Channels.CreateChannel(w.session, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	w.channel = c.ID
	return w
}

func (w contractWorld) key(t *testing.T, scopes ...string) string {
	t.Helper()
	issued, err := w.app.parts.Keys.CreateMyAPIKey(w.session, identity.NewAPIKey{Name: strings.Join(scopes, " "), Scopes: scopes})
	if err != nil {
		t.Fatal(err)
	}
	return issued.Token
}

func (w contractWorld) post(t *testing.T, path, token, contentType, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	w.app.handler.ServeHTTP(rec, req)
	return rec
}

// A key without the scope is refused before the contract is checked, so it
// learns nothing of the contract's rules; a body of another type than the
// contract's is malformed.
func TestTheScopeComesBeforeTheContract(t *testing.T) {
	t.Parallel()
	w := newContractWorld(t)
	path := "/api/v1/channels/" + w.channel.String() + "/messages"
	tooLong := `{"markdown":"` + strings.Repeat("a", 40001) + `"}`
	if rec := w.post(t, path, w.key(t, identity.ScopeChatRead), "application/json", tooLong); rec.Code != http.StatusForbidden {
		t.Errorf("without chat:write: %d %s, want 403", rec.Code, rec.Body)
	}
	writer := w.key(t, identity.ScopeChatWrite)
	rec := w.post(t, path, writer, "application/json", tooLong)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "markdown: maxLength 40000") {
		t.Errorf("with chat:write: %d %s, want 400 naming the limit", rec.Code, rec.Body)
	}
	if rec := w.post(t, path, writer, "text/plain", `{"markdown":"hi"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("text/plain: %d %s, want 400", rec.Code, rec.Body)
	}
}

// Senders post to an incoming webhook without saying it is JSON (curl -d
// sends a form): its body is JSON whatever its type, and checked as such
// once its token verified.
func TestAnIncomingWebhookTakesJSONOfAnyType(t *testing.T) {
	t.Parallel()
	w := newContractWorld(t)
	hook := w.app.incomingWebhook(t, w.session, w.channel)
	u, err := url.Parse(*hook.Url)
	if err != nil {
		t.Fatal(err)
	}
	path := u.RequestURI()
	for _, contentType := range []string{"", "application/x-www-form-urlencoded", "application/json"} {
		if rec := w.post(t, path, "", contentType, `{"markdown":"build green"}`); rec.Code >= http.StatusMultipleChoices {
			t.Errorf("type %q: %d %s", contentType, rec.Code, rec.Body)
		}
		tooLong := `{"markdown":"` + strings.Repeat("a", 40001) + `"}`
		if rec := w.post(t, path, "", contentType, tooLong); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "markdown: maxLength 40000") {
			t.Errorf("type %q, too long: %d %s, want 400 naming the limit", contentType, rec.Code, rec.Body)
		}
	}
}

// wordsOnly is the workspace search without a module's vectors.
type wordsOnly struct{ search *search.Service }

func (w wordsOnly) SearchWorkspace(ctx context.Context, q string, limit int) (search.WorkspacePage, error) {
	page, err := w.search.SearchWorkspace(ctx, search.WorkspaceQuery{Q: q, Limit: limit})
	return search.WorkspacePage{SearchPage: page}, err
}

// incomingWebhook creates an incoming webhook in the channel as the
// caller in ctx, through the integrations module's operation.
func (a testApp) incomingWebhook(t *testing.T, ctx context.Context, channelID uuid.UUID) api.IssuedWebhook {
	t.Helper()
	i := slices.IndexFunc(a.features, func(b module.Built) bool { return b.Name == "integrations" })
	if i < 0 {
		t.Fatal("no integrations module in the test list")
	}
	resp, err := a.features[i].API.(api.IntegrationsPart).CreateWebhook(ctx, api.CreateWebhookRequestObject{
		ChannelId: api.ChannelId(channelID), Body: &api.CreateWebhookJSONRequestBody{Kind: api.WebhookKindIncoming, Name: "ci"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return api.IssuedWebhook(resp.(api.CreateWebhook201JSONResponse))
}

// testRealtimeSettings are serve's, with a new key and the in-memory broker.
func testRealtimeSettings(t *testing.T) realtime.Settings {
	t.Helper()
	return realtime.Settings{SigningKey: realtimetest.SigningKey(t), PublicOrigin: "https://chat.example", Lifetime: realtime.Lifetime}
}

func testRealtime(t *testing.T) *realtime.Server {
	t.Helper()
	rt, err := realtime.NewServer(t.Context(), slog.New(slog.DiscardHandler), testRealtimeSettings(t))
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

// The realtime WebSocket answers only the public origin.
func TestTheWebSocketServesOnlyThePublicOrigin(t *testing.T) {
	t.Parallel()
	handler := testRoutes(t, "dev")
	for origin, want := range map[string]int{"https://evil.example": http.StatusForbidden, "": http.StatusForbidden} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, realtime.Path, nil)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==") // gitleaks:allow RFC 6455 sample nonce
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Origin %q: %d, want %d", origin, rec.Code, want)
		}
	}
}

// testLogger shows what the api logs as failed (a 500 and its error) in
// the test's output, which go test prints when the test fails.
func testLogger(t *testing.T) *slog.Logger {
	return slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelError}))
}

// Web speaks HTTP/2 to the api, so the requests in flight share a few
// connections; only the realtime WebSocket, which HTTP/2 cannot upgrade,
// speaks HTTP/1.1.
func TestWebSpeaksHTTP2ToTheAPI(t *testing.T) {
	t.Parallel()
	caddyfile := readCaddyfile(t)
	if api := caddyBlock(t, caddyfile, "\t", "handle /api/*"); !strings.Contains(api, "\t\t\t\tversions 2\n") {
		t.Error("web's /api/* route does not speak HTTP/2 to the api")
	}
	if ws := caddyBlock(t, caddyfile, "\t", "handle "+realtime.Path); !strings.Contains(ws, "\t\t\t\tversions 1.1\n") {
		t.Error("the realtime WebSocket route does not speak HTTP/1.1 to the api")
	}
}

// testCore is what the modules build on in the test app, without notify
// and the visitors' erasure, which the caller adds.
func testCore(
	t *testing.T, service *identity.Service, parts module.IdentityParts, chats *chat.Service, chatParts module.ChatParts, audits *audit.Service,
) module.Core {
	t.Helper()
	core := moduletest.Core(t)
	core.Blobs, core.Identity, core.IdentityParts, core.Chat, core.ChatParts, core.Audit = membackend.New(), service, parts, chats, chatParts, audits
	core.SignIns, core.Message = identityhttp.SignIns{}, chathttp.ToMessage
	core.PublicURL, core.MCPTools = &url.URL{Scheme: "https", Host: "chat.example"}, module.MCPToolsOf(featurestest.List())
	return core
}
