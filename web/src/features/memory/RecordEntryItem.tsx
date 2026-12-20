// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  TextLink,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import { useKeptState } from '../../ui/keptState';
import { placeLink, usePlaceName } from '../chat';
import type { Proposal } from '../notify';
import { ConfirmButton, useEntryFacts } from './EntryRecord';
import { EntryDialog, type EntryMode } from './EntryDialog';
import { type ChannelEntry, useDeleteEntry } from './queries';

/** An entry an assistant proposes for a conversation's record, in Waiting
 * for you: its words and facts, accepted (through the dialog when an
 * action item lacks its owner or day) or rejected in place, with the way
 * to the record. */
export function RecordEntryItem({ proposal }: { proposal: Proposal }) {
  const { t } = useTranslation();
  const e = proposal.details as unknown as ChannelEntry;
  const facts = useEntryFacts(e).join(' · ');
  const placeName = usePlaceName();
  const reject = useDeleteEntry(e.channelId);
  // Kept beyond the item, which the phone and desk layouts mount anew.
  const [editing, setEditing] = useKeptState<EntryMode>(`waiting.entry.${e.id}`);
  return (
    <section aria-label={e.text}>
      <Notice tone="neutral">
        <NoticeText>
          <NoticeTitle>{e.text}</NoticeTitle>
          <NoticeBody>
            {facts}
            {' · '}
            <TextLink render={<Link {...placeLink(e.channelId)} />}>
              {t('memory.waiting.in', { place: placeName(e.channelId) })}
            </TextLink>
          </NoticeBody>
        </NoticeText>
        <NoticeAction>
          <ConfirmButton entry={e} onEdit={setEditing} />
          <Button
            size="sm"
            variant="secondary"
            aria-label={t('memory.record.rejectNamed', { name: e.text })}
            loading={reject.isPending}
            onClick={() => {
              reject.mutate(e.id);
            }}
          >
            {t('memory.record.reject')}
          </Button>
        </NoticeAction>
      </Notice>
      <ErrorText error={reject.error} />
      {editing && (
        <EntryDialog
          entry={e}
          mode={editing}
          onClose={() => {
            setEditing(undefined);
          }}
        />
      )}
    </section>
  );
}
