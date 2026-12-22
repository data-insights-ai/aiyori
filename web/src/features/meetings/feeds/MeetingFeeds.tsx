// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  Disclosure,
  Entry,
  EntryDetail,
  EntryEnd,
  RecordBody,
  RecordCard,
  RecordDetail,
  RecordFooter,
  RecordStatus,
  Stack,
  StatusPill,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { entryOf } from '../../../i18n/i18n';

import { useTimeZone } from '../../people';
import { useClock } from '../../people/preferences';
import { zoned } from '../../../ui/when';

import { Collection } from '../../../ui/lists/collection';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import type { Channel } from '../../chat';
import { PagedLog } from '../../integrations';
import { ImportMeetingDialog, MeetingFeedDialog } from './MeetingFeedDialog';
import {
  type MeetingFeed,
  type MeetingImport,
  useDeleteMeetingFeed,
  useMeetingFeeds,
  useMeetingImports,
} from '../meetingQueries';
import { usePeople } from '../../people/directory';

/** A channel's meeting feeds: connecting one, and each with its settings,
 * an import of a past meeting, its log and disconnecting. */
export function MeetingFeeds({
  channelId,
  connectable,
}: {
  channelId: string;
  connectable: boolean;
}) {
  const { t } = useTranslation();
  const feeds = useMeetingFeeds(channelId);
  const [connecting, setConnecting] = useState(false);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={feeds.error} />}
        title={t('meetings.tool.title')}
        note={t('meetings.tool.intro')}
        newLabel={t('meetings.tool.connectTitle')}
        onNew={
          connectable
            ? () => {
                setConnecting(true);
              }
            : undefined
        }
        pending={feeds.isPending}
        empty={
          feeds.data?.length === 0 && {
            title: t('meetings.tool.none'),
            body: t('meetings.tool.noneBody'),
          }
        }
      >
        {feeds.data?.map((f) => (
          <MeetingFeedCard key={f.id} feed={f} />
        ))}
      </Collection>
      {connecting && (
        <MeetingFeedDialog
          channelId={channelId}
          onClose={() => {
            setConnecting(false);
          }}
        />
      )}
    </Stack>
  );
}

type Asking = 'edit' | 'import' | 'disconnect';

function MeetingFeedCard({ feed }: { feed: MeetingFeed }) {
  const { t } = useTranslation();
  const person = usePeople();
  const remove = useDeleteMeetingFeed(feed.channelId);
  const mine = useMe().data?.id === feed.connectedBy;
  const [asking, setAsking] = useState<Asking>();
  const close = () => {
    setAsking(undefined);
  };
  const tool = t(`meetings.tool.tools.${feed.tool}`);
  const facts = [
    feed.agentId === undefined
      ? t('meetings.tool.noSummary')
      : t('meetings.tool.summarizedBy', { name: person(feed.agentId).displayName }),
    feed.meetingId === undefined
      ? t('meetings.tool.allMeetings')
      : t('meetings.tool.only', { id: feed.meetingId }),
  ];
  const action = (what: Asking, label: string, variant: 'secondary' | 'danger' = 'secondary') => (
    <Button
      variant={variant}
      size="sm"
      onClick={() => {
        setAsking(what);
      }}
    >
      {label}
    </Button>
  );
  return (
    <RecordCard title={tool} heading={3}>
      {feed.refusedAt !== undefined && (
        <RecordStatus>
          <StatusPill tone="warn" track="prose">
            {t('meetings.tool.refused')}
          </StatusPill>
        </RecordStatus>
      )}
      <RecordDetail>{facts.join(' · ')}</RecordDetail>
      <RecordBody>
        <Stack gap={12}>
          {feed.refusedAt !== undefined && (
            <p className="hint">{t('meetings.tool.refusedBody', { name: tool })}</p>
          )}
          <ErrorText error={remove.error} />
          <Disclosure title={t('meetings.tool.log', { name: tool })} headingLevel={4}>
            <ImportLog feed={feed} label={t('meetings.tool.log', { name: tool })} />
          </Disclosure>
        </Stack>
      </RecordBody>
      <RecordFooter>
        {action('edit', t('meetings.tool.edit', { name: tool }))}
        {/* Imports read the connecting person's account, so only they ask. */}
        {mine && action('import', t('meetings.tool.importTitle'))}
        {action('disconnect', t('meetings.tool.disconnect', { name: tool }), 'danger')}
      </RecordFooter>
      {asking === 'edit' && (
        <MeetingFeedDialog channelId={feed.channelId} feed={feed} onClose={close} />
      )}
      {asking === 'import' && <ImportMeetingDialog feedId={feed.id} onClose={close} />}
      <ConfirmDialog
        open={asking === 'disconnect'}
        tone="danger"
        title={t('meetings.tool.disconnect', { name: tool })}
        body={t('meetings.tool.disconnectBody')}
        confirmLabel={t('meetings.tool.disconnectConfirm')}
        cancelLabel={t('integrations.cancel')}
        busy={remove.isPending}
        onConfirm={() => {
          remove.mutate(feed.id, { onSuccess: close });
        }}
        onClose={close}
      />
    </RecordCard>
  );
}

const tones = { imported: 'ok', failed: 'danger', pending: 'warn', skipped: 'neutral' } as const;

/** A feed's imports, newest first, each linking to its transcript. */
function ImportLog({ feed, label }: { feed: MeetingFeed; label: string }) {
  const { t } = useTranslation();
  return (
    <PagedLog
      label={label}
      log={useMeetingImports(feed.id)}
      empty={{
        title: t('meetings.tool.noImports'),
        body: t('meetings.tool.noImportsBody'),
      }}
      entry={(i) => <ImportEntry item={i} />}
    />
  );
}

function ImportEntry({ item }: { item: MeetingImport }) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const clock = useClock();
  const when = new Date(item.updatedAt).toLocaleString(regional(i18n.language), {
    ...zoned(zone),
    ...clock,
    dateStyle: 'short',
    timeStyle: 'short',
  });
  const facts = [t('meetings.tool.meeting', { id: item.meetingId }), item.error ?? ''].filter(
    (f) => f !== '',
  );
  return (
    <Entry>
      <StatusPill tone={entryOf(tones, item.status) ?? 'neutral'}>
        {t(`meetings.tool.status.${item.status}`)}
      </StatusPill>
      <EntryDetail>
        {item.messageId === undefined ? (
          facts.join(' · ')
        ) : (
          <Link to="/messages/$messageId" params={{ messageId: item.messageId }}>
            {facts.join(' · ')}
          </Link>
        )}
      </EntryDetail>
      <EntryEnd>
        <time dateTime={item.updatedAt}>{when}</time>
      </EntryEnd>
    </Entry>
  );
}

/** A conversation's Meetings tab, for its owners and admins: its meeting
 * feeds, which they connect there. */
export function ChannelMeetingsTab({ channel }: { channel: Channel }) {
  return <MeetingFeeds channelId={channel.id} connectable />;
}
