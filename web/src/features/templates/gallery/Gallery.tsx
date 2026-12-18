// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { Collection, RecordRow, useOpened } from '../../../ui/lists/collection';
import { useTemplates } from '../queries';
import { useTemplateTexts } from '../texts';
import { ApplyDialog } from './ApplyDialog';

/**
 * The gallery: the templates the release ships, each with its summary; a
 * row opens the template with its form and the preview of what applying
 * creates. assistant-template.changed refetches it.
 */
export function Gallery() {
  const { t } = useTranslation();
  const list = useTemplates();
  const texts = useTemplateTexts();
  const opened = useOpened<string>();
  return (
    <>
      <Collection
        title={t('templates.gallery.title')}
        note={t('templates.gallery.intro')}
        pending={list.isPending}
        error={<ErrorText error={list.error} />}
        empty={
          list.data?.length === 0 && {
            title: t('templates.gallery.none'),
            body: t('templates.gallery.noneBody'),
          }
        }
      >
        {list.data?.map((s) => {
          const own = texts(s.texts);
          return (
            <RecordRow
              key={s.id}
              title={own.title}
              onOpen={() => {
                opened.open(s.id);
              }}
            >
              <RecordDetail>{own.summary}</RecordDetail>
            </RecordRow>
          );
        })}
      </Collection>
      {opened.opened !== null && <ApplyDialog templateId={opened.opened} onClose={opened.close} />}
    </>
  );
}
