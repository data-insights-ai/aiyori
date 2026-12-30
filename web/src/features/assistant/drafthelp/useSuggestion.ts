// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useMutation, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { plainOnly } from '../../chat';
import { useNames } from '../../people/directory';
import { useCommandAnswer, useDismissCommandAnswer } from '..';

type Request = components['schemas']['DraftRevisionRequest'];
type Problem = components['schemas']['CommandProblem'];

/** What the person asks of their agent: a preset, with a language to
 * translate into, or their own instruction, and what it reads besides the
 * text. */
export type Ask = Pick<Request, 'preset' | 'language' | 'instruction' | 'context'>;

/** The text the person writes, and where. */
export interface Writing {
  channelId: string;
  threadRootId: string | undefined;
  text: string;
}

/** Asks for a suggestion; the server reads the text, so only of a channel
 * known to be plain, and only while it is `wanted`: a request waits while
 * the browser is offline, and the person may stop it meanwhile. */
async function askSuggestion(
  client: QueryClient,
  at: Writing,
  asked: Ask & { agentId: string },
  wanted: () => boolean,
) {
  const { channelId, threadRootId, text } = at;
  if (wanted()) await plainOnly(client, channelId);
  if (!wanted()) return undefined;
  const { data, error, response } = await api.POST('/channels/{channelId}/draft-revisions', {
    params: { path: { channelId } },
    body: { draft: text, ...asked, ...(threadRootId === undefined ? {} : { threadRootId }) },
  });
  if (error) fail(error, response);
  return data;
}

/**
 * The agent's suggestion for the text (`reviseDraft`): it streams as a
 * private command answer, which only the person reads. Each request works
 * on the last suggestion, the first on the text itself, which stays as it
 * is until the person takes a suggestion. An answer is dismissed as soon
 * as it is read, or as its reader goes, so the server keeps none longer
 * than needed.
 */
export function useSuggestion(at: Writing) {
  const { t } = useTranslation();
  const names = useNames();
  const client = useQueryClient();
  const { mutate: dismiss } = useDismissCommandAnswer();
  const [suggestion, setSuggestion] = useState<string>();
  const [run, setRun] = useState<{ answerId: string; agentId: string }>();
  const [problem, setProblem] = useState<string>();
  // The request that still counts: stopping, asking anew or leaving ends it.
  const current = useRef<object>(undefined);
  const say = (why: Problem | undefined, agentId = '') => {
    setProblem(
      why === 'noAgent'
        ? t('agents.draftHelp.noAgent')
        : t(`chat.answer.problem.${why ?? 'failed'}`, { name: names(agentId) }),
    );
  };
  const start = useMutation({
    mutationFn: async (p: { mine: object; at: Writing; asked: Ask & { agentId: string } }) =>
      askSuggestion(client, p.at, p.asked, () => current.current === p.mine),
    onSuccess: (result, { mine }) => {
      if (!result) return;
      const { answerId, agentId } = result;
      if (current.current !== mine) {
        if (answerId !== undefined) dismiss(answerId);
      } else if (answerId === undefined || agentId === undefined) say(result.problem, agentId);
      else setRun({ answerId, agentId });
    },
  });
  const answer = useCommandAnswer(run?.answerId).data;
  if (run && answer !== undefined && answer?.state !== 'writing') {
    // It ended: what it brought is kept here, and the run is over.
    setRun(undefined);
    if (answer === null) setProblem(t('agents.draftHelp.gone'));
    else if (answer.state === 'failed') say(answer.problem, run.agentId);
    else setSuggestion(answer.markdown);
  }
  // However a run is over (ended, stopped, asked anew, its reader gone),
  // its answer goes from the server.
  useEffect(() => {
    if (!run) return;
    return () => {
      dismiss(run.answerId);
    };
  }, [run, dismiss]);
  useEffect(
    () => () => {
      current.current = undefined;
    },
    [],
  );
  const busy = start.isPending || run !== undefined;
  return {
    /** The last suggestion, while one is written its text so far. */
    text: (run && answer?.markdown) || suggestion,
    /** Whether there is a whole suggestion to take or to go on from. */
    ready: suggestion !== undefined && !busy,
    busy,
    problem,
    error: start.error,
    ask: (ask: Ask, agentId: string) => {
      setProblem(undefined);
      const mine = {};
      current.current = mine;
      start.mutate({
        mine,
        at: { ...at, text: suggestion ?? at.text },
        asked: { ...ask, agentId },
      });
    },
    /** Stops the one being written; the one before it stays. */
    stop: () => {
      current.current = undefined;
      setRun(undefined);
      start.reset();
    },
    /** Goes back to the person's own text. */
    drop: () => {
      setSuggestion(undefined);
      setProblem(undefined);
    },
  };
}
