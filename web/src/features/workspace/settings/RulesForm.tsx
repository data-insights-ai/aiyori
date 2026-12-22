// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Checkbox,
  ChoiceGroup,
  Fact,
  FactList,
  Grid,
  Section,
  Stack,
  TextField,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { WorkspaceChange, WorkspaceSettings } from '..';
import { useWorkspaceDraft, WorkspaceSettingsSection } from './SettingsForm';

type Who = WorkspaceSettings['channelCreation'];

const mib = 1024 * 1024;

/** The form's values: the choices, and the numbers as typed. Sizes are in MB. */
interface Draft {
  channelCreation: Who;
  groupCreation: Who;
  invitations: Who;
  emojiCreation: Who;
  externalAgentCreation: Who;
  pollCreation: Who;
  pollOptions: string;
  notifyAll: string;
  edit: string;
  remove: string;
  size: string;
  files: string;
  previews: boolean;
  encrypted: boolean;
}

function draftOf(s: WorkspaceSettings): Draft {
  return {
    channelCreation: s.channelCreation,
    groupCreation: s.groupCreation,
    invitations: s.invitations,
    emojiCreation: s.emojiCreation,
    externalAgentCreation: s.externalAgentCreation,
    pollCreation: s.pollCreation,
    pollOptions: String(s.pollOptions),
    notifyAll: String(s.notifyAllMembers),
    edit: String(s.editWindowMinutes),
    remove: String(s.deleteWindowMinutes),
    size: String(Math.floor(s.maxUploadSize / mib)),
    files: String(s.maxAttachmentsPerMessage),
    previews: s.linkPreviews,
    encrypted: s.encryptedChannels,
  };
}

function changeOf(d: Draft): WorkspaceChange {
  return {
    channelCreation: d.channelCreation,
    groupCreation: d.groupCreation,
    invitations: d.invitations,
    emojiCreation: d.emojiCreation,
    externalAgentCreation: d.externalAgentCreation,
    pollCreation: d.pollCreation,
    pollOptions: Number(d.pollOptions),
    notifyAllMembers: Number(d.notifyAll),
    editWindowMinutes: Number(d.edit),
    deleteWindowMinutes: Number(d.remove),
    maxUploadSize: Number(d.size) * mib,
    maxAttachmentsPerMessage: Number(d.files),
    linkPreviews: d.previews,
    encryptedChannels: d.encrypted,
  };
}

/** The rules the server enforces: who creates channels, groups and polls,
 * invites, adds custom emoji and notifies a whole channel, a poll's most
 * options, the edit and delete windows, link previews,
 * whether members may create end-to-end encrypted channels, and the upload
 * limits within the server's bounds. */
export function RulesForm({ settings }: { settings: WorkspaceSettings }) {
  const { t } = useTranslation();
  const { draft, set: patch, section } = useWorkspaceDraft(settings, draftOf, changeOf);
  const set =
    <K extends keyof Draft>(key: K) =>
    (value: Draft[K]) => {
      patch({ [key]: value });
    };
  return (
    <WorkspaceSettingsSection
      title={t('workspace.rules.title')}
      facts={<RuleFacts settings={settings} />}
      {...section}
    >
      <RuleFields draft={draft} set={set} limits={settings.limits} />
    </WorkspaceSettingsSection>
  );
}

