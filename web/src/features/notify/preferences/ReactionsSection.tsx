// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup, Fact, FactList, Switch } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { type NotificationSettings, useUpdateSettings } from '..';
import { toDraft, toUpdate } from './draft';

type Choice = NotificationSettings['reactions'];

const choices: Choice[] = ['off', 'activity', 'push'];

/** Settings → Notifications → Reactions: how the person hears of
 * reactions to their own messages, and whether an assistant's count. The
 * rest of the settings goes along unchanged, as the update replaces them. */
export function ReactionsSection({ settings }: { settings: NotificationSettings }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateSettings();
  const [choice, setChoice] = useState<Choice>(settings.reactions);
  const [assistants, setAssistants] = useState(settings.assistantReactions);
  return (
    <SettingsSection
      title={t('notify.reactions.title')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('notify.reactions.title')}>
            {t(`notify.reactions.${settings.reactions}`)}
          </Fact>
          <Fact label={t('notify.reactions.assistants')}>
            {t(settings.assistantReactions ? 'notify.settings.on' : 'notify.settings.off')}
          </Fact>
        </FactList>
      }
      onEdit={() => {
        setChoice(settings.reactions);
        setAssistants(settings.assistantReactions);
        update.reset();
      }}
      onSave={(done) => {
        update.mutate(
          { ...toUpdate(toDraft(settings)), reactions: choice, assistantReactions: assistants },
          { onSuccess: done },
        );
      }}
      saving={update.isPending}
    >
      <ChoiceGroup
        legend={t('notify.reactions.title')}
        name={`${id}-reactions`}
        value={choice}
        onChange={(value) => {
          setChoice(value as Choice);
        }}
        options={choices.map((value) => ({
          value,
          label: t(`notify.reactions.${value}`),
          description: t(`notify.reactions.${value}Hint`),
        }))}
      />
      <Switch
        id={`${id}-assistants`}
        on={assistants}
        onToggle={setAssistants}
        title={t('notify.reactions.assistants')}
        description={t('notify.reactions.assistantsHint')}
        layout="row"
      />
      <ErrorText error={update.error} />
    </SettingsSection>
  );
}
