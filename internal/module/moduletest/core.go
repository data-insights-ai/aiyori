// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package moduletest

import (
	"context"
	"log/slog"
	"net/url"
	"testing"
	"time"

	"github.com/bds421/rho-kit/crypto/v2/envelope/kekstatic"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/outbox/outboxtest"

	"bytes"

	"github.com/data-insights-ai/aiyori/internal/chat"

	"github.com/data-insights-ai/aiyori/internal/api"

	"github.com/oapi-codegen/runtime/types"
)

// Core is a core without infrastructure, what a module builds on but does
// not call while it builds: an outbox that keeps nothing, a Redis client
// that reaches no server (it connects on its first command), a key
// encryption key, ten years of run retention, a public URL, an egress client that lists
// no internal host, a message shown by its ids and text, and background
// tasks that never start. A test sets what its module calls.
func Core(t testing.TB) module.Core {
	t.Helper()
	kek, err := kekstatic.NewKEK("test", make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	redis := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1"})
	t.Cleanup(func() { _ = redis.Close() })
	return module.Core{
		Events: outboxtest.Discard(), Redis: redis, AIKeys: kek, Secrets: kek,
		SecretOf:     func(salt []byte) string { return egress.SecretOf(bytes.Repeat([]byte{7}, egress.MinKeyLength), salt) },
		Logger:       slog.New(slog.DiscardHandler),
		RunRetention: 3653 * 24 * time.Hour,
		Background:   func(string, func(context.Context) error) {},
		PublicURL:    &url.URL{Scheme: "https", Host: "aiyori.example"},
		Egress:       egress.New(func(context.Context, string, int) (bool, error) { return false, nil }),
		Message: func(_ context.Context, m chat.MessageView) api.Message {
			return api.Message{Id: types.UUID(m.ID), ChannelId: types.UUID(m.ChannelID), Markdown: m.Markdown}
		},
	}
}
