// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, TextArea } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import './proposals.css';
import { ErrorText } from '../../../ui/ErrorText';
import { ToolNotice } from '../../../ui/page/toolNotice';
import { usePlaceName } from '../../chat';
import { Markdown, MarkdownTargets } from '../../chat/markdown';
import { useNames, usePersonLookup } from '../../people/directory';
import {
  type MessageProposal,
  useDiscardProposal,
  useMessageProposals,
  useSendProposal,
} from './queries';

// How many proposals show at once, so they leave the page room; the next
// shows when one is decided.
const shown = 3;

/**
 * The messages the person's own service accounts (their AI tools)
 * propose: a private preview only they see, at the top of every page,
 * which they send as the account, edit first, or discard. Nothing is
 * posted before they send it.
 */
export function ProposalNotices() {
  const { t } = useTranslation();
  const proposals = useMessageProposals().data ?? [];
  if (proposals.length === 0) return null;
  const more = proposals.length - shown;
  return (
    <>
      {proposals.slice(0, shown).map((p) => (
        <ProposalNotice key={p.id} proposal={p} />
      ))}
      {more > 0 && <p role="status">{t('schedule.proposals.more', { count: more })}</p>}
    </>
  );
}

function ProposalNotice({ proposal: p }: { proposal: MessageProposal }) {
  const { t } = useTranslation();
  const name = useNames();
  const personOf = usePersonLookup();
  const placeName = usePlaceName();
  const send = useSendProposal();
  const discard = useDiscardProposal();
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
                ...(editing === undefined || editing === p.markdown ? {} : { markdown: editing }),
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
      {/* A link's text may say anything: what is sent with one click
          names where each link really leads and whom it mentions. */}
      <div className="proposal-targets">
        <MarkdownTargets text={editing ?? p.markdown} label={t('schedule.proposals.targets')} />
      </div>
      {/* An outside agent's text was written where Aiyori enforces
          nothing (ADR 0040): the card says so before it is sent. */}
      {personOf(p.accountId)?.runtime === 'external' && (
        <p className="proposal-note">{t('schedule.proposals.outside', names)}</p>
      )}
      <p className="proposal-note">{t('schedule.proposals.privately', names)}</p>
      <ErrorText error={send.error ?? discard.error} />
    </ToolNotice>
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
