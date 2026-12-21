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
		return &TargetRefused{Field: field, Rule: "this host is listed for integrations an admin creates", Listed: true}
	case u.Scheme != "https" && !listed:
		return &TargetRefused{Field: field, Rule: "https; http only to a host an admin listed"}
	}
	return nil
}

// TargetRefused is CheckTarget's refusal of a URL, an ErrInvalidInput:
// Listed when the host is one admins listed, which only a privileged
// integration reaches, else a plain http URL to a host nobody listed.
type TargetRefused struct {
	Field  string
	Rule   string
	Listed bool
}

func (e *TargetRefused) Error() string { return Invalid(e.Field, e.Rule).Error() }

// Unwrap makes it an ErrInvalidInput, as every refused field.
func (e *TargetRefused) Unwrap() error { return ErrInvalidInput }
