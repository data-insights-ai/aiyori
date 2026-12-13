// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

func TestALineIsCheckedWhole(t *testing.T) {
	for line, want := range map[string]error{
		`{"type":"version","version":1}`: nil,
		`{"type":"post","post":{"team":"a","channel":"b","user":"c","message":"hi","create_at":1,"replies":[{"user":"d","message":"x","create_at":2}]}}`: nil,
		`{"type":"role","role":{"name":"x"}}`: nil,
		`{"type":"post",`:                     mattermost.ErrMalformed,
		`[1,2]`:                               mattermost.ErrMalformed,
		`{"type":"post","type":"user"}`:       mattermost.ErrMalformed,
		`{"type":"webhook"}`:                  mattermost.ErrUnknownType,
		`{"type":"post"}`:                     mattermost.ErrInvalid,
		`{"type":"channel","channel":{"team":"a","name":"b","type":"D"}}`:                                                                 mattermost.ErrInvalid,
		`{"type":"post","post":{"team":"a","channel":"b","user":"c","message":"hi","create_at":1,"replies":[{"user":"","create_at":2}]}}`: mattermost.ErrInvalid,
		`{"type":"post","post":{"team":"a","channel":"b","user":"c","create_at":1,"attachments":[{"path":"../../etc/passwd"}]}}`:          mattermost.ErrInvalid,
		`{"type":"direct_channel","direct_channel":{"members":["a","b","c","d","e","f","g","h","i"]}}`:                                    mattermost.ErrInvalid,
		`{"type":"user","user":{"username":"a\u0000b","email":"a@b.c"}}`:                                                                  mattermost.ErrInvalid,
		`{"type":"emoji","emoji":{"name":"x","image":"/etc/passwd"}}`:                                                                     mattermost.ErrInvalid,
	} {
		_, err := mattermost.Decode([]byte(line))
		if want == nil && err != nil || want != nil && !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", line, err, want)
		}
	}
}

// An attachment's or emoji's path is relative to the archive's data
// directory, where Mattermost's own import looks for it.
func TestAnAttachmentPathStaysInTheArchive(t *testing.T) {
	for p, want := range map[string]string{
		"20240614/teams/t/channels/c/users/u/f/a.png": "data/20240614/teams/t/channels/c/users/u/f/a.png",
		"emoji/e1/image": "data/emoji/e1/image", "b//./c.txt": "data/b/c.txt",
	} {
		if got, ok := mattermost.DataPath(p); !ok || got != want {
			t.Errorf("%s: %q %v", p, got, ok)
		}
	}
	for _, p := range []string{"", "/etc/passwd", "../x", "data/../../x", `data\x`, ".", strings.Repeat("a", 2000)} {
		if _, ok := mattermost.DataPath(p); ok {
			t.Errorf("%q was taken", p)
		}
	}
}

func TestAPersonsNameIsAsMattermostShowsIt(t *testing.T) {
	for want, u := range map[string]mattermost.User{
		"Ada Lovelace": {Username: "ada", FirstName: "Ada", LastName: "Lovelace"},
		"Countess":     {Username: "ada", Nickname: "Countess"},
		"ada":          {Username: "ada"},
	} {
		if got := u.DisplayName(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestALinesTimesAreBounded(t *testing.T) {
	for _, c := range []struct {
		line string
		want bool
	}{
		{`{"type":"post","post":{"team":"a","channel":"b","user":"c","message":"hi","create_at":150}}`, true},
		{`{"type":"post","post":{"team":"a","channel":"b","user":"c","message":"hi","create_at":250}}`, false},
		{`{"type":"post","post":{"team":"a","channel":"b","user":"c","message":"hi","create_at":150,"edit_at":250}}`, false},
		{`{"type":"post","post":{"team":"a","channel":"b","user":"c","message":"hi","create_at":150,"replies":[{"user":"d","message":"x","create_at":50}]}}`, false},
		{`{"type":"direct_post","direct_post":{"channel_members":["c"],"user":"c","message":"hi","create_at":150,"reactions":[{"user":"c",` +
			`"emoji_name":"x","create_at":300}]}}`, false},
		{`{"type":"channel","channel":{"team":"a","name":"b","type":"O","deleted_at":300}}`, false},
		{`{"type":"version","version":1}`, true},
	} {
		line, want := c.line, c.want
		l, err := mattermost.Decode([]byte(line))
		if err != nil || l.Within(100, 200) != want {
			t.Errorf("%s: within %v, %v", line, !want, err)
		}
	}
}
