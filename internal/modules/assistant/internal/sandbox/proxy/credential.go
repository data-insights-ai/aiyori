// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package proxy

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"
	"uuid"
)

// credentialUser is the user name of a run's proxy credential.
const credentialUser = "run"

// Signer makes the proxy credentials of runs whose script may reach
// Aiyori's own address (docs/explanation/agent-tools.md): the work role holds the secret the
// proxy shares, so a credential needs no database and ends by itself.
type Signer struct{ secret []byte }

// NewSigner returns a signer with the secret the proxy verifies with.
func NewSigner(secret []byte) Signer { return Signer{secret: secret} }

// Credential is the user and password ("run:<run>.<unix>.<mac>") a run's
// script sends the proxy, valid until until.
func (s Signer) Credential(runID uuid.UUID, until time.Time) string {
	claim := runID.String() + "." + strconv.FormatInt(until.Unix(), 10)
	return credentialUser + ":" + claim + "." + s.mac(claim)
}

func (s Signer) mac(claim string) string {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte(claim))
	return hex.EncodeToString(m.Sum(nil))
}

// verifies reports whether r carries a credential s made that has not
// expired at now.
func (s Signer) verifies(r *http.Request, now time.Time) bool {
	if len(s.secret) == 0 {
		return false
	}
	raw, ok := strings.CutPrefix(r.Header.Get("Proxy-Authorization"), "Basic ")
	if !ok {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	user, password, ok := strings.Cut(string(decoded), ":")
	claim, mac, found := strings.CutLast(password, ".")
	if !ok || !found || user != credentialUser || !hmac.Equal([]byte(mac), []byte(s.mac(claim))) {
		return false
	}
	_, unix, _ := strings.Cut(claim, ".")
	until, err := strconv.ParseInt(unix, 10, 64)
	return err == nil && now.Before(time.Unix(until, 0))
}
