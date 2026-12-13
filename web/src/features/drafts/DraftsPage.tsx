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
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { PencilLine } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useListTime } from '../people/preferences';

import { usePageTitle } from '../../app/pageTitle';
import { ListPageHeader } from '../../ui/page/TopBar';
import { ErrorText } from '../../ui/ErrorText';
import { LoadMore } from '../../ui/lists/LoadMore';
import { placeLink, usePlaceName } from '../chat';
import { type Draft, useDeleteDraft, useDraftPages } from './queries';
import { useExcerpt } from '../chat/markdown';

/** The person's drafts, the last edited first, a page at a time, each
 * with a way back to its place. */
export function DraftsPage() {
  const { t } = useTranslation();
  const excerpt = useExcerpt();
  const listTime = useListTime();
  const drafts = useDraftPages();
  const remove = useDeleteDraft();
  const placeName = usePlaceName();
  const [deleting, setDeleting] = useState<Draft>();
  usePageTitle(t('schedule.drafts.title'));
  const items = drafts.data?.pages.flatMap((p) => p.items) ?? [];

  return (
    <Page width="list">
      <ListPageHeader
        title={t('schedule.drafts.title')}
        lede={t('schedule.drafts.intro')}
        back={<Link to="/" />}
        backLabel={t('navigation.chats')}
      />
      <Panel>
        <ErrorText error={drafts.error} />
        {drafts.isPending && <Loading label={t('ui.loading')} />}
        {drafts.isSuccess && items.length === 0 && (
          <EmptyState title={t('schedule.drafts.empty')} body={t('schedule.drafts.emptyBody')}>
            <EmptyStateIcon>
              <PencilLine />
            </EmptyStateIcon>
          </EmptyState>
        )}
        {items.map((d) => (
          <RecordCard key={d.id} layout="row" title={excerpt(d.snippet)}>
            <RecordDetail>
              {`${placeName(d.channelId, d.threadRootId)} · ${t('schedule.drafts.edited', { when: listTime(d.updatedAt) })}`}
            </RecordDetail>
            <RecordActions>
              <Button
                variant="secondary"
                size="sm"
                render={<Link {...placeLink(d.channelId, d.threadRootId)} />}
              >
                {t('schedule.drafts.open')}
              </Button>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  setDeleting(d);
                }}
              >
                {t('schedule.drafts.delete')}
              </Button>
            </RecordActions>
          </RecordCard>
        ))}
        <LoadMore list={drafts} shown={items.length} />
      </Panel>
      {deleting && (
        <ConfirmDialog
          open
          tone="danger"
          title={t('schedule.drafts.deleteTitle')}
          body={t('schedule.drafts.deleteBody')}
          confirmLabel={t('schedule.drafts.delete')}
          cancelLabel={t('schedule.drafts.keep')}
          busy={remove.isPending}
          {...(remove.error ? { error: t('ui.error.unknown') } : {})}
          onConfirm={() => {
            remove.mutate(deleting.id, {
              onSuccess: () => {
                setDeleting(undefined);
              },
            });
          }}
          onClose={() => {
            setDeleting(undefined);
          }}
        />
      )}
    </Page>
  );
}
