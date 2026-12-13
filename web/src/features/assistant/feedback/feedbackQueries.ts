// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { useIsGuest } from '../../identity';
import { assistantKeys } from '..';

type AnswerRating = components['schemas']['AnswerRating'];
export type RatingReason = components['schemas']['AnswerRatingReason'];
export type AssistantVersion = components['schemas']['AssistantVersion'];
export type EvaluationSet = components['schemas']['EvaluationSet'];
export type Evaluation = components['schemas']['Evaluation'];
export type EvaluationRequest = components['schemas']['EvaluationRequest'];
type EvaluationSetRequest = components['schemas']['EvaluationSetRequest'];

export const ratingReasons: RatingReason[] = [
  'wrong',
  'incomplete',
  'unclear',
  'offTopic',
  'other',
];

/** The most answers one request names (the contract's maxItems). */
const maxAnswers = 200;

/** A query waiting for its answer's rating. */
interface Waiter {
  resolve: (r: AnswerRating | null) => void;
  reject: (e: unknown) => void;
}
type Waiting = Map<string, Waiter[]>;
let waiting: Waiting = new Map();

/** Asks for the ratings of every answer that asked in this tick at once,
 * 200 to a request, so a page of answers costs one request, not one each. */
function askWaiting() {
  const asked = waiting;
  waiting = new Map();
  const ids = [...asked.keys()];
  for (let i = 0; i < ids.length; i += maxAnswers)
    void askChunk(ids.slice(i, i + maxAnswers), asked);
}

async function askChunk(ids: string[], asked: Waiting) {
  const each = (settle: (w: Waiter, id: string) => void) => {
    for (const id of ids) for (const w of asked.get(id) ?? []) settle(w, id);
  };
  try {
    const { data, error, response } = await api.GET('/answer-ratings', {
      params: { query: { answerId: ids } },
    });
    if (error) fail(error, response);
    const found = new Map(data.items.map((r) => [r.answerId, r]));
    each((w, id) => {
      w.resolve(found.get(id) ?? null);
    });
  } catch (e) {
    each((w) => {
      w.reject(e);
    });
  }
}

function ratingOf(answerId: string): Promise<AnswerRating | null> {
  return new Promise((resolve, reject) => {
    if (waiting.size === 0) setTimeout(askWaiting, 0);
    waiting.set(answerId, [...(waiting.get(answerId) ?? []), { resolve, reject }]);
  });
}

/** The caller's rating of an answer on screen, null for none; the answers
 * shown together are asked for in one request. answer.rated makes it
 * stale. */
export function useMyRating(answerId: string) {
  const guest = useIsGuest();
  return useQuery({
    queryKey: assistantKeys.rating(answerId),
    enabled: !guest,
    queryFn: () => ratingOf(answerId),
  });
}

/** Rates an answer, or takes the rating back (null). */
export function useRateAnswer(answerId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (rating: { helpful: boolean; reason?: RatingReason } | null) => {
      const params = { path: { answerId } };
      if (rating === null) {
        const { error, response } = await api.DELETE('/answers/{answerId}/rating', { params });
        if (error) fail(error, response);
        return;
      }
      const { error, response } = await api.PUT('/answers/{answerId}/rating', {
        params,
        body: rating,
      });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assistantKeys.rating(answerId) }),
  });
}

/** An assistant's versions, newest first, with their results; older
 * pages on demand. */
export function useAssistantVersions(assistantId: string) {
  return useInfiniteQuery({
    queryKey: assistantKeys.versions(assistantId),
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const query = pageParam === undefined ? {} : { cursor: pageParam };
      const { data, error, response } = await api.GET('/assistants/{assistantId}/versions', {
        params: { path: { assistantId }, query },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
    select: (data) => ({ ...data, versions: data.pages.flatMap((p) => p.items) }),
  });
}

export function useEvaluationSets(assistantId: string) {
  return useQuery({
    queryKey: assistantKeys.evaluationSets(assistantId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistants/{assistantId}/evaluation-sets', {
        params: { path: { assistantId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Saves a set: a new one without setId, else that one; null deletes it. */
export function useSaveEvaluationSet(assistantId: string, setId?: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: EvaluationSetRequest | null) => {
      if (setId === undefined) {
        if (body === null) return;
        const { error, response } = await api.POST('/assistants/{assistantId}/evaluation-sets', {
          params: { path: { assistantId } },
          body,
        });
        if (error) fail(error, response);
        return;
      }
      const params = { path: { assistantId, setId } };
      const { error, response } =
        body === null
          ? await api.DELETE('/assistants/{assistantId}/evaluation-sets/{setId}', { params })
          : await api.PUT('/assistants/{assistantId}/evaluation-sets/{setId}', { params, body });
      if (error) fail(error, response);
    },
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: assistantKeys.evaluationSets(assistantId) }),
  });
}

export function useEvaluations(assistantId: string) {
  return useQuery({
    queryKey: assistantKeys.evaluations(assistantId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistants/{assistantId}/evaluations', {
        params: { path: { assistantId }, query: { limit: 50 } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** One evaluation with its answers; evaluation.updated makes it stale. */
export function useEvaluation(assistantId: string, evaluationId: string) {
  return useQuery({
    queryKey: [...assistantKeys.evaluations(assistantId), evaluationId],
    queryFn: async () => {
      const { data, error, response } = await api.GET(
        '/assistants/{assistantId}/evaluations/{evaluationId}',
        { params: { path: { assistantId, evaluationId } } },
      );
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Starts an evaluation (a body) or deletes one (its id). */
export function useEvaluationAction(assistantId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (action: EvaluationRequest | string) => {
      if (typeof action === 'string') {
        const { error, response } = await api.DELETE(
          '/assistants/{assistantId}/evaluations/{evaluationId}',
          { params: { path: { assistantId, evaluationId: action } } },
        );
        if (error) fail(error, response);
        return;
      }
      const { error, response } = await api.POST('/assistants/{assistantId}/evaluations', {
        params: { path: { assistantId } },
        body: action,
      });
      if (error) fail(error, response);
    },
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: assistantKeys.evaluations(assistantId) }),
  });
}
