// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package previews

import (
	"net/url"
	"testing"
)

// The common token shapes get no preview; an ordinary link does.
func TestSecretLinksAreTheCommonTokenShapes(t *testing.T) {
	checkSecretLinks(t, map[string]bool{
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
		"https://example.com/news/parliament-votes-on-the-new-budget-10482937":       false,
		"https://example.com/wiki/List_of_matches_of_the_2026_world_cup":             false,
		"https://example.com/i/550e8400-e29b-41d4-a716-446655440000":                 true,
		"https://example.com/i/abcd-efgh-ijkl-mnop-1234-5678":                        true,
		"https://example.com/i/dGhpcy1p-c2Fub3Ro-ZXIgdG9r_ZW4":                       true,
		"https://example.com/i/confirm-email-4839201746":                             true,
		"https://example.com/i/my-title-of-this-post-3f2a1b9c8d7e6f5a":               true,
		"https://example.com/i/sk-live-reset-Ab3dEf9GhIjK2lMnOpQr7sT":                true,
		"https://example.com/news/parliament-votes-on-the-new-budget-104829375":      true,
		"https://example.com/i/red-fox-blue-moon-1234567890":                         true,
		"https://example.com/i/red-fox-blue-moon-12345678":                           true,
		"https://example.com/confirm/red-fox-blue-moon-1234567890":                   true,
		"https://example.com/Confirm/red-fox-blue-moon-42":                           true,
		"https://example.com/email-verification/red-fox-blue-moon-42":                true,
		"https://example.com/join/correct-horse-battery-staple-42/now":               true,
		"https://example.com/account/reset-your-password-in-2026-now":                true,
		"https://example.com/i/red-fox-blue-moon-hill-1234-5678-9012":                true,
		"https://example.com/p?invite=red-fox-blue-moon-1234567890":                  true,
		"https://example.com/p?i=correct-horse-battery-staple-42":                    true,
		"https://example.com/p?title=10-things-to-know-about-postgres-in-2026":       true,
		"https://invite.example.com/red-fox-blue-moon-42":                            true,
		"https://example.com/i/red-fox-83920174658392":                               true,
	})
}

// Words and a number are an article's title only with a sign of one in the
// address, and never where the address names an action.
func TestATitleNeedsTheSignOfAnArticle(t *testing.T) {
	checkSecretLinks(t, map[string]bool{
		"https://app.example/l/brave-tiger-silver-cloud-4821":                        true,
		"https://example.de/einladung/rote-katze-blauer-mond-42":                     true,
		"https://example.de/bestaetigen/rote-katze-blauer-mond-42":                   true,
		"https://example.de/abmelden/rote-katze-blauer-mond-42":                      true,
		"https://example.com/i/correct-horse-battery-staple-42":                      true,
		"https://example.com/s/kqzvbnx-rtplmxw-qwe-4821":                             true,
		"https://example.com/claim/rote-katze-blauer-mond-42":                        true,
		"https://example.com/questions/how-to-parse-json-in-go-1-27":                 true,
		"https://example.com/claim/2026/12/brave-tiger-silver-cloud-4821":            true,
		"https://example.com/blog/unlock/brave-tiger-silver-cloud-4821.html":         true,
		"https://sso.example.com/news/brave-tiger-silver-cloud-4821":                 true,
		"https://example.com/blog/brave-tiger-silver-cloud-4821?do=delete":           true,
		"https://example.com/blog/brave-tiger-silver-cloud-4821?Cancel=1":            true,
		"https://example.com/blog/brave-tiger-silver-cloud-4821?a=%62est%C3%A4tigen": true,
		"https://example.de/best%C3%A4tigen/rote-katze-blauer-mond-2026":             true,
		"https://example.de/besta%CC%88tigen/rote-katze-blauer-mond-2026":            true,
		"https://example.de/zur%C3%BCcksetzen/rote-katze-blauer-mond-2026":           true,
		"https://example.de/einl%C3%B6sen/rote-katze-blauer-mond-2026":               true,
		"https://example.es/invitaci%C3%B3n/gato-rojo-luna-azul-2026":                true,
		"https://example.es/contrase%C3%B1a/gato-rojo-luna-azul-2026":                true,
		"https://example.es/restablecer/gato-rojo-luna-azul-2026":                    true,
		"https://example.com/2026/12/what-is-new-in-go-1-27":                         false,
		"https://example.com/2026/13/what-is-new-in-go-1-27":                         true,
		"https://example.com/log/2026-12-22/what-is-new-in-go-1-27":                  false,
		"https://example.com/politics/what-is-new-in-go-1-27.html":                   false,
		"https://example.com/politics/what-is-new-in-go-1-27.htm":                    false,
		"https://example.com/Blog/what-is-new-in-go-1-27/":                           false,
		"https://example.de/artikel/was-ist-neu-in-go-1-27":                          false,
		"https://example.es/noticias/novedades-de-la-version-18":                     false,
		"https://example.com/blogger/what-is-new-in-go-1-27":                         true,
		"https://example.com/world-cup-results-1966":                                 false,
		"https://example.com/brave-tiger-silver-cloud-1899":                          true,
		"https://example.com/blog/550e8400-e29b-41d4-a716-446655440000":              true,
	})
}

func checkSecretLinks(t *testing.T, links map[string]bool) {
	t.Helper()
	for raw, want := range links {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := secretLink(u); got != want {
			t.Errorf("%s: %v, want %v", raw, got, want)
		}
	}
}
