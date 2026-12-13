// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Select, TextArea, TextField } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { type ConnectorLimit, ConnectorLimitField } from './ConnectorLimit';

type Model = components['schemas']['AssistantModel'];

/** What the form edits; `initials` empty means the name's initials. */
export interface AssistantFields {
  displayName: string;
  initials: string;
  provider: string;
  model: string;
  instructions: string;
  browser: boolean;
  workspace: boolean;
  web: boolean;
  connectorLimit: ConnectorLimit;
}

/** The fields of an assistant and their setter, for creating one and for
 * changing it. */
export function useAssistantFields(initial: AssistantFields) {
  const [fields, setFields] = useState(initial);
  const set = (change: Partial<AssistantFields>) => {
    setFields((current) => ({ ...current, ...change }));
  };
  return { fields, set, reset: setFields };
}

/** Name, initials, provider, model, instructions, the switches (browser,
 * workspace, web) and the connectors it may use of an assistant, inside the form of a dialog or a section. `id` keeps the
 * field ids unique on the page. */
export function AssistantFieldset({
  id,
  fields,
  set,
  models,
}: {
  id: string;
  fields: AssistantFields;
  set: (change: Partial<AssistantFields>) => void;
  models: Model[];
}) {
  const { t } = useTranslation();
  return (
    <>
      <NameFields id={id} fields={fields} set={set} />
      <ModelFields id={id} fields={fields} models={models} set={set} />
      <TextArea
        id={`${id}-instructions`}
        label={t('assistants.form.instructions')}
        hint={t('assistants.form.instructionsHint')}
        value={fields.instructions}
        onChange={(event) => {
          set({ instructions: event.target.value });
        }}
        rows={5}
        maxLength={20000}
      />
      <Checkbox
        id={`${id}-browser`}
        label={t('assistants.form.browser')}
        description={t('assistants.form.browserHint')}
        checked={fields.browser}
        onChange={(event) => {
          set({ browser: event.target.checked });
        }}
      />
      <Checkbox
        id={`${id}-workspace`}
        label={t('assistants.form.workspace')}
        description={t('assistants.form.workspaceHint')}
        checked={fields.workspace}
        onChange={(event) => {
          set({ workspace: event.target.checked });
        }}
      />
      <Checkbox
        id={`${id}-web`}
        label={t('assistants.form.web')}
        description={t('assistants.form.webHint')}
        checked={fields.web}
        onChange={(event) => {
          set({ web: event.target.checked });
        }}
      />
      <ConnectorLimitField
        id={id}
        value={fields.connectorLimit}
        onChange={(connectorLimit) => {
          set({ connectorLimit });
        }}
      />
    </>
  );
}

/** The name and the avatar's initials. */
function NameFields({
  id,
  fields,
  set,
}: {
  id: string;
  fields: AssistantFields;
  set: (change: Partial<AssistantFields>) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <TextField
        id={`${id}-name`}
        label={t('assistants.form.name')}
        value={fields.displayName}
        onChange={(event) => {
          set({ displayName: event.target.value });
        }}
        required
        maxLength={100}
      />
      <TextField
        id={`${id}-initials`}
        label={t('assistants.form.initials')}
        hint={t('assistants.form.initialsHint')}
        value={fields.initials}
        onChange={(event) => {
          set({ initials: event.target.value });
        }}
        maxLength={2}
        autoComplete="off"
      />
    </>
  );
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
export function firstModel(models: Model[]): Pick<AssistantFields, 'provider' | 'model'> {
  const m = models.find((x) => x.keyed) ?? models[0];
  return { provider: m?.provider ?? '', model: m?.id ?? '' };
}

/** The provider, which decides the key that pays, and one of its models. */
function ModelFields({
  id,
  fields,
  models,
  set,
}: {
  id: string;
  fields: AssistantFields;
  models: Model[];
  set: (change: Partial<AssistantFields>) => void;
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
