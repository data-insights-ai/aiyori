// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { AutoLoad } from '../../../ui/lists/LoadMore';
import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { type TemplateSummary, useTemplate, useTemplates, useViewer } from '../queries';
import { useTemplateTexts } from '../texts';
import {
  ImportTemplate,
  SaveAsTemplate,
  WrittenTemplate,
  useAuthorName,
  writableScopes,
} from '../written';
import { ApplyDialog } from './ApplyDialog';

/** What is open: a template to apply, or a written one to change. */
interface Opened {
  id: string;
  manage: boolean;
}

/**
 * The gallery: the templates the release ships and those people wrote,
 * each with its summary; a row opens the template with its form and the
 * preview of what applying creates. "Import" stores one from a file, and
 * `from` names an agent to save as a template. agent-template.changed
 * refetches it.
 */
export function Gallery({ from, onSaved }: { from?: string | undefined; onSaved: () => void }) {
  const { t } = useTranslation();
  const list = useTemplates();
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  const scopes = writableScopes(useViewer());
  const opened = useOpened<Opened>();
  const importing = useCreating();
  const open = opened.opened;
  return (
    <>
      <Collection
        title={t('templates.gallery.title')}
        note={t('templates.gallery.intro')}
        newLabel={t('templates.written.import')}
        onNew={scopes.length > 0 ? importing.start : undefined}
        pending={list.isPending}
        error={<ErrorText error={list.error} />}
        empty={
          list.isSuccess &&
          items.length === 0 && {
            title: t('templates.gallery.none'),
            body: t('templates.gallery.noneBody'),
          }
        }
      >
        {items.map((s) => (
          <TemplateRow
            key={s.id}
            template={s}
            onOpen={() => {
              opened.open({ id: s.id, manage: false });
            }}
          />
        ))}
        <AutoLoad list={list} />
      </Collection>
      {open && !open.manage && (
        <ApplyDialog
          templateId={open.id}
          onManage={() => {
            opened.open({ id: open.id, manage: true });
          }}
          onClose={opened.close}
        />
      )}
      {open?.manage && <Managed id={open.id} onClose={opened.close} />}
      {importing.opened && <ImportTemplate scopes={scopes} onClose={importing.close} />}
      {from !== undefined && scopes.length > 0 && (
        <SaveAsTemplate agentId={from} scopes={scopes} onClose={onSaved} />
      )}
    </>
  );
}

function Managed({ id, onClose }: { id: string; onClose: () => void }) {
  const template = useTemplate(id).data;
  return template ? <WrittenTemplate template={template} onClose={onClose} /> : null;
}

function TemplateRow({ template, onOpen }: { template: TemplateSummary; onOpen: () => void }) {
  const { t } = useTranslation();
  const texts = useTemplateTexts()(template.texts);
  const author = useAuthorName();
  const origin =
    template.source === 'shipped'
      ? undefined
      : template.scope === 'person'
        ? t('templates.written.onlyYou')
        : t('templates.written.byAuthor', { name: author(template.authorId) });
  return (
    <RecordRow title={texts.title} onOpen={onOpen}>
      <RecordDetail>{[origin, texts.summary].filter(Boolean).join(' · ')}</RecordDetail>
    </RecordRow>
  );
}
