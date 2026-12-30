// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, TextArea, Toolbar } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type Always, AlwaysAllow, AskReason, alwaysChoices, useToolName } from '../trust';
import './aihooks.css';
import { CallInput } from './CallInput';
import {
  type AssistantConfirmation,
  type Decision,
  useAssistantConfirmations,
  useDecideConfirmation,
} from './hookQueries';
import '../assistant.css';

/** The tools that write in the person's Google account or in another
 * conversation: the person confirms what each would write, shown in full. */
const writes = new Set([
  'calendar_create_event',
  'calendar_update_event',
  'calendar_delete_event',
  'drive_create_file',
  'drive_update_file',
  'docs_edit',
  'sheets_edit',
  'slides_edit',
  'my_mail_draft',
  'my_mail_send',
  'my_mail_modify',
  'create_document_in_channel',
]);

/** The tools whose calls have words of their own; any other is named. */
const described = new Set(['react', 'read_thread', 'use_browser', 'run', 'web_fetch', ...writes]);

/**
 * The tool call an assistant's answer waits for, when it waits for the
 * caller: what it would do and the buttons that confirm or refuse it.
 * Nothing for anyone else, whose list holds no such call.
 */
export function ConfirmCall({ replyId, author }: { replyId: string; author: string }) {
  const confirmations = useAssistantConfirmations();
  const c = confirmations.data?.find((x) => x.replyId === replyId && x.state === 'pending');
  return c ? <Confirmation confirmation={c} author={author} /> : null;
}

/** A call to decide or a question to answer, under its answer or in
 * Waiting for you. */
export function Confirmation({
  confirmation: c,
  author,
}: {
  confirmation: AssistantConfirmation;
  author: string;
}) {
  return c.tool === 'ask_person' ? (
    <Answer confirmation={c} author={author} />
  ) : (
    <Decide confirmation={c} author={author} />
  );
}

/** Whether d is the decision the button for choice gives. */
function same(d: Decision | undefined, choice: Decision) {
  return d?.confirm === choice.confirm && Boolean(d.readChannel) === Boolean(choice.readChannel);
}

function Decide({ confirmation, author }: { confirmation: AssistantConfirmation; author: string }) {
  const { t } = useTranslation();
  const id = useId();
  const decide = useDecideConfirmation(confirmation);
  const { tool, input, readsChannel } = confirmation;
  const toolName = useToolName();
  const allow = alwaysChoices(confirmation.ask, toolName(tool));
  const [always, setAlways] = useState<Always | undefined>(undefined);
  const emoji = typeof input.emoji === 'string' ? input.emoji : '';
  // A command says whether it reaches the internet, as its input says.
  const key = tool === 'run' && input.internet !== true ? 'run_offline' : tool;
  const what = described.has(tool)
    ? t(`hooks.confirm.tool.${key}`, { name: author, emoji })
    : t('hooks.confirm.tool.other', { name: author, tool });
  // A script that asks to read the conversation gets a yes with reading,
  // a yes without it, or a refusal.
  const choices: { decision: Decision; label: string; secondary: boolean }[] = readsChannel
    ? [
        {
          decision: { confirm: true, readChannel: true },
          label: t('hooks.confirm.allowRead'),
          secondary: false,
        },
        { decision: { confirm: true }, label: t('hooks.confirm.withoutRead'), secondary: true },
        { decision: { confirm: false }, label: t('hooks.confirm.no'), secondary: true },
      ]
    : [
        { decision: { confirm: true }, label: t('hooks.confirm.yes'), secondary: false },
        { decision: { confirm: false }, label: t('hooks.confirm.no'), secondary: true },
      ];
  return (
    <div className="msg-answer-confirm" role="group" aria-labelledby={`${id}-what`}>
      <p id={`${id}-what`}>{what}</p>
      {readsChannel && <p>{t('hooks.confirm.readsChannel')}</p>}
      <AskReason ask={confirmation.ask} />
      {tool === 'use_browser' ? <BrowserSteps steps={input.steps} /> : null}
      {tool === 'run' ? <pre className="msg-answer-command">{text(input.command)}</pre> : null}
      {tool === 'run' && Array.isArray(input.files) && input.files.length > 0 ? (
        <p>{t('hooks.confirm.runFiles', { count: input.files.length })}</p>
      ) : null}
      {tool === 'web_fetch' ? <p className="msg-answer-url">{text(input.url)}</p> : null}
      {writes.has(tool) || !described.has(tool) ? (
        <CallInput tool={tool} input={input} plain={!writes.has(tool)} />
      ) : null}
      <AlwaysAllow id={`${id}-always`} choices={allow} onChange={setAlways} />
      <Toolbar>
        {choices.map((c) => (
          <Button
            key={c.label}
            size="sm"
            {...(c.secondary ? { variant: 'secondary' as const } : {})}
            loading={decide.isPending && same(decide.variables, c.decision)}
            disabled={decide.isPending}
            onClick={() => {
              decide.mutate(c.decision.confirm && always ? { ...c.decision, always } : c.decision);
            }}
          >
            {c.label}
          </Button>
        ))}
      </Toolbar>
      <ErrorText error={decide.error} conflict={t('hooks.confirm.gone')} />
    </div>
  );
}

