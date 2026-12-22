// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Flyout, FlyoutFooter, FlyoutTrigger, Pressable } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { type ReactNode, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Avatar } from './Avatar';
import { GuestBadge } from './GuestBadge';
import { LocalTime } from './LocalTime';
import { useIsRemoved } from '../directory';
import { useProfile } from '..';
import './profiles.css';

/** A name or avatar that opens the person's profile card: avatar, title,
 * pronouns and local time, with "Message" and "View profile". `quiet`
 * leaves the trigger out of the tab order, for an avatar beside a name
 * that is a trigger itself; such an avatar names the card itself (its alt
 * text), so the visible initials and the name do not disagree. */
export function ProfileCard({
  userId,
  name,
  quiet = false,
  children,
}: {
  userId: string;
  name: string;
  quiet?: boolean;
  children: ReactNode;
}) {
  const id = useId();
  const [open, setOpen] = useState(false);
  return (
    <span className="profile-anchor">
      <Flyout id={id} title={name} size="sm" open={open} onOpenChange={setOpen}>
        <FlyoutTrigger>
          <Pressable
            layout="inline"
            className="profile-trigger"
            aria-expanded={open}
            aria-controls={open ? id : undefined}
            aria-haspopup="dialog"
            {...(quiet ? { tabIndex: -1 } : {})}
            onClick={() => {
              setOpen(!open);
            }}
          >
            {children}
          </Pressable>
        </FlyoutTrigger>
        <CardBody userId={userId} name={name} />
        <CardActions userId={userId} />
      </Flyout>
    </span>
  );
}

function CardBody({ userId, name }: { userId: string; name: string }) {
  const { t } = useTranslation();
  const profile = useProfile(userId);
  const removed = useIsRemoved()(userId);
  const p = profile.data;
  return (
    <div className="profile-card">
      <Avatar
        name={name}
        userId={userId}
        version={p?.avatarVersion}
        size={64}
        alt={t('profile.avatarOf', { name })}
      />
      <div className="profile-card-text">
        <GuestBadge guest={p?.guest} />
        {p?.title && <p className="profile-title">{p.title}</p>}
        {p?.pronouns && <p className="profile-quiet">{p.pronouns}</p>}
        {p?.timeZone && !p.timeZoneHidden && (
          <p className="profile-quiet">
            <LocalTime timeZone={p.timeZone} />
          </p>
        )}
        {profile.isError && (
          <p className="profile-quiet">
            {t(removed ? 'profile.removedHint' : 'profile.unavailable')}
          </p>
        )}
      </div>
    </div>
  );
}

function CardActions({ userId }: { userId: string }) {
  const { t } = useTranslation();
  // Not another person's assistant (directable); oneself opens the notes to self.
  const profile = useProfile(userId);
  const canMessage = profile.data?.directable === true;
  return (
    <FlyoutFooter className="profile-card-actions">
      {canMessage && (
        <Button size="sm" render={<Link to="/direct/$userId" params={{ userId }} />}>
          {t('profile.message')}
        </Button>
      )}
      <Button
        size="sm"
        variant="secondary"
        render={<Link to="/people/$userId" params={{ userId }} />}
      >
        {t('profile.view')}
      </Button>
    </FlyoutFooter>
  );
}
