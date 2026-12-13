// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useMutation, useQueryClient } from '@tanstack/react-query';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { plainOnly } from '../../chat';
import { useNames } from '../../people/directory';
import type { ComposerContext } from '../../slots';
import { useCommandAnswer, useDismissCommandAnswer } from '..';

type Request = components['schemas']['DraftRevisionRequest'];
type Problem = components['schemas']['CommandProblem'];

/** What the person asks of a revision: a preset, with a language to
 * translate into, or their own instruction, and the assistant; with the
 * context calendar, the instruction asks the person's calendar. */
export type Ask = Pick<Request, 'preset' | 'language' | 'instruction' | 'assistantId' | 'context'>;

/** Where a revision is: none, streaming, put into the field (with Undo),
 * or why it was not. */
type Shown =
  | { kind: 'idle' }
  | { kind: 'writing'; answerId: string; assistantId: string; draft: string }
  | { kind: 'done'; assistantId: string }
  | { kind: 'problem'; text: string };

/** Asks for a revision of the draft; the server reads it, so only of a
 * channel known to be plain. */
async function askRevision(client: QueryClient, context: ComposerContext, ask: Ask) {
  const { channelId, threadRootId, text } = context;
  await plainOnly(client, channelId);
  const { data, error, response } = await api.POST('/channels/{channelId}/draft-revisions', {
    params: { path: { channelId } },
    body: { draft: text, ...ask, ...(threadRootId === undefined ? {} : { threadRootId }) },
  });
  if (error) fail(error, response);
  return { result: data, draft: text };
}

/**
 * A revision of the composer's draft by the person's assistant
 * (`reviseDraft`): it streams as a private command answer, which only
 * they read, and once done replaces the draft as one step they can undo,
 * if the draft did not change meanwhile; its answer is dismissed at once,
 * so the server keeps no revision longer than needed.
 */
export function useDraftRevision(context: ComposerContext) {
  const { t } = useTranslation();
  const names = useNames();
  const latest = useRef(context);
  useLayoutEffect(() => {
    latest.current = context;
  });
  const [shown, setShown] = useState<Shown>({ kind: 'idle' });
  const dismissal = useDismissCommandAnswer();
  const client = useQueryClient();
  const problemText = (problem: Problem | undefined, assistantId: string | undefined) =>
    problem === 'noAssistant'
      ? t('assistants.draftHelp.noAssistant')
      : t(`chat.answer.problem.${problem ?? 'failed'}`, { name: names(assistantId ?? '') });
  const start = useMutation({
    mutationFn: (ask: Ask) => askRevision(client, latest.current, ask),
    onSuccess: ({ result, draft }) => {
      if (result.answerId === undefined || result.assistantId === undefined)
        setShown({ kind: 'problem', text: problemText(result.problem, result.assistantId) });
      else
        setShown({
          kind: 'writing',
          answerId: result.answerId,
          assistantId: result.assistantId,
          draft,
        });
    },
  });
  const writing = shown.kind === 'writing' ? shown : undefined;
  const answer = useCommandAnswer(writing?.answerId).data;
  // The answer that ended and was handled, so a refetch handles it once.
  const settled = useRef<string>(undefined);
  useEffect(() => {
    if (!writing || answer === undefined || answer?.state === 'writing') return;
    if (settled.current === writing.answerId) return;
    settled.current = writing.answerId;
    let next: Shown;
    if (answer === null) next = { kind: 'problem', text: t('assistants.draftHelp.gone') };
    else if (answer.state === 'failed')
      next = { kind: 'problem', text: problemText(answer.problem, writing.assistantId) };
    else if (latest.current.text !== writing.draft)
      next = { kind: 'problem', text: t('assistants.draftHelp.changed') };
    else {
      latest.current.revise(answer.markdown);
      next = { kind: 'done', assistantId: writing.assistantId };
    }
    // Deleted at once: the server keeps no revision longer than needed.
    dismissal.mutate(writing.answerId, {
      onSettled: () => {
        setShown(next);
      },
    });
    // Only the answer's end matters; the rest is read through latest.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [answer, writing?.answerId]);
  return {
    shown,
    name: names('assistantId' in shown ? shown.assistantId : ''),
    busy: start.isPending || writing !== undefined,
    error: start.error,
    start: (ask: Ask) => {
      setShown({ kind: 'idle' });
      start.mutate(ask);
    },
    /** Stops a revision that streams: its answer is deleted, its run ends. */
    stop: () => {
      if (writing) dismissal.mutate(writing.answerId);
      setShown({ kind: 'idle' });
    },
    forget: () => {
      setShown({ kind: 'idle' });
    },
    /** Says under the text why nothing is revised. */
    tell: (text: string) => {
      setShown({ kind: 'problem', text });
    },
  };
}
