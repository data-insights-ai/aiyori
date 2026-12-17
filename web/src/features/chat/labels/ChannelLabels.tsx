// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Entry, EntryEnd, EntryList, Select } from '@data-insights-ai/ui';
import { X } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, useCreating } from '../../../ui/lists/collection';
import { FormDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import { type Label, useChannelLabel, useChannelLabels, useLabels } from './labelQueries';

/**
 * A channel's labels in its settings: the workspace's workflows that name
 * a label reach every channel with it (ADR 0037). Its owners and admins
 * (manage) put a label on and take it off; every reader sees them. A
 * direct conversation has none and asks for none. No workflow runs in an
 * end-to-end encrypted channel, labelled or not, and its hint says so.
 */
export function ChannelLabels({
  channel,
  manage,
}: {
  channel: { id: string; kind: string; archived: boolean; encrypted: boolean };
  manage: boolean;
}) {
  const { t } = useTranslation();
  const direct = channel.kind === 'direct';
  const labels = useChannelLabels(channel.id, !direct);
  const change = useChannelLabel(channel.id);
  const adding = useCreating();
  if (direct) return null;
  const may = manage && !channel.archived;
  const list = labels.data ?? [];
  // Only the label being taken off shows that it waits.
  const removing = change.isPending ? change.variables.labelId : undefined;
  return (
    <Collection
      title={t('chat.labels.channelTitle')}
      note={t(channel.encrypted ? 'chat.labels.channelHintEncrypted' : 'chat.labels.channelHint')}
      newLabel={t('chat.labels.add')}
      onNew={may ? adding.start : undefined}
      pending={labels.isPending}
      error={<ErrorText error={labels.error ?? change.error} />}
      empty={
        list.length === 0 && {
          title: t('chat.labels.channelNone'),
          body: t('chat.labels.channelNoneBody'),
        }
      }
    >
      {adding.opened && <AddLabel channelId={channel.id} on={list} onClose={adding.close} />}
      <EntryList label={t('chat.labels.channelTitle')}>
        {list.map((l) => (
          <Entry key={l.id}>
            <bdi>{l.name}</bdi>
            <EntryEnd>
              {may && (
                <Button
                  variant="ghost"
                  size="sm"
                  iconOnly
                  aria-label={t('chat.labels.remove', { name: l.name })}
                  title={t('chat.labels.remove', { name: l.name })}
                  loading={removing === l.id}
                  onClick={() => {
                    change.mutate({ labelId: l.id, on: false });
                  }}
                >
                  <X aria-hidden />
                </Button>
              )}
            </EntryEnd>
          </Entry>
        ))}
      </EntryList>
    </Collection>
  );
}

/** Puts one of the labels the channel lacks on it. */
function AddLabel({
  channelId,
  on,
  onClose,
}: {
  channelId: string;
  on: Label[];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const all = useLabels();
  const change = useChannelLabel(channelId);
  const offered = (all.data ?? []).filter((l) => !on.some((x) => x.id === l.id));
  const [chosen, setChosen] = useState('');
  const value = chosen || offered[0]?.id || '';
  return (
    <FormDialog
      eyebrow={t('chat.labels.channelTitle')}
      title={t('chat.labels.add')}
      submitLabel={t('chat.labels.addSubmit')}
      pending={change.isPending}
      canSubmit={value !== ''}
      onClose={onClose}
      onSubmit={() => {
        change.mutate({ labelId: value, on: true }, { onSuccess: onClose });
      }}
    >
      {offered.length === 0 && !all.isPending ? (
        <p>{t('chat.labels.noneLeft')}</p>
      ) : (
        <Select
          id={`${id}-label`}
          label={t('chat.labels.label')}
          value={value}
          onChange={(event) => {
            setChosen(event.target.value);
          }}
        >
          {offered.map((l) => (
            <option key={l.id} value={l.id}>
              {l.name}
            </option>
          ))}
        </Select>
      )}
      <ErrorText error={all.error ?? change.error} />
    </FormDialog>
  );
}
