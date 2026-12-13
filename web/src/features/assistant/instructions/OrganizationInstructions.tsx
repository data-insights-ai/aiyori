// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextArea } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { useOrganizationInstructions, useSetOrganizationInstructions } from './instructionsQueries';
import '../assistant.css';

/** The organization's instructions for every assistant, above the
 * assistants: changed with Edit where admins manage them, read-only for
 * members, who see what governs the assistants they ask. */
export function OrganizationInstructions({ manage }: { manage: boolean }) {
  const { t } = useTranslation();
  const id = useId();
  const stored = useOrganizationInstructions();
  const set = useSetOrganizationInstructions();
  const [text, setText] = useState('');
  return (
    <SettingsSection
      title={t('assistants.organizationInstructions.title')}
      editLabel={
        manage && stored.data !== undefined ? t('assistants.organizationInstructions.edit') : ''
      }
      saveLabel={t('assistants.organizationInstructions.save')}
      facts={
        <>
          <p>{t('assistants.organizationInstructions.intro')}</p>
          <ErrorText error={stored.error} />
          {stored.data !== undefined && (
            <p className="assistant-instructions">
              {stored.data || t('assistants.organizationInstructions.none')}
            </p>
          )}
        </>
      }
      onEdit={() => {
        setText(stored.data ?? '');
        set.reset();
      }}
      onSave={(done) => {
        set.mutate(text, { onSuccess: done });
      }}
      saving={set.isPending}
    >
      <TextArea
        id={`${id}-instructions`}
        label={t('assistants.organizationInstructions.label')}
        hint={t('assistants.organizationInstructions.hint')}
        value={text}
        onChange={(event) => {
          setText(event.target.value);
        }}
        rows={8}
        maxLength={20000}
      />
      <ErrorText error={set.error} invalid={t('assistants.organizationInstructions.invalid')} />
    </SettingsSection>
  );
}
