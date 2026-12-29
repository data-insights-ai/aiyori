// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package encryptiontest

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
)

// Harness is the module's parts on the real chat service, all in memory,
// with chat asking the groups part as its delivery service.
type Harness struct {
	*moduletest.Chats
	Store   *Store
	Audit   *audittest.Recorder
	Account *account.Service
	Devices *devices.Service
	Groups  *mlsgroups.Service
	// The groups part's limiters (mlsgroups.Limiters), as the api's limit.
	Claims, Skips, Reports, Resets, MemberResets *PerKey
	// Registrations is the devices part's limiter of registrations a day.
	Registrations *PerKey
}

// NewHarness builds the harness.
func NewHarness(t testing.TB) *Harness {
	h := &Harness{Chats: moduletest.NewChats(t), Store: NewStore(), Audit: &audittest.Recorder{}, Claims: &PerKey{Most: 10}, Skips: &PerKey{Most: 30},
		Reports: &PerKey{Most: mlsgroups.MaxReportsOfPoster}, Resets: &PerKey{Most: 3}, MemberResets: &PerKey{Most: 1},
		Registrations: &PerKey{Most: devices.MaxRegistrations},
	}
	h.Account = account.New(h.Store.Account(), h.Audit, h.Clock)
	h.Devices = devices.New(h.Store.Devices(), h.Account, h.Audit, h.Registrations, h.Clock)
	limits := mlsgroups.Limiters{Claims: h.Claims, Skips: h.Skips, Reports: h.Reports, Resets: h.Resets, MemberResets: h.MemberResets}
	h.Groups = mlsgroups.New(h.Store.Groups(), h.Parts, h.Devices, h.Account, h.Audit, limits, h.Clock)
	h.Chats.Chats.SetEpochs(h.Groups)
	h.Chats.Chats.SetSeatKeys(h.Groups)
	return h
}

// Person is a person who set up their keys, with the private half of
// their identity key.
type Person struct {
	Ctx      context.Context
	ID       uuid.UUID
	Identity ed25519.PrivateKey
}

// SetUp is a new person who set up their keys in a browser session.
func (h *Harness) SetUp() Person {
	h.T.Helper()
	ctx, id := h.Person()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, err := h.Account.SetUp(ctx, pub, []byte("wrapped by the code"),
		account.Passkey{CredentialID: []byte("cred"), Wrapped: []byte("wrapped by the passkey")}, true)
	if err != nil {
		h.T.Fatalf("set up: %v", err)
	}
	return Person{Ctx: ctx, ID: id, Identity: priv}
}

// Device registers a device of the person, certified by their identity
// key, with KeyPackages to claim.
func (h *Harness) Device(p Person, packages ...string) devices.Device {
	h.T.Helper()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	d, err := h.Devices.Register(p.Ctx, "Browser", pub, ed25519.Sign(p.Identity, devices.CertificateMessage(p.ID, pub)))
	if err != nil {
		h.T.Fatalf("register: %v", err)
	}
	if len(packages) > 0 {
		var kps [][]byte
		for _, kp := range packages {
			kps = append(kps, []byte(kp))
		}
		if _, err := h.Devices.AddKeyPackages(p.Ctx, d.ID, kps, nil); err != nil {
			h.T.Fatalf("key packages: %v", err)
		}
	}
	return d
}

// Encrypted is an encrypted channel of the owner with the others in it.
func (h *Harness) Encrypted(owner Person, others ...Person) chat.ChannelView {
	h.T.Helper()
	c, err := h.Parts.CreateChannel(owner.Ctx, channels.NewChannel{Name: "vault-" + uuid.NewV7().String()[24:], Kind: chat.KindPrivate, Encrypted: true})
	if err != nil {
		h.T.Fatalf("create: %v", err)
	}
	for _, o := range others {
		h.Join(owner.Ctx, c.ID, o.ID)
	}
	return c
}

// Revoke revokes the person's device, signed by their identity key.
func (h *Harness) Revoke(p Person, d devices.Device) {
	h.T.Helper()
	if err := h.Devices.Revoke(p.Ctx, d.ID, ed25519.Sign(p.Identity, devices.RevocationMessage(p.ID, d.SignatureKey))); err != nil {
		h.T.Fatalf("revoke: %v", err)
	}
}

// PerKey allows Most calls per key, as a keyed rate limit within its
// window.
type PerKey struct {
	Most  int
	mu    sync.Mutex
	calls map[string]int
}

// Allow implements encryption.Limiter.
func (l *PerKey) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.calls == nil {
		l.calls = map[string]int{}
	}
	l.calls[key]++
	return l.calls[key] <= l.Most, time.Minute, nil
}
