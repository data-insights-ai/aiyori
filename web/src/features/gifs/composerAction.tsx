// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { ComposerAction } from '../slots';
import { readKept, useKeptState } from '../../ui/keptState';
import { ChosenGif } from './ChosenGif';
import { GifPicker, GifSearch } from './GifPicker';
import { type Gif, useGifSettings } from './queries';
import './gifs.css';

/** While GIF search is on: the GIF tab of the composer's picker, and
 * `/gif`, which opens the search with what follows it. A GIF picked in
 * either goes into the draft, shown above the text with a way to take it
 * out, and is sent with Send after the text; picking another replaces
 * it. Like files, it stays when a command takes the text. While Send
 * sends an email, which would carry the GIF as raw Markdown, neither is
 * offered, and a GIF chosen before blocks Send email until it is removed
 * (useDraft). */
export const gifAction: ComposerAction = function useGifAction(context) {
  const { t } = useTranslation();
  const [query, setQuery] = useState<string>();
  // Kept beyond the composer, as its text and files are.
  const key = `gif:${context.channelId}:${context.threadRootId ?? ''}`;
  const [chosen, setChosen] = useKeptState<Gif>(key);
  const offered = useGifSettings().data?.enabled === true && !context.external;
  const close = () => {
    setQuery(undefined);
  };
  return {
    markdown: chosen?.markdown,
    onSent: () => {
      setChosen(undefined);
    },
    restore: () => () => {
      if (chosen && readKept(key) === undefined) setChosen(chosen);
    },
    above: chosen && (
      <ChosenGif
        gif={chosen}
        onRemove={() => {
          setChosen(undefined);
          document.getElementById(context.fieldId)?.focus();
        }}
      />
    ),
    localCommands: {
      gif: context.external
        ? null
        : (args, onDone) => {
            setQuery(args);
            onDone();
          },
    },
    ...(offered && {
      pickerTab: {
        id: 'gif',
        label: t('gifs.tab'),
        panel: ({ done }) => (
          <GifSearch
            initial=""
            onPick={(gif) => {
              setChosen(gif);
              done();
            }}
          />
        ),
      },
    }),
    below: !context.external && query !== undefined && (
      <GifPicker
        initial={query}
        onPick={(gif) => {
          setChosen(gif);
          close();
        }}
        onClose={close}
      />
    ),
  };
};
