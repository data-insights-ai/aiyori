// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, TextArea, TextField } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { ModelFields } from '../model';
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
