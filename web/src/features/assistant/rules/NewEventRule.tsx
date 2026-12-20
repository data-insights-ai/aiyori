// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select, TextArea, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useMembers } from '../../chat';
import { FormDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { type EventRuleKind, type EventRuleRequest, useCreateEventRule } from './eventRuleQueries';
import { usePersonLookup } from '../../people/directory';

const kinds: EventRuleKind[] = ['message', 'file', 'member', 'question', 'actionItem'];

/** A rule as typed in the form. */
interface Draft {
  name: string;
  kind: EventRuleKind;
  assistantId: string;
  words: string;
  pattern: string;
  senderId: string;
  instruction: string;
  afterHours: string;
}

const emptyDraft: Draft = {
  name: '',
  kind: 'message',
  assistantId: '',
  words: '',
  pattern: '',
  senderId: '',
  instruction: '',
  afterHours: '24',
};

/** The props of the fields that edit a part of the draft. */
interface FieldProps {
  id: string;
  draft: Draft;
  set: (change: Partial<Draft>) => void;
}

/** The draft as typed and a change to some of its fields. */
function useDraft() {
  const [draft, setDraft] = useState<Draft>(emptyDraft);
  const change = (part: Partial<Draft>) => {
    setDraft((d) => ({ ...d, ...part }));
  };
  return { draft, set: change };
}

const followUp = (kind: EventRuleKind) => kind === 'question' || kind === 'actionItem';

/** The request of a draft: words split at commas, only the fields its
 * kind takes. */
function requestOf(draft: Draft, channelId: string): EventRuleRequest {
  const words = draft.words
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
  const message = draft.kind === 'message';
  return {
    channelId,
    assistantId: draft.assistantId,
    name: draft.name,
    kind: draft.kind,
    ...(message && words.length > 0 ? { words } : {}),
    ...(message && draft.pattern.trim() ? { pattern: draft.pattern.trim() } : {}),
    ...((message || draft.kind === 'file') && draft.senderId ? { senderId: draft.senderId } : {}),
    ...(followUp(draft.kind)
      ? { afterMinutes: Math.round(Number(draft.afterHours) * 60) }
      : { instruction: draft.instruction }),
  };
}

/** The channel's members of a kind, by name. */
function useMemberOptions(channelId: string, assistants: boolean) {
  const lookup = usePersonLookup();
  return (useMembers(channelId).data ?? []).flatMap((m) => {
    const e = lookup(m.userId);
    if (!e || e.disabled || (e.kind === 'agent' && e.runtime === 'hosted') !== assistants)
      return [];
    return [{ id: e.id, name: e.displayName }];
  });
}

/** Adds a rule in a side dialog: what fires it, the assistant among the
 * channel's members and what it does, or how long a follow-up waits. */
export function NewEventRule({ channelId, onClose }: { channelId: string; onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateEventRule(channelId);
  const assistants = useMemberOptions(channelId, true);
  const { draft, set } = useDraft();
  return (
    <FormDialog
      eyebrow={t('eventRules.eyebrow')}
      title={t('eventRules.add')}
      lede={t('eventRules.intro')}
      submitLabel={t('eventRules.add')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        create.mutate(requestOf(draft, channelId), { onSuccess: onClose });
      }}
    >
      <TextField
        id={`${id}-name`}
        label={t('eventRules.name')}
        value={draft.name}
        maxLength={80}
        required
        onChange={(event) => {
          set({ name: event.target.value });
        }}
      />
      <Select
        id={`${id}-kind`}
        label={t('eventRules.kindLabel')}
        hint={t(`eventRules.explain.${draft.kind}`)}
        value={draft.kind}
        onChange={(event) => {
          set({ kind: event.target.value as EventRuleKind });
        }}
      >
        {kinds.map((k) => (
          <option key={k} value={k}>
            {t(`eventRules.kind.${k}`)}
          </option>
        ))}
      </Select>
      <Select
        id={`${id}-assistant`}
        label={t('eventRules.assistant')}
        hint={t('eventRules.assistantHint')}
        value={draft.assistantId}
        required
        onChange={(event) => {
          set({ assistantId: event.target.value });
        }}
      >
        <option value="">{t('eventRules.chooseAssistant')}</option>
        {assistants.map((a) => (
          <option key={a.id} value={a.id}>
            {a.name}
          </option>
        ))}
      </Select>
      <KindFields id={id} channelId={channelId} draft={draft} set={set} />
      <ErrorText
        error={create.error}
        invalid={t('eventRules.invalid')}
        conflict={t('eventRules.conflict')}
      />
    </FormDialog>
  );
}

/** The fields the kind takes: what a message must hold and who wrote it,
 * the instruction, or how long a follow-up waits. */
function KindFields({ id, channelId, draft, set }: FieldProps & { channelId: string }) {
  const { t } = useTranslation();
  const people = useMemberOptions(channelId, false);
  if (followUp(draft.kind))
    return (
      <TextField
        id={`${id}-after`}
        label={t('eventRules.afterHours')}
        hint={t('eventRules.afterHoursHint')}
        type="number"
        inputMode="decimal"
        min={0.25}
        max={720}
        step={0.25}
        value={draft.afterHours}
        required
        onChange={(event) => {
          set({ afterHours: event.target.value });
        }}
      />
    );
  return (
    <>
      {draft.kind === 'message' && <MessageFields id={id} draft={draft} set={set} />}
      {draft.kind !== 'member' && (
        <Select
          id={`${id}-sender`}
          label={t('eventRules.sender')}
          value={draft.senderId}
          onChange={(event) => {
            set({ senderId: event.target.value });
          }}
        >
          <option value="">{t('eventRules.anySender')}</option>
          {people.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </Select>
      )}
      <TextArea
        id={`${id}-instruction`}
        label={t('eventRules.instruction')}
        hint={t('eventRules.instructionHint')}
        value={draft.instruction}
        maxLength={2000}
        required
        onChange={(event) => {
          set({ instruction: event.target.value });
        }}
      />
    </>
  );
}

/** What a message must hold: words or a pattern. */
function MessageFields({ id, draft, set }: FieldProps) {
  const { t } = useTranslation();
  return (
    <>
      <TextField
        id={`${id}-words`}
        label={t('eventRules.words')}
        hint={t('eventRules.wordsHint')}
        value={draft.words}
        onChange={(event) => {
          set({ words: event.target.value });
        }}
      />
      <TextField
        id={`${id}-pattern`}
        label={t('eventRules.pattern')}
        hint={t('eventRules.patternHint')}
        value={draft.pattern}
        maxLength={200}
        onChange={(event) => {
          set({ pattern: event.target.value });
        }}
      />
    </>
  );
}
