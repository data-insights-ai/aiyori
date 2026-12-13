// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"
	"uuid"

	kithttpx "github.com/bds421/rho-kit/httpx/v2"
	"github.com/bds421/rho-kit/httpx/v2/middleware/stack"

	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// transferServer is the api's routes inside rho-kit's stack, as serve
// builds them, with a key of ada's and a channel she is in, a client for
// it, and what the handler reads of each upload (bodies). The same routes
// are served a second time with the request timeout as idle time
// (steadily): the traffic a test does not put under its idle time, which
// a busy machine may pause longer than that.
type transferServer struct {
	url, token, channel string
	store               *chattest.Store
	client              *http.Client
	bodies              *bodies
	steady              *transferServer
}

// steadily is s on the routes whose idle time is the request timeout.
func (s transferServer) steadily() transferServer { return *s.steady }

// newTransferServer serves HTTP/1.1.
func newTransferServer(t *testing.T, transfer limits.Transfer, opts ...files.Option) transferServer {
	t.Helper()
	return newTransferServerOn(t, false, transfer, opts...)
}

// newTransferServerOn serves HTTP/2 over TLS when h2 is set, as Caddy
// reaches the api, and HTTP/1.1 otherwise.
func newTransferServerOn(t *testing.T, h2 bool, transfer limits.Transfer, opts ...files.Option) transferServer {
	t.Helper()
	accounts := identitytest.NewStore()
	ada := identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, Email: "ada@example.org", DisplayName: "Ada",
		Role: identity.RoleMember, CreatedAt: time.Now(),
	}
	if err := accounts.InsertUser(t.Context(), ada); err != nil {
		t.Fatal(err)
	}
	app := newTestApp(t, accounts, "dev", opts...)
	asAda := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada.ID, Role: ada.Role, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	key, err := app.parts.Keys.CreateMyAPIKey(asAda, identity.NewAPIKey{Name: "test", Scopes: []string{identity.ScopeChatRead, identity.ScopeChatWrite}})
	if err != nil {
		t.Fatal(err)
	}
	channel, err := app.chatParts.Channels.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	observed := newBodies(t)
	serve := func(transfer limits.Transfer) transferServer {
		server := httptest.NewUnstartedServer(stack.Default(observed.wrap(app.handler), testLogger(t), limits.StackOptions(transfer, realtime.Path)...))
		limits.ServerTimeouts(server.Config) // as serve sets them
		if h2 {
			server.EnableHTTP2 = true
			server.StartTLS()
		} else {
			server.Start()
		}
		t.Cleanup(server.Close)
		return transferServer{url: server.URL, token: key.Token, channel: channel.ID.String(), store: app.chatStore, client: server.Client(), bodies: observed}
	}
	s, steady := serve(transfer), serve(testLimits(limits.RequestTimeout))
	s.steady = &steady
	return s
}

