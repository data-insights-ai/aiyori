// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, ConfirmDialog, Fact, FactList, Panel } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { DangerPanel } from '../../../../ui/page/dialogs';
import { SettingsSection } from '../../../../ui/page/settings';
import { slot } from '../../../slots';
import { useMe } from '../../../identity';
import { ErrorText } from '../../../../ui/ErrorText';
import { AutonomySetting } from './AutonomySetting';
import { manages } from './ChannelAbout';
import { ArchiveChannelDialog, LeaveChannelDialog } from './ChannelDangerDialogs';
import { PostingSettings } from './posting';
import { type Channel, useTitle } from '../..';
import { useUpdateChannel } from './settingsQueries';
import { PartBoundary } from '../../../../ui/PartBoundary';
import { ChannelLabels } from '../../labels';

/**
 * A channel's settings, as far as the reader may change them: owners and
 * admins make a public channel private (after a confirmation: it cannot
 * be undone, since making it public again would open its history) and
 * archive or unarchive it, set who posts in it (PostingSettings) and
 * whether new links get previews (LinkPreviewSetting), whether what
 * automation changes counts at once (AutonomySetting) and its labels
 * (ChannelLabels);
 * admins make a public channel a default one, which every new member
 * joins; features add sections of their own (sharing it with another
 * organization, slot channelSettings); members leave. What assistants do
 * there is on the Agents tab.
 */
export function ChannelSettings({ channel, admin }: { channel: Channel; admin: boolean }) {
  return (
    <>
      <ChannelOptions channel={channel} admin={admin} />
      <PostingSettings channel={channel} manage={manages(channel, admin)} />
      <LinkPreviewSetting channel={channel} manage={manages(channel, admin)} />
      <AutonomySetting channel={channel} manage={manages(channel, admin)} />
      <ChannelLabels channel={channel} manage={manages(channel, admin)} />
      {slot('channelSettings').map((Part, i) => (
        <PartBoundary key={i}>
          <Part channel={channel} admin={admin} />
        </PartBoundary>
      ))}
      <DangerZone channel={channel} manage={manages(channel, admin)} />
    </>
  );
}

/** What the channel does: whether it is a default one, read first and
 * changed with Edit; a private one says it stays private. */
function ChannelOptions({ channel, admin }: { channel: Channel; admin: boolean }) {
  const { t } = useTranslation();
  if (!(admin && channel.kind === 'public')) {
    if (channel.kind !== 'private') return null;
    return (
      <Panel title={t('chat.settings.title')} heading={3}>
        <p>{t('chat.settings.staysPrivate')}</p>
      </Panel>
    );
  }
  return <OptionsSection channel={channel} />;
}

/** Whether a public channel is a default one, for admins. */
function OptionsSection({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateChannel(channel.id);
  const [isDefault, setDefault] = useState(channel.isDefault);
  return (
    <SettingsSection
      title={t('chat.settings.title')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('chat.settings.default')}>
            {t(channel.isDefault ? 'chat.settings.yes' : 'chat.settings.no')}
          </Fact>
        </FactList>
      }
      onEdit={() => {
        setDefault(channel.isDefault);
        update.reset();
      }}
      onSave={(done) => {
        update.mutate(isDefault !== channel.isDefault ? { isDefault } : {}, { onSuccess: done });
      }}
      saving={update.isPending}
    >
      <Checkbox
        id={`${id}-default`}
        label={t('chat.settings.default')}
        description={t('chat.settings.defaultHint')}
        checked={isDefault}
        onChange={(event) => {
          setDefault(event.target.checked);
        }}
      />
      <ErrorText error={update.error} />
    </SettingsSection>
  );
}

/**
 * Whether the links posted in a channel from now on get previews, for its
 * owners and admins (Edit, then Save: WCAG 3.2.2). Off keeps the previews
 * there are; on again fetches none for older links. A direct conversation
 * and an end-to-end encrypted channel have none to turn off.
 */
function LinkPreviewSetting({ channel, manage }: { channel: Channel; manage: boolean }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateChannel(channel.id);
  const [on, setOn] = useState(channel.linkPreviews);
  if (!manage || channel.archived || channel.kind === 'direct' || channel.encrypted) return null;
  return (
    <SettingsSection
      title={t('chat.linkPreviews.title')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('chat.linkPreviews.label')}>
            {t(channel.linkPreviews ? 'chat.settings.yes' : 'chat.settings.no')}
          </Fact>
        </FactList>
      }
      onEdit={() => {
        setOn(channel.linkPreviews);
        update.reset();
      }}
      onSave={(done) => {
        update.mutate(on !== channel.linkPreviews ? { linkPreviews: on } : {}, {
          onSuccess: done,
        });
      }}
      saving={update.isPending}
    >
      <Checkbox
        id={`${id}-link-previews`}
        label={t('chat.linkPreviews.label')}
        description={t('chat.linkPreviews.hint')}
        checked={on}
        onChange={(event) => {
          setOn(event.target.checked);
        }}
      />
      <ErrorText error={update.error} />
    </SettingsSection>
  );
}

/** What cannot be undone or takes the reader out: make private, archive,
 * leave. Archiving and leaving confirm in the dialogs the channel menu
 * opens too. */
function DangerZone({ channel, manage }: { channel: Channel; manage: boolean }) {
  const { t } = useTranslation();
  const [confirming, setConfirming] = useState<'private' | 'archive' | 'leave'>();
  const title = useTitle()(channel, useMe().data?.id ?? '');
  const member = channel.role !== undefined;
  const archive = channel.archived ? 'unarchive' : 'archive';
  const close = () => {
    setConfirming(undefined);
  };
  return (
    <DangerPanel
      actions={[
        manage &&
          channel.kind === 'public' && {
            title: t('chat.settings.private'),
            body: t('chat.settings.privateBody'),
            label: t('chat.settings.privateAction'),
            onClick: () => {
              setConfirming('private');
            },
          },
        manage && {
          title: t(`chat.settings.${archive}`),
          body: t(`chat.settings.${archive}Body`),
          variant: 'secondary',
          onClick: () => {
            setConfirming('archive');
          },
        },
        member && {
          title: t('chat.settings.leave'),
          body: t('chat.settings.leaveBody'),
          variant: 'secondary',
          onClick: () => {
            setConfirming('leave');
          },
        },
      ]}
    >
      {confirming === 'private' && <MakePrivateDialog channel={channel} onClose={close} />}
      {confirming === 'archive' && (
        <ArchiveChannelDialog channel={channel} title={title} onClose={close} />
      )}
      {confirming === 'leave' && (
        <LeaveChannelDialog channel={channel} title={title} onClose={close} />
      )}
    </DangerPanel>
  );
}

function MakePrivateDialog({ channel, onClose }: { channel: Channel; onClose: () => void }) {
  const { t } = useTranslation();
  const update = useUpdateChannel(channel.id);
  return (
    <ConfirmDialog
      open
      tone="danger"
      title={t('chat.settings.privateTitle', { name: channel.name ?? '' })}
      body={t('chat.settings.privateBody')}
      confirmLabel={t('chat.settings.privateAction')}
      cancelLabel={t('chat.message.cancel')}
      busy={update.isPending}
      {...(update.error ? { error: t('ui.error.unknown') } : {})}
      onConfirm={() => {
        update.mutate({ kind: 'private' }, { onSuccess: onClose });
      }}
      onClose={onClose}
    />
  );
}
