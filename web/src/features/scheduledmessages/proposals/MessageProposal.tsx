// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, TextArea } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import './proposals.css';
import type { components } from '../../../api/schema.gen';
import { ErrorText } from '../../../ui/ErrorText';
import { ToolNotice } from '../../../ui/page/toolNotice';
import { usePlaceName } from '../../chat';
import { Markdown, MarkdownTargets } from '../../chat/markdown';
import { type Proposal, useAcceptProposal, useRejectProposal } from '../../notify';
import { useNames, usePersonLookup } from '../../people/directory';

type MessageProposal = components['schemas']['MessageProposal'];

/**
 * A message one of the person's agents proposes, in Waiting for you: a
 * private preview only they see, which they send as the agent, edit
 * first, or discard. Nothing is posted before they send it.
 */
export function MessageProposalItem({ proposal }: { proposal: Proposal }) {
  const { t } = useTranslation();
  const p = proposal.details as unknown as MessageProposal;
  const name = useNames();
  const placeName = usePlaceName();
  const send = useAcceptProposal();
  const discard = useRejectProposal();
  const [editing, setEditing] = useState<string>();
  const names = { account: name(p.accountId), place: placeName(p.channelId, p.threadRootId) };
  const busy = send.isPending || discard.isPending;
  const title = t('schedule.proposals.title', names);
  return (
    <ToolNotice
      title={title}
      actions={
        <>
          <Button
            variant="secondary"
            loading={send.isPending}
            disabled={busy || editing?.trim() === ''}
            onClick={() => {
              send.mutate({
                id: p.id,
                ...(editing === undefined || editing === p.markdown
                  ? {}
                  : { edits: { markdown: editing } }),
              });
            }}
          >
            {t('schedule.proposals.send')}
          </Button>
          {editing === undefined ? (
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() => {
                setEditing(p.markdown);
              }}
            >
              {t('schedule.proposals.edit')}
            </Button>
          ) : (
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() => {
                setEditing(undefined);
              }}
            >
              {t('schedule.proposals.undoEdit')}
            </Button>
          )}
          <Button
            variant="ghost"
            loading={discard.isPending}
            disabled={busy}
            onClick={() => {
              discard.mutate(p.id);
            }}
          >
            {t('schedule.proposals.discard')}
          </Button>
        </>
      }
    >
      <ProposalText proposal={p} editing={editing} onEdit={setEditing} />
      <ProposalNotes proposal={p} text={editing ?? p.markdown} names={names} />
      <ErrorText error={send.error ?? discard.error} />
    </ToolNotice>
  );
}

/** Under the text: where its links lead and whom it mentions, and who
 * wrote it and who sees it. */
function ProposalNotes({
  proposal: p,
  text,
  names,
}: {
  proposal: MessageProposal;
  text: string;
  names: { account: string; place: string };
}) {
  const { t } = useTranslation();
  const personOf = usePersonLookup();
  return (
    <>
      {/* A link's text may say anything: what is sent with one click
          names where each link really leads and whom it mentions. */}
      <div className="proposal-targets">
        <MarkdownTargets text={text} label={t('schedule.proposals.targets')} />
      </div>
      {/* An outside agent's text was written where Aiyori enforces
          nothing (ADR 0040): the card says so before it is sent. */}
      {personOf(p.accountId)?.runtime === 'external' && (
        <p className="proposal-note">{t('schedule.proposals.outside', names)}</p>
      )}
      <p className="proposal-note">{t('schedule.proposals.privately', names)}</p>
    </>
  );
}

/** The proposed text as it will show, or the field to change it. */
function ProposalText({
  proposal: p,
  editing,
  onEdit,
}: {
  proposal: MessageProposal;
  editing: string | undefined;
  onEdit: (text: string) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  if (editing === undefined)
    return (
      <div className="proposal-text" tabIndex={0} aria-label={t('schedule.proposals.text')}>
        <Markdown id={`proposal-${p.id}`} text={p.markdown} />
      </div>
    );
  return (
    <TextArea
      id={id}
      label={t('schedule.proposals.text')}
      value={editing}
      rows={4}
      maxLength={40000}
      required
      onChange={(event) => {
        onEdit(event.target.value);
      }}
    />
  );
}
