// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package llm

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"

	llm "github.com/bds421/rho-llm"
)

// statusClientClosed is what some gateways answer when they gave up on a
// request the provider may have worked on.
const statusClientClosed = 499

// refused says the provider did no work for the request that failed with
// err, so it bills nothing: it turned the request away (the key, its
// quota, the rate, an overload, a request it cannot take), or the request
// never reached it. A timeout, a stop, a broken connection or a server's
// error is none of these: the provider may have read it all.
func refused(err error) bool {
	if api, ok := errors.AsType[*llm.APIError](err); ok {
		switch s := api.StatusCode; s {
		case http.StatusRequestTimeout, statusClientClosed:
			return false
		default:
			return s >= 400 && s < 500 || llm.IsOverloaded(err)
		}
	}
	if op, ok := errors.AsType[*net.OpError](err); ok && (op.Op == "dial" || op.Op == "proxyconnect") {
		return true
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return true
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return true
	}
	return errors.Is(err, llm.ErrPrivateAddress) || errors.Is(err, llm.ErrCircuitOpen) || errors.Is(err, llm.ErrNoAvailableProfiles)
}
