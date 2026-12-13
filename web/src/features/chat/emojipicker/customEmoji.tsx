// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMemo } from 'react';

import type { components } from '../../../api/schema.gen';
import { type CustomEmojiSource, slot } from '../../slots';

/** A custom emoji of the workspace, as the emoji feature serves it. */
export type CustomEmoji = components['schemas']['CustomEmoji'];

/** Without the emoji feature there are none. */
const none: CustomEmojiSource = { emoji: () => undefined, Image: () => null };

/** The feature that serves the custom emoji (slot customEmoji), if any. */
const source = () => slot('customEmoji')[0] ?? none;

/** A custom emoji's name as messages and reactions write it, `:name:`. */
const tokenPattern = /^:([a-z0-9_-]{2,32}):$/;

/** The name in a token `:name:`, if it is one. */
export function customEmojiName(token: string): string | undefined {
  return tokenPattern.exec(token)?.[1];
}

/** The workspace's custom emoji; none while they load. */
export function useCustomEmoji(): readonly CustomEmoji[] {
  return source().emoji() ?? [];
}

/** The custom emoji by name, for messages and reactions; empty while they load. */
export function useEmojiByName(): Map<string, CustomEmoji> {
  const items = source().emoji();
  return useMemo(() => new Map((items ?? []).map((e) => [e.name, e])), [items]);
}

/** A custom emoji's image, as its feature draws it; `decorative` leaves
 * its name to what surrounds it (a button's label). */
export function CustomEmojiImage({
  emoji,
  decorative = false,
}: {
  emoji: CustomEmoji;
  decorative?: boolean;
}) {
  const { Image } = source();
  return <Image emoji={emoji} decorative={decorative} />;
}
