// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { AutoLoad } from '../../../ui/lists/LoadMore';
import { Collection, RecordRow, useOpened } from '../../../ui/lists/collection';
import { useListTime } from '../../people/preferences';
import { type Applied, useAppliedTemplates, useTemplates } from '../queries';
import { useTemplateTexts } from '../texts';
import { AppliedDialog } from './AppliedDialog';

/**
 * The applied templates the person owns or applied, and for an admin the
 * organization's, newest first; a row opens one with its parts and its
 * removal. applied-assistant-template.changed refetches the list.
 */
export function AppliedTemplates() {
  const { t } = useTranslation();
  const list = useAppliedTemplates();
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  const opened = useOpened<Applied>();
  // The record as the list has it now; once removed it is no longer in
  // the list, and the record stays open as it was, with what became of
  // each part.
  const open = items.find((a) => a.id === opened.opened?.id) ?? opened.opened;
  const collection = (
    <Collection
      title={t('templates.applied.title')}
      note={t('templates.applied.intro')}
      pending={list.isPending}
      error={<ErrorText error={list.error} />}
      empty={
        list.isSuccess &&
        items.length === 0 && {
          title: t('templates.applied.none'),
          body: t('templates.applied.noneBody'),
        }
      }
    >
      {items.map((a) => (
        <AppliedRow
          key={a.id}
          applied={a}
          onOpen={() => {
            opened.open(a);
          }}
        />
      ))}
      <AutoLoad list={list} />
    </Collection>
  );
  return (
    <>
      {collection}
      {open && <AppliedDialog key={open.id} applied={open} onClose={opened.close} />}
    </>
  );
}

function AppliedRow({ applied, onOpen }: { applied: Applied; onOpen: () => void }) {
  const { t } = useTranslation();
  const texts = useTemplateTexts();
  const when = useListTime();
  const summary = useTemplates().data?.find((s) => s.id === applied.templateId);
  const detail = [
    when(applied.appliedAt),
    t(applied.ownerId ? 'templates.applied.person' : 'templates.applied.organization'),
  ];
  return (
    <RecordRow title={summary ? texts(summary.texts).title : applied.templateId} onOpen={onOpen}>
      <RecordDetail>{detail.join(' · ')}</RecordDetail>
    </RecordRow>
  );
}
