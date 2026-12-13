// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Dialog, Pressable, SearchField, Stack } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useSettled } from '../../ui/settled';
import { ErrorText } from '../../ui/ErrorText';
import './gifs.css';
import { useHoverOrFocus, useReducedMotion } from '../../ui/motion';
import { GifFrame } from './GifFrame';
import { type Gif, gifImageUrl, useGifSearch } from './queries';

/** The composer's `/gif`: the GIF search in a dialog, which opens with
 * what followed the command. */
export function GifPicker({
  initial,
  onPick,
  onClose,
}: {
  initial: string;
  onPick: (gif: Gif) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('gifs.title')}
      closeLabel={t('chat.thread.close')}
      size="md"
    >
      <GifSearch initial={initial} onPick={onPick} />
    </Dialog>
  );
}

/**
 * A search of the GIF provider an admin enabled, through the server
 * (searchGifs), and the GIFs it found as buttons named by their titles:
 * in `/gif`'s dialog and the GIF tab of the composer's picker. Picking
 * one hands it to the draft (`onPick`); Send sends it. The previews come
 * from the server too and show their first frames, playing only while
 * hovered or focused and never for readers who ask for reduced motion.
 */
export function GifSearch({ initial, onPick }: { initial: string; onPick: (gif: Gif) => void }) {
  const { t } = useTranslation();
  const [query, setQuery] = useState(initial);
  const q = useSettled(query.trim());
  const found = useGifSearch(q);
  const items = found.data ?? [];
  return (
    <Stack gap={12}>
      <SearchField
        label={t('gifs.search')}
        placeholder={t('gifs.search')}
        shortcut=""
        value={query}
        onChange={(event) => {
          setQuery(event.target.value);
        }}
      />
      <p className="hint" role="status">
        {q === '' || found.isPending || found.isError
          ? ''
          : items.length === 0
            ? t('gifs.none')
            : t('gifs.found', { count: items.length })}
      </p>
      <ErrorText error={found.error} />
      {items.length > 0 && (
        <ul className="gif-grid">
          {items.map((g) => (
            <li key={g.id}>
              <GifChoice gif={g} label={t('gifs.choose', { title: g.title })} onPick={onPick} />
            </li>
          ))}
        </ul>
      )}
      <p className="hint">{t('gifs.attribution')}</p>
    </Stack>
  );
}

/** One found GIF as a button that adds it to the draft, in a box of its
 * shape; its preview plays only while the button is hovered or focused. */
function GifChoice({
  gif,
  label,
  onPick,
}: {
  gif: Gif;
  label: string;
  onPick: (gif: Gif) => void;
}) {
  const reduced = useReducedMotion();
  const [ref, active] = useHoverOrFocus<HTMLImageElement>();
  return (
    <Pressable
      layout="block"
      aria-label={label}
      title={gif.title}
      onClick={() => {
        onPick(gif);
      }}
    >
      <GifFrame
        imgRef={ref}
        src={gifImageUrl(gif.id, !active || reduced)}
        alt=""
        title={gif.title}
        width={gif.width}
        height={gif.height}
      />
    </Pressable>
  );
}
