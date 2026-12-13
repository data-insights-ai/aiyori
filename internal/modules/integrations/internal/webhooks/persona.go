// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reactions"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// personaOf is the name and icon a message of the webhook shows under:
// none unless the webhook allows overrides and the message names a
// display name, as in Mattermost, where an icon alone keeps the
// webhook's name. The icon is one emoji or a custom emoji's ":name:";
// anything else (Slack's ":ghost:" names of standard emoji, which Aiyori
// does not map) leaves the icon out rather than refusing the message.
// An icon URL is never taken (the contract's icon_url says why).
func personaOf(i integrations.Integration, asked chat.Persona) (*chat.Persona, error) {
	if !i.Overrides || asked.Name == "" {
		return nil, nil
	}
	name, err := integrations.NormalizeText("username", asked.Name, 1, 80)
	if err != nil {
		return nil, err
	}
	out := &chat.Persona{Name: name}
	if e, ok := reactions.NormalizeEmoji(asked.Emoji); ok {
		out.Emoji = e
	} else if reactions.CustomEmojiToken(asked.Emoji) {
		out.Emoji = asked.Emoji
	}
	return out, nil
}
