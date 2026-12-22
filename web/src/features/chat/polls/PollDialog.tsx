// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup, Checkbox, TextArea } from '@data-insights-ai/ui';
import { type SyntheticEvent, useEffect, useId, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog } from '../../../ui/page/dialogs';
import { useTimeZone } from '../../people';
import { usePostMessage, useSealing } from '..';
import { OptionsField } from './OptionsField';
import { longestQuestion, newPoll, type PollDraft, type Problems, problemsOf } from './pollDraft';
import { TimeChoice } from './TimeChoice';
import './polls.css';

const fresh = (): PollDraft => ({
  question: '',
  options: [
    { key: 'a', text: '' },
    { key: 'b', text: '' },
  ],
  multiple: false,
  votes: 'changeable',
  ballot: 'open',
  closes: { on: false, day: '', time: '' },
  remind: { on: false, day: '', time: '' },
  recordsDecision: true,
});

type Set = (change: Partial<PollDraft>) => void;

/** Focuses the element with the id it was handed once the dialog
 * rendered: a field that a change adds, or the first with a problem. */
function useFocusAfter() {
  const next = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (next.current === undefined) return;
    document.getElementById(next.current)?.focus();
    next.current = undefined;
  });
  return (id: string) => {
    next.current = id;
  };
}

/**
 * The dialog that starts a poll (docs/explanation/documents-and-polls.md, "Where people start one"): the
 * question, 2 to `most` options, one or several choices, the votes' and
 * the ballot's mode, when it closes and reminds, and whether closing
 * records a decision; posted with postMessage in the composer's place.
 * Problems show on their field once the person posts, and the first one
 * takes the focus. In a portal: the composer is a form, and a form inside
 * a form submits the outer one.
 */
