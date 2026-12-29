// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, StatusPill } from '@data-insights-ai/ui';
import { Download, Eye, ShieldExclamationPoint } from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import type { components } from '../../../api/schema.gen';
import { fetchContent, formatSize, isPdf, PdfViewer } from '../../files';
import { type Opened, type SealedFile, openFile } from '../crypto';
import { useEncryptionStatus, useOpened } from '..';
import { AnonymousSealedPoll, SealedPoll } from '../polls';
import './encryption.css';

type Message = components['schemas']['Message'];

/** A message of an end-to-end encrypted channel as this device opened it
 * (ADR 0006): its text and files, marked when the sender's device was not
 * trusted, the message is not where its sender put it or not from whom the
 * server names, and when the sender's key was not compared. A message the
 * server lists without ciphertext there is no message of a member: it
 * shows as such, with nothing of what the server says it holds. */
export function SealedBody({ message, mine }: { message: Message; mine: boolean }) {
  const { t } = useTranslation();
  if (message.ciphertext === undefined)
    return <p className="msg-deleted">{t('encryption.message.notEncrypted')}</p>;
  return <OpenedBody message={message} mine={mine} />;
}

function OpenedBody({ message, mine }: { message: Message; mine: boolean }) {
  const { t } = useTranslation();
  const opened = useOpened(message);
  const o = opened.data;
  if (o?.state !== 'open') {
    const why =
      o?.state === 'beforeJoined'
        ? 'encryption.message.beforeJoined'
        : o === undefined && opened.isPending
          ? 'encryption.message.opening'
          : 'encryption.message.notYet';
    return <p className="msg-deleted">{t(why)}</p>;
  }
  // Only files the server lists with the message: the others are not there.
  const files = o.payload.files.filter((f) =>
    message.attachments.some((a) => a.id === f.attachmentId),
  );
  return (
    <div className="sealed-body">
      <p className="sealed-text">{o.payload.text}</p>
      {/* A poll where both say so: the server keeps its ballots, the
          sealed message its options. */}
      {o.payload.poll && message.sealedPoll && (
        <PollOfMessage
          trusted={isTrusted(o, message.authorId)}
          message={message}
          sealed={message.sealedPoll}
          question={o.payload.text}
          content={o.payload.poll}
        />
      )}
      {files.length > 0 && (
        <ul className="att-list" aria-label={t('attachments.files')}>
          {files.map((f) => (
            <li key={f.attachmentId}>
              <SealedDownload file={f} />
              {/* While the workspace scans uploads, a reader learns that
                  ciphertext was not checked (scan encrypted). */}
              {message.attachments.some(
                (a) => a.id === f.attachmentId && a.scan === 'encrypted',
              ) && <p className="hint">{t('attachments.scan.encrypted')}</p>}
            </li>
          ))}
        </ul>
      )}
      <Marks opened={o} authorId={message.authorId} mine={mine} />
    </div>
  );
}

/** An anonymous poll where either side says so: a vote goes under its
 * voter's name only where the sealed message and the server both say it is
 * an open one. */
function PollOfMessage({
  trusted,
  ...poll
}: Parameters<typeof SealedPoll>[0] & { trusted: boolean }) {
  const anonymous = poll.content.anonymous !== undefined || poll.sealed.ballot === 'anonymous';
  return anonymous ? <AnonymousSealedPoll trusted={trusted} {...poll} /> : <SealedPoll {...poll} />;
}

type OpenMessage = Extract<Opened, { state: 'open' }>;

/** Whether a message is where a verified device of its listed author put
 * it. */
const isTrusted = ({ sender, misplaced }: OpenMessage, authorId: string) =>
  sender.verified && misplaced !== true && sender.userId === authorId;

/** Whether the reader can rely on who sent a message. */
function Marks({
  opened,
  authorId,
  mine,
}: {
  opened: OpenMessage;
  authorId: string;
  mine: boolean;
}) {
  const { t } = useTranslation();
  const people = useEncryptionStatus().data?.people;
  if (!isTrusted(opened, authorId))
    return (
      <StatusPill tone="warn">
        <ShieldExclamationPoint aria-hidden />
        {t('encryption.message.unverified')}
      </StatusPill>
    );
  const compared = people?.find((p) => p.userId === opened.sender.userId)?.verified === true;
  if (mine || compared) return null;
  return <StatusPill tone="neutral">{t('encryption.message.notCompared')}</StatusPill>;
}

/** The blob URL of the file saved last: a click only starts its download,
 * which a browser may read from the URL later (Firefox and Safari do), so
 * it stays until the next save or until the message leaves the page. */
function useSavedUrl() {
  const url = useRef<string | undefined>(undefined);
  const revoke = () => {
    if (url.current) URL.revokeObjectURL(url.current);
    url.current = undefined;
  };
  useEffect(() => revoke, []);
  return (blob: Blob) => {
    revoke();
    url.current = URL.createObjectURL(blob);
    return url.current;
  };
}

/** Downloads a file and decrypts it in the page with the message's key; a
 * PDF opens in the viewer as well, from the bytes decrypted here. */
function SealedDownload({ file }: { file: SealedFile }) {
  const { t, i18n } = useTranslation();
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const saved = useSavedUrl();
  const save = async () => {
    setBusy(true);
    setFailed(false);
    try {
      const plain = await openFile(await fetchContent(file.attachmentId), file.key);
      // Bytes to save, whatever type the sender named: a blob of this
      // origin that a browser showed as HTML would run as the app.
      const a = document.createElement('a');
      a.href = saved(new Blob([new Uint8Array(plain)], { type: 'application/octet-stream' }));
      a.download = file.name;
      a.click();
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  return (
    <span className="sealed-file">
      <Button variant="secondary" size="sm" loading={busy} onClick={() => void save()}>
        <Download aria-hidden />
        {t('encryption.message.download', {
          name: file.name,
          size: formatSize(file.size, t, regional(i18n.language)),
        })}
      </Button>
      {isPdf(file.type) && <SealedPdf file={file} />}
      {failed && (
        <span role="alert" className="hint">
          {t('encryption.message.downloadFailed')}
        </span>
      )}
    </span>
  );
}

/** Opens an encrypted PDF in the viewer. Its type is the one its sender's
 * device named; pdf.js refuses what is no PDF, and the viewer says so. */
function SealedPdf({ file }: { file: SealedFile }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const { attachmentId, key } = file;
  const load = useCallback(
    async (signal: AbortSignal) => openFile(await fetchContent(attachmentId, signal), key),
    [attachmentId, key],
  );
  return (
    <>
      <Button
        variant="secondary"
        size="sm"
        aria-haspopup="dialog"
        onClick={() => {
          setOpen(true);
        }}
      >
        <Eye aria-hidden />
        {t('attachments.pdf.view', { name: file.name })}
      </Button>
      <PdfViewer
        open={open}
        name={file.name}
        load={load}
        onClose={() => {
          setOpen(false);
        }}
      />
    </>
  );
}
