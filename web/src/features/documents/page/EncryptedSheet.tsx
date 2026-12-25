// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Loading } from '@data-insights-ai/ui';
import { type ReactNode, useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import type { Channel } from '../../chat';
import { useMe } from '../../identity';
import { slot } from '../../slots';
import { DocumentEditor } from '../editor';
import {
  draftOf,
  type OpenDocument,
  type OpenState,
  takeDraft,
  titleOf,
  useOpenDocument,
} from '../encrypted';
import type { Document, DocumentWithText } from '../queries';
import type { Shelf } from '../together';
import { Settling } from './Settling';
import { useSheet } from './useSheet';

/** A document of an end-to-end encrypted conversation: this device opens
 * its text, and says where members' devices disagree about it. */
export function EncryptedSheet({
  document: listed,
  channel,
}: {
  document: DocumentWithText;
  channel: Channel;
}) {
  const { t } = useTranslation();
  const opened = useOpenDocument(listed, true);
  const title = titleOf(opened?.state) ?? t('documents.encrypted.untitled');
  const document = { ...listed, title };
  const { frame, head, ...sheet } = useSheet(document, channel, opened?.open);
  // Where the head says whether all is saved, which the editor below knows.
  const [spot, setSpot] = useState<HTMLElement | null>(null);
  const Gate = slot('sealing')[0]?.Gate;
  if (!Gate) return null;
  return frame(
    <>
      {head(null, <span ref={setSpot} />)}
      <Gate channelId={document.channelId}>
        {opened ? (
          <Opened document={document} {...sheet} {...opened} spot={spot} />
        ) : (
          <Loading label={t('ui.loading')} />
        )}
      </Gate>
    </>,
  );
}

function Opened({
  document,
  writes,
  open,
  state,
  spot,
  ...comments
}: {
  document: Document;
  writes: boolean;
  open: OpenDocument;
  state: OpenState;
  spot: HTMLElement | null;
  comment: string | undefined;
  block: number | undefined;
  onComment: (messageId: string) => void;
}) {
  const { t } = useTranslation();
  const { shelf, round, startAgain, failed } = useDraft(open);
  const { shown } = state;
  const error = state.error ?? failed;
  const waits = !error && !shelf && shown.phase !== 'stopped';
  return (
    <>
      <ErrorText error={error ?? null} inset="surface" />
      <Settling
        open={open}
        shown={shown}
        writes={writes}
        onStartAnew={async () => {
          await open.text.startAnew();
          startAgain();
        }}
      />
      {shelf && shown.stood ? (
        <Text
          key={round}
          document={document}
          opened={{ open, state }}
          title={document.title}
          shelf={shelf}
          editable={writes && shown.phase === 'following'}
          onStartAgain={startAgain}
          {...comments}
          head={(_, standing) => spot && createPortal(standing, spot)}
        />
      ) : (
        waits && <Loading label={t('ui.loading')} />
      )}
    </>
  );
}

/** The editor, started from the text as this device has it now. */
function Text({
  document,
  ...editor
}: Omit<Parameters<typeof DocumentEditor>[0], 'document' | 'opened'> & {
  document: Document;
  opened: { open: OpenDocument; state: OpenState };
}): ReactNode {
  const held = editor.opened.state.shown.stood?.held;
  const [start] = useState(() => ({
    version: held?.version ?? 0,
    content: held?.text.doc.toJSON() as Record<string, unknown>,
  }));
  return <DocumentEditor document={{ ...document, ...start }} {...editor} />;
}

/** This device's unsent edits of the document, and the document opened
 * with them. */
function useDraft(open: OpenDocument) {
  const me = useMe().data?.id;
  const [taken, setTaken] = useState<{ of: OpenDocument; by: string; shelf: Shelf }>();
  const [round, setRound] = useState(0);
  const [failed, setFailed] = useState<{ of: OpenDocument; by: string; error: Error }>();
  useEffect(() => {
    if (me === undefined) return;
    const until = new AbortController();
    takeDraft(open, me, until.signal)
      .then(async (shelf) => {
        await open.start(draftOf(shelf));
        if (!until.signal.aborted) setTaken({ of: open, by: me, shelf });
      })
      .catch((e: unknown) => {
        const error = e instanceof Error ? e : new Error(String(e));
        if (!until.signal.aborted) setFailed({ of: open, by: me, error });
      });
    return () => {
      until.abort();
    };
  }, [open, me]);
  // Never one person's for the next.
  const shelf = taken?.of === open && taken.by === me ? taken.shelf : undefined;
  return {
    shelf,
    round,
    /** This device's store of drafts did not answer. */
    failed: failed?.of === open && failed.by === me ? failed.error : undefined,
    startAgain: () => {
      shelf?.clear();
      setRound((n) => n + 1);
    },
  };
}
