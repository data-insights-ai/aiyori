// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package webpush sends the delivery module's pushes (delivery.Pusher): the
// payload encrypted for the browser's keys with aes128gcm (RFC 8291,
// RFC 8188), the request signed with the server's VAPID key (RFC 8292)
// and sent through the egress client (ADR 0013), so a push service is a
// public https host.
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
)

// How long a push service keeps a push for a browser it cannot reach, such
// as a phone switched off: news of the day, not of a week.
const (
	ttl          = 12 * time.Hour
	recordSize   = 4096
	jwtLifetime  = 12 * time.Hour
	maxPayload   = 3993 // RFC 8291: 4096 less the header and tag
	answerToRead = 4096
)

// Sender implements delivery.Pusher.
type Sender struct {
	key     *ecdsa.PrivateKey
	public  []byte
	subject string
	client  *http.Client
	now     func() time.Time
}

// New reads the VAPID key (PKCS #8 PEM, P-256, as deploy/compose/secrets.sh
// writes it) and returns a sender that names subject (a mailto: or https
// URL); it posts once Through gave it its client, so the key is checked
// with the configuration, before the egress client exists.
func New(keyPEM []byte, subject string) (*Sender, error) {
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		return nil, redact.Safe("VAPID_PRIVATE_KEY: not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, redact.WrapSafe("VAPID_PRIVATE_KEY", err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, redact.Safe("VAPID_PRIVATE_KEY: not an EC key")
	}
	pub, err := key.PublicKey.ECDH()
	if err != nil || pub.Curve() != ecdh.P256() {
		return nil, redact.Safe("VAPID_PRIVATE_KEY: not a P-256 key")
	}
	if u, err := url.Parse(subject); err != nil || u.Scheme != "mailto" && u.Scheme != "https" {
		return nil, redact.Safe("VAPID_SUBJECT must be a mailto: or https URL")
	}
	return &Sender{key: key, public: pub.Bytes(), subject: subject, now: time.Now}, nil
}

// Through returns the sender posting with client, the egress package's
// web push client.
func (s *Sender) Through(client *http.Client) *Sender {
	out := *s
	out.client = client
	return &out
}

// PublicKey implements delivery.Pusher.
func (s *Sender) PublicKey() string { return base64.RawURLEncoding.EncodeToString(s.public) }

// Send implements delivery.Pusher.
func (s *Sender) Send(ctx context.Context, sub delivery.Subscription, payload []byte) error {
	if s.client == nil {
		return errors.New("webpush: no client (Through)")
	}
	if len(payload) > maxPayload {
		return fmt.Errorf("webpush: payload of %d bytes", len(payload))
	}
	body, err := Encrypt(sub.P256dh, sub.Auth, payload)
	if err != nil {
		return err
	}
	auth, err := s.authorization(sub.Endpoint)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("webpush: request: %w", err)
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", fmt.Sprint(int(ttl.Seconds())))
	req.Header.Set("Urgency", "high")
	resp, err := s.client.Do(req)
	if err != nil {
		// The endpoint is a secret address that lets anyone push to this
		// browser; the error of a failed request names it, the log must not.
		if ue, ok := errors.AsType[*url.Error](err); ok {
			return fmt.Errorf("webpush: send: %s: %w", ue.Op, ue.Err)
		}
		return fmt.Errorf("webpush: send: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.CopyN(io.Discard, resp.Body, answerToRead) // lets the connection be reused
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return delivery.ErrPushGone
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return fmt.Errorf("webpush: the push service answered %d", resp.StatusCode)
	}
	return nil
}

// authorization is the VAPID header: a JWT (ES256) for the endpoint's
// origin, and the public key.
func (s *Sender) authorization(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", fmt.Errorf("webpush: endpoint: %w", err)
	}
	enc := base64.RawURLEncoding
	header := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}{audience(u), s.now().Add(jwtLifetime).Unix(), s.subject})
	if err != nil {
		return "", err
	}
	signed := header + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signed))
	r, sig, err := ecdsa.Sign(rand.Reader, s.key, digest[:])
	if err != nil {
		return "", fmt.Errorf("webpush: sign: %w", err)
	}
	raw := make([]byte, 64)
	r.FillBytes(raw[:32])
	sig.FillBytes(raw[32:])
	return "vapid t=" + signed + "." + enc.EncodeToString(raw) + ", k=" + s.PublicKey(), nil
}

// Encrypt is RFC 8291: an ephemeral P-256 key agrees a secret with the
// browser's key, which with the browser's auth secret derives the key and
// nonce of one aes128gcm record (RFC 8188) carrying payload.
func Encrypt(browserKey, authSecret, payload []byte) ([]byte, error) {
	ua, err := ecdh.P256().NewPublicKey(browserKey)
	if err != nil {
		return nil, fmt.Errorf("webpush: browser key: %w", err)
	}
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // crypto/rand never fails
	return seal(shared, authSecret, salt, ua.Bytes(), as.PublicKey().Bytes(), payload)
}

func seal(shared, authSecret, salt, uaPublic, asPublic, payload []byte) ([]byte, error) {
	info := append(append([]byte("WebPush: info\x00"), uaPublic...), asPublic...)
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, string(info), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	header := make([]byte, 0, 16+4+1+len(asPublic))
	header = append(header, salt...)
	header = binary.BigEndian.AppendUint32(header, recordSize)
	header = append(header, byte(len(asPublic))) //nolint:gosec // a P-256 point, 65 bytes
	header = append(header, asPublic...)
	// The last (and only) record ends with the delimiter 0x02.
	return gcm.Seal(header, nonce, slices.Concat(payload, []byte{0x02}), nil), nil
}

// audience is the endpoint's origin as RFC 8292 wants it in "aud":
// without the default port, which push services leave out.
func audience(u *url.URL) string {
	return u.Scheme + "://" + strings.TrimSuffix(u.Host, ":443")
}
