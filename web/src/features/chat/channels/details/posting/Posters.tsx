// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Badge, Button, Entry, EntryEnd, EntryList } from '@data-insights-ai/ui';
import { X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, useCreating } from '../../../../../ui/lists/collection';
import { FormDialog } from '../../../../../ui/page/dialogs';
import { useKnownGroups } from '../../..';
import { ErrorText } from '../../../../../ui/ErrorText';
import { PeoplePicker } from '../../../../people/picker';
import { useNames } from '../../../../people/directory';
import type { Channel } from '../../..';
import { type Poster, usePosters, useSetPosters } from './postingQueries';
import '../../channels.css';

/** Group values in the picker, apart from accounts' ids. */
const groupMark = 'group:';

/**
 * An announcement channel's posters: people, groups, assistants and
 * service accounts who post there besides its owners and admins. A
 * group's people post while they are in it; a guest only when named.
 * Owners and admins add and remove them; everyone else reads the list.
 */
export function Posters({ channel, manage }: { channel: Channel; manage: boolean }) {
  const { t } = useTranslation();
  const posters = usePosters(channel.id);
  const set = useSetPosters(channel.id);
  const adding = useCreating();
  const label = usePosterLabel();
  const list = posters.data ?? [];
  return (
    <Collection
      title={t('chat.posting.posters')}
      note={t('chat.posting.postersHint')}
      newLabel={t('chat.posting.add')}
      onNew={manage ? adding.start : undefined}
      pending={posters.isPending}
      error={<ErrorText error={posters.error ?? set.error} />}
      empty={
        list.length === 0 && { title: t('chat.posting.none'), body: t('chat.posting.noneBody') }
      }
    >
      {adding.opened && <AddPosters channelId={channel.id} posters={list} onClose={adding.close} />}
      <EntryList label={t('chat.posting.posters')}>
        {list.map((p) => {
          const name = label(p);
          return (
            <Entry key={p.id}>
              <span className="entry-named">
                <bdi>{name}</bdi>
                {p.kind === 'group' && <Badge tone="neutral">{t('chat.posting.groupMark')}</Badge>}
              </span>
              <EntryEnd>
                {manage && (
                  <Button
                    variant="ghost"
                    size="sm"
                    iconOnly
                    aria-label={t('chat.posting.remove', { name })}
                    title={t('chat.posting.remove', { name })}
                    loading={set.isPending}
                    onClick={() => {
                      set.mutate(list.filter((x) => x.id !== p.id));
                    }}
                  >
                    <X aria-hidden />
                  </Button>
                )}
              </EntryEnd>
            </Entry>
          );
        })}
      </EntryList>
    </Collection>
  );
}

/** A poster's name: a group's handle and name, an account's display name. */
function usePosterLabel() {
  const groups = useKnownGroups() ?? [];
  const names = useNames();
  return (p: Poster) => {
    if (p.kind === 'account') return names(p.id);
    const g = groups.find((x) => x.id === p.id);
    return g ? `@${g.handle} – ${g.displayName}` : p.id;
  };
}

/** Adds posters in one dialog: accounts from the directory and groups. */
function AddPosters({
  channelId,
  posters,
  onClose,
}: {
  channelId: string;
  posters: Poster[];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [chosen, setChosen] = useState<string[]>([]);
  const set = useSetPosters(channelId);
  const named = posters.map((p) => p.id);
  const groupOptions = (useKnownGroups() ?? [])
    .filter((g) => !named.includes(g.id))
    .map((g) => ({
      value: groupMark + g.id,
      label: `@${g.handle} – ${g.displayName}`,
      marks: [{ label: t('chat.posting.groupMark') }],
    }));
  const added: Poster[] = chosen.map((v) =>
    v.startsWith(groupMark)
      ? { kind: 'group', id: v.slice(groupMark.length) }
      : { kind: 'account', id: v },
  );
  return (
    <FormDialog
      eyebrow={t('chat.posting.posters')}
      title={t('chat.posting.add')}
      submitLabel={t('chat.posting.addSubmit')}
      pending={set.isPending}
      canSubmit={chosen.length > 0}
      onClose={onClose}
      onSubmit={() => {
        set.mutate([...posters, ...added], { onSuccess: onClose });
      }}
    >
      <PeoplePicker
        id={`add-posters-${channelId}`}
        label={t('chat.posting.addLabel')}
        values={chosen}
        onChange={setChosen}
        exclude={named}
        also={groupOptions}
      />
      <ErrorText error={set.error} />
    </FormDialog>
  );
}
