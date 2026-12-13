// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package seed

import (
	"regexp"
	"strings"
	"testing"
)

// The chat module's rule for a channel's name.
var channelName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,79}$`)

// Every language has the whole seed, in the same shape, and names only
// the demo accounts.
func TestTheSeedExistsInEveryLanguage(t *testing.T) {
	en, err := seedIn("en")
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"en", "de", "es"} {
		c, err := seedIn(language)
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Titles) != minPeople || len(c.Channels) != len(en.Channels) || c.Question == "" || c.Hook == "" || c.File.Text == "" {
			t.Errorf("%s: the seed is incomplete: %+v", language, c)
		}
		if !strings.Contains(c.Skill, "name: "+skillName+"\n") {
			t.Errorf("%s: the skill is not named %s", language, skillName)
		}
		for i, ch := range c.Channels {
			checkChannel(t, language, ch, en.Channels[i])
		}
	}
}

func checkChannel(t *testing.T, language string, ch, en channel) {
	t.Helper()
	if !channelName.MatchString(ch.Name) || len(ch.Thread) != len(en.Thread) || ch.Private != en.Private {
		t.Errorf("%s: channel %q differs from English", language, ch.Name)
	}
	for _, p := range ch.Thread {
		if p.Author < 0 || p.Author >= minPeople || p.Text == "" {
			t.Errorf("%s: post %+v", language, p)
		}
	}
}
