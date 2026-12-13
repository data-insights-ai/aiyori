// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useState } from 'react';

import { type AvatarSize, avatarUrl } from '..';

/** How large an avatar shows, in CSS pixels. */
export type AvatarDisplay = 16 | 32 | 64 | 96;

/** The stored size that stays sharp on a screen of twice the density. */
const fetched: Record<AvatarDisplay, AvatarSize> = { 16: 32, 32: 64, 64: 256, 96: 256 };

/** An assistant's own initials, a person's from their name. */
function initialsOf(name: string, initials: string | undefined): string {
  return (
    initials ??
    (name
      .split(/\s+/)
      .filter(Boolean)
      .slice(0, 2)
      .map((part) => part[0]?.toUpperCase() ?? '')
      .join('') ||
      '?')
  );
}

/** An account's avatar image, or its initials in a round mark when it has
 * none or the image does not load. The design system has no avatar yet;
 * this one is drawn from its tokens. Without `alt` it is decoration, for
 * when the name stands beside it; with `alt` it names the account. */
export function Avatar({
  name,
  initials,
  userId,
  version,
  size = 32,
  alt,
}: {
  name: string;
  initials?: string | undefined;
  userId?: string | undefined;
  version?: string | undefined;
  size?: AvatarDisplay;
  alt?: string | undefined;
}) {
  const src = userId && version ? avatarUrl(userId, version, fetched[size]) : undefined;
  const [failed, setFailed] = useState<string>();
  const className = `avatar avatar-${String(size)}`;
  const label = alt === undefined ? { 'aria-hidden': true } : undefined;
  if (src && failed !== src)
    return (
      <img
        className={className}
        src={src}
        alt={alt ?? ''}
        {...label}
        width={size}
        height={size}
        loading="lazy"
        decoding="async"
        onError={() => {
          setFailed(src);
        }}
      />
    );
  return (
    <span className={className} {...(label ?? { role: 'img', 'aria-label': alt })}>
      {initialsOf(name, initials)}
    </span>
  );
}
