// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { CommandBar, CommandEmpty, CommandGroup, CommandRow, Dialog } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { Hash, Lock, Search, UserRound, Users } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { maxChannelSearch, unreadWords, useChannelDirectory } from '../../channels';
import { useTitle, type Channel, useMyChannels, useModShortcut } from '../..';
import { type Destination, type Row, switcherRows } from './switcherRows';
import { maxPeopleSearch, usePeopleSearch } from '../../../people/picker';

const apple = /Mac|iPhone|iPad/.test(navigator.userAgent);

/** Ctrl+K (⌘K on a Mac) opens the quick switcher from anywhere, a text
 * field too, but not on top of another modal. */
export function QuickSwitcher({ me }: { me: string }) {
  const [open, setOpen] = useState(false);
  useModShortcut('k', () => {
    setOpen(true);
  });
  if (!open) return null;
  return (
    <SwitcherDialog
      me={me}
      onClose={() => {
        setOpen(false);
      }}
    />
  );
}

/** The icon of a conversation's row: what kind it is. */
function KindIcon({ channel }: { channel: Channel | undefined }) {
  if (!channel) return <UserRound aria-hidden />;
  if (channel.kind === 'private') return <Lock aria-hidden />;
  if (channel.kind === 'public') return <Hash aria-hidden />;
  return <Users aria-hidden />;
}

/** Goes where a row leads, closing the switcher. */
function useGo(onClose: () => void) {
  const navigate = useNavigate();
  return (d: Destination) => {
    onClose();
    if (d.to === 'channel')
      void navigate({ to: '/channels/$channelId', params: { channelId: d.id } });
    else if (d.to === 'person') void navigate({ to: '/direct/$userId', params: { userId: d.id } });
    else void navigate({ to: '/search', search: { q: d.q } });
  };
}

/** The switcher: recent conversations, then what matches the typed name
 * among one's conversations, public channels and people, and searching
 * the messages for it, which is the search page's own. */
function SwitcherDialog({ me, onClose }: { me: string; onClose: () => void }) {
  const { t } = useTranslation();
  const title = useTitle();
  const [q, setQ] = useState('');
  const mine = useMyChannels().data ?? [];
  // The server finds the public channels by the text among hundreds;
  // "#general" names the channel general.
  const channelText = q.trim().replace(/^#/, '').slice(0, maxChannelSearch);
  const publicChannels = useChannelDirectory(channelText, 'name', true, { type: 'public' }).items;
  const people = usePeopleSearch(q, 8).people.filter((p) => p.kind === 'person');
  const byId = new Map([...mine, ...publicChannels].map((c) => [c.id, c]));
  const groups = switcherRows({
    q,
    mine,
    publicChannels,
    people,
    title: (c) => title(c, me),
    meta: (c) => unreadWords(t, c.unreadCount ?? 0, c.unread === true).join(''),
  });
  const go = useGo(onClose);
  const group = (label: string, rows: Row[]) =>
    rows.length > 0 && (
      <CommandGroup label={label}>
        {rows.map((r) => (
          <CommandRow
            key={r.key}
            label={r.label}
            meta={r.meta}
            onSelect={() => {
              go(r.go);
            }}
          >
            <KindIcon channel={r.go.to === 'channel' ? byId.get(r.go.id) : undefined} />
          </CommandRow>
        ))}
      </CommandGroup>
    );
  const typed = q.trim();
  return (
    <Dialog open onClose={onClose} title={t('switcher.title')} placement="center" size="md">
      <CommandBar
        label={t('switcher.label')}
        placeholder={t('switcher.placeholder')}
        value={q}
        // The bar takes no length (a design system gap); the directory
        // searches at most this much.
        onValueChange={(next) => {
          setQ(next.slice(0, maxPeopleSearch));
        }}
        hints={[
          t('switcher.hintMove'),
          t('switcher.hintOpen'),
          t('switcher.hintClose'),
          { keys: apple ? '⌥↑↓' : 'Alt+↑↓', label: t('switcher.hintStep') },
        ]}
        privacyNote={t('switcher.privacy')}
      >
        {group(t('switcher.recent'), groups.recent)}
        {group(t('switcher.conversations'), groups.conversations)}
        {group(t('switcher.others'), groups.others)}
        {group(t('switcher.people'), groups.people)}
        {typed !== '' && (
          <CommandGroup label={t('switcher.search')}>
            <CommandRow
              label={t('switcher.searchFor', { q: typed })}
              meta=""
              onSelect={() => {
                go({ to: 'search', q: typed });
              }}
            >
              <Search aria-hidden />
            </CommandRow>
          </CommandGroup>
        )}
        {typed === '' && groups.recent.length === 0 && (
          <CommandEmpty>{t('switcher.none')}</CommandEmpty>
        )}
      </CommandBar>
    </Dialog>
  );
}