/** The rules as stored, in words. */
function RuleFacts({ settings }: { settings: WorkspaceSettings }) {
  const { t } = useTranslation();
  const who = (value: Who) => t(`workspace.rules.${value}`);
  // 0 means no limit, which a bare "0 minutes" would deny.
  const within = (minutes: number) =>
    minutes === 0 ? t('workspace.rules.always') : t('workspace.rules.within', { count: minutes });
  return (
    <FactList layout="stacked">
      <Fact label={t('workspace.rules.channelCreation')}>{who(settings.channelCreation)}</Fact>
      <Fact label={t('workspace.rules.groupCreation')}>{who(settings.groupCreation)}</Fact>
      <Fact label={t('workspace.rules.invitations')}>{who(settings.invitations)}</Fact>
      <Fact label={t('workspace.rules.emojiCreation')}>{who(settings.emojiCreation)}</Fact>
      <Fact label={t('workspace.rules.externalAgentCreation')}>
        {who(settings.externalAgentCreation)}
      </Fact>
      <Fact label={t('workspace.rules.pollCreation')}>{who(settings.pollCreation)}</Fact>
      <Fact label={t('workspace.rules.pollOptions')}>{settings.pollOptions}</Fact>
      <Fact label={t('workspace.rules.notifyAll')}>{settings.notifyAllMembers}</Fact>
      <Fact label={t('workspace.rules.editing')}>{within(settings.editWindowMinutes)}</Fact>
      <Fact label={t('workspace.rules.deleting')}>{within(settings.deleteWindowMinutes)}</Fact>
      <Fact label={t('workspace.rules.linkPreviews')}>
        {t(settings.linkPreviews ? 'chat.settings.yes' : 'chat.settings.no')}
      </Fact>
      <Fact label={t('workspace.rules.encryptedChannels')}>
        {t(settings.encryptedChannels ? 'chat.settings.yes' : 'chat.settings.no')}
      </Fact>
      <Fact label={t('workspace.rules.uploadSize')}>
        {Math.floor(settings.maxUploadSize / mib)}
      </Fact>
      <Fact label={t('workspace.rules.uploadFiles')}>{settings.maxAttachmentsPerMessage}</Fact>
    </FactList>
  );
}

type Setter = <K extends keyof Draft>(key: K) => (value: Draft[K]) => void;

interface FieldsProps {
  draft: Draft;
  set: Setter;
}

/** The form's fields in three groups side by side, so the rules use the
 * panel's width while each hint keeps a readable line; the upload ones are
 * bounded by the server's limits. */
function RuleFields({ draft, set, limits }: FieldsProps & { limits: WorkspaceSettings['limits'] }) {
  const { t } = useTranslation();
  return (
    <Grid min="18rem" gap={24}>
      <Section title={t('workspace.rules.who')} heading={3}>
        <WhoFields draft={draft} set={set} />
      </Section>
      <Section title={t('workspace.rules.messages')} heading={3}>
        <MessageFields draft={draft} set={set} />
      </Section>
      <Section title={t('workspace.rules.uploads')} heading={3}>
        <UploadFields draft={draft} set={set} limits={limits} />
      </Section>
    </Grid>
  );
}

function WhoFields({ draft, set }: FieldsProps) {
  const { t } = useTranslation();
  return (
    <Stack variant="form">
      <WhoChoice
        name="channel-creation"
        legend={t('workspace.rules.channelCreation')}
        value={draft.channelCreation}
        onChange={set('channelCreation')}
      />
      <WhoChoice
        name="group-creation"
        legend={t('workspace.rules.groupCreation')}
        value={draft.groupCreation}
        onChange={set('groupCreation')}
      />
      <WhoChoice
        name="invitations"
        legend={t('workspace.rules.invitations')}
        value={draft.invitations}
        onChange={set('invitations')}
      />
      <WhoChoice
        name="emoji-creation"
        legend={t('workspace.rules.emojiCreation')}
        value={draft.emojiCreation}
        onChange={set('emojiCreation')}
      />
      <WhoChoice
        name="service-account-creation"
        legend={t('workspace.rules.externalAgentCreation')}
        value={draft.externalAgentCreation}
        onChange={set('externalAgentCreation')}
      />
      <WhoChoice
        name="poll-creation"
        legend={t('workspace.rules.pollCreation')}
        value={draft.pollCreation}
        onChange={set('pollCreation')}
      />
    </Stack>
  );
}

