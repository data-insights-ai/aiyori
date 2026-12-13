// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pictures_test

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

func TestOnlyGooglesPictureHostsAreTaken(t *testing.T) {
	for claim, want := range map[string]string{
		"https://lh3.googleusercontent.com/a/ACg8ocK1=s96-c":      "https://lh3.googleusercontent.com/a/ACg8ocK1=s256-c",
		"https://lh5.googleusercontent.com/a/ACg8ocK1":            "https://lh5.googleusercontent.com/a/ACg8ocK1=s256-c",
		"https://lh3.googleusercontent.com:443/a/X=s96-c?sz=50#f": "https://lh3.googleusercontent.com/a/X=s256-c",
		"http://lh3.googleusercontent.com/a/X=s96-c":              "",
		"https://doc-0s-1c.googleusercontent.com/a/X":             "",
		"https://lh3.googleusercontent.com.example.org/a/X":       "",
		"https://evil.example.org/lh3.googleusercontent.com/a/X":  "",
		"https://user@lh3.googleusercontent.com/a/X":              "",
		"https://lh3.googleusercontent.com:8443/a/X":              "",
		"https://lh3.googleusercontent.com/":                      "",
		"https://127.0.0.1/a/X":                                   "",
		"lh3.googleusercontent.com/a/X":                           "",
	} {
		got, err := pictures.GooglePicture(claim)
		if want == "" && !errors.Is(err, pictures.ErrNotAGooglePicture) || want != "" && (err != nil || got != want) {
			t.Errorf("%s: %q, %v; want %q", claim, got, err, want)
		}
	}
}

// googleServer stands in for Google's picture hosts: it serves the PNG of
// pictures[path], counting the requests.
type googleServer struct {
	pictures map[string][]byte
	requests atomic.Int32
}

// newSignOnHarness is a harness whose pictures fetch through the egress
// client from s, whatever the Google host an address names.
func newSignOnHarness(t *testing.T, s *googleServer) (*harness, *pictures.Service) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		body, ok := s.pictures[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", http.DetectContentType(body))
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	client := egress.New(func(context.Context, string, int) (bool, error) { return false, nil }, egress.WithAnyAddress(), egress.WithRoots(roots))
	fetch := func(ctx context.Context, address string) (pictures.AvatarUpload, error) {
		u, err := url.Parse(address)
		if err != nil {
			return pictures.AvatarUpload{}, err
		}
		f, err := client.Picture(ctx, srv.URL+u.Path)
		if err != nil {
			return pictures.AvatarUpload{}, err
		}
		return pictures.AvatarUpload{ContentType: f.ContentType, Body: f.Body}, nil
	}
	h := newHarness(t)
	return h, pictures.New(h.Service, h.Store, pictures.WithSignOnPictures(fetch, nil))
}

func avatarOf(t *testing.T, h *harness, userID uuid.UUID) identity.Profile {
	t.Helper()
	p, err := h.Store.ProfileOf(t.Context(), userID)
	if err != nil && !errors.Is(err, identity.ErrNotFound) {
		t.Fatal(err)
	}
	return p
}

func TestASignOnPictureIsReplacedWhenGooglesChanges(t *testing.T) {
	google := &googleServer{pictures: map[string][]byte{
		"/a/one=s256-c": encodePNG(t, halves(96, 96, false)),
		"/a/two=s256-c": encodePNG(t, halves(96, 96, true)),
	}}
	h, pics := newSignOnHarness(t, google)
	bob := h.Member()
	ctx := t.Context()
	if err := pics.SignOnAvatar(ctx, bob.User.ID, "https://lh3.googleusercontent.com/a/one=s96-c"); err != nil {
		t.Fatal(err)
	}
	first := avatarOf(t, h, bob.User.ID)
	if !first.HasAvatar() || first.AvatarSource != identity.AvatarSignOn || h.blobs.Len() != 2*len(identity.AvatarSizes) {
		t.Fatalf("the first sign-on: %+v, %d files", first, h.blobs.Len())
	}
	if err := pics.SignOnAvatar(ctx, bob.User.ID, "https://lh3.googleusercontent.com/a/one=s96-c"); err != nil {
		t.Fatal(err)
	}
	if n := google.requests.Load(); n != 1 || avatarOf(t, h, bob.User.ID).Avatar != first.Avatar {
		t.Errorf("an unchanged picture: %d requests, want it fetched once", n)
	}
	if err := pics.SignOnAvatar(ctx, bob.User.ID, "https://lh3.googleusercontent.com/a/two=s96-c"); err != nil {
		t.Fatal(err)
	}
	if second := avatarOf(t, h, bob.User.ID); second.Avatar == first.Avatar || second.AvatarSource != identity.AvatarSignOn {
		t.Errorf("a changed picture kept the avatar %v", second.Avatar)
	}
	if n := len(changes(h)); n != 2 {
		t.Errorf("%d events, want one per picture taken", n)
	}
}

