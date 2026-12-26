// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { FileField, Notice, NoticeTitle } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FormDialog } from '../../../ui/page/dialogs';
import { DefinitionError } from './DefinitionError';
import { type TemplateScope, useCreateTemplate } from './queries';
import { ScopeChoice } from './ScopeChoice';

/** The server's bound for a definition, whatever the policy says. */
const maxFile = 256 * 1024;

/** The object a file holds, or undefined. */
function definitionIn(text: string): object | undefined {
  try {
    const value: unknown = JSON.parse(text);
    return typeof value === 'object' && value !== null && !Array.isArray(value) ? value : undefined;
  } catch {
    return undefined;
  }
}

/** Stores a template from the file another workspace, or this one,
 * exported; the server checks it like any definition. */
export function ImportTemplate({
  scopes,
  onClose,
}: {
  scopes: readonly TemplateScope[];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateTemplate();
  const [file, setFile] = useState<File | undefined>();
  const [unreadable, setUnreadable] = useState(false);
  const [scope, setScope] = useState<TemplateScope>(scopes[0] ?? 'person');
  const submit = async (chosen: File) => {
    const definition = definitionIn(await chosen.text());
    setUnreadable(definition === undefined);
    if (definition) create.mutate({ scope, definition }, { onSuccess: onClose });
  };
  return (
    <FormDialog
      eyebrow={t('templates.eyebrow')}
      title={t('templates.written.import')}
      lede={t('templates.written.importLede')}
      submitLabel={t('templates.written.importSubmit')}
      pending={create.isPending}
      canSubmit={file !== undefined}
      onSubmit={() => {
        if (file) void submit(file);
      }}
      onClose={onClose}
    >
      <FileField
        id={`${id}-file`}
        label={t('templates.written.file')}
        file={file}
        accept=".json,application/json"
        maxBytes={maxFile}
        dropLabel={t('templates.written.fileDrop')}
        chooseLabel={t('templates.written.fileChoose')}
        emptyLabel={t('templates.written.fileEmpty')}
        clearLabel={t('templates.written.fileClear')}
        wrongTypeLabel={t('templates.written.fileWrongType')}
        tooLargeLabel={t('templates.written.fileTooLarge')}
        onFileChange={(next) => {
          setFile(next);
          setUnreadable(false);
          create.reset();
        }}
      />
      <ScopeChoice scopes={scopes} value={scope} onChange={setScope} />
      {unreadable && (
        <Notice variant="line" tone="danger">
          <NoticeTitle>{t('templates.written.unreadable')}</NoticeTitle>
        </Notice>
      )}
      <DefinitionError error={create.error} />
    </FormDialog>
  );
}
