// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Loading,
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  TextLink,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { ErrorText } from '../../../ui/ErrorText';
import { placeLink, usePlaceName } from '../../chat';
import { type Proposal, useAcceptProposal, useProposal, useRejectProposal } from '../../notify';
import { type DataSetColumn, useDataSet } from '../queries';
import { useAudienceText } from '../settings/useAudienceText';
import { RowsTable } from '../view/shapes';

type Details = components['schemas']['DataSetWriteProposal'];

/** The first write of a workflow into a data set, in Waiting for you: what
 * it writes, where and who sees it, accepted or rejected in place. */
export function WriteItem({ proposal }: { proposal: Proposal }) {
  const { t } = useTranslation();
  const details = proposal.details as unknown as Details;
  const placeName = usePlaceName();
  const sees = useAudienceText();
  const dataSet = useDataSet(details.dataSetId).data;
  const accept = useAcceptProposal();
  const reject = useRejectProposal();
  const channelId = proposal.channelId ?? dataSet?.channelId;
  const title = t('dataSets.waiting.title', { name: details.name });
  return (
    <section aria-label={title}>
      <Notice tone="neutral">
        <NoticeText>
          <NoticeTitle>{title}</NoticeTitle>
          <NoticeBody>
            {t('dataSets.waiting.body')}
            {channelId && (
              <>
                {' · '}
                <TextLink render={<Link {...placeLink(channelId)} />}>
                  {placeName(channelId)}
                </TextLink>
              </>
            )}
            {dataSet && <> {sees(dataSet)}</>}
          </NoticeBody>
        </NoticeText>
        <NoticeAction>
          <Button
            size="sm"
            loading={accept.isPending}
            onClick={() => {
              accept.mutate({ id: proposal.id });
            }}
          >
            {t('dataSets.waiting.accept')}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            loading={reject.isPending}
            onClick={() => {
              reject.mutate(proposal.id);
            }}
          >
            {t('dataSets.waiting.reject')}
          </Button>
        </NoticeAction>
      </Notice>
      <ProposedRows id={proposal.id} details={details} />
      <ErrorText error={accept.error ?? reject.error} />
    </section>
  );
}

/** The rows a person lets in by accepting: the first of them, and all of
 * them on request, since every one is written. */
function ProposedRows({ id, details }: { id: string; details: Details }) {
  const { t } = useTranslation();
  const [all, setAll] = useState(false);
  const rest = details.rowCount > details.rows.length;
  if (all) return <AllRows id={id} />;
  return (
    <>
      <Cells details={details} />
      {rest && (
        <Button
          size="sm"
          variant="secondary"
          onClick={() => {
            setAll(true);
          }}
        >
          {t('dataSets.waiting.all', { count: details.rowCount })}
        </Button>
      )}
    </>
  );
}

function AllRows({ id }: { id: string }) {
  const { t } = useTranslation();
  const whole = useProposal(id);
  if (whole.isPending) return <Loading label={t('ui.loading')} />;
  if (!whole.data) return <ErrorText error={whole.error} />;
  return <Cells details={whole.data.details as unknown as Details} />;
}

function Cells({ details }: { details: Details }) {
  const names = [...new Set(details.rows.flatMap((r) => Object.keys(r)))];
  const columns = names.map((name): DataSetColumn => ({
    name,
    type: details.rows.some((r) => typeof r[name] === 'number') ? 'number' : 'text',
  }));
  const rows = details.rows.map((cells, i) => ({ id: String(i), cells, writtenAt: '' }));
  return <RowsTable name={details.name} columns={columns} rows={rows} />;
}
