// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ConversationTopics } from '../../realtime/useTopic';
import { ErrorText } from '../../ui/ErrorText';
import { ListStates } from '../../ui/lists/listStates';
import { FormDialog } from '../../ui/page/dialogs';
import { useTitle } from '../chat';
import { useMe } from '../identity';
import type { LiveBlockParams, LiveBlockSettings } from '../slots';
import { Hit } from './Hit';
import { type SearchProblem, useWorkspaceSearch } from './queries';
import { isQueryParams, longestQuestion, mostHits, type QueryParams } from './queryParams';

/** The live block `query`: the messages that answer a question in a
 * document, among those the reader may read. */
export function QueryBlock({ params }: { params: LiveBlockParams }) {
  return isQueryParams(params) ? <Answers params={params} /> : null;
}

/** Why a search found by words alone, as the reader can act on it; the
 * rest are refusals of their own AI provider or its limits. */
const why: Partial<Record<SearchProblem, 'off' | 'busy' | 'failed'>> = {
  off: 'off',
  rateLimited: 'busy',
  unavailable: 'failed',
  timedOut: 'failed',
  failed: 'failed',
};

function Answers({ params: { q, limit } }: { params: QueryParams }) {
  const { t } = useTranslation();
  const me = useMe().data?.id ?? '';
  const title = useTitle();
  const search = useWorkspaceSearch(q, limit);
  const items = search.data?.items ?? [];
  const channels = new Map(search.data?.channels.map((c) => [c.id, c]));
  return (
    <>
      <p className="hint">{q}</p>
      <ListStates pending={search.isPending} error={<ErrorText error={search.error} />} />
      {search.isSuccess && items.length === 0 && <p>{t('search.none')}</p>}
      {search.data?.problem && (
        <p className="hint">{t(`search.live.byWords.${why[search.data.problem] ?? 'refused'}`)}</p>
      )}
      {items.length > 0 && (
        <ol className="search-hits">
          {items.map((r) => {
            const channel = channels.get(r.message.channelId);
            return <Hit key={r.message.id} result={r} place={channel && title(channel, me)} />;
          })}
        </ol>
      )}
      <ConversationTopics ids={items.map((r) => r.message.channelId)} />
      <Button
        variant="ghost"
        size="sm"
        loading={search.isFetching}
        onClick={() => {
          void search.refetch();
        }}
      >
        {t('search.live.again')}
      </Button>
    </>
  );
}

const usualHits = 10;

/** Asks for the question a block answers. */
export function QuerySettings({ params, onDone, onClose }: LiveBlockSettings) {
  const { t } = useTranslation();
  const id = useId();
  const before = params && isQueryParams(params) ? params : undefined;
  const [q, setQ] = useState(before?.q ?? '');
  const [limit, setLimit] = useState(String(before?.limit ?? usualHits));
  const next = { q: q.trim(), limit: Number(limit) };
  return (
    <FormDialog
      title={t('search.live.title')}
      submitLabel={t('search.live.show')}
      pending={false}
      canSubmit={isQueryParams(next)}
      onSubmit={() => {
        onDone(next);
      }}
      onClose={onClose}
    >
      <TextField
        id={`${id}-q`}
        label={t('search.live.question')}
        hint={t('search.live.hint')}
        value={q}
        required
        maxLength={longestQuestion}
        onChange={(event) => {
          setQ(event.target.value);
        }}
      />
      <TextField
        type="number"
        id={`${id}-limit`}
        label={t('search.live.limit')}
        value={limit}
        min={1}
        max={mostHits}
        onChange={(event) => {
          setLimit(event.target.value);
        }}
      />
    </FormDialog>
  );
}
