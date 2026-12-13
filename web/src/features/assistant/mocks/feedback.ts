// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockAnswer } from './answers';
import { mockAssistant, mockVersions } from './assistants';
import { me, state as chat } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import type { RealtimeEvent } from '../../../realtime/contract';
import { problem } from '../../../mocks/problem';

type Rating = components['schemas']['AnswerRating'];
type EvaluationSet = components['schemas']['EvaluationSet'];
type Evaluation = components['schemas']['Evaluation'];
type Side = components['schemas']['EvaluationSide'];

// Ratings of answers and evaluations of assistants in memory. The caller
// rates the answers in chat's mock; an evaluation answers at once with
// the mock model's text, as the work role would, and tells the caller.
const state = {
  ratings: new Map<string, Rating>(),
  sets: [] as EvaluationSet[],
  evaluations: [] as Evaluation[],
  next: 1,
};

const costPerAnswer = 0.0021;
const releaseHelper = '0193a5d0-0000-7000-8000-0000000000e1';

const newId = () => `0193a5d0-0000-7000-a000-${String(state.next++).padStart(12, '0')}`;
const now = () => new Date().toISOString();

/** Starts over with one set of questions for the release helper. */
export function resetFeedbackMock() {
  state.ratings.clear();
  state.evaluations = [];
  state.next = 1;
  state.sets = [
    {
      id: newId(),
      assistantId: releaseHelper,
      name: 'Release questions',
      questions: ['How do I roll back a release?', 'Which checks run before a deploy?'],
      createdAt: '2026-11-20T09:00:00Z',
      updatedAt: '2026-11-20T09:00:00Z',
    },
  ];
}
resetFeedbackMock();

// A refusal as the handlers answer it: its body and its status.
const failure = (status: 404 | 409 | 422 | 429) => ({ body: problem(status), init: { status } });

const notFound = failure(404);

const told = (event: RealtimeEvent) => {
  mockRealtime.emit(`user:${me()}`, event);
};

/** The rater hears which answer; whoever manages the assistant (here the
 * same person) only that its results changed. */
const rated = (answerId: string, assistantId: string) => {
  told({ type: 'answer.rated', answerId, ownerId: assistantId });
  told({ type: 'assistant_results.updated', assistantId });
};

/** A page of the contract's size: 50 unless the caller asks, at most 200. */
const pageOf = (limit: string | null) => Math.min(Number(limit ?? 50) || 50, 200);

/** The assistant's answers in chat count for its current version. */
function results(assistantId: string) {
  const answers = chat.messages.filter((m) => m.authorId === assistantId && m.answer !== undefined);
  const ratings = [...state.ratings.values()].filter((r) => r.assistantId === assistantId);
  const current = mockAssistant(assistantId)?.version;
  return mockVersions(assistantId).map((v) => {
    const mine = ratings.filter((r) => r.version === v.version);
    const reason = (name: string) => mine.filter((r) => r.reason === name).length;
    const counted = v.version === current ? answers : [];
    return {
      ...v,
      current: v.version === current,
      answers: counted.length,
      failed: counted.filter((m) => m.answer?.state === 'failed').length,
      costUsd: counted.length * costPerAnswer,
      helpful: mine.filter((r) => r.helpful).length,
      unhelpful: mine.filter((r) => !r.helpful).length,
      reasons: {
        wrong: reason('wrong'),
        incomplete: reason('incomplete'),
        unclear: reason('unclear'),
        offTopic: reason('offTopic'),
        other: reason('other'),
      },
    };
  });
}

/** Both sides answer every question at once. */
function answered(e: Evaluation): Evaluation {
  const answers = e.questions.flatMap((_, question) =>
    [0, 1].map((side) => ({
      question,
      side,
      markdown: mockAnswer,
      state: 'done' as const,
      inputTokens: 420,
      outputTokens: 80,
      costUsd: costPerAnswer,
    })),
  );
  const sides = e.sides.map((s) => ({ ...s, costUsd: costPerAnswer * e.questions.length }));
  return { ...e, answers, sides, state: 'done', finishedAt: now() };
}

function sideOf(
  assistantId: string,
  choice: components['schemas']['EvaluationSideRequest'],
): Side | undefined {
  if (choice.candidate) return { ...choice.candidate, costUsd: 0 };
  const saved = mockVersions(assistantId).find((v) => v.version === choice.version);
  return (
    saved && {
      version: saved.version,
      provider: saved.provider,
      model: saved.model,
      instructions: saved.instructions,
      costUsd: 0,
    }
  );
}

const setRequest = (body: { name: string; questions: string[] }) => {
  const questions = body.questions.map((q) => q.trim()).filter(Boolean);
  const name = body.name.trim();
  return name === '' || questions.length === 0 || questions.length > 20
    ? undefined
    : { name, questions };
};

