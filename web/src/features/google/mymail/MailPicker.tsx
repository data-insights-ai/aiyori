// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter, TextArea, TextField } from '@data-insights-ai/ui';
import { Mail } from 'lucide-react';
import { useId, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { ErrorText } from '../../../ui/ErrorText';
import { useSettled } from '../../../ui/settled';
import { zoned } from '../../../ui/when';
import { useTimeZone } from '../../people';
import { useClock } from '../../people/preferences';
import { PickList } from '..';
import { mailQuoteMarkdown, quotable, senderOf } from './mailQuote';
import { type MyMail, useMyMailSearch, useMyMailText } from './myMailQueries';
import '../drive/drive.css';

/** Finds a mail in the person's own Gmail (Gmail's search words), then
 * lets them choose the part to quote, and gives `onPick` the message text
 * that shares it. In a portal: the composer is a form, and a form inside
 * a form submits the outer one. */
export function MailPicker({
  onClose,
  onPick,
}: {
  onClose: () => void;
  onPick: (markdown: string) => void;
}) {
  const { t } = useTranslation();
  const [chosen, setChosen] = useState<MyMail>();
  return createPortal(
    <Dialog
      open
      onClose={onClose}
      title={t(chosen ? 'google.myMail.quoteTitle' : 'google.myMail.pickTitle')}
      placement="center"
      size="md"
      closeLabel={t('google.drive.cancel')}
      onSubmit={(event) => {
        event.preventDefault();
        event.stopPropagation();
      }}
    >
      {chosen ? (
        <Quote
          mail={chosen}
          onBack={() => {
            setChosen(undefined);
          }}
          onPick={onPick}
        />
      ) : (
        <Search onChoose={setChosen} onClose={onClose} />
      )}
    </Dialog>,
    document.body,
  );
}

/** When a mail was sent, as the person reads dates. */
function useSentAt() {
  const { i18n } = useTranslation();
  const format = new Intl.DateTimeFormat(regional(i18n.language), {
    dateStyle: 'medium',
    timeStyle: 'short',
    ...zoned(useTimeZone()),
    ...useClock(),
  });
  return (mail: MyMail) => (mail.date ? format.format(new Date(mail.date)) : '');
}

function Search({ onChoose, onClose }: { onChoose: (m: MyMail) => void; onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const [q, setQ] = useState('');
  const search = useMyMailSearch(useSettled(q.trim()));
  const sentAt = useSentAt();
  const mails = search.data ?? [];
  return (
    <>
      <TextField
        id={id}
        type="search"
        label={t('google.myMail.search')}
        hint={t('google.myMail.searchHint')}
        labelTrack="prose"
        value={q}
        maxLength={500}
        onChange={(event) => {
          setQ(event.target.value);
        }}
      />
      <ErrorText error={search.error} />
      <PickList
        items={mails}
        status={
          search.isFetching
            ? t('google.drive.searching')
            : t('google.myMail.found', { count: mails.length })
        }
        icon={<Mail aria-hidden />}
        label={(m) =>
          t('google.myMail.item', {
            subject: m.subject || t('google.myMail.noSubject'),
            from: m.from.name ?? m.from.email,
            date: sentAt(m),
          })
        }
        onPick={onChoose}
        onClose={onClose}
      />
    </>
  );
}

function Quote({
  mail,
  onBack,
  onPick,
}: {
  mail: MyMail;
  onBack: () => void;
  onPick: (markdown: string) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const read = useMyMailText(mail.id);
  const [quote, setQuote] = useState<string>();
  const sentAt = useSentAt();
  const shown = quote ?? read.data?.text.slice(0, quotable).trim() ?? '';
  return (
    <>
      <p>
        <strong>{mail.subject || t('google.myMail.noSubject')}</strong>
        <br />
        <span className="drive-card-meta">
          {senderOf(mail)} · {sentAt(mail)}
        </span>
      </p>
      <ErrorText error={read.error} />
      <TextArea
        id={id}
        label={t('google.myMail.quote')}
        hint={t('google.myMail.quoteHint')}
        value={shown}
        rows={8}
        maxLength={quotable}
        disabled={read.isPending}
        onChange={(event) => {
          setQuote(event.target.value);
        }}
      />
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onBack}>
          {t('google.myMail.back')}
        </Button>
        <Button
          type="button"
          variant="primary"
          disabled={read.isPending}
          onClick={() => {
            onPick(mailQuoteMarkdown(mail, shown, sentAt(mail), t('google.myMail.noSubject')));
          }}
        >
          {t('google.myMail.share')}
        </Button>
      </DialogFooter>
    </>
  );
}