// upload stores size random bytes and returns them and the download path.
func (s transferServer) upload(t *testing.T, size int) ([]byte, string) {
	t.Helper()
	file := make([]byte, size)
	rand.Read(file)
	status, body := s.steadily().send(t.Context(), t, http.MethodPost, "/api/v1/channels/"+s.channel+"/attachments?name=big.bin", file)
	if status != http.StatusCreated {
		t.Fatalf("upload: %d %s", status, body)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	return file, "/api/v1/attachments/" + created.ID + "/content"
}

// A file well over the kit's 1 MiB response buffer goes up and comes back.
// It tests the sizes, not the deadlines: the idle time is the request
// timeout, as a busy machine may leave the client's writer without a CPU
// for longer than a second, and a server that cut it off then would close
// the connection under its upload (broken pipe).
func TestLargeFilesPassTheStackBothWays(t *testing.T) {
	t.Parallel()
	s := newTransferServer(t, testLimits(limits.RequestTimeout))
	file, path := s.upload(t, 3<<20)
	status, got := s.send(t.Context(), t, http.MethodGet, path, nil)
	if status != http.StatusOK || !bytes.Equal(got, file) {
		t.Errorf("download: %d, %d bytes", status, len(got))
	}
}

// A client that stops reading is cut off after the idle time, and its
// download slot goes to the next one (one slot in all here).
func TestAStalledReaderLosesItsSlot(t *testing.T) {
	t.Parallel()
	// Only the stalled reader meets the short idle time; the upload and the
	// next download go steadily, so no pause of theirs is cut off.
	s := newTransferServer(t, testLimits(100*time.Millisecond), files.WithMaxDownloads(1))
	file, path := s.upload(t, 24<<20)
	stalled, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", strings.TrimPrefix(s.url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stalled.Close() })         //nolint:errcheck // test connection
	stalled.(*net.TCPConn).SetReadBuffer(4 << 10) //nolint:errcheck // smaller only makes the stall come sooner
	request := "GET " + path + " HTTP/1.1\r\nHost: test\r\nAuthorization: Bearer " + s.token + "\r\n\r\n"
	if _, err := io.WriteString(stalled, request); err != nil {
		t.Fatal(err)
	}
	// The server answers before the stall. A busy machine may read the
	// answer only after the cut-off, whose reset discards it: either way the
	// stalled download held the slot.
	head := make([]byte, 12)
	_, err = io.ReadFull(stalled, head)
	if err == nil && string(head) != "HTTP/1.1 200" || err != nil && !errors.Is(err, syscall.ECONNRESET) {
		t.Fatalf("the stalled download did not start: %q, %v", head, err)
	}
	// It reads no further; the next download gets the slot once the stalled
	// one is cut off. Kept, the slot would hang the test until go test's
	// timeout.
	status, got := s.steadily().send(t.Context(), t, http.MethodGet, path, nil)
	if status != http.StatusOK || !bytes.Equal(got, file) {
		t.Errorf("download after the stall: %d, %d bytes", status, len(got))
	}
}

// send calls the server at path with ada's key and returns the status and
// body.
func (s transferServer) send(ctx context.Context, t *testing.T, method, path string, body []byte) (int, []byte) {
	t.Helper()
	res, err := s.do(ctx, method, path, bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // read-only
	got, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, got
}

// do sends body of length bytes (-1 for unknown) with ada's key; it does
// not fail the test, so a goroutine may call it.
func (s transferServer) do(ctx context.Context, method, path string, body io.Reader, length int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.url+path, body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = length
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/octet-stream")
	return s.client.Do(req)
}

func TestOnlyTransfersGetTheLongDeadline(t *testing.T) {
	t.Parallel()
	transfer := testLimits(time.Second)
	id := "0193a5d0-0000-7000-8000-000000000001"
	cases := map[string]time.Duration{
		http.MethodPost + " /api/v1/channels/" + id + "/attachments": transfer.Deadline,
		http.MethodGet + " /api/v1/attachments/" + id + "/content":   transfer.Deadline,
		http.MethodPut + " /api/v1/me/avatar":                        transfer.Deadline,
		http.MethodPut + " /api/v1/workspace/logo":                   transfer.Deadline,
		http.MethodGet + " /api/v1/audit-events/export":              transfer.Deadline,
		http.MethodDelete + " /api/v1/attachments/" + id:             limits.RequestTimeout,
		http.MethodPost + " /api/v1/channels/" + id + "/messages":    limits.RequestTimeout,
		http.MethodGet + " /api/v1/channels":                         limits.RequestTimeout,
	}
	for request, want := range cases {
		var left time.Duration
		handler := stack.Default(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			deadline, _ := r.Context().Deadline()
			left = time.Until(deadline)
		}), slog.New(slog.DiscardHandler), limits.StackOptions(transfer, realtime.Path)...)
		method, path, _ := strings.Cut(request, " ")
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), method, path, nil))
		// More than half of it left tells 30 s from an hour, however long a
		// busy machine takes from the deadline to the handler.
		if left > want || left <= want/2 {
			t.Errorf("%s: %v left, want about %v", request, left, want)
		}
	}
}

// The server's own timeouts stay short for every route: only transfers
// get longer deadlines, set per request on the connection. The write
// timeout outlasts the request timeout, so its 503 still goes out.
func TestTheServerTimeoutsStayShort(t *testing.T) {
	t.Parallel()
	s := kithttpx.NewServer("127.0.0.1:0", http.NotFoundHandler(), limits.ServerTimeouts)
	if s.ReadTimeout != 15*time.Second || s.WriteTimeout != 35*time.Second {
		t.Errorf("read timeout %v, write timeout %v; want 15s and 35s", s.ReadTimeout, s.WriteTimeout)
	}
	if s.WriteTimeout <= limits.RequestTimeout || s.ReadTimeout >= limits.TransferTimeout {
		t.Errorf("write timeout %v must outlast the request timeout %v", s.WriteTimeout, limits.RequestTimeout)
	}
}
