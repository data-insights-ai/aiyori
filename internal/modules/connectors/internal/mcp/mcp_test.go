// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mcp_test

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	mcpclient "github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/mcp"
)

const skillMD = "---\nname: notes\ndescription: How we write notes.\n---\nWrite short notes."

type listParams struct {
	mcp.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

type listResult struct {
	mcp.ResultBase
	Skills     []map[string]any `json:"skills"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

// remote is an MCP server at /mcp behind a bearer token, with its
// protected resource metadata and an authorization server at its root.
type remote struct {
	*httptest.Server
	mu     sync.Mutex
	forms  []map[string][]string
	skills bool
}

func newRemote(t *testing.T, skills bool) (*remote, *mcpclient.Client) {
	t.Helper()
	r := &remote{skills: skills}
	mux := http.NewServeMux()
	mux.Handle("/mcp", r.guarded(stateless(func() *mcp.Server { return r.server(t) })))
	mux.HandleFunc("/prm", func(w http.ResponseWriter, _ *http.Request) {
		r.json(w, map[string]any{"resource": r.URL + "/mcp", "authorization_servers": []string{r.URL}, "scopes_supported": []string{"files.read"}})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		r.json(w, map[string]any{
			"issuer": r.URL, "authorization_endpoint": r.URL + "/authorize", "token_endpoint": r.URL + "/token",
			"response_types_supported": []string{"code"}, "code_challenge_methods_supported": []string{"S256"}, "revocation_endpoint": r.URL + "/revoke",
			"authorization_response_iss_parameter_supported": true, "client_id_metadata_document_supported": true,
		})
	})
	mux.HandleFunc("POST /revoke", func(w http.ResponseWriter, req *http.Request) {
		if err := req.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		r.mu.Lock()
		r.forms = append(r.forms, req.PostForm)
		r.mu.Unlock()
	})
	r.Server = httptest.NewTLSServer(mux)
	t.Cleanup(r.Close)
	roots := x509.NewCertPool()
	roots.AddCert(r.Certificate())
	noInternalHost := func(context.Context, string, int) (bool, error) { return false, nil }
	return r, mcpclient.New(egress.New(noInternalHost, egress.WithAnyAddress(), egress.WithRoots(roots)).Connectors())
}

// stateless serves the MCP server that server gives, without sessions.
func stateless(server func() *mcp.Server) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server() }, &mcp.StreamableHTTPOptions{Stateless: true})
}

func (r *remote) json(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, v) // a test server's answer
}

// guarded answers 401 with the metadata's URL without the token.
func (r *remote) guarded(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer tok" {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+r.URL+`/prm"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, req)
	})
}

