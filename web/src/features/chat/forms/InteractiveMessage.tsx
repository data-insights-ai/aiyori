// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type FieldValues, type Interaction, useAnswerInteraction } from './interactionQueries';
import { Part } from './InteractiveParts';
import type { Message } from '..';
import '../chat.css';
import './interactive.css';
import { useNames } from '../../people/directory';

/** A message's buttons and form (A2UI, Aiyori's catalog): a form landmark
 * named after its sender, fields with their labels, the sender's buttons
 * as buttons, and a status line that a screen reader hears when an answer
 * comes in, the caller's own or another's (realtime refetches it). */
export function InteractiveMessage({
  message,
  interaction,
  author,
}: {
  message: Message;
  interaction: Interaction;
  author: string;
}) {
  const { t } = useTranslation();
  const idPrefix = useId();
  const form = useRef<HTMLFormElement>(null);
  const [values, setValues] = useState<FieldValues>(interaction.myAnswer?.values ?? {});
  const answer = useAnswerInteraction(message);
  const byId = new Map(interaction.ui.components.map((c) => [c.id, c]));
  const frame = {
    byId,
    idPrefix,
    values: interaction.myAnswer?.values ?? values,
    setValue: (name: string, value: FieldValues[string]) => {
      setValues((v) => ({ ...v, [name]: value }));
    },
    answerable: interaction.canAnswer && !answer.isPending,
    busy: answer.isPending,
    onAction: (action: string) => {
      if (form.current?.reportValidity() === false) return;
      answer.mutate({ action, values });
    },
    tableCaption: t('chat.form.table', { name: author }),
  };
  return (
    <form
      ref={form}
      className="msg-form"
      aria-label={t('chat.form.label', { name: author })}
      onSubmit={(e) => {
        e.preventDefault();
      }}
    >
      <Part id="root" frame={frame} />
      <FormStatus interaction={interaction} pending={answer.isPending} />
      <ErrorText
        error={answer.error}
        invalid={t('chat.form.invalid')}
        conflict={t('chat.form.conflict')}
        forbidden={t('chat.form.forbidden')}
      />
    </form>
  );
}

/** Says where the form stands: who answered last, the caller's own
 * answer, closed, or that the caller may not answer. */
function FormStatus({ interaction, pending }: { interaction: Interaction; pending: boolean }) {
  const { t } = useTranslation();
  const names = useNames();
  const labelOf = (action: string) =>
    interaction.ui.components.find((c) => c.component === 'Button' && c.action === action)?.label ??
    action;
  const lines: string[] = [];
  if (pending) lines.push(t('chat.form.sending'));
  if (interaction.myAnswer)
    lines.push(t('chat.form.mine', { action: labelOf(interaction.myAnswer.action) }));
  else if (interaction.lastAnswer)
    lines.push(
      t('chat.form.last', {
        name: names(interaction.lastAnswer.userId),
        action: labelOf(interaction.lastAnswer.action),
      }),
    );
  if (interaction.answerCount > 1)
    lines.push(t('chat.form.count', { count: interaction.answerCount }));
  if (interaction.closedAt !== undefined) lines.push(t('chat.form.closed'));
  else if (!interaction.canAnswer && !interaction.myAnswer)
    lines.push(t(interaction.people.length > 0 ? 'chat.form.notYou' : 'chat.form.readOnly'));
  return (
    <p className="msg-form-status" role="status">
      {lines.join(' ')}
    </p>
  );
}