export const feedbackHandlers = [
  http.put('/answers/{answerId}/rating', async ({ params, request, response }) => {
    const body = await request.json();
    const m = chat.messages.find((x) => x.id === params.answerId);
    if (m?.answer?.state !== 'done') return response('default').json(notFound.body, notFound.init);
    if (body.helpful && body.reason) {
      const invalid = failure(422);
      return response('default').json(invalid.body, invalid.init);
    }
    const rating = {
      answerId: m.id,
      assistantId: m.authorId,
      helpful: body.helpful,
      ...(body.reason ? { reason: body.reason } : {}),
      ...(mockAssistant(m.authorId) ? { version: mockAssistant(m.authorId)?.version ?? 1 } : {}),
      ratedAt: now(),
    };
    state.ratings.set(m.id, rating);
    rated(m.id, m.authorId);
    return response(200).json(rating);
  }),
  http.delete('/answers/{answerId}/rating', ({ params, response }) => {
    const rating = state.ratings.get(params.answerId);
    if (!rating) return response('default').json(notFound.body, notFound.init);
    state.ratings.delete(params.answerId);
    rated(params.answerId, rating.assistantId);
    return response(204).empty();
  }),
  http.get('/answer-ratings', ({ query, response }) => {
    const ids = new Set(query.getAll('answerId'));
    return response(200).json({
      items: [...state.ratings.values()].filter((r) => ids.has(r.answerId)),
    });
  }),
  http.get('/assistants/{assistantId}/versions', ({ params, query, response }) => {
    if (!mockAssistant(params.assistantId))
      return response('default').json(notFound.body, notFound.init);
    const cursor = query.get('cursor');
    const all = results(params.assistantId).filter(
      (v) => cursor === null || v.version < Number(cursor),
    );
    const items = all.slice(0, pageOf(query.get('limit')));
    const last = items.at(-1);
    return response(200).json({
      items,
      ...(all.length > items.length && last ? { nextCursor: String(last.version) } : {}),
    });
  }),
  http.get('/assistants/{assistantId}/evaluation-sets', ({ params, response }) =>
    response(200).json({
      items: state.sets
        .filter((s) => s.assistantId === params.assistantId)
        .sort((a, b) => a.name.localeCompare(b.name)),
    }),
  ),
  http.post('/assistants/{assistantId}/evaluation-sets', async ({ params, request, response }) => {
    const fields = setRequest(await request.json());
    if (!fields) {
      const invalid = failure(422);
      return response('default').json(invalid.body, invalid.init);
    }
    const set = {
      id: newId(),
      assistantId: params.assistantId,
      ...fields,
      createdAt: now(),
      updatedAt: now(),
    };
    state.sets.push(set);
    told({
      type: 'evaluation_set.updated',
      setId: set.id,
      ownerId: params.assistantId,
    });
    return response(201).json(set);
  }),
  http.put(
    '/assistants/{assistantId}/evaluation-sets/{setId}',
    async ({ params, request, response }) => {
      const fields = setRequest(await request.json());
      const set = state.sets.find(
        (s) => s.id === params.setId && s.assistantId === params.assistantId,
      );
      if (!set) return response('default').json(notFound.body, notFound.init);
      if (!fields) {
        const invalid = failure(422);
        return response('default').json(invalid.body, invalid.init);
      }
      Object.assign(set, fields, { updatedAt: now() });
      told({
        type: 'evaluation_set.updated',
        setId: set.id,
        ownerId: params.assistantId,
      });
      return response(200).json(set);
    },
  ),
  http.delete('/assistants/{assistantId}/evaluation-sets/{setId}', ({ params, response }) => {
    const before = state.sets.length;
    state.sets = state.sets.filter((s) => s.id !== params.setId);
    if (state.sets.length === before) return response('default').json(notFound.body, notFound.init);
    told({
      type: 'evaluation_set.updated',
      setId: params.setId,
      ownerId: params.assistantId,
    });
    return response(204).empty();
  }),
  ...evaluationHandlers(),
];

function evaluationHandlers() {
  return [
    http.get('/assistants/{assistantId}/evaluations', ({ params, response }) =>
      response(200).json({
        items: state.evaluations
          .filter((e) => e.assistantId === params.assistantId)
          .map((e) => ({ ...e, answers: [], sides: e.sides.map((s) => ({ ...s, costUsd: 0 })) })),
      }),
    ),
    http.post('/assistants/{assistantId}/evaluations', async ({ params, request, response }) => {
      const body = await request.json();
      const set = state.sets.find(
        (s) => s.id === body.setId && s.assistantId === params.assistantId,
      );
      const sides = body.sides.map((choice) => sideOf(params.assistantId, choice));
      // AI_EVALUATIONS_PER_PERSON_PER_HOUR, 3 unless configured.
      const hourAgo = Date.now() - 3_600_000;
      if (state.evaluations.filter((e) => Date.parse(e.createdAt) > hourAgo).length >= 3) {
        const limited = failure(429);
        return response('default').json(limited.body, limited.init);
      }
      if (!set || sides.length !== 2 || sides.some((s) => s === undefined)) {
        const invalid = failure(422);
        return response('default').json(invalid.body, invalid.init);
      }
      const started: Evaluation = {
        id: newId(),
        assistantId: params.assistantId,
        setId: set.id,
        setName: set.name,
        questions: [...set.questions],
        sides: sides.filter((s) => s !== undefined),
        state: 'running',
        createdAt: now(),
        answers: [],
      };
      state.evaluations.unshift(answered(started));
      told({
        type: 'evaluation.updated',
        evaluationId: started.id,
        ownerId: params.assistantId,
      });
      return response(202).json(started);
    }),
    http.get('/assistants/{assistantId}/evaluations/{evaluationId}', ({ params, response }) => {
      const found = state.evaluations.find(
        (e) => e.id === params.evaluationId && e.assistantId === params.assistantId,
      );
      return found
        ? response(200).json(found)
        : response('default').json(notFound.body, notFound.init);
    }),
    http.delete('/assistants/{assistantId}/evaluations/{evaluationId}', ({ params, response }) => {
      const found = state.evaluations.find((e) => e.id === params.evaluationId);
      if (!found) return response('default').json(notFound.body, notFound.init);
      if (found.state === 'running') {
        const conflict = failure(409);
        return response('default').json(conflict.body, conflict.init);
      }
      state.evaluations = state.evaluations.filter((e) => e !== found);
      told({
        type: 'evaluation.updated',
        evaluationId: found.id,
        ownerId: params.assistantId,
      });
      return response(204).empty();
    }),
  ];
}
