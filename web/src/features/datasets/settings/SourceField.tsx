// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select, TextArea, TextField } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useDataSetTools } from '../queries';
import { argumentsOf, type Draft } from './draft';

/** The reading tool of the setting own with its arguments: only tools the
 * admins released are offered, and one set before stays named. */
export function SourceField({
  draft,
  set,
}: {
  draft: Draft;
  set: (change: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const tools = useDataSetTools();
  const released = (tools.data ?? []).filter((x) => x.released);
  const names = new Set([...released.map((x) => x.name), ...(draft.tool ? [draft.tool] : [])]);
  const chosen = released.find((x) => x.name === draft.tool);
  const wrong = argumentsOf(draft.args) === undefined;
  return (
    <>
      <ErrorText error={tools.error} />
      <Select
        id={`${id}-tool`}
        label={t('dataSets.source.tool')}
        required
        mono
        hint={
          tools.isSuccess && names.size === 0
            ? t('dataSets.source.none')
            : (chosen?.description ?? t('dataSets.source.toolHint'))
        }
        value={draft.tool}
        onChange={(e) => {
          set({ tool: e.target.value });
        }}
      >
        <option value="">{t('dataSets.source.choose')}</option>
        {[...names].map((name) => (
          <option key={name} value={name}>
            {name}
          </option>
        ))}
      </Select>
      <TextArea
        id={`${id}-arguments`}
        label={t('dataSets.source.arguments')}
        mono
        rows={4}
        maxLength={4096}
        hint={t(wrong ? 'dataSets.source.argumentsWrong' : 'dataSets.source.argumentsHint')}
        hintTone={wrong ? 'error' : 'neutral'}
        value={draft.args}
        onChange={(e) => {
          set({ args: e.target.value });
        }}
      />
      <TextField
        id={`${id}-rows`}
        label={t('dataSets.source.rowsField')}
        hint={t('dataSets.source.rowsFieldHint')}
        mono
        maxLength={64}
        value={draft.rowsField}
        onChange={(e) => {
          set({ rowsField: e.target.value });
        }}
      />
    </>
  );
}