func (r *remote) server(t *testing.T) *mcp.Server {
	caps := &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}, Resources: &mcp.ResourceCapabilities{}}
	if r.skills {
		caps.Extensions = map[string]any{"io.modelcontextprotocol/skills": map[string]any{}}
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "drive", Version: "1"}, &mcp.ServerOptions{Capabilities: caps})
	search := &mcp.Tool{
		Name: "search", Description: "Searches.", InputSchema: map[string]any{"type": "object"},
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}
	s.AddTool(search,
		func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "found " + string(req.Params.Arguments)}}}, nil
		})
	s.AddTool(&mcp.Tool{Name: "send", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "no such file"}}}, nil
	})
	s.AddTool(&mcp.Tool{Name: "choose", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: "pick one"},
			&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "ui://form", MIMEType: connectors.A2UIMediaType, Text: `{"components":[]}`}},
			&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "ui://app", MIMEType: "text/html;profile=mcp-app", Text: "<script>"}},
		}}, nil
	})
	s.AddResource(&mcp.Resource{URI: "skill://notes/SKILL.md", Name: "notes"},
		func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, Text: skillMD}}}, nil
		})
	sum := sha256.Sum256([]byte(skillMD))
	if err := mcp.AddReceivingCustomMethod(s, "skills/list", func(_ context.Context, _ *mcp.ServerSession, p *listParams) (*listResult, error) {
		if p.Cursor == "" {
			return &listResult{NextCursor: "2", Skills: []map[string]any{{
				"uri": "skill://notes/SKILL.md", "frontmatter": map[string]any{"name": "notes"},
				"resources": []map[string]any{{"uri": "skill://notes/SKILL.md", "digest": "sha256:" + hex.EncodeToString(sum[:]), "size": len(skillMD)}},
			}}}, nil
		}
		return &listResult{Skills: []map[string]any{
			{"uri": "skill://live/SKILL.md", "frontmatter": map[string]any{"name": "live"}, "resources": "dynamic"},
			{"uri": "skill://broken/SKILL.md", "frontmatter": map[string]any{"name": "broken"}},
		}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestToolsAreListedAndCalledWithTheToken(t *testing.T) {
	r, c := newRemote(t, false)
	e := connectors.Endpoint{URL: r.URL + "/mcp", Token: "tok"}
	tools, err := c.Tools(t.Context(), e)
	if err != nil || len(tools) != 3 {
		t.Fatalf("tools %+v: %v", tools, err)
	}
	i := slices.IndexFunc(tools, func(t connectors.RemoteTool) bool { return t.Name == "search" })
	if i < 0 || !tools[i].ReadOnly || tools[i].Destructive || tools[i].Schema["type"] != "object" {
		t.Errorf("tools %+v", tools)
	}
	// A tool that does not say whether it destroys may (MCP's default).
	if i := slices.IndexFunc(tools, func(t connectors.RemoteTool) bool { return t.Name == "send" }); i < 0 || !tools[i].Destructive {
		t.Errorf("send %+v", tools)
	}
	res, err := c.CallTool(t.Context(), e, "search", map[string]any{"q": "plan"}, false)
	if err != nil || res.IsError || len(res.Texts) != 1 || !strings.Contains(res.Texts[0], `"q":"plan"`) {
		t.Errorf("result %+v: %v", res, err)
	}
	if res, err := c.CallTool(t.Context(), e, "send", nil, false); err != nil || !res.IsError {
		t.Errorf("result %+v: %v", res, err)
	}
	// An A2UI form comes apart from the texts; an MCP App stays a resource.
	res, err = c.CallTool(t.Context(), e, "choose", nil, false)
	if err != nil || string(res.UI) != `{"components":[]}` || len(res.Texts) != 2 || res.Texts[1] != "<script>" {
		t.Errorf("a form: %+v: %v", res, err)
	}
	if _, err := c.Tools(t.Context(), connectors.Endpoint{URL: e.URL, Token: "wrong"}); err == nil {
		t.Error("listed without the token")
	}
}

func TestSkillsAreListedOnEveryPageAndRead(t *testing.T) {
	r, c := newRemote(t, true)
	e := connectors.Endpoint{URL: r.URL + "/mcp", Token: "tok"}
	listed, err := c.Skills(t.Context(), e)
	if err != nil || len(listed) != 2 || listed[0].URI != "skill://notes/SKILL.md" || len(listed[0].Files) != 1 ||
		listed[0].Files[0].Size != int64(len(skillMD)) || !listed[1].Dynamic {
		t.Fatalf("skills %+v: %v", listed, err)
	}
	contents, err := c.Read(t.Context(), e, []string{"skill://notes/SKILL.md"})
	if err != nil || len(contents) != 1 || string(contents[0]) != skillMD {
		t.Errorf("read %q: %v", contents, err)
	}
	r.skills = false
	if _, err := c.Skills(t.Context(), e); err != connectors.ErrNoSkills { //nolint:errorlint // returned as is
		t.Errorf("a server without the extension: %v", err)
	}
}

func TestTheAuthorizationServerIsFoundAndATokenRevoked(t *testing.T) {
	r, c := newRemote(t, false)
	a, err := c.Authorization(t.Context(), r.URL+"/mcp")
	if err != nil || a.Issuer != r.URL || a.TokenEndpoint != r.URL+"/token" || a.Resource != r.URL+"/mcp" || !a.IssParameter || !a.MetadataDocuments ||
		!slices.Equal(a.Scopes, []string{"files.read"}) {
		t.Fatalf("authorization %+v: %v", a, err)
	}
	conn := connectors.Connection{TokenEndpoint: a.TokenEndpoint, RevocationEndpoint: a.RevocationEndpoint, ClientID: "client", Resource: a.Resource}
	if err := c.Revoke(t.Context(), conn, "ref"); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	revoke := r.forms[0]
	if revoke["token"][0] != "ref" || revoke["client_id"][0] != "client" || a.RevocationEndpoint != r.URL+"/revoke" {
		t.Errorf("forms %+v", r.forms)
	}
}