function MessageFields({ draft, set }: FieldsProps) {
  const { t } = useTranslation();
  return (
    <Stack variant="form">
      <NumberField
        id="notify-all"
        label={t('workspace.rules.notifyAll')}
        hint={t('workspace.rules.notifyAllHint')}
        value={draft.notifyAll}
        max={100000}
        onChange={set('notifyAll')}
      />
      <NumberField
        id="edit-window"
        label={t('workspace.rules.editWindow')}
        hint={t('workspace.rules.windowHint')}
        value={draft.edit}
        max={525600}
        onChange={set('edit')}
      />
      <NumberField
        id="delete-window"
        label={t('workspace.rules.deleteWindow')}
        hint={t('workspace.rules.deleteHint')}
        value={draft.remove}
        max={525600}
        onChange={set('remove')}
      />
      <NumberField
        id="poll-options"
        label={t('workspace.rules.pollOptions')}
        hint={t('workspace.rules.pollOptionsHint')}
        value={draft.pollOptions}
        min={2}
        max={20}
        onChange={set('pollOptions')}
      />
      <Checkbox
        id="link-previews"
        label={t('workspace.rules.linkPreviews')}
        description={t('workspace.rules.linkPreviewsHint')}
        checked={draft.previews}
        onChange={(event) => {
          set('previews')(event.target.checked);
        }}
      />
      <Checkbox
        id="encrypted-channels"
        label={t('workspace.rules.encryptedChannels')}
        description={t('workspace.rules.encryptedChannelsHint')}
        checked={draft.encrypted}
        onChange={(event) => {
          set('encrypted')(event.target.checked);
        }}
      />
    </Stack>
  );
}

function UploadFields({
  draft,
  set,
  limits,
}: FieldsProps & { limits: WorkspaceSettings['limits'] }) {
  const { t } = useTranslation();
  return (
    <Stack variant="form">
      <NumberField
        id="upload-size"
        label={t('workspace.rules.uploadSize')}
        hint={t('workspace.rules.uploadSizeHint', {
          max: Math.floor(limits.maxUploadSize / mib),
        })}
        value={draft.size}
        min={1}
        max={Math.floor(limits.maxUploadSize / mib)}
        onChange={set('size')}
      />
      <NumberField
        id="upload-files"
        label={t('workspace.rules.uploadFiles')}
        hint={t('workspace.rules.uploadFilesHint', { max: limits.maxAttachmentsPerMessage })}
        value={draft.files}
        min={1}
        max={limits.maxAttachmentsPerMessage}
        onChange={set('files')}
      />
    </Stack>
  );
}

function WhoChoice({
  name,
  legend,
  value,
  onChange,
}: {
  name: string;
  legend: string;
  value: Who;
  onChange: (who: Who) => void;
}) {
  const { t } = useTranslation();
  return (
    <ChoiceGroup
      name={name}
      legend={legend}
      appearance="segments"
      value={value}
      onChange={(next) => {
        onChange(next === 'admins' ? 'admins' : 'everyone');
      }}
      options={[
        { value: 'everyone', label: t('workspace.rules.everyone') },
        { value: 'admins', label: t('workspace.rules.admins') },
      ]}
    />
  );
}

export interface NumberFieldProps {
  id: string;
  label: string;
  hint: string;
  value: string;
  min?: number;
  max: number;
  /** Takes the hint's place and marks the field invalid. */
  error?: string | undefined;
  /** False when empty means a default (the workspace's value). */
  required?: boolean;
  onChange: (value: string) => void;
}

/** A whole number typed, within min and max; the server checks again. */
export function NumberField({
  id,
  label,
  hint,
  value,
  min = 0,
  max,
  error,
  required = true,
  onChange,
}: NumberFieldProps) {
  return (
    <TextField
      id={id}
      type="number"
      inputMode="numeric"
      label={label}
      hint={error ?? hint}
      {...(error ? { hintTone: 'error' as const } : {})}
      value={value}
      min={min}
      max={max}
      step={1}
      required={required}
      onChange={(event) => {
        onChange(event.target.value);
      }}
    />
  );
}
