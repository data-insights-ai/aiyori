// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter, Select, Stack, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useMembers } from '../../chat';
import { ErrorText } from '../../../ui/ErrorText';
import {
  type MeetingFeed,
  type MeetingTool,
  useMeetingApps,
  useImportMeeting,
  useStartMeetingSignIn,
  useUpdateMeetingFeed,
} from '../meetingQueries';
import { usePeople } from '../../people/directory';

/** A meeting ID as the contract takes it. */
const meetingIdInput = { maxLength: 64, pattern: '[A-Za-z0-9+/=_\\-]+' };

/** The settings a person enters: the assistant that summarizes, if any,
 * and the one meeting the feed is limited to, if any. */
function settingsOf(assistant: string, meeting: string) {
  return {
    ...(assistant === '' ? {} : { assistantId: assistant }),
    ...(meeting.trim() === '' ? {} : { meetingId: meeting.trim() }),
  };
}

/**
 * Connects the channel to a meeting tool (the browser then signs in at the
 * tool) or, given feed, changes a feed's settings.
 */
export function MeetingFeedDialog({
  channelId,
  feed,
  onClose,
}: {
  channelId: string;
  feed?: MeetingFeed;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const apps = useMeetingApps().data ?? [];
  const start = useStartMeetingSignIn();
  const update = useUpdateMeetingFeed(channelId);
  const [tool, setTool] = useState<MeetingTool>(feed?.tool ?? 'zoom');
  const [assistant, setAssistant] = useState(feed?.assistantId ?? '');
  const [meeting, setMeeting] = useState(feed?.meetingId ?? '');
  const pending = start.isPending || update.isPending;
  return (
    <Dialog
      open
      title={t(feed ? 'meetings.tool.editTitle' : 'meetings.tool.connectTitle')}
      closeLabel={t('integrations.cancel')}
      placement="side"
      size="sm"
      onClose={onClose}
      onSubmit={(event) => {
        event.preventDefault();
        const settings = settingsOf(assistant, meeting);
        if (feed) update.mutate({ feedId: feed.id, settings }, { onSuccess: onClose });
        else start.mutate({ channelId, tool, ...settings });
      }}
    >
      <Stack variant="form">
        {!feed && (
          <ToolField
            id={`${id}-tool`}
            tools={apps.map((a) => a.tool)}
            value={tool}
            onChange={setTool}
          />
        )}
        <AssistantField
          id={`${id}-assistant`}
          channelId={channelId}
          value={assistant}
          onChange={setAssistant}
        />
        <TextField
          id={`${id}-meeting`}
          label={t('meetings.tool.meetingId')}
          hint={t('meetings.tool.meetingIdHint')}
          value={meeting}
          {...meetingIdInput}
          onChange={(event) => {
            setMeeting(event.target.value);
          }}
        />
        <ErrorText
          error={start.error ?? update.error}
          invalid={t('meetings.tool.invalid')}
          forbidden={t('meetings.tool.notYours')}
        />
      </Stack>
      <DialogFooter>
        <Actions
          label={t(feed ? 'meetings.tool.save' : 'meetings.tool.connect')}
          pending={pending}
          disabled={!feed && apps.length === 0}
          onClose={onClose}
        />
      </DialogFooter>
    </Dialog>
  );
}

/** The meeting tools an admin has set up. */
function ToolField({
  id,
  tools,
  value,
  onChange,
}: {
  id: string;
  tools: MeetingTool[];
  value: MeetingTool;
  onChange: (tool: MeetingTool) => void;
}) {
  const { t } = useTranslation();
  return (
    <Select
      id={id}
      label={t('meetings.tool.tool')}
      {...(tools.length === 0 ? { hint: t('meetings.tool.noTool') } : {})}
      value={value}
      required
      onChange={(event) => {
        onChange(event.target.value as MeetingTool);
      }}
    >
      {tools.map((tool) => (
        <option key={tool} value={tool}>
          {t(`meetings.tool.tools.${tool}`)}
        </option>
      ))}
    </Select>
  );
}

/** The channel's assistants, one of which summarizes each transcript. */
function AssistantField({
  channelId,
  ...select
}: {
  channelId: string;
  id: string;
  value: string;
  onChange: (id: string) => void;
}) {
  const { t } = useTranslation();
  const person = usePeople();
  const members = useMembers(channelId).data ?? [];
  const options = [
    { id: '', displayName: t('meetings.tool.noAssistant') },
    ...members
      .map((m) => person(m.userId))
      .filter((p) => p.kind === 'agent' && p.runtime === 'hosted'),
  ];
  return (
    <Select
      id={select.id}
      label={t('meetings.tool.assistant')}
      hint={t('meetings.tool.assistantHint')}
      value={select.value}
      onChange={(event) => {
        select.onChange(event.target.value);
      }}
    >
      {options.map((a) => (
        <option key={a.id} value={a.id}>
          {a.displayName}
        </option>
      ))}
    </Select>
  );
}

/** Brings the transcript of one past meeting into the channel. */
export function ImportMeetingDialog({ feedId, onClose }: { feedId: string; onClose: () => void }) {
  const { t } = useTranslation();
  const importMeeting = useImportMeeting(feedId);
  const [meeting, setMeeting] = useState('');
  return (
    <Dialog
      open
      title={t('meetings.tool.importTitle')}
      closeLabel={t('integrations.cancel')}
      placement="side"
      size="sm"
      onClose={onClose}
      onSubmit={(event) => {
        event.preventDefault();
        importMeeting.mutate(meeting.trim(), { onSuccess: onClose });
      }}
    >
      <Stack variant="form">
        <TextField
          id={`${feedId}-import`}
          label={t('meetings.tool.meetingId')}
          hint={t('meetings.tool.importHint')}
          value={meeting}
          {...meetingIdInput}
          required
          onChange={(event) => {
            setMeeting(event.target.value);
          }}
        />
        <ErrorText error={importMeeting.error} invalid={t('meetings.tool.invalid')} />
      </Stack>
      <DialogFooter>
        <Actions
          label={t('meetings.tool.import')}
          pending={importMeeting.isPending}
          onClose={onClose}
        />
      </DialogFooter>
    </Dialog>
  );
}

/** Cancels or submits a meeting feed's dialog, in its DialogFooter. */
function Actions({
  label,
  pending,
  disabled = false,
  onClose,
}: {
  label: string;
  pending: boolean;
  disabled?: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <Button variant="secondary" onClick={onClose}>
        {t('integrations.cancel')}
      </Button>
      <Button type="submit" loading={pending} disabled={disabled}>
        {label}
      </Button>
    </>
  );
}
