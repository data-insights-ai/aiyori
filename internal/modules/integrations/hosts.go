// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"context"
	"net/url"
	"strconv"
)

// CheckTarget is the save-time rule for an integration's URL: https, or
// http to a host on the workspace's list of internal hosts (Deps.Hosts);
// and a listed host only for an integration an admin created. The egress
// client enforces the same at every call.
func (s *Service) CheckTarget(ctx context.Context, field, raw string, privileged bool) error {
	u, err := url.Parse(raw)
	if err != nil {
		return Invalid(field, "a URL")
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	n, _ := strconv.Atoi(port) // checkURL took the port
	listed, err := s.p.Hosts.HostAllowed(ctx, u.Hostname(), n)
	switch {
	case err != nil:
		return err
	case listed && !privileged:
		return Invalid(field, "this host is listed for integrations an admin creates")
	case u.Scheme != "https" && !listed:
		return Invalid(field, "https; http only to a host an admin listed")
	}
	return nil
}