export function PollDialog({
  channelId,
  thread,
  most,
  onClose,
  onDone,
}: {
  channelId: string;
  /** The thread the composer replies in, and whether the reply shows in
   * the channel too ("Also send to the channel"). */
  thread: { rootId: string; alsoInChannel: boolean } | undefined;
  most: number;
  onClose: () => void;
  onDone: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const zone = useTimeZone();
  const post = usePostMessage(channelId);
  // In an end-to-end encrypted channel the poll is sealed (docs/explanation/documents-and-polls.md,
  // "Polls, sealed"): no anonymous ballot yet, and neither a reminder nor
  // a recorded decision, which need the server to read the poll.
  const sealed = useSealing(channelId) === 'sealed';
  const [draft, setDraft] = useState(fresh);
  const [tried, setTried] = useState(false);
  const focus = useFocusAfter();
  const problems = tried ? problemsOf(draft, zone, new Date()) : {};
  const set: Set = (change) => {
    setDraft((d) => ({ ...d, ...change }));
  };
  const submit = () => {
    setTried(true);
    const first = Object.keys(problemsOf(draft, zone, new Date()))[0];
    if (first !== undefined) {
      // The field is there already; its problem shows with this render.
      document.getElementById(fieldOf(id, first))?.focus();
      return;
    }
    post.mutate(
      {
        markdown: draft.question.trim(),
        poll: newPoll(draft, zone),
        ...(thread && { threadRootId: thread.rootId, alsoInChannel: thread.alsoInChannel }),
      },
      { onSuccess: onDone },
    );
  };
  return createPortal(
    // The submit stays here: React hands it on through the portal to the
    // composer's form otherwise.
    <div
      onSubmit={(e: SyntheticEvent) => {
        e.stopPropagation();
      }}
    >
      <FormDialog
        title={t('chat.pollDialog.title')}
        submitLabel={t('chat.pollDialog.post')}
        pending={post.isPending}
        onSubmit={submit}
        onClose={onClose}
      >
        <Question id={id} value={draft.question} problem={problems.question} set={set} />
        <OptionsField
          idPrefix={id}
          options={draft.options}
          most={most}
          problems={problems}
          onChange={(options) => {
            set({ options });
          }}
          focus={focus}
        />
        <Modes draft={draft} set={set} name={id} sealed={sealed} />
        <Times draft={draft} set={set} id={id} problems={problems} sealed={sealed} />
        <ErrorText error={post.error} forbidden={t('chat.pollDialog.forbidden')} />
      </FormDialog>
    </div>,
    document.body,
  );
}

/** The question, the message's text. Not the browser's check of a
 * required field: the dialog marks its own problems on the field, in the
 * reader's language. */
function Question({
  id,
  value,
  problem,
  set,
}: {
  id: string;
  value: string;
  problem: string | undefined;
  set: Set;
}) {
  const { t } = useTranslation();
  return (
    <TextArea
      id={`${id}-question`}
      label={t('chat.pollDialog.question')}
      value={value}
      maxLength={longestQuestion}
      rows={2}
      aria-required
      {...(problem ? { hint: t(`chat.pollDialog.${problem}`), hintTone: 'error' as const } : {})}
      onChange={(e) => {
        set({ question: e.target.value });
      }}
    />
  );
}

/** The element a problem's field focuses: an option's field, the time of
 * a closing or a reminder, or the question. */
function fieldOf(id: string, problem: string): string {
  if (problem === 'closes' || problem === 'remind') return `${id}-${problem}-time`;
  return `${id}-${problem}`;
}

const hour = 60 * 60_000;

/** When the poll closes and reminds, which start a day and half a day
 * ahead, and whether closing records a decision; a sealed poll only
 * closes. */
function Times({
  draft,
  set,
  id,
  problems,
  sealed,
}: {
  draft: PollDraft;
  set: Set;
  id: string;
  problems: Problems;
  sealed: boolean;
}) {
  const { t } = useTranslation();
  const zone = useTimeZone();
  const [opened] = useState(() => Date.now());
  return (
    <>
      <TimeChoice
        id={`${id}-closes`}
        label={t('chat.pollDialog.closes')}
        description={t('chat.pollDialog.closesHint')}
        value={draft.closes}
        zone={zone}
        start={new Date(opened + 24 * hour)}
        problem={problems.closes}
        onChange={(closes) => {
          set({ closes });
        }}
      />
      {!sealed && (
        <>
          <TimeChoice
            id={`${id}-remind`}
            label={t('chat.pollDialog.remind')}
            description={t('chat.pollDialog.remindHint')}
            value={draft.remind}
            zone={zone}
            start={new Date(opened + 12 * hour)}
            problem={problems.remind}
            onChange={(remind) => {
              set({ remind });
            }}
          />
          <Checkbox
            id={`${id}-decision`}
            label={t('chat.pollDialog.decision')}
            description={t('chat.pollDialog.decisionHint')}
            checked={draft.recordsDecision}
            onChange={(e) => {
              set({ recordsDecision: e.target.checked });
            }}
          />
        </>
      )}
    </>
  );
}

/** One or several choices, the votes' and the ballot's modes. A sealed
 * poll's anonymous ballot is coming, after an outside review of its
 * design: shown, and not chosen yet. */
function Modes({
  draft,
  set,
  name,
  sealed,
}: {
  draft: PollDraft;
  set: Set;
  name: string;
  sealed: boolean;
}) {
  const { t } = useTranslation();
  const described = (value: string, key: string) => ({
    value,
    label: t(`chat.pollDialog.${key}`),
    description: t(`chat.pollDialog.${key}Hint`),
  });
  const anonymous = sealed
    ? {
        ...described('anonymous', 'anonymous'),
        description: t('chat.pollDialog.anonymousComing'),
        disabled: true,
      }
    : described('anonymous', 'anonymous');
  return (
    <>
      <ChoiceGroup
        legend={t('chat.pollDialog.choice')}
        name={`${name}-multiple`}
        appearance="segments"
        options={[
          { value: 'one', label: t('chat.pollDialog.one') },
          { value: 'several', label: t('chat.pollDialog.several') },
        ]}
        value={draft.multiple ? 'several' : 'one'}
        onChange={(v: string) => {
          set({ multiple: v === 'several' });
        }}
      />
      <ChoiceGroup
        legend={t('chat.pollDialog.votes')}
        name={`${name}-votes`}
        options={[described('changeable', 'changeable'), described('final', 'final')]}
        value={draft.votes}
        onChange={(v: string) => {
          set({ votes: v === 'final' ? 'final' : 'changeable' });
        }}
      />
      <ChoiceGroup
        legend={t('chat.pollDialog.ballot')}
        name={`${name}-ballot`}
        options={[described('open', 'open'), anonymous]}
        value={draft.ballot}
        onChange={(v: string) => {
          set({ ballot: v === 'anonymous' ? 'anonymous' : 'open' });
        }}
      />
    </>
  );
}
