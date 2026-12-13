// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, ChoiceGroup, Fact, FactList, Stack, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../ui/page/settings';
import { ErrorText } from '../../ui/ErrorText';
import {
  type DictationMode,
  type DictationSettings as Settings,
  type DictationSettingsChange,
  useDictationSettings,
  useUpdateDictationSettings,
} from './queries';

const modes: readonly DictationMode[] = ['off', 'browser', 'service'];

/** Administration → Dictation: off, the browser's recognition, or a
 * speech-to-text service the server calls, each saying where the audio
 * goes. The service's key is sent once and never shown again. */
export function DictationSettings() {
  const { t } = useTranslation();
  const settings = useDictationSettings();
  return (
    <Stack gap={16}>
      <p className="hint">{t('dictation.admin.intro')}</p>
      <ErrorText error={settings.error} />
      {settings.data && <DictationSection settings={settings.data} />}
    </Stack>
  );
}

/** What the form holds while it is open; the key is never filled in. */
interface Draft {
  mode: DictationMode;
  baseUrl: string;
  model: string;
  key: string;
  dropKey: boolean;
}

const draftOf = (s: Settings): Draft => ({
  mode: s.mode,
  baseUrl: s.baseUrl ?? '',
  model: s.model ?? '',
  key: '',
  dropKey: false,
});

/** The change a saved form makes: the service's fields only for the
 * service, the key only when one is typed or removed. */
function changeOf(d: Draft): DictationSettingsChange {
  const key = d.key.trim();
  return {
    mode: d.mode,
    ...(d.mode === 'service' && { baseUrl: d.baseUrl.trim(), model: d.model.trim() }),
    ...(key !== '' ? { key } : d.dropKey ? { key: '' } : {}),
  };
}

/** The mode and, for the service, its address, model and key, changed
 * with Edit. */
function DictationSection({ settings }: { settings: Settings }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateDictationSettings();
  const [draft, setDraft] = useState(() => draftOf(settings));
  const set = (patch: Partial<Draft>) => {
    setDraft((d) => ({ ...d, ...patch }));
  };
  return (
    <SettingsSection
      title={t('dictation.admin.section')}
      saveLabel={t('dictation.admin.save')}
      facts={<Facts settings={settings} />}
      onEdit={() => {
        setDraft(draftOf(settings));
        update.reset();
      }}
      onSave={(done) => {
        update.mutate(changeOf(draft), { onSuccess: done });
      }}
      saving={update.isPending}
    >
      <ChoiceGroup
        name={`${id}-mode`}
        legend={t('dictation.admin.mode')}
        appearance="list"
        value={draft.mode}
        onChange={(value) => {
          set({ mode: value as DictationMode });
        }}
        options={modes.map((m) => ({
          value: m,
          label: t(`dictation.admin.modes.${m}`),
          description: t(`dictation.admin.modeHints.${m}`),
        }))}
      />
      {draft.mode === 'service' && (
        <ServiceFields id={id} draft={draft} set={set} keySet={settings.keySet === true} />
      )}
      <ErrorText error={update.error} invalid={t('dictation.admin.invalid')} />
    </SettingsSection>
  );
}

/** What is stored, and where the audio goes: nowhere, the browser
 * maker's service, or the service's host. */
function Facts({ settings }: { settings: Settings }) {
  const { t } = useTranslation();
  const where =
    settings.mode === 'service'
      ? settings.host
      : t(settings.mode === 'off' ? 'dictation.admin.whereOff' : 'dictation.admin.whereBrowser');
  return (
    <FactList layout="stacked">
      <Fact label={t('dictation.admin.mode')}>{t(`dictation.admin.modes.${settings.mode}`)}</Fact>
      <Fact label={t('dictation.admin.where')}>{where}</Fact>
      {settings.mode === 'service' && (
        <>
          <Fact label={t('dictation.admin.model')}>{settings.model}</Fact>
          <Fact label={t('dictation.admin.key')}>
            {t(settings.keySet ? 'dictation.admin.stored' : 'dictation.admin.none')}
          </Fact>
        </>
      )}
    </FactList>
  );
}

/** The service's address, model and key; a stored key can be removed. */
function ServiceFields({
  id,
  draft,
  set,
  keySet,
}: {
  id: string;
  draft: Draft;
  set: (patch: Partial<Draft>) => void;
  keySet: boolean;
}) {
  const { t } = useTranslation();
  return (
    <>
      <TextField
        id={`${id}-url`}
        label={t('dictation.admin.baseUrl')}
        hint={t('dictation.admin.baseUrlHint')}
        type="url"
        required
        value={draft.baseUrl}
        maxLength={500}
        onChange={(event) => {
          set({ baseUrl: event.target.value });
        }}
      />
      <TextField
        id={`${id}-model`}
        label={t('dictation.admin.model')}
        hint={t('dictation.admin.modelHint')}
        required
        value={draft.model}
        maxLength={100}
        onChange={(event) => {
          set({ model: event.target.value });
        }}
      />
      <TextField
        id={`${id}-key`}
        label={t('dictation.admin.key')}
        hint={keySet ? t('dictation.admin.keySet') : t('dictation.admin.keyHint')}
        type="password"
        autoComplete="off"
        value={draft.key}
        maxLength={500}
        onChange={(event) => {
          set({ key: event.target.value });
        }}
      />
      {keySet && (
        <Checkbox
          id={`${id}-drop`}
          label={t('dictation.admin.dropKey')}
          checked={draft.dropKey}
          onChange={(event) => {
            set({ dropKey: event.target.checked });
          }}
        />
      )}
    </>
  );
}
