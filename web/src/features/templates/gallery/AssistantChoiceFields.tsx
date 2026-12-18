// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { FieldHint, Select } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ModeChoice } from '../../../ui/page/settings';
import { ModelFields, useAssistantModels, useAssistants } from '../../assistant';
import type { AssistantDraft, AssistantMode } from './values';

/**
 * Which assistant the template uses: a new one, the caller's own or, for
 * an admin, the organization's, with its provider and model; or one that
 * exists, which keeps its name and instructions. `problem` is what the
 * preview found wrong with the choice.
 */
export function AssistantChoiceFields({
  draft,
  admin,
  problem,
  onChange,
}: {
  draft: AssistantDraft;
  admin: boolean;
  problem: string;
  onChange: (change: Partial<AssistantDraft>) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const models = useAssistantModels().data?.items ?? [];
  const assistants = (useAssistants().data ?? []).filter((a) => !a.disabled);
  const modes: AssistantMode[] = admin ? ['me', 'organization', 'existing'] : ['me', 'existing'];
  return (
    <>
      <ModeChoice
        name={`${id}-mode`}
        legend={t('templates.form.assistant')}
        label={(m) => t(`templates.form.mode.${m}`)}
        hint={(m) => t(`templates.form.modeHint.${m}`)}
        modes={modes}
        value={draft.mode}
        onChange={(mode) => {
          onChange({ mode });
        }}
      />
      {draft.mode === 'existing' ? (
        <Select
          id={`${id}-existing`}
          label={t('templates.form.existing')}
          required
          value={draft.assistantId}
          onChange={(e) => {
            onChange({ assistantId: e.target.value });
          }}
        >
          <option value="">{t('templates.form.choose')}</option>
          {assistants.map((a) => (
            <option key={a.id} value={a.id}>
              {a.displayName}
            </option>
          ))}
        </Select>
      ) : (
        <ModelFields id={id} fields={draft} models={models} set={onChange} />
      )}
      {problem && (
        <FieldHint id={`${id}-problem`} tone="error">
          {problem}
        </FieldHint>
      )}
    </>
  );
}
