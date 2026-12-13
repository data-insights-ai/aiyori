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
