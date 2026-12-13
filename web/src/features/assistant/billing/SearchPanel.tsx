// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select, Stack } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { type AiSearchModel, useAiSearch, useSearchModels, useSetAiSearch } from './billingQueries';

const off = '';
const keyOf = (m: AiSearchModel) => `${m.provider}/${m.id}`;

/** The embedding model of the workspace search in words, changed with
 * Edit; saving re-embeds every message. */
export function SearchPanel() {
  const { t } = useTranslation();
  const id = useId();
  const search = useAiSearch();
  const models = useSearchModels();
  const set = useSetAiSearch();
  const current = search.data ?? null;
  const [choice, setChoice] = useState(off);
  const label = current
    ? (models.data?.find((m) => keyOf(m) === keyOf(current))?.label ?? current.id)
    : undefined;
  return (
    <SettingsSection
      title={t('billing.search.title')}
      editLabel={t('billing.search.change')}
      saveLabel={t('billing.search.save')}
      facts={
        <Stack gap={12}>
          <p className="hint">{t('billing.search.intro')}</p>
          <ErrorText error={search.error ?? models.error} />
          {search.isSuccess && (
            <p>
              {label === undefined
                ? t('billing.search.off')
                : t('billing.search.on', { model: label, provider: current?.provider ?? '' })}
            </p>
          )}
        </Stack>
      }
      onEdit={() => {
        setChoice(current ? keyOf(current) : off);
        set.reset();
      }}
      onSave={(done) => {
        const model = models.data?.find((m) => keyOf(m) === choice);
        set.mutate(model ? { provider: model.provider, id: model.id } : null, {
          onSuccess: done,
        });
      }}
      saving={set.isPending}
    >
      <Select
        id={`${id}-model`}
        label={t('billing.search.model')}
        hint={t('billing.search.hint')}
        value={choice}
        onChange={(event) => {
          setChoice(event.target.value);
        }}
      >
        <option value={off}>{t('billing.search.none')}</option>
        {models.data?.map((m) => (
          <option key={keyOf(m)} value={keyOf(m)}>
            {m.keyed
              ? `${m.provider} · ${m.label}`
              : t('billing.search.unkeyed', { model: `${m.provider} · ${m.label}` })}
          </option>
        ))}
      </Select>
      <ErrorText error={models.error ?? set.error} />
    </SettingsSection>
  );
}
