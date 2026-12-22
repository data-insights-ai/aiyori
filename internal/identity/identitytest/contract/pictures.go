// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"bytes"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

// picturesCases are what a pictures.Store holds of avatars and the logo.
var picturesCases = cases{
	{"an upload shows over a sign-on picture, which shows again once it is removed", avatars},
	{"an avatar keeps the profile's texts", avatarKeepsTexts},
	{"the logo is stored with its time and removed", logo},
}

// shown fails the test unless the account shows version from source.
func shown(t *testing.T, s Store, userID, version uuid.UUID, source identity.AvatarSource) {
	t.Helper()
	got := Must(s.ProfileOf(t.Context(), userID))(t)
	if got.Avatar != version || got.AvatarSource != source {
		t.Errorf("shows %v from %q, want %v from %q", got.Avatar, got.AvatarSource, version, source)
	}
}

func avatars(t *testing.T, s Store) {
	ctx := t.Context()
	ada := Person(t, s, "Ada", 1)
	digest := bytes.Repeat([]byte{7}, 32)
	google := uuid.NewV7()
	if on, err := s.SetSignOnAvatar(ctx, ada.ID, google, digest, At(2)); err != nil || !on {
		t.Fatalf("the first sign-on picture: %v, %v", on, err)
	}
	shown(t, s, ada.ID, google, identity.AvatarSignOn)
	if got := Must(s.ProfileOf(ctx, ada.ID))(t); !bytes.Equal(got.AvatarPicture, digest) {
		t.Errorf("the picture's digest %x", got.AvatarPicture)
	}
	uploaded := uuid.NewV7()
	if err := s.SetAvatar(ctx, ada.ID, uploaded, At(3)); err != nil {
		t.Fatal(err)
	}
	google = uuid.NewV7()
	if on, err := s.SetSignOnAvatar(ctx, ada.ID, google, digest, At(4)); err != nil || on {
		t.Fatalf("a sign-on picture over an upload: %v, %v", on, err)
	}
	shown(t, s, ada.ID, uploaded, identity.AvatarUploaded)
	if removed := Must(s.RemoveAvatar(ctx, ada.ID, At(5)))(t); removed != identity.AvatarUploaded {
		t.Fatalf("removing the upload: %q", removed)
	}
	shown(t, s, ada.ID, google, identity.AvatarSignOn)
	if removed := Must(s.RemoveAvatar(ctx, ada.ID, At(6)))(t); removed != identity.AvatarSignOn {
		t.Fatalf("removing the sign-on picture: %q", removed)
	}
	shown(t, s, ada.ID, uuid.UUID{}, "")
	_, err := s.RemoveAvatar(ctx, ada.ID, At(7))
	NotFound(t, "removing none", err)
}

func avatarKeepsTexts(t *testing.T, s Store) {
	ctx := t.Context()
	ada := Person(t, s, "Ada", 1)
	if err := s.ChangeProfile(ctx, ada.ID, profileTitle("Founder"), At(2)); err != nil {
		t.Fatal(err)
	}
	uploaded := uuid.NewV7()
	if err := s.SetAvatar(ctx, ada.ID, uploaded, At(3)); err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeProfile(ctx, ada.ID, profileTitle("CEO"), At(4)); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.ProfileOf(ctx, ada.ID))(t); got.Title != "CEO" || got.Avatar != uploaded || got.AvatarSource != identity.AvatarUploaded {
		t.Errorf("profile %+v", got)
	}
}

func logo(t *testing.T, s Store) {
	ctx := t.Context()
	_, err := s.WorkspaceLogo(ctx)
	NotFound(t, "no logo", err)
	if err := s.SetWorkspaceLogo(ctx, pictures.Logo{PNG: []byte("png"), UpdatedAt: At(1)}); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.WorkspaceLogo(ctx))(t); string(got.PNG) != "png" || !got.UpdatedAt.Equal(At(1)) {
		t.Errorf("logo %+v", got)
	}
	if got := Must(s.Workspace(ctx))(t); got.LogoUpdatedAt == nil || !got.LogoUpdatedAt.Equal(At(1)) {
		t.Errorf("the workspace's logo time %v", got.LogoUpdatedAt)
	}
	if err := s.SetWorkspaceLogo(ctx, pictures.Logo{UpdatedAt: At(2)}); err != nil {
		t.Fatal(err)
	}
	_, err = s.WorkspaceLogo(ctx)
	NotFound(t, "a removed logo", err)
	if got := Must(s.Workspace(ctx))(t); got.LogoUpdatedAt != nil {
		t.Errorf("the workspace's logo time after removal %v", got.LogoUpdatedAt)
	}
}