/** The actions of a browser's steps that have words of their own. */
const actions = new Set([
  'navigate',
  'type',
  'select',
  'click',
  'hover',
  'press',
  'wait',
  'snapshot',
  'screenshot',
  'back',
]);

const text = (v: unknown): string => (typeof v === 'string' ? v : '');

/** A browser call's steps as the person confirms them: every URL it opens
 * and every text it types, in full. */
function BrowserSteps({ steps }: { steps: unknown }) {
  const { t } = useTranslation();
  const list = Array.isArray(steps) ? (steps as Record<string, unknown>[]) : [];
  return (
    <ol className="msg-answer-steps">
      {list.map((s, i) => {
        const action = text(s.action);
        const values = Array.isArray(s.values) ? s.values.map(text).join(', ') : '';
        const element = text(s.element) || text(s.target);
        return (
          <li key={i}>
            {actions.has(action)
              ? t(`hooks.confirm.step.${action}`, {
                  url: text(s.url),
                  text: text(s.text),
                  element,
                  values,
                  key: text(s.key),
                })
              : action}
          </li>
        );
      })}
    </ol>
  );
}

/** A question the assistant asks the caller (ask_person): its text, a
 * field for the answer, which the answer goes on with, and a way to
 * decline it. */
function Answer({ confirmation, author }: { confirmation: AssistantConfirmation; author: string }) {
  const { t } = useTranslation();
  const id = useId();
  const decide = useDecideConfirmation(confirmation);
  const [reply, setReply] = useState('');
  const asked = text(confirmation.input.question);
  return (
    <form
      className="msg-answer-confirm"
      aria-labelledby={`${id}-asks`}
      onSubmit={(event) => {
        event.preventDefault();
        if (reply.trim() !== '') decide.mutate({ confirm: true, answer: reply.trim() });
      }}
    >
      <p id={`${id}-asks`}>{t('hooks.question.asks', { name: author })}</p>
      <blockquote className="msg-answer-question">{asked}</blockquote>
      <TextArea
        id={`${id}-reply`}
        label={t('hooks.question.reply')}
        value={reply}
        rows={2}
        maxLength={4000}
        required
        onChange={(event) => {
          setReply(event.target.value);
        }}
      />
      <Toolbar>
        <Button
          size="sm"
          type="submit"
          loading={decide.isPending && decide.variables.confirm}
          disabled={decide.isPending}
        >
          {t('hooks.question.send')}
        </Button>
        <Button
          size="sm"
          variant="secondary"
          type="button"
          loading={decide.isPending && !decide.variables.confirm}
          disabled={decide.isPending}
          onClick={() => {
            decide.mutate({ confirm: false });
          }}
        >
          {t('hooks.question.decline')}
        </Button>
      </Toolbar>
      <ErrorText error={decide.error} conflict={t('hooks.confirm.gone')} />
    </form>
  );
}
