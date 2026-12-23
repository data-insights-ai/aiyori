// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Fact, FactList, Stack, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../ui/page/settings';
import { ErrorText } from '../../ui/ErrorText';
import { type GifSettings as Settings, useGifSettings, useUpdateGifSettings } from './queries';

/** Administration → GIF search, off until an admin enables GIPHY with its
 * key. The key is sent once and never shown again; the provider gets the
 * search text from the server, never who searches. */
export function GifSettings() {
  const { t } = useTranslation();
  const settings = useGifSettings();
  return (
    <Stack gap={16}>
      <p className="hint">{t('gifs.settings.intro')}</p>
      <ErrorText error={settings.error} />
      {settings.data && <GifSection settings={settings.data} />}
    </Stack>
  );
}

/** Whether search is on and whether a key is stored, changed with Edit. */
function GifSection({ settings }: { settings: Settings }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateGifSettings();
  const [before, setBefore] = useState(settings.enabled);
  const [enabled, setEnabled] = useState(settings.enabled);
  const [key, setKey] = useState('');
  return (
    <SettingsSection
      title={t('gifs.settings.provider')}
      saveLabel={t('gifs.settings.save')}
      facts={
        <>
          <FactList layout="stacked">
            <Fact label={t('gifs.settings.state')}>
              {t(settings.enabled ? 'gifs.settings.on' : 'gifs.settings.off')}
            </Fact>
            <Fact label={t('gifs.settings.key')}>
              {t(settings.keySet ? 'gifs.settings.stored' : 'gifs.settings.none')}
            </Fact>
          </FactList>
        </>
      }
      onEdit={() => {
        setBefore(settings.enabled);
        setEnabled(settings.enabled);
        setKey('');
        update.reset();
      }}
      onSave={(done) => {
        update.mutate(
          {
            provider: 'giphy',
            ...(enabled === before ? {} : { enabled }),
            ...(key.trim() === '' ? {} : { key: key.trim() }),
          },
          { onSuccess: done },
        );
      }}
      saving={update.isPending}
    >
      <TextField
        id={`${id}-key`}
        label={t('gifs.settings.key')}
        hint={settings.keySet ? t('gifs.settings.keySet') : t('gifs.settings.keyHint')}
        type="password"
        autoComplete="off"
        value={key}
        minLength={8}
        maxLength={256}
        onChange={(event) => {
          setKey(event.target.value);
        }}
      />
      <Checkbox
        id={`${id}-enabled`}
        label={t('gifs.settings.enabled')}
        checked={enabled}
        onChange={(event) => {
          setEnabled(event.target.checked);
        }}
      />
      <ErrorText error={update.error} invalid={t('gifs.settings.invalid')} />
    </SettingsSection>
  );
}
