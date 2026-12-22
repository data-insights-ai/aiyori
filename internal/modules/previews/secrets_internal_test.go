// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package previews

import (
	"net/url"
	"testing"
)

// The common token shapes get no preview; an ordinary link does.
func TestSecretLinksAreTheCommonTokenShapes(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://example.com/docs/getting-started?page=2":                            false,
		"https://example.com/reset?oauth_code=x":                                     true,
		"https://s3.example.com/f?X-Amz-Credential=a&X-Amz-Signature=b":              true,
		"https://example.com/v?apiKey=x":                                             true,
		"https://example.com/j/eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.sig": true,
		"https://example.com/i?t=aGVsbG8gd29ybGQgMTIzNDU2Nzg5MA%3D%3D":               true,
		"https://example.com/i?t=ab12%2Bcd34%2Bef56%2Bgh78%2Bij90":                   true,
		"https://example.com/d/Ab3dEf9GhIjK.lMnOpQr7sTuV0wXyZ12345.pdf":              true,
		"https://example.com/10-things-to-know-about-postgres-in-2026":               false,
		"https://example.com/blog/introducing-postgresql-18.html":                    false,
		"https://example.com/2026/12/Release-notes-for-version-5-of-the-v2-api":      false,
		"https://example.com/news/parliament-votes-on-the-new-budget-104829375":      false,
		"https://example.com/wiki/List_of_matches_of_the_2026_world_cup":             false,
		"https://example.com/i/550e8400-e29b-41d4-a716-446655440000":                 true,
		"https://example.com/i/abcd-efgh-ijkl-mnop-1234-5678":                        true,
		"https://example.com/i/dGhpcy1p-c2Fub3Ro-ZXIgdG9r_ZW4":                       true,
		"https://example.com/i/confirm-email-4839201746":                             true,
		"https://example.com/i/my-title-of-this-post-3f2a1b9c8d7e6f5a":               true,
		"https://example.com/i/sk-live-reset-Ab3dEf9GhIjK2lMnOpQr7sT":                true,
		"https://example.com/i/red-fox-83920174658392":                               true,
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := secretLink(u); got != want {
			t.Errorf("%s: %v, want %v", raw, got, want)
		}
	}
}
