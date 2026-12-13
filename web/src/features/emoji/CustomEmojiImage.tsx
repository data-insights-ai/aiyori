// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import './emoji.css';

import { type CustomEmoji, emojiImageUrl } from './customEmoji';
import { useHoverOrFocus, useReducedMotion } from '../../ui/motion';

/**
 * A custom emoji as an image named by its `:name:`, the size of the text
 * around it. An animated one shows its first frame and plays only while
 * it, or the button it is in, is hovered or focused, never for readers
 * who ask for reduced motion. `decorative` leaves the name to what
 * surrounds it (a button's label).
 */
export function CustomEmojiImage({
  emoji,
  decorative = false,
}: {
  emoji: CustomEmoji;
  decorative?: boolean;
}) {
  const reduced = useReducedMotion();
  const [ref, active] = useHoverOrFocus<HTMLImageElement>();
  const moving = emoji.animated && active && !reduced;
  return (
    <img
      ref={ref}
      className="custom-emoji"
      src={emojiImageUrl(emoji, emoji.animated && !moving)}
      alt={decorative ? '' : `:${emoji.name}:`}
      title={decorative ? undefined : `:${emoji.name}:`}
      width={20}
      height={20}
      loading="lazy"
    />
  );
}
