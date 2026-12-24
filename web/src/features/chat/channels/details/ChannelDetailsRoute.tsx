// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  PageHeader,
  PageHeaderTitle,
  Page,
  PageSections,
  PageSectionsBack,
  PageSectionsMain,
  PageSectionsNav,
  Stack,
  TabNav,
  TabNavLink,
} from '@data-insights-ai/ui';
import { useQueries } from '@tanstack/react-query';
import { getRouteApi, Link, Outlet, useParams } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../../api/schema.gen';
import { usePageTitle } from '../../../../app/pageTitle';
import { usePhoneLayout } from '../../../../ui/media';
import { TopBar } from '../../../../ui/page/TopBar';
import { Collection, SectionName } from '../../../../ui/lists/collection';
import { useTopic } from '../../../../realtime/useTopic';
import { useMe } from '../../../identity';
import { ErrorText } from '../../../../ui/ErrorText';
import { isMissing } from '../../../../ui/page/missing';
import { MissingChannel } from './MissingChannel';
import { slot } from '../../../slots';
import { ChannelAbout } from './ChannelAbout';
import { ChannelFiles } from './ChannelFiles';
import { ChannelSettings } from './ChannelSettings';
import './details.css';
import { ChannelMembers } from '../members';
import { useTitle, type Channel, useChannel } from '../..';
import { PartBoundary } from '../../../../ui/PartBoundary';

const route = getRouteApi('/signed-in/channels/$channelId/details');

/** Chat's own tabs, then those of the features that plug into it. */
type Tab = 'about' | 'members' | 'files' | (string & {});
type Role = components['schemas']['Role'];

/** The tabs a reader has of a conversation, in order: About (its facts,
 * settings and what cannot be undone; not for a direct conversation,
 * which opens on its members), its members, its files, then the tabs
 * features add for the readers they show them to (src/features/slots/),
 * to a guest only those open to it (docs/explanation/guests.md). */
function tabsOf(channel: Channel, role: Role | undefined): Tab[] {
  const direct = channel.kind === 'direct';
  const admin = role === 'admin';
  const plugged = slot('channelTabs').filter((tab) => role !== 'guest' || tab.guests === true);
  const tabs: (Tab | false)[] = [
    !direct && 'about',
    'members',
    'files',
    ...plugged.map((tab) => tab.shown(channel, admin) && tab.id),
  ];
  return tabs.filter((t): t is Tab => t !== false);
}

/** The i18n key of a tab's name. */
function labelOf(tab: Tab): string {
  return slot('channelTabs').find((t) => t.id === tab)?.label ?? `chat.details.${tab}`;
}

/**
 * /channels/$channelId/details/$tab: a conversation's details, laid out as
 * Settings and Administration are (`PageSections`): its parts in a
 * vertical navigation beside the open one, each a place a link and Back
 * reach. Narrow, the details' own address shows the navigation alone and
 * a part shows under a way back to it; wide, without a part the first
 * opens. The actions follow the API's rules, which decides either way.
 */
