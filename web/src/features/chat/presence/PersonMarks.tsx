// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { isolated } from '..';
import { type PresenceState, type UserStatus, usePerson } from './peopleQueries';
import '../chat.css';
import './presence.css';

/** A presence dot. The dot is drawn, so its state is also said in words
 * for screen readers (WCAG 1.1.1) and shown as a tooltip; online is a
 * filled disc, away a half-filled one, offline a hollow ring, so the three
 * differ in shape, not in colour alone (WCAG 1.4.1; styles.css). */
function PresenceDot({ state }: { state: PresenceState }) {
  const { t } = useTranslation();
  const label = t(`people.presence.${state}`);
  return (
    <span className="presence" title={label}>
      <span className={`presence-dot is-${state}`} aria-hidden="true" />
      <span className="sr-only">{label}</span>
    </span>
  );
}

/** A person's status beside their name: the emoji, and the text when
 * `withText`; without it the text is the tooltip and what a screen reader
 * hears. */
export function StatusMark({ status, withText }: { status: UserStatus; withText?: boolean }) {
  const { t } = useTranslation();
  const words = status.text || status.emoji;
  return (
    <span className="status-mark" title={withText ? undefined : words}>
      {status.emoji && <bdi aria-hidden="true">{status.emoji}</bdi>}
      {withText && status.text ? (
        <bdi className="status-text">{status.text}</bdi>
      ) : (
        <span className="sr-only">{t('people.status.said', { status: isolated(words) })}</span>
      )}
    </span>
  );
}

/** An avatar with its account's presence as a dot on it, when known;
 * assistants have none. `silent` leaves the words out, for an avatar
 * inside a button whose name must start with the visible name: the
 * caller says them after it (`PresenceWords`). */
export function WithPresence({
  userId,
  silent = false,
  children,
}: {
  userId: string;
  silent?: boolean;
  children: ReactNode;
}) {
  const presence = usePerson(userId)?.state;
  return (
    <span className="avatar-frame">
      {children}
      {presence &&
        (silent ? (
          <span className="presence" aria-hidden="true">
            <span className={`presence-dot is-${presence}`} />
          </span>
        ) : (
          <PresenceDot state={presence} />
        ))}
    </span>
  );
}

/** An account's presence in words only, for screen readers. */
export function PresenceWords({ userId }: { userId: string }) {
  const { t } = useTranslation();
  const presence = usePerson(userId)?.state;
  return presence ? <span className="sr-only">{t(`people.presence.${presence}`)}</span> : null;
}
