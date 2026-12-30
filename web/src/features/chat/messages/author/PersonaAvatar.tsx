// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Message } from '../..';
import { EmojiToken } from '../../markdown';
import { Avatar } from '../../../people/profile';

const customToken = /^:([a-z0-9_-]{2,32}):$/;

/** The icon of a message a webhook posted under a name of its own: its
 * emoji, a custom emoji's image, or the name's initials. Never an image
 * from elsewhere (the API takes no icon URL). */
export function PersonaAvatar({ persona }: { persona: NonNullable<Message['persona']> }) {
  if (!persona.emoji) return <Avatar name={persona.name} />;
  const custom = customToken.exec(persona.emoji)?.[1];
  return (
    <span className="avatar" aria-hidden="true">
      {custom ? <EmojiToken name={custom} /> : persona.emoji}
    </span>
  );
}