export function ChannelDetailsRoute() {
  const { t } = useTranslation();
  const { channelId } = route.useParams();
  const params = useParams({ strict: false });
  const me = useMe().data;
  const channel = useChannel(channelId);
  const title = useTitle();
  const name = channel.data ? title(channel.data, me?.id ?? '') : '';
  const tab = useOpenTab(channel.data, me?.role);
  const label = tab ? t(labelOf(tab)) : '';
  const phone = usePhoneLayout();
  const atList = params.tab === undefined;
  usePageTitle(t('chat.details.title', { name }));
  // Members, files and the record change live while the page is open.
  useTopic(`channel:${channelId}`);
  if (isMissing(channel.error)) return <MissingChannel />;
  return (
    <Page width="list">
      <DetailsHead phone={phone} atList={atList} name={name} label={label} channelId={channelId} />
      <ErrorText error={channel.error} />
      {channel.data && tab && (
        <PageSections view={atList ? 'nav' : 'section'}>
          <PageSectionsNav>
            <TabNav label={t('chat.details.tabs')} orientation="vertical">
              {tabsOf(channel.data, me?.role).map((value) => (
                <TabNavLink
                  key={value}
                  active={!(phone && atList) && value === tab}
                  render={
                    <Link
                      to="/channels/$channelId/details/$tab"
                      params={{ channelId, tab: value }}
                    />
                  }
                >
                  {t(labelOf(value))}
                </TabNavLink>
              ))}
            </TabNav>
          </PageSectionsNav>
          <PageSectionsMain>
            {!phone && (
              <PageSectionsBack
                render={<Link to="/channels/$channelId/details" params={{ channelId }} />}
              >
                {t('chat.details.tabs')}
              </PageSectionsBack>
            )}
            <section aria-label={label}>
              <Stack gap={24}>
                {!phone && (
                  <div className="section-title">
                    <PageHeader level={2}>
                      <PageHeaderTitle>{label}</PageHeaderTitle>
                    </PageHeader>
                  </div>
                )}
                <SectionName value={label}>
                  <Outlet />
                </SectionName>
              </Stack>
            </section>
          </PageSectionsMain>
        </PageSections>
      )}
    </Page>
  );
}

/** The page's head, one top bar: its arrow goes back to the list from a
 * part on a phone, else to the conversation. */
function DetailsHead({
  phone,
  atList,
  name,
  label,
  channelId,
}: {
  phone: boolean;
  atList: boolean;
  name: string;
  label: string;
  channelId: string;
}) {
  const { t } = useTranslation();
  const toList = phone && !atList;
  return (
    <TopBar
      title={toList ? label : t('chat.details.title', { name })}
      backLabel={toList ? t('chat.details.tabs') : t('chat.details.back', { name })}
      back={
        toList ? (
          <Link to="/channels/$channelId/details" params={{ channelId }} />
        ) : (
          <Link to="/channels/$channelId" params={{ channelId }} />
        )
      }
    />
  );
}

/** The tab the address names, also by an id it had before
 * (`ChannelTab.formerly`), the first one the reader has without one or
 * with one they do not have. */
function useOpenTab(channel: Channel | undefined, role: Role | undefined): Tab | undefined {
  const params = useParams({ strict: false });
  const asked = useQueries({
    queries: slot('channelTabs').flatMap((tab) =>
      tab.query ? [{ ...tab.query(), enabled: role !== undefined && role !== 'guest' }] : [],
    ),
  });
  if (!channel || asked.some((q) => q.isPending && q.fetchStatus !== 'idle')) return undefined;
  const tabs = tabsOf(channel, role);
  const named =
    slot('channelTabs').find((t) => t.formerly?.includes(params.tab ?? '') === true)?.id ??
    params.tab;
  return tabs.find((t) => t === named) ?? tabs[0];
}

/** The open tab's content. */
export function ChannelDetailsTab() {
  const { t } = useTranslation();
  const { channelId } = route.useParams();
  const me = useMe().data;
  const channel = useChannel(channelId).data;
  const admin = me?.role === 'admin';
  const tab = useOpenTab(channel, me?.role);
  if (!channel || !tab) return null;
  switch (tab) {
    case 'about':
      return (
        <Stack>
          <ChannelAbout channel={channel} admin={admin} />
          <ChannelSettings channel={channel} admin={admin} />
        </Stack>
      );
    case 'members':
      return <ChannelMembers channel={channel} framed />;
    case 'files':
      return (
        <Collection title={t('chat.details.files')}>
          <ChannelFiles channelId={channel.id} />
        </Collection>
      );
    default: {
      const Plugged = slot('channelTabs').find((t) => t.id === tab)?.Tab;
      return Plugged ? (
        <PartBoundary resetKey={tab}>
          <Plugged channel={channel} admin={admin} />
        </PartBoundary>
      ) : null;
    }
  }
}
