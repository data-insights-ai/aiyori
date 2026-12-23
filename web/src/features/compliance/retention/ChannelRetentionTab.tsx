// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../ui/page/settings';
import type { Channel } from '../../chat';
import { ErrorText } from '../../../ui/ErrorText';
import { NumberField } from '../../workspace/settings';
import { useDays, useChannelRetention, useRetentionPolicy, useSetChannelRetention } from '..';

/** A channel's Retention tab in its details, for its owners and admins
 * (a direct conversation follows the workspace): how long it keeps its
 * messages, shorter than the workspace's at most. */
export function ChannelRetentionTab({ channel }: { channel: Channel }) {
  return <ChannelRetentionForm channelId={channel.id} />;
}

function ChannelRetentionForm({ channelId }: { channelId: string }) {
  const { t } = useTranslation();
  const days = useDays();
  const current = useChannelRetention(channelId);
  const workspace = useRetentionPolicy().data?.messageDays;
  const save = useSetChannelRetention(channelId);
  const [value, setValue] = useState('');
  return (
    <Stack gap={12}>
      <ErrorText error={current.error} />
      {current.data && (
        <SettingsSection
          title={t('compliance.channel.period')}
          facts={
            <FactList layout="stacked">
              <Fact label={t('compliance.channel.own')}>
                {current.data.messageDays === 0
                  ? t('compliance.channel.asWorkspace')
                  : days(current.data.messageDays)}
              </Fact>
              <Fact label={t('compliance.channel.effectiveLabel')}>
                {days(current.data.effectiveDays)}
              </Fact>
            </FactList>
          }
          onEdit={() => {
            setValue(String(current.data.messageDays));
            save.reset();
          }}
          onSave={(done) => {
            save.mutate(Number(value), { onSuccess: done });
          }}
          saving={save.isPending}
        >
          <NumberField
            id="channel-retention"
            label={t('compliance.channel.days')}
            hint={t('compliance.channel.hint', {
              workspace: workspace === undefined ? '' : days(workspace),
            })}
            value={value}
            min={0}
            max={workspace === undefined || workspace === 0 ? 36500 : workspace}
            onChange={setValue}
          />
          <ErrorText error={save.error} invalid={t('compliance.invalid')} />
        </SettingsSection>
      )}
    </Stack>
  );
}
