// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package signon_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// pictured records the picture claims sign-ins handed on.
type pictured struct{ claims map[uuid.UUID]string }

func (p *pictured) TakeSignOnPicture(_ context.Context, userID uuid.UUID, claim string) {
	p.claims[userID] = claim
}

const picture = "https://lh3.googleusercontent.com/a/ACg8oc=s96-c"

// Only a Google provider's picture claim reaches the avatars: another
// provider's could name any address. Linking the account hands it on as a
// sign-in does: a person who links Google and keeps signing in with their
// passkey gets the picture too.
func TestOnlyAGoogleSignInOrLinkHandsOnItsPicture(t *testing.T) {
	for kind, want := range map[signon.ProviderKind]string{signon.KindOIDC: "", signon.KindGoogle: picture} {
		p := &pictured{claims: map[uuid.UUID]string{}}
		s := newSignOnHarness(t, signon.WithPictures(p))
		if kind != signon.KindOIDC {
			if _, err := s.signOns.UpdateSignOnProvider(s.admin, s.provider.ID, signon.SignOnProviderChange{Kind: new(kind)}); err != nil {
				t.Fatal(err)
			}
		}
		s.flow.Person.Picture = picture
		bob := s.linkBob()
		if got := p.claims[bob.User.ID]; got != want {
			t.Errorf("%s: linking handed on %q, want %q", kind, got, want)
		}
		clear(p.claims)
		s.ssoSession("idp-1", signon.SignOnStart{})
		if got := p.claims[bob.User.ID]; got != want {
			t.Errorf("%s: signing in handed on %q, want %q", kind, got, want)
		}
	}
}
