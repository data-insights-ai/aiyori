// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package seed

import (
	"embed"
	"encoding/json/v2"
	"fmt"
)

// seedFiles are the seed's texts, one file per DEMO_LANGUAGE (German and
// Spanish formal).
//
//go:embed seed/*.json
var seedFiles embed.FS

// content is the seed in one language: a fictional organization, so no
// real person's or company's name is in it. The people are the demo
// accounts in their order (an admin, then members); a post's author names
// one by that position.
type content struct {
	Workspace string `json:"workspace"`
	// Titles are the people's job titles, in the accounts' order.
	Titles    []string  `json:"titles"`
	Group     group     `json:"group"`
	Channels  []channel `json:"channels"`
	File      file      `json:"file"`
	Assistant assistant `json:"assistant"`
	// Skill is the SKILL.md of the organization's skill, named skillName.
	Skill string `json:"skill"`
	Hook  string `json:"hook"`
	// Question is what the second person asks the assistant in the first
	// channel's thread, so a scripted answer is there from the start.
	Question string `json:"question"`
}

type group struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
}

// channel is a channel with its first thread; a private one gets the
// group as members, a public one everyone.
type channel struct {
	Name    string `json:"name"`
	Topic   string `json:"topic"`
	Private bool   `json:"private"`
	// Assistant: the assistant is a member, so it can be mentioned there.
	Assistant bool   `json:"assistant"`
	Thread    []post `json:"thread"`
	// Attach: the thread's first post carries the seed's file.
	Attach bool `json:"attach"`
}

// post is a message by the person at Author.
type post struct {
	Author int    `json:"author"`
	Text   string `json:"text"`
}

type file struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

type assistant struct {
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
}

// skillName is the name in the SKILL.md of every language.
const skillName = "meeting-notes"

// seedIn reads the seed in language.
func seedIn(language string) (content, error) {
	data, err := seedFiles.ReadFile("seed/" + language + ".json")
	if err != nil {
		return content{}, fmt.Errorf("demo: no seed in %q", language)
	}
	var c content
	if err := json.Unmarshal(data, &c, json.RejectUnknownMembers(true)); err != nil {
		return content{}, fmt.Errorf("demo: seed in %q: %w", language, err)
	}
	return c, nil
}
