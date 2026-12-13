// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Checkbox,
  ChoiceGroup,
  Dialog,
  DialogFooter,
  TextArea,
  TextLink,
} from '@data-insights-ai/ui';
import { Reply } from 'lucide-react';
import { useId, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { type Message, useChannel } from '../../chat';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { senderOf } from './mailQuote';
import {
  type MyMail,
  type ReplyDraft,
  useCreateReplyDraft,
  useHasReplyDrafts,
  useMyMails,
  useMyMailText,
} from './myMailQueries';
import { answerMailIds, replyRecipients, replyText } from './replyDraft';

/** The longest reply the API takes. */
const maxReply = 20000;

/**
 * Under an assistant's finished answer to the reader that links one of
 * their own mails: "Reply in Gmail" puts its text, which they edit first,
 * into their Gmail as a draft of a reply to that mail, which they open
 * and send there. The recipients are the mail's own, shown before; the
 * text never adds one. Only the person the answer is for sees it, once
 * they granted Aiyori reply drafts.
 */
export function ReplyInGmail({ message }: { message: Message }) {
  const { t } = useTranslation();
  const me = useMe().data;
  const drafts = useHasReplyDrafts();
  const encrypted = useChannel(message.channelId).data?.encrypted ?? true;
  const [open, setOpen] = useState(false);
  const answer = message.answer;
  const mails = answerMailIds(message.markdown);
  if (!answer || answer.state !== 'done' || answer.forId !== me?.id || !drafts || encrypted) {
    return null;
  }
  if (mails.length === 0) return null;
  return (
    <div>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        onClick={() => {
          setOpen(true);
        }}
      >
        <Reply aria-hidden />
        {t('google.myMail.reply.open')}
      </Button>
      {open && (
        <ReplyDialog
          mails={mails}
          text={replyText(message.markdown)}
          onClose={() => {
            setOpen(false);
          }}
        />
      )}
    </div>
  );
}

/** Choosing the mail, checking its recipients and the text, then the
 * draft's link. In a portal, outside the message's own elements. */
function ReplyDialog({
  mails,
  text,
  onClose,
}: {
  mails: string[];
  text: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [mailId, setMailId] = useState(mails[0] ?? '');
  const [kept, setKept] = useState<ReplyDraft>();
  return createPortal(
    <Dialog
      open
      onClose={onClose}
      title={t(kept ? 'google.myMail.reply.keptTitle' : 'google.myMail.reply.title')}
      placement="center"
      size="md"
      closeLabel={t('google.drive.cancel')}
      onSubmit={(event) => {
        event.preventDefault();
      }}
    >
      {kept ? (
        <Kept draft={kept} onClose={onClose} />
      ) : (
        <>
          {mails.length > 1 && <MailChoice mails={mails} value={mailId} onChange={setMailId} />}
          <ReplyForm key={mailId} mailId={mailId} text={text} onKept={setKept} onClose={onClose} />
        </>
      )}
    </Dialog>,
    document.body,
  );
}

/** Which of the answer's mails is answered. */
function MailChoice({
  mails,
  value,
  onChange,
}: {
  mails: string[];
  value: string;
  onChange: (id: string) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const read = useMyMails(mails);
  // A mail is named by its subject and sender once read.
  const label = (mail: MyMail | undefined, n: number) =>
    mail
      ? `${mail.subject || t('google.myMail.noSubject')} — ${senderOf(mail)}`
      : t('google.myMail.reply.mailN', { n });
  return (
    <ChoiceGroup
      name={`${id}-mail`}
      legend={t('google.myMail.reply.which')}
      options={mails.map((m, i) => ({ value: m, label: label(read[i], i + 1) }))}
      value={value}
      onChange={(v) => {
        onChange(v);
      }}
    />
  );
}

function ReplyForm({
  mailId,
  text,
  onKept,
  onClose,
}: {
  mailId: string;
  text: string;
  onKept: (d: ReplyDraft) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const read = useMyMailText(mailId);
  const create = useCreateReplyDraft(mailId);
  const [body, setBody] = useState(text.slice(0, maxReply));
  const [all, setAll] = useState(false);
  const self = useMe().data?.email ?? '';
  const mail = read.data?.mail;
  return (
    <>
      <ErrorText error={read.error} />
      {mail && <Recipients mail={mail} self={self} all={all} />}
      {mail && replyRecipients(mail, self, true).cc.length > 0 && (
        <Checkbox
          id={`${id}-all`}
          label={t('google.myMail.reply.all')}
          checked={all}
          onChange={(event) => {
            setAll(event.target.checked);
          }}
        />
      )}
      <TextArea
        id={`${id}-text`}
        label={t('google.myMail.reply.text')}
        hint={t('google.myMail.reply.textHint')}
        value={body}
        rows={10}
        maxLength={maxReply}
        required
        onChange={(event) => {
          setBody(event.target.value);
        }}
      />
      <ErrorText error={create.error} />
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t('google.drive.cancel')}
        </Button>
        <Button
          type="button"
          variant="primary"
          disabled={!mail || body.trim() === ''}
          loading={create.isPending}
          onClick={() => {
            create.mutate({ text: body, replyAll: all }, { onSuccess: onKept });
          }}
        >
          {t('google.myMail.reply.create')}
        </Button>
      </DialogFooter>
    </>
  );
}

/** Whom the reply goes to, as the server will address it. */
function Recipients({ mail, self, all }: { mail: MyMail; self: string; all: boolean }) {
  const { to, cc } = replyRecipients(mail, self, all);
  return <Parties to={to} cc={cc} />;
}

/** A reply's recipients, as a mail client shows them. */
function Parties({ to, cc }: { to: ReplyDraft['to']; cc: ReplyDraft['to'] }) {
  const { t } = useTranslation();
  const names = (ps: ReplyDraft['to']) =>
    ps.map((p) => (p.name ? `${p.name} <${p.email}>` : p.email)).join(', ');
  return (
    <p>
      {t('google.myMail.reply.to', { to: names(to) })}
      {cc.length > 0 && (
        <>
          <br />
          {t('google.myMail.reply.cc', { cc: names(cc) })}
        </>
      )}
    </p>
  );
}

/** The kept draft: whom it goes to, and where to send it. */
function Kept({ draft, onClose }: { draft: ReplyDraft; onClose: () => void }) {
  const { t } = useTranslation();
  return (
    <>
      <p>{t('google.myMail.reply.keptBody', { subject: draft.subject })}</p>
      <Parties to={draft.to} cc={draft.cc ?? []} />
      <p>
        <TextLink href={draft.link} target="_blank" rel="noopener noreferrer">
          {t('google.myMail.reply.openDraft')}
        </TextLink>
      </p>
      <DialogFooter>
        <Button type="button" variant="primary" onClick={onClose}>
          {t('google.myMail.reply.done')}
        </Button>
      </DialogFooter>
    </>
  );
}