// bottomLeft is the color of the bottom left pixel of the avatar shown:
// red for halves side by side (Google's here), blue for halves one above
// the other (the upload).
func bottomLeft(t *testing.T, h *harness, token string, userID uuid.UUID) color.Color {
	t.Helper()
	img := readAvatar(t, h, token, userID, 64)
	return color.RGBAModel.Convert(img.At(0, 63))
}

// The upload is shown over the Google picture, which is stored apart:
// removing the upload shows it at once, under a new version; removing it
// too shows none until the next sign-on.
func TestAnUploadIsShownOverTheSignOnPicture(t *testing.T) {
	google := &googleServer{pictures: map[string][]byte{"/a/one=s256-c": encodePNG(t, halves(96, 96, false))}}
	h, pics := newSignOnHarness(t, google)
	ada, bob := h.Admin(), h.Member()
	uploaded, err := pics.SetAvatar(h.As(bob.Token), pictures.AvatarUpload{ContentType: "image/png", Body: bytes.NewReader(encodePNG(t, halves(64, 64, true)))})
	if err != nil {
		t.Fatal(err)
	}
	if err := pics.SignOnAvatar(t.Context(), bob.User.ID, "https://lh3.googleusercontent.com/a/one=s96-c"); err != nil {
		t.Fatal(err)
	}
	p := avatarOf(t, h, bob.User.ID)
	if p.Avatar != uploaded.Avatar || p.AvatarSource != identity.AvatarUploaded || bottomLeft(t, h, ada.Token, bob.User.ID) != blue {
		t.Fatalf("the sign-on picture replaced the upload: %+v", p)
	}
	if err := pics.RemoveAvatar(h.As(bob.Token)); err != nil {
		t.Fatal(err)
	}
	google1 := avatarOf(t, h, bob.User.ID)
	if google1.Avatar == uploaded.Avatar || google1.AvatarSource != identity.AvatarSignOn || bottomLeft(t, h, ada.Token, bob.User.ID) != red {
		t.Fatalf("removing the upload: %+v, want the Google picture under a new version", google1)
	}
	if err := pics.RemoveAvatar(h.As(bob.Token)); err != nil {
		t.Fatal(err)
	}
	if p := avatarOf(t, h, bob.User.ID); p.HasAvatar() || h.blobs.Len() != 0 {
		t.Fatalf("removing the Google picture: %+v, %d files left", p, h.blobs.Len())
	}
	// The next sign-on brings it back, though Google's is the same.
	if err := pics.SignOnAvatar(t.Context(), bob.User.ID, "https://lh3.googleusercontent.com/a/one=s96-c"); err != nil {
		t.Fatal(err)
	}
	if p := avatarOf(t, h, bob.User.ID); p.AvatarSource != identity.AvatarSignOn || google.requests.Load() != 2 {
		t.Errorf("the sign-on after removing: %+v, %d requests", p, google.requests.Load())
	}
}

func TestASignOnPictureMustBeAnImageWithinItsSize(t *testing.T) {
	google := &googleServer{pictures: map[string][]byte{
		"/a/html=s256-c":  []byte("<html><body>not an image</body></html>"),
		"/a/large=s256-c": append(encodePNG(t, halves(8, 8, false)), make([]byte, 2<<20)...),
	}}
	h, pics := newSignOnHarness(t, google)
	bob := h.Member()
	for _, claim := range []string{
		"https://lh3.googleusercontent.com/a/html=s96-c",
		"https://lh3.googleusercontent.com/a/large=s96-c",
		"https://lh3.googleusercontent.com/a/missing=s96-c",
		"https://drive.example.org/a/one",
	} {
		if err := pics.SignOnAvatar(t.Context(), bob.User.ID, claim); err == nil {
			t.Errorf("%s was taken", claim)
		}
	}
	if avatarOf(t, h, bob.User.ID).HasAvatar() || h.blobs.Len() != 0 {
		t.Error("a refused picture became the avatar")
	}
}

// A picture whose fetch failed is not fetched again at every sign-in,
// only once pictureBackoff (an hour) passed.
func TestAFailedPictureIsNotFetchedAgainForAWhile(t *testing.T) {
	google := &googleServer{pictures: map[string][]byte{}}
	h, pics := newSignOnHarness(t, google)
	bob := h.Member()
	const claim = "https://lh3.googleusercontent.com/a/later=s96-c"
	if err := pics.SignOnAvatar(t.Context(), bob.User.ID, claim); err == nil {
		t.Fatal("a missing picture was taken")
	}
	if err := pics.SignOnAvatar(t.Context(), bob.User.ID, claim); err != nil || google.requests.Load() != 1 {
		t.Fatalf("the next sign-in: %v, %d requests, want the failure remembered", err, google.requests.Load())
	}
	google.pictures["/a/later=s256-c"] = encodePNG(t, halves(96, 96, false))
	h.Advance(time.Hour)
	if err := pics.SignOnAvatar(t.Context(), bob.User.ID, claim); err != nil || !avatarOf(t, h, bob.User.ID).HasAvatar() {
		t.Fatalf("after the backoff: %v", err)
	}
}
