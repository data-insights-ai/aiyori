// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  EmptyState,
  Fact,
  FactList,
  Loading,
  Page,
  PageHeader,
  PageHeaderAside,
  PageHeaderTitle,
  Panel,
  TextLink,
} from '@data-insights-ai/ui';
import { getRouteApi, Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { usePageTitle } from '../../../app/pageTitle';
import { Avatar } from './Avatar';
import { GuestBadge } from './GuestBadge';
import { avatarOf, useNames, useIsRemoved } from '../directory';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { isMissing, MissingPage } from '../../../ui/page/missing';
import { LocalTime } from './LocalTime';
import { type Profile, useProfile, useSharedChannels } from '..';
import './profiles.css';

const route = getRouteApi('/signed-in/people/$userId');

/** /people/$userId. The key starts a fresh page per person. */
export function ProfileRoute() {
  const { userId } = route.useParams();
  return <ProfilePage key={userId} userId={userId} />;
}

/** A person's profile: avatar, name, what they tell about themselves, how
 * to reach them, and the channels you share. */
function ProfilePage({ userId }: { userId: string }) {
  const { t } = useTranslation();
  const profile = useProfile(userId);
  const removed = useIsRemoved()(userId);
  const p = profile.data;
  usePageTitle(p?.displayName ?? t(removed ? 'profile.removedAccount' : 'profile.title'));
  if (!removed && isMissing(profile.error))
    return (
      <MissingPage
        kind={t('profile.title')}
        title={t('profile.missing')}
        body={t('profile.missingBody')}
      />
    );
  return (
    <Page width="list">
      {p && (
        <PageHeader {...(p.title ? { lede: p.title } : {})}>
          <PageHeaderTitle>
            <span className="profile-heading">
              <Avatar
                {...avatarOf(p)}
                size={96}
                alt={t('profile.avatarOf', { name: p.displayName })}
              />
              {p.displayName}
              <GuestBadge guest={p.guest} />
            </span>
          </PageHeaderTitle>
          <PageHeaderAside>
            <ProfileAction profile={p} />
          </PageHeaderAside>
        </PageHeader>
      )}
      {profile.isPending && <Loading label={t('ui.loading')} />}
      {removed ? (
        <EmptyState title={t('profile.removedAccount')} body={t('profile.removedHint')} />
      ) : (
        <ErrorText error={profile.error} />
      )}
      {p && <About profile={p} />}
      {p && <SharedChannels userId={p.id} />}
    </Page>
  );
}

/** "Message" for someone else, "Edit your profile" for oneself. */
function ProfileAction({ profile }: { profile: Profile }) {
  const { t } = useTranslation();
  const me = useMe();
  if (me.data?.id === profile.id)
    return (
      <Button variant="secondary" render={<Link to="/settings/profile" />}>
        {t('profile.edit.title')}
      </Button>
    );
  if (!profile.directable) return null;
  return (
    <Button render={<Link to="/direct/$userId" params={{ userId: profile.id }} />}>
      {t('profile.message')}
    </Button>
  );
}

function About({ profile: p }: { profile: Profile }) {
  const { t } = useTranslation();
  const name = useNames();
  const facts = [
    p.pronouns && (
      <Fact key="pronouns" label={t('profile.pronouns')}>
        {p.pronouns}
      </Fact>
    ),
    // One's own page shows what others see of it.
    p.timeZone && !p.timeZoneHidden && (
      <Fact key="time" label={t('profile.time')}>
        <LocalTime timeZone={p.timeZone} labelled />
      </Fact>
    ),
    p.email && (
      <Fact key="email" label={t('profile.email')}>
        <TextLink href={`mailto:${p.email}`}>{p.email}</TextLink>
      </Fact>
    ),
    p.phone && (
      <Fact key="phone" label={t('profile.phone')}>
        <TextLink href={`tel:${p.phone.replaceAll(/[^\d+]/g, '')}`}>{p.phone}</TextLink>
      </Fact>
    ),
    p.ownerId && (
      <Fact key="owner" label={t('profile.owner')}>
        <TextLink render={<Link to="/people/$userId" params={{ userId: p.ownerId }} />}>
          {name(p.ownerId)}
        </TextLink>
      </Fact>
    ),
  ].filter(Boolean);
  return (
    <Panel title={t('profile.about')} heading={2}>
      {facts.length > 0 ? (
        <FactList layout="rows">{facts}</FactList>
      ) : (
        <p className="hint">{t('profile.nothingShared')}</p>
      )}
    </Panel>
  );
}

function SharedChannels({ userId }: { userId: string }) {
  const { t } = useTranslation();
  const shared = useSharedChannels(userId);
  return (
    <Panel title={t('profile.shared')} heading={2}>
      <ErrorText error={shared.error} />
      {shared.data?.length === 0 && (
        <EmptyState title={t('profile.noShared')} body={t('profile.noSharedBody')} />
      )}
      <ul className="profile-channels">
        {shared.data?.map((c) => (
          <li key={c.id}>
            <TextLink render={<Link to="/channels/$channelId" params={{ channelId: c.id }} />}>
              #{c.name}
            </TextLink>
          </li>
        ))}
      </ul>
    </Panel>
  );
}
