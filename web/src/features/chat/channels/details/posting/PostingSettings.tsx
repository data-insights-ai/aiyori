// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Fact, FactList, Panel, Select, Stack } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../../../ui/page/settings';
import { ErrorText } from '../../../../../ui/ErrorText';
import type { Channel } from '../../..';
import { Posters } from './Posters';
import { useUpdateChannel } from '../settingsQueries';

type Mode = Channel['postingMode'];

/**
 * Who writes in a channel: everyone, or as an announcement channel only
 * its owners, admins and posters, while the others read and react or
 * reply in threads as its owners allow. Owners and admins edit the mode
 * and the readers' rights (Edit, then Save: WCAG 3.2.2) and the posters;
 * everyone else reads them in an announcement channel. A direct
 * conversation has none.
 */
export function PostingSettings({ channel, manage }: { channel: Channel; manage: boolean }) {
  if (channel.kind === 'direct') return null;
  if (!manage && channel.postingMode !== 'announcement') return null;
  return (
    <Stack>
      {manage && !channel.archived ? (
        <PostingSection channel={channel} />
      ) : (
        <PostingFacts channel={channel} />
      )}
      {channel.postingMode === 'announcement' && (
        <Posters channel={channel} manage={manage && !channel.archived} />
      )}
    </Stack>
  );
}

/** The mode and the readers' rights in words. */
function Facts({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const yes = (on: boolean) => t(on ? 'chat.settings.yes' : 'chat.settings.no');
  return (
    <FactList layout="stacked">
      <Fact label={t('chat.posting.mode')}>{t(`chat.posting.${channel.postingMode}`)}</Fact>
      {channel.postingMode === 'announcement' && (
        <>
          <Fact label={t('chat.posting.readerReactions')}>{yes(channel.readerReactions)}</Fact>
          <Fact label={t('chat.posting.readerReplies')}>{yes(channel.readerReplies)}</Fact>
        </>
      )}
    </FactList>
  );
}

function PostingFacts({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  return (
    <Panel title={t('chat.posting.title')} heading={3}>
      <Facts channel={channel} />
    </Panel>
  );
}

/** The mode and the readers' rights, for owners and admins. */
function PostingSection({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateChannel(channel.id);
  const [mode, setMode] = useState<Mode>(channel.postingMode);
  const [reactions, setReactions] = useState(channel.readerReactions);
  const [replies, setReplies] = useState(channel.readerReplies);
  return (
    <SettingsSection
      title={t('chat.posting.title')}
      facts={<Facts channel={channel} />}
      onEdit={() => {
        setMode(channel.postingMode);
        setReactions(channel.readerReactions);
        setReplies(channel.readerReplies);
        update.reset();
      }}
      onSave={(done) => {
        update.mutate(
          { postingMode: mode, readerReactions: reactions, readerReplies: replies },
          { onSuccess: done },
        );
      }}
      saving={update.isPending}
    >
      <Select
        id={`${id}-mode`}
        label={t('chat.posting.mode')}
        hint={t('chat.posting.modeHint')}
        value={mode}
        onChange={(event) => {
          setMode(event.target.value === 'announcement' ? 'announcement' : 'everyone');
        }}
      >
        <option value="everyone">{t('chat.posting.everyone')}</option>
        <option value="announcement">{t('chat.posting.announcement')}</option>
      </Select>
      {mode === 'announcement' && (
        <>
          <Checkbox
            id={`${id}-reactions`}
            label={t('chat.posting.readerReactions')}
            checked={reactions}
            onChange={(event) => {
              setReactions(event.target.checked);
            }}
          />
          <Checkbox
            id={`${id}-replies`}
            label={t('chat.posting.readerReplies')}
            description={t('chat.posting.readerRepliesHint')}
            checked={replies}
            onChange={(event) => {
              setReplies(event.target.checked);
            }}
          />
        </>
      )}
      <ErrorText error={update.error} />
    </SettingsSection>
  );
}
