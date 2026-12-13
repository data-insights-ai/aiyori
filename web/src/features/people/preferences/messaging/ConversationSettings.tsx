// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Panel, Stack, Switch } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { usePreferenceValues, useUpdatePreferences } from '../queries';

type Key = 'unreadSection' | 'joinLeave' | 'linkPreviews' | 'previewMyLinks';

const keys: readonly Key[] = ['unreadSection', 'joinLeave', 'linkPreviews', 'previewMyLinks'];

/** What the sidebar and the conversations show: unread ones in a section
 * of their own, people joining and leaving, link previews; and whether
 * the links the person posts from now on get previews. Each switch
 * saves as it changes. */
export function ConversationSettings() {
  const { t } = useTranslation();
  const id = useId();
  const prefs = usePreferenceValues();
  const update = useUpdatePreferences();
  return (
    <Panel title={t('preferences.conversations')} heading={3}>
      <Stack variant="form">
        {keys.map((key) => (
          <Switch
            key={key}
            id={`${id}-${key}`}
            on={prefs[key]}
            onToggle={(on) => {
              update.mutate({ [key]: on });
            }}
            title={t(`preferences.${key}.label`)}
            description={t(`preferences.${key}.hint`)}
            layout="row"
          />
        ))}
      </Stack>
    </Panel>
  );
}
