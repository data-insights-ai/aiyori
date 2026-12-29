// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/httpx/v2/middleware/requestid"
	"github.com/getkin/kin-openapi/openapi3"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// keyWorld is an account with a key limited to one channel, and a second
// channel of the same account with a message, a reply and a file in it.
type keyWorld struct {
	app                          testApp
	accounts                     *identitytest.Store
	token, adminToken            string
	owner, bob, allowed, other   uuid.UUID
	message, attachment, private uuid.UUID
}

func newKeyWorld(t *testing.T) keyWorld {
	t.Helper()
	accounts := identitytest.NewStore()
	w := keyWorld{app: newTestApp(t, accounts, "dev"), accounts: accounts, owner: uuid.NewV7()}
	if err := accounts.InsertUser(t.Context(), identity.User{ID: w.owner, Kind: identity.KindPerson, Email: "ada@example.org",
		DisplayName: "Ada", Role: identity.RoleAdmin, Handle: []byte{1}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	w.bob = uuid.NewV7()
	if err := accounts.InsertUser(t.Context(), identity.User{ID: w.bob, Kind: identity.KindPerson, Email: "bob@example.org",
		DisplayName: "Bob", Role: identity.RoleMember, Handle: []byte{2}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	channel := func(name string, kind chat.Kind) uuid.UUID {
		c, err := w.app.chatParts.Channels.CreateChannel(session, channels.NewChannel{Name: name, Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	w.allowed, w.other, w.private = channel("allowed", chat.KindPublic), channel("other", chat.KindPublic), channel("private", chat.KindPrivate)
	upload, err := w.app.chatParts.Files.Upload(session, w.other, chat.Upload{Name: "a.txt", Body: strings.NewReader("a")})
	if err != nil {
		t.Fatal(err)
	}
	m, err := w.app.chatParts.Messages.Post(session, w.other, chat.NewMessage{Markdown: "hello", AttachmentIDs: []uuid.UUID{upload.ID}})
	if err != nil {
		t.Fatal(err)
	}
	w.message, w.attachment = m.ID, upload.ID
	// Every scope, so only the channel limit refuses what is refused.
	scopes, err := testScopes()
	if err != nil {
		t.Fatal(err)
	}
	issued, err := w.app.parts.Keys.CreateMyAPIKey(session, identity.NewAPIKey{
		Name: "assistant", Scopes: scopes.Names(), Channels: []uuid.UUID{w.allowed},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.token = issued.Token
	unlimited, err := w.app.parts.Keys.CreateMyAPIKey(session, identity.NewAPIKey{
		Name: "auditor", Scopes: []string{identity.ScopeIdentityAdminRead, identity.ScopeAuditAdminRead},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.adminToken = unlimited.Token
	return w
}

func (w keyWorld) call(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return w.callWith(t, w.token, method, path, body)
}

// callWith calls the API with token, for the owner's unlimited key.
func (w keyWorld) callWith(t *testing.T, token, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	// rho-kit's stack gives every request its id before routes.
	requestid.WithRequestID(w.app.handler).ServeHTTP(rec, req)
	return rec
}

// Every operation of the contract, called with an admin's key limited to
// one channel on everything outside it. An operation marked x-channels
// answers 404 where it names another channel or its contents, and the
// listed status otherwise; every other operation, admin ones included,
// is refused (403) by the scopes middleware. A new operation is refused
// until it declares x-channels, and then fails here until it is listed,
// so none can forget the limit (ADR 0009).
func TestAKeyLimitedToAChannelReachesNoOtherThroughAnyOperation(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{
		"{channelId}": w.other.String(), "{messageId}": w.message.String(),
		"{attachmentId}": w.attachment.String(), "{userId}": w.owner.String(),
		"{emoji}": "%F0%9F%91%8D", "{name}": "shipit", "{gifId}": "abc", "{position}": "0", "{index}": "0", "{epoch}": "0", "{version}": "1",
	}
	bodies := w.bodies()
	w.withSchedule(t, ids, bodies)
	w.withMemory(t, ids, bodies)
	w.withWorkflows(t, ids, bodies)
	w.withDocuments(t, ids, bodies)
	w.withDataSets(t, ids, bodies)
	// Open to the key but naming no channel: the listings are checked
	// below, a new direct conversation is refused.
	unscoped := map[string]int{
		"ListMyChannels": http.StatusOK, "ListChannelDirectory": http.StatusOK, "GetRealtimeToken": http.StatusOK,
		"GetMe": http.StatusOK, "GetHealth": http.StatusOK, "OpenDirectChannel": http.StatusForbidden,
		// What changed is listed within the key's reach, checked below.
		"SyncChanges": http.StatusOK,
		// The directory is workspace-wide and names no channel; threads and
		// shared channels are listed, and threads marked read, within the
		// key's reach (chat tests).
		"ListDirectory": http.StatusOK, "GetDirectoryEntries": http.StatusOK, "ListMyThreads": http.StatusOK,
		"MarkAllThreadsRead": http.StatusNoContent, "ListSharedChannels": http.StatusOK,
		// Saves are listed within the key's reach; presence, statuses and
		// availability of named people are workspace-wide like the directory
		// and name no channel.
		"ListSavedMessages": http.StatusOK, "ListPresence": http.StatusOK, "ListAvailability": http.StatusOK,
		// Groups are read like the directory (getGroup names a group, so a
		// random one answers 404 below); creating and changing them is
		// workspace-wide and closed to the key (no x-channels, docs/explanation/user-groups.md).
		"ListGroups": http.StatusOK,
		// Channel labels are workspace-wide names, read like the groups;
		// which channels carry one is read per channel or through the
		// directory, both within the key's reach (ADR 0037).
		"ListLabels": http.StatusOK,
		// Both searches find only in the key's channels: the message of the
		// other one is not found (listingsShowOnlyTheKeysChannel).
		"SearchMessages": http.StatusOK, "SearchWorkspace": http.StatusOK,
		// Channels by id: one outside the key's channels is left out
		// (channelsByIDHoldToTheKeysChannel).
		"GetChannels": http.StatusOK,
		// Messages by id: one outside the key's channels is unavailable
		// (messagesByIDHoldToTheKeysChannel).
		"GetMessages": http.StatusOK,
		// The handbook is the same for every channel; a limited key never
		// acts as admin, so it finds no administration page (handbook tests).
		"SearchHandbook": http.StatusOK,
	}
	maps.Copy(unscoped, moreUnscoped)
	maps.Copy(unscoped, workflowsUnscoped)
	complianceClosedToLimitedKeys(t, spec)
	tokenOnly := tokenOnlyOperations(bodies)
	walked := 0
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			walked++
			want := wantFor(t, op, path, unscoped, tokenOnly)
			target := fill(path, ids) + queryOf(op.OperationID, ids)
			body, ok := bodies[op.OperationID]
			if !ok && method != http.MethodGet && method != http.MethodDelete {
				body = "{}"
			}
			if rec := w.call(t, method, target, body); rec.Code != want {
				t.Errorf("%s %s: %d, want %d: %s", op.OperationID, target, rec.Code, want, rec.Body)
			}
		}
	}
	if walked < 50 {
		t.Errorf("walked %d operations; the contract has more", walked)
	}
	w.listingsShowOnlyTheKeysChannel(t)
	w.messagesByIDHoldToTheKeysChannel(t)
	w.channelsByIDHoldToTheKeysChannel(t)
	w.scheduleListsShowOnlyTheKeysChannel(t)
	if rec := w.callWith(t, w.adminToken, http.MethodGet, "/users", ""); rec.Code != http.StatusOK {
		t.Errorf("the owner's unlimited key: %d %s", rec.Code, rec.Body)
	}
}

func (w keyWorld) listingsShowOnlyTheKeysChannel(t *testing.T) {
	t.Helper()
	for _, path := range []string{"/channels", "/channel-directory"} {
		rec := w.call(t, http.MethodGet, path, "")
		var list api.ChannelList
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Items) != 1 || uuid.UUID(list.Items[0].Id) != w.allowed {
			t.Errorf("%s lists %+v, want only the key's channel", path, list.Items)
		}
	}
	w.syncShowsOnlyTheKeysChannel(t)
	if rec := w.call(t, http.MethodGet, "/channels/"+w.allowed.String()+"/messages", ""); rec.Code != http.StatusOK {
		t.Errorf("the key's own channel: %d %s", rec.Code, rec.Body)
	}
	for _, q := range []string{"hello", "hello+in:%23other", "in:%23other"} {
		rec := w.call(t, http.MethodGet, "/search/messages?q="+q, "")
		var found api.SearchResults
		if err := json.Unmarshal(rec.Body.Bytes(), &found); err != nil {
			t.Fatal(err)
		}
		if len(found.Items) != 0 || len(found.Channels) != 0 {
			t.Errorf("search %q finds %+v outside the key's channel", q, found.Items)
		}
	}
	owner := identity.WithPrincipal(t.Context(), identity.Principal{UserID: w.owner, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	if page, err := w.app.chatParts.Search.Search(owner, "hello", search.Newest, "", 0); err != nil || len(page.Items) != 1 {
		t.Errorf("the owner finds %+v, %v; want the message", page.Items, err)
	}
}

// keyContext is a request context of the world's key, for calls past HTTP.
func (w keyWorld) keyContext(t *testing.T) context.Context {
	t.Helper()
	p, err := w.app.identities.AuthenticateKey(t.Context(), w.token)
	if err != nil {
		t.Fatal(err)
	}
	return identity.WithPrincipal(t.Context(), p)
}

func TestTheRealtimeTokenOfALimitedKeyCarriesItsChannels(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	rt := testRealtime(t)
	res, err := realtime.Handler{Tokens: rt.Tokens}.GetRealtimeToken(w.keyContext(t), api.GetRealtimeTokenRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	token := res.(api.GetRealtimeToken200JSONResponse).Body.Token
	_, payload, _ := strings.Cut(token, ".")
	payload, _, _ = strings.Cut(payload, ".")
	if payload == "" {
		t.Fatalf("token %q is no JWT", token[:min(len(token), 10)])
	}
	claims := decodeSegment(t, payload)
	if claims[realtime.ChannelsClaim] != w.allowed.String() {
		t.Errorf("channels claim %q, want %s", claims[realtime.ChannelsClaim], w.allowed)
	}
}

func decodeSegment(t *testing.T, segment string) map[string]any {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(segment)
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}

// expected is the status a limited key gets from an operation outside its
// channel: 404 where the path names one, the listed status otherwise.
func expected(t *testing.T, operationID, path string, unscoped map[string]int) int {
	t.Helper()
	if want, ok := unscoped[operationID]; ok {
		return want
	}
	if strings.Contains(path, "{") {
		return http.StatusNotFound
	}
	want, ok := unscoped[operationID]
	if !ok {
		t.Errorf("%s names no channel and is not listed here: decide how a limited key may use it", operationID)
	}
	return want
}

// fill puts the ids into a path of the contract.
func fill(path string, ids map[string]string) string {
	for name, id := range ids {
		path = strings.ReplaceAll(path, name, id)
	}
	// Any other id (a key, a session, an assistant) only has to parse.
	for strings.Contains(path, "{") {
		start, end := strings.Index(path, "{"), strings.Index(path, "}")
		path = path[:start] + uuid.NewV7().String() + path[end+1:]
	}
	return path
}

// wantFor is the status a channel-limited key gets from op: 403 unless
// the operation declares x-channels, or what a token-only one answers.
func wantFor(t *testing.T, op *openapi3.Operation, path string, unscoped, tokenOnly map[string]int) int {
	t.Helper()
	if code, ok := tokenOnly[op.OperationID]; ok {
		return code
	}
	if op.Extensions["x-channels"] == true {
		return expected(t, op.OperationID, path, unscoped)
	}
	return http.StatusForbidden
}

// complianceClosedToLimitedKeys checks what was decided for compliance: no
// x-channels. The retention policies and a channel's are the workspace's
// and its owners' business, the export and deleting an account span every
// channel (ADR 0016); the walk finds them refused (403).
func complianceClosedToLimitedKeys(t *testing.T, spec *openapi3.T) {
	t.Helper()
	for _, id := range []string{
		"GetRetentionPolicy", "SetRetentionPolicy", "GetChannelRetention", "SetChannelRetention",
		"ExportMyData", "DeleteMyAccount", "DeleteUser",
	} {
		if op := operation(spec, id); op == nil || op.Extensions["x-channels"] != nil {
			t.Errorf("%s: want it in the contract without x-channels", id)
		}
	}
}

// operation finds an operation of the contract by its generated name.
func operation(spec *openapi3.T, id string) *openapi3.Operation {
	for _, item := range spec.Paths.Map() {
		for _, op := range item.Operations() {
			if strings.EqualFold(op.OperationID, id) {
				return op
			}
		}
	}
	return nil
}

// The billing operations are closed to a key limited to channels, the
// channel's own keys and usage included: a provider key spends money
// wherever it is used, and usage names every channel (docs/explanation/assistants.md#who-pays).
func TestBillingIsClosedToAKeyLimitedToChannels(t *testing.T) {
	t.Parallel()
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	billing := 0
	for _, item := range spec.Paths.Map() {
		for _, op := range item.Operations() {
			if op.Tags[0] != "billing" {
				continue
			}
			billing++
			if op.Extensions["x-channels"] == true {
				t.Errorf("%s is open to a key limited to channels", op.OperationID)
			}
		}
	}
	if billing != 14 {
		t.Errorf("%d billing operations; decide x-channels for a new one here", billing)
	}
}

// A quote is held to the key's channels at both ends: a message of the
// key's channel cannot be forwarded out of it (the walk above checks the
// other way in).
func TestAKeyLimitedToAChannelForwardsNothingOutOfIt(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	rec := w.call(t, http.MethodPost, "/channels/"+w.allowed.String()+"/messages", `{"markdown":"inside"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("post: %d %s", rec.Code, rec.Body)
	}
	var m api.Message
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	out := w.call(t, http.MethodPost, "/messages/"+m.Id.String()+"/quotes", `{"channelId":"`+w.other.String()+`"}`)
	if out.Code != http.StatusNotFound {
		t.Errorf("forward out of the key's channel: %d %s", out.Code, out.Body)
	}
	in := w.call(t, http.MethodPost, "/messages/"+m.Id.String()+"/quotes", `{"channelId":"`+w.allowed.String()+`","markdown":"yes"}`)
	if in.Code != http.StatusCreated {
		t.Errorf("a quote-reply in the key's channel: %d %s", in.Code, in.Body)
	}
	if rec := w.call(t, http.MethodPost, "/messages/"+m.Id.String()+"/unread", ""); rec.Code != http.StatusNoContent {
		t.Errorf("marking unread in the key's channel: %d %s", rec.Code, rec.Body)
	}
}

// queryOf is the query an operation requires, so the walk reaches its
// handler rather than the contract's 400.
func queryOf(operationID string, ids map[string]string) string {
	return map[string]string{
		"UploadAttachment":         "?name=x.txt",
		"ListAvailability":         "?userIds=" + ids["{userId}"],
		"ListPresence":             "?userIds=" + ids["{userId}"],
		"ListAiProviders":          "?scope=channel&channelId=" + ids["{channelId}"],
		"ListAgentHooks":           "?scope=channel&ownerId=" + ids["{channelId}"],
		"ListAgentHookOwners":      "?scope=channel",
		"ListWorkflows":            "?channelId=" + ids["{channelId}"],
		"GetAiUsage":               "?by=channel",
		"SearchMessages":           "?q=hello",
		"SearchWorkspace":          "?q=hello",
		"SearchHandbook":           "?q=hello",
		"SearchGifs":               "?q=cat",
		"GetDirectoryEntries":      "?id=" + ids["{userId}"],
		"GetMessages":              "?messageIds=" + ids["{messageId}"],
		"GetChannels":              "?id=" + ids["{channelId}"],
		"ListSkills":               "?scope=channel&ownerId=" + ids["{channelId}"],
		"GetSkillFile":             "?path=SKILL.md",
		"ListConnectors":           "?scope=channel&ownerId=" + ids["{channelId}"],
		"ListConnectorConnections": "?side=channel&ownerId=" + ids["{channelId}"],
		"ListMyAnswerRatings":      "?answerId=" + ids["{messageId}"],
		"GetCalendarFreeBusy":      "?from=2026-12-01T09:00:00Z&to=2026-12-02T09:00:00Z",
		"ListCalendarEvents":       "?from=2026-12-01T09:00:00Z&to=2026-12-02T09:00:00Z",
		"ReadDocument":             "?kind=document",
		"ListCommits":              "?since=0",
		"ListDocumentCommits":      "?after=0",
		"PruneBackupEntries":       "?before=1",

		"ListSealedDocumentEntries": "?after=0", "ListSealedDocumentObjections": "?version=1",
	}[operationID]
}

// messagesByIDHoldToTheKeysChannel reads the other channel's message by id
// With the key: it is unavailable, not shown.
func (w keyWorld) messagesByIDHoldToTheKeysChannel(t *testing.T) {
	t.Helper()
	rec := w.call(t, http.MethodGet, "/messages?messageIds="+w.message.String(), "")
	var read api.MessagesByID
	if err := json.Unmarshal(rec.Body.Bytes(), &read); err != nil {
		t.Fatal(err)
	}
	if len(read.Items) != 0 || len(read.Unavailable) != 1 || uuid.UUID(read.Unavailable[0]) != w.message {
		t.Errorf("messages by id outside the key's channel: %+v", read)
	}
}

// channelsByIDHoldToTheKeysChannel names both channels by id with the
// key: only its own comes back.
func (w keyWorld) channelsByIDHoldToTheKeysChannel(t *testing.T) {
	t.Helper()
	rec := w.call(t, http.MethodGet, "/channels/by-id?id="+w.other.String()+"&id="+w.allowed.String(), "")
	var read api.ChannelList
	if err := json.Unmarshal(rec.Body.Bytes(), &read); err != nil {
		t.Fatal(err)
	}
	if len(read.Items) != 1 || uuid.UUID(read.Items[0].Id) != w.allowed {
		t.Errorf("channels by id with a key limited to one: %+v", read.Items)
	}
}

// bodies are the request bodies of the operations that need more than {}.
func (w keyWorld) bodies() map[string]string {
	return map[string]string{
		"UpdateChannel": `{"topic":"x"}`, "AddChannelMember": `{"userId":"` + w.owner.String() + `"}`,
		"PostMessage": `{"markdown":"x"}`, "EditMessage": `{"markdown":"x"}`, "UploadAttachment": "x",
		"MarkChannelRead":   `{"messageId":"` + w.message.String() + `"}`,
		"MarkThreadRead":    `{"messageId":"` + w.message.String() + `"}`,
		"AskAgent":          `{"agentId":"` + uuid.NewV7().String() + `"}`,
		"OpenDirectChannel": `{"userIds":["` + w.bob.String() + `"]}`,
		// A quote into the key's own channel of a message outside it.
		"QuoteMessage":             `{"channelId":"` + w.allowed.String() + `"}`,
		"AddChannelGroup":          `{"groupId":"` + uuid.NewV7().String() + `"}`,
		"SetChannelPosters":        `{"items":[]}`,
		"UpdateChannelAgentSwitch": `{"off":true}`, "SetChannelAgentPolicy": `{"grant":"thread"}`,
		"AnswerInteraction": `{"action":"ok"}`, "UpdateInteraction": `{"closed":true}`,
		"CastSealedBallot": `{"ciphertext":"eA==","epoch":0}`,
		"IssueBallotToken": `{"deviceId":"` + uuid.NewV7().String() + `","generation":0,"epoch":0,"digest":"` + strings.Repeat("A", 43) +
			`=","blinded":"` + strings.Repeat("A", 512) + `","signature":"` + strings.Repeat("A", 86) + `=="}`,
		"ReviseDraft":           `{"draft":"x","preset":"improve"}`,
		"PostCommit":            `{"deviceId":"` + uuid.NewV7().String() + `","epoch":0,"commit":"eA==","groupInfo":"eA=="}`,
		"CreateEncryptionGroup": `{"deviceId":"` + uuid.NewV7().String() + `","groupInfo":"eA=="}`,
		"ClaimKeyPackages":      `{"deviceIds":["` + uuid.NewV7().String() + `"]}`,
		"SkipCommit":            `{"deviceId":"` + uuid.NewV7().String() + `"}`,
		"ResetEncryptionGroup":  `{"deviceId":"` + uuid.NewV7().String() + `","groupInfo":"eA=="}`,
		"SetMailThreadState":    `{"state":"done"}`, "SendMailReply": `{"markdown":"x","to":["ada@acme.example"]}`,
		"PullIntoMailThread":       `{"userId":"` + w.owner.String() + `"}`,
		"DecideAgentAnswerPreview": `{"post":true,"textHash":"` + strings.Repeat("0", 64) + `"}`,
		"SetWorkflowBearerToken":   `{"url":"https://erp.example.org/","bearerToken":""}`,
	}
}

// tokenOnlyOperations are those a key is no credential for, with the
// status a key gets there, and their bodies: an incoming webhook takes its
// token alone, a meeting tool's event its signature (here no tool is set
// up), a provider's logout its logout token (here without single sign-on:
// no provider), a SAML answer its signed assertion (here no provider
// either), another
// workspace connecting to a shared channel its code,
// and its events their signature headers, without which they are
// malformed.
func tokenOnlyOperations(bodies map[string]string) map[string]int {
	bodies["RegisterOAuthClient"] = `{"redirect_uris":["ftp://tool.example.org/back"]}`
	bodies["RequestOwnerAccess"] = `{"scopes":["chat:read"],"reason":"x"}`
	bodies["ReceiveZoomEvent"] = `{"event":"x"}`
	bodies["ConnectChannelShare"] = `{"code":"omshare_x","url":"https://other.example.org","shareId":"` + uuid.NewV7().String() + `","name":"Other"}`
	bodies["ReceiveChannelShareEvent"] = `{"shareId":"` + uuid.NewV7().String() + `","event":"{}"}`
	return map[string]int{"PostWebhookMessage": http.StatusUnauthorized, "ReceiveZoomEvent": http.StatusUnauthorized,
		"LogoutSignOnSessions": http.StatusNotFound, "FinishSamlSignOn": http.StatusNotFound,
		"ConnectChannelShare": http.StatusUnauthorized, "ReceiveChannelShareEvent": http.StatusBadRequest,
		// An anonymous ballot is refused with any key, before it is read.
		"CastAnonymousBallot": http.StatusUnprocessableEntity,
		// The OAuth endpoints of MCP clients take no session or key: the
		// client's own credentials or none (docs/explanation/mcp-oauth.md).
		"RegisterOAuthClient": http.StatusBadRequest, "ExchangeOAuthToken": http.StatusBadRequest, "RevokeOAuthToken": http.StatusOK}
}

// syncShowsOnlyTheKeysChannel: what changed names the key's channel alone.
func (w keyWorld) syncShowsOnlyTheKeysChannel(t *testing.T) {
	t.Helper()
	var synced api.Sync
	if err := json.Unmarshal(w.call(t, http.MethodGet, "/sync", "").Body.Bytes(), &synced); err != nil {
		t.Fatal(err)
	}
	for _, c := range synced.Channels {
		if uuid.UUID(c.ChannelId) != w.allowed {
			t.Errorf("sync names %s, want only the key's channel", c.ChannelId)
		}
	}
	for _, c := range synced.Changes {
		if c.ChannelId == nil || uuid.UUID(*c.ChannelId) != w.allowed {
			t.Errorf("sync tells of %+v, want only what names the key's channel", c)
		}
	}
}
