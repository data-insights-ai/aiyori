// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  EmptyState,
  EmptyStateIcon,
  Loading,
  Page,
  Panel,
  RecordActions,
  RecordCard,
  RecordDetail,
  RecordStatus,
  StatusPill,
  TextArea,
} from '@data-insights-ai/ui';
import { Clock } from 'lucide-react';
import { useId, useState } from 'react';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { useTimeZone } from '../people';

import { usePageTitle } from '../../app/pageTitle';
import { ListPageHeader } from '../../ui/page/TopBar';
import { ErrorText } from '../../ui/ErrorText';
import { LoadMore } from '../../ui/lists/LoadMore';
import { usePlaceName } from '../chat';
import { useListTime } from '../people/preferences';
import {
  type ScheduledMessage,
  useCancelScheduled,
  useScheduledPages,
  useUpdateScheduled,
} from './queries';
import { WhenDialog } from '../../ui/when';
import { useExcerpt } from '../chat/markdown';

/** The person's scheduled messages, earliest first, a page at a time; a
 * failed one says why and can be scheduled again. */
export function ScheduledPage() {
  const { t } = useTranslation();
  const scheduled = useScheduledPages();
  const [editing, setEditing] = useState<ScheduledMessage>();
  const [cancelling, setCancelling] = useState<ScheduledMessage>();
  usePageTitle(t('schedule.scheduled.title'));
  const items = scheduled.data?.pages.flatMap((p) => p.items) ?? [];

  return (
    <Page width="list">
      <ListPageHeader
        title={t('schedule.scheduled.title')}
        lede={t('schedule.scheduled.intro')}
        back={<Link to="/" />}
        backLabel={t('navigation.chats')}
      />
      <Panel title={t('schedule.scheduled.listTitle')}>
        <ErrorText error={scheduled.error} />
        {scheduled.isPending && <Loading label={t('ui.loading')} />}
        {scheduled.isSuccess && items.length === 0 && (
          <EmptyState
            title={t('schedule.scheduled.empty')}
            body={t('schedule.scheduled.emptyBody')}
          >
            <EmptyStateIcon>
              <Clock />
            </EmptyStateIcon>
          </EmptyState>
        )}
        {items.map((m) => (
          <ScheduledItem key={m.id} message={m} onEdit={setEditing} onCancel={setCancelling} />
        ))}
        <LoadMore list={scheduled} shown={items.length} />
      </Panel>
      {editing && (
        <EditScheduled
          message={editing}
          onClose={() => {
            setEditing(undefined);
          }}
        />
      )}
      {cancelling && (
        <CancelScheduled
          message={cancelling}
          onClose={() => {
            setCancelling(undefined);
          }}
        />
      )}
    </Page>
  );
}

function ScheduledItem({
  message: m,
  onEdit,
  onCancel,
}: {
  message: ScheduledMessage;
  onEdit: (m: ScheduledMessage) => void;
  onCancel: (m: ScheduledMessage) => void;
}) {
  const { t } = useTranslation();
  const excerpt = useExcerpt();
  const listTime = useListTime();
  const placeName = usePlaceName();
  const failed = m.state === 'failed';
  const when = failed
    ? t(`schedule.scheduled.failure.${m.failure ?? 'access_lost'}`)
    : t('schedule.scheduled.sendsAt', { when: listTime(m.sendAt) });
  return (
    <RecordCard layout="row" title={excerpt(m.markdown)}>
      <RecordDetail>
        {[
          placeName(m.channelId, m.threadRootId),
          when,
          ...(m.attachmentIds?.length
            ? [t('schedule.scheduled.files', { count: m.attachmentIds.length })]
            : []),
        ].join(' · ')}
      </RecordDetail>
      {(failed || m.sending) && (
        <RecordStatus>
          <StatusPill tone={failed ? 'danger' : 'neutral'}>
            {failed ? t('schedule.scheduled.failed') : t('schedule.scheduled.sending')}
          </StatusPill>
        </RecordStatus>
      )}
      {!m.sending && (
        <RecordActions>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              onEdit(m);
            }}
          >
            {failed ? t('schedule.scheduled.reschedule') : t('schedule.scheduled.edit')}
          </Button>
          <Button
            variant="ghost"
            size="sm"
            onClick={() => {
              onCancel(m);
            }}
          >
            {t('schedule.scheduled.cancel')}
          </Button>
        </RecordActions>
      )}
    </RecordCard>
  );
}

/** Changes the text and the time; for a failed message the time is new. */
function EditScheduled({ message, onClose }: { message: ScheduledMessage; onClose: () => void }) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const id = useId();
  const update = useUpdateScheduled();
  const [text, setText] = useState(message.markdown);
  const failed = message.state === 'failed';
  const [initial] = useState(() =>
    failed ? new Date(Date.now() + 30 * 60_000) : new Date(message.sendAt),
  );
  return (
    <WhenDialog
      zone={zone}
      title={t('schedule.scheduled.editTitle')}
      initial={initial}
      submitLabel={t('schedule.scheduled.save')}
      busy={update.isPending}
      error={<ErrorText error={update.error} />}
      onClose={onClose}
      onPick={(at) => {
        update.mutate(
          {
            id: message.id,
            channelId: message.channelId,
            markdown: text,
            sendAt: at.toISOString(),
          },
          { onSuccess: onClose },
        );
      }}
    >
      <TextArea
        id={id}
        label={t('schedule.scheduled.text')}
        value={text}
        rows={4}
        maxLength={40000}
        required
        onChange={(event) => {
          setText(event.target.value);
        }}
      />
    </WhenDialog>
  );
}

function CancelScheduled({ message, onClose }: { message: ScheduledMessage; onClose: () => void }) {
  const { t } = useTranslation();
  const cancel = useCancelScheduled();
  return (
    <ConfirmDialog
      open
      tone="danger"
      title={t('schedule.scheduled.cancelTitle')}
      body={t('schedule.scheduled.cancelBody')}
      confirmLabel={t('schedule.scheduled.cancel')}
      cancelLabel={t('schedule.scheduled.keep')}
      busy={cancel.isPending}
      {...(cancel.error ? { error: t('ui.error.unknown') } : {})}
      onConfirm={() => {
        cancel.mutate(message.id, { onSuccess: onClose });
      }}
      onClose={onClose}
    />
  );
}
