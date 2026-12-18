// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';

type Model = components['schemas']['AssistantModel'];

/** An assistant's provider and model, as ids of the catalog (listAssistantModels). */
export interface ModelChoice {
  provider: string;
  model: string;
}

/** The providers in the catalog's order, each once, with whether a key of
 * it is in place. */
function providersOf(models: Model[]): { name: string; keyed: boolean }[] {
  const seen = new Map<string, boolean>();
  for (const m of models) seen.set(m.provider, (seen.get(m.provider) ?? false) || m.keyed);
  return [...seen].map(([name, keyed]) => ({ name, keyed }));
}

/** The model a new assistant starts with: the first of a provider with a
 * key, else the first of all. */
export function firstModel(models: Model[]): ModelChoice {
  const m = models.find((x) => x.keyed) ?? models[0];
  return { provider: m?.provider ?? '', model: m?.id ?? '' };
}

/** The provider, which decides the key that pays, and one of its models:
 * of an assistant, and of the one a template creates. */
export function ModelFields({
  id,
  fields,
  models,
  set,
}: {
  id: string;
  fields: ModelChoice;
  models: Model[];
  set: (change: Partial<ModelChoice>) => void;
}) {
  const { t } = useTranslation();
  const ofProvider = models.filter((m) => m.provider === fields.provider);
  return (
    <>
      <Select
        id={`${id}-provider`}
        label={t('assistants.form.provider')}
        hint={t('assistants.form.providerHint')}
        value={fields.provider}
        onChange={(event) => {
          const provider = event.target.value;
          set({ provider, model: models.find((m) => m.provider === provider)?.id ?? '' });
        }}
        required
      >
        {providersOf(models).map((p) => (
          <option key={p.name} value={p.name}>
            {p.keyed ? p.name : t('assistants.form.providerWithoutKey', { provider: p.name })}
          </option>
        ))}
      </Select>
      <Select
        id={`${id}-model`}
        label={t('assistants.form.model')}
        value={fields.model}
        onChange={(event) => {
          set({ model: event.target.value });
        }}
        required
      >
        {ofProvider.map((m) => (
          <option key={m.id} value={m.id}>
            {m.priced ? m.label : t('assistants.form.modelWithoutPrice', { model: m.label })}
          </option>
        ))}
      </Select>
    </>
  );
}
