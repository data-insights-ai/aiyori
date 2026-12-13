// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package cores

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity/hosts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// Sign-on reaches an identity provider on a private network once an admin
// listed its host, with identity alone: the list is identity's, so it
// holds whichever modules are on, the integrations module among them.
func TestSignOnReachesAListedPrivateHostWithoutIntegrations(t *testing.T) {
	t.Parallel()
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<EntityDescriptor/>")
	}))
	t.Cleanup(issuer.Close)
	u, err := url.Parse(issuer.URL)
	if err != nil {
		t.Fatal(err)
	}
	stack := identitytest.NewStack(t)
	list := hosts.New(stack.Service, stack.Store)
	// The api's client, as internal/app builds it: before any module.
	fetch := fetchMetadata(egress.New(hosts.Allowed(stack.Store)).Privileged())
	if _, err := fetch(t.Context(), issuer.URL); err == nil {
		t.Fatal("an unlisted private host was reached")
	}
	if _, err := list.Allow(stack.As(stack.Admin().Token), u.Host); err != nil {
		t.Fatal(err)
	}
	got, err := fetch(t.Context(), issuer.URL)
	if err != nil || string(got) != "<EntityDescriptor/>" {
		t.Errorf("the listed issuer: %q, %v", got, err)
	}
}
