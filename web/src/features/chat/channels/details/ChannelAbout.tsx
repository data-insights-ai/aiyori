// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, TextArea, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../../ui/page/settings';
import { ErrorText } from '../../../../ui/ErrorText';
import type { Channel } from '../..';
import { useUpdateChannel } from './settingsQueries';

/** Whether the reader may change the channel: its owners and admins, never
 * a direct conversation. */
export function manages(channel: Channel, admin: boolean): boolean {
  return channel.kind !== 'direct' && (channel.role === 'owner' || admin);
}

/** A channel's name, topic and description, read by everyone; Edit
 * switches them to the form for its owners and admins. */
export function ChannelAbout({ channel, admin }: { channel: Channel; admin: boolean }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateChannel(channel.id);
  const [name, setName] = useState('');
  const [topic, setTopic] = useState('');
  const [description, setDescription] = useState('');
  return (
    <SettingsSection
      title={t('chat.details.facts')}
      editLabel={manages(channel, admin) ? t('chat.details.edit') : ''}
      saveLabel={t('chat.message.save')}
      facts={
        <>
          <FactList layout="stacked">
            {channel.name !== undefined && (
              <Fact label={t('chat.details.name')}>#{channel.name}</Fact>
            )}
            <Fact label={t('chat.details.topic')}>{channel.topic || t('chat.details.none')}</Fact>
            <Fact label={t('chat.details.description')} wide>
              <span className="details-description">
                {channel.description || t('chat.details.none')}
              </span>
            </Fact>
          </FactList>
        </>
      }
      onEdit={() => {
        setName(channel.name ?? '');
        setTopic(channel.topic);
        setDescription(channel.description);
        update.reset();
      }}
      onSave={(done) => {
        update.mutate({ name, topic, description }, { onSuccess: done });
      }}
      saving={update.isPending}
    >
      <TextField
        id={`${id}-name`}
        label={t('chat.details.name')}
        value={name}
        maxLength={81}
        required
        onChange={(event) => {
          setName(event.target.value);
        }}
      />
      <TextField
        id={`${id}-topic`}
        label={t('chat.details.topic')}
        value={topic}
        maxLength={250}
        onChange={(event) => {
          setTopic(event.target.value);
        }}
      />
      <TextArea
        id={`${id}-description`}
        label={t('chat.details.description')}
        hint={t('chat.details.descriptionHint')}
        value={description}
        rows={4}
        maxLength={1000}
        onChange={(event) => {
          setDescription(event.target.value);
        }}
      />
      <ErrorText error={update.error} conflict={t('chat.details.nameTaken')} />
    </SettingsSection>
  );
}
